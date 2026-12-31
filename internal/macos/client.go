package macos

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// macrecovery protocol (acidanthera fetch-macOS-v2.py against osrecovery.apple.com):
//
//  1. GET  http://osrecovery.apple.com/            (User-Agent: InternetRecovery/1.0) -> Set-Cookie: session=...
//  2. POST http://osrecovery.apple.com/InstallationPayload/RecoveryImage
//     body "cid=<16 hex>\nsn=<MLB>\nbid=<board-id>\nk=<64 hex>\nfg=<64 hex>\nos=<default|latest>\n"
//     (Content-Type: text/plain, Cookie: the session cookie)
//     -> "KEY: value" lines; required: AP product, AU image URL, AH image hash, AT image session,
//     CU chunklist URL, CH chunklist hash, CT chunklist session.
//  3. GET the chunklist URL with Cookie: AssetToken=<CT>, then the image URL with AssetToken=<AT>.
//  4. Verify: sha256 of each download against AH/CH, then the chunklist itself (ParseChunklist +
//     VerifySignature + VerifyImage).
const (
	defaultBaseURL = "http://osrecovery.apple.com"
	userAgent      = "InternetRecovery/1.0"
)

// Client is a macrecovery client.
type Client struct {
	HTTP *http.Client // nil = http.Client with a 5-minute timeout (the image is ~1 GB)
	Base string       // "" = http://osrecovery.apple.com
	// Progress, when set, is called with (done, total) bytes while downloading (total may be -1).
	Progress func(done, total int64)
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 5 * time.Minute}
}

func (c *Client) baseURL() string {
	if c.Base != "" {
		return strings.TrimRight(c.Base, "/")
	}
	return defaultBaseURL
}

// FetchOptions is one recovery fetch.
type FetchOptions struct {
	Version  string // catalog version (name/number); "" errors
	OutDir   string // where BaseSystem.dmg / BaseSystem.chunklist are written
	BoardID  string // "" = the catalog board-id of the version
	MLB      string // "" = the zero MLB (generic recovery)
	OSType   string // "" = the catalog os_type ("default"/"latest")
	BaseName string // "" = "BaseSystem" (file names <BaseName>.dmg / <BaseName>.chunklist)
}

// FetchResult is what a successful fetch produced.
type FetchResult struct {
	Version   Version
	Product   string // AP: e.g. "082-12345-001 com.apple.recovery"
	DMPath    string
	ChunkPath string
	DMSize    int64
	ChunkSize int64
	Chunklist *Chunklist // parsed (signature verified)
	CachedDir string
}

// Fetch downloads the recovery BaseSystem + chunklist of a version, verifies both and returns the paths.
// Files are written as <OutDir>/<BaseName>.{chunklist,dmg} (the chunklist first, so a rerun reuses nothing
// blindly: both downloads are always re-verified).
func (c *Client) Fetch(ctx context.Context, o FetchOptions) (*FetchResult, error) {
	ver, err := Lookup(o.Version)
	if err != nil {
		return nil, err
	}
	if o.OutDir == "" {
		return nil, fmt.Errorf("macos fetch: OutDir required")
	}
	base := o.BaseName
	if base == "" {
		base = "BaseSystem"
	}
	bid := o.BoardID
	if bid == "" {
		bid = ver.BoardID
	}
	mlb := o.MLB
	if mlb == "" {
		mlb = ver.MLB
	}
	osType := o.OSType
	if osType == "" {
		osType = ver.OSType
	}

	hc := c.httpClient()
	session, err := c.session(ctx, hc)
	if err != nil {
		return nil, err
	}
	info, err := c.payload(ctx, hc, session, bid, mlb, osType)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(o.OutDir, 0o755); err != nil {
		return nil, err
	}
	chunkPath := filepath.Join(o.OutDir, base+".chunklist")
	dmgPath := filepath.Join(o.OutDir, base+".dmg")

	chunkData, chunkSum, err := c.download(ctx, hc, info["CU"], info["CT"], chunkPath, c.Progress)
	if err != nil {
		return nil, fmt.Errorf("chunklist: %w", err)
	}
	if !strings.EqualFold(chunkSum, info["CH"]) {
		os.Remove(chunkPath)
		return nil, fmt.Errorf("chunklist: sha256 %s does not match the server's %s", chunkSum, info["CH"])
	}
	chunkBytes, err := os.ReadFile(chunkPath)
	if err != nil {
		return nil, err
	}
	cl, err := ParseChunklist(chunkBytes)
	if err != nil {
		os.Remove(chunkPath)
		return nil, fmt.Errorf("chunklist: %w", err)
	}
	if err := cl.VerifySignature(); err != nil {
		os.Remove(chunkPath)
		return nil, fmt.Errorf("chunklist: %w", err)
	}

	_, dmgSum, err := c.download(ctx, hc, info["AU"], info["AT"], dmgPath, c.Progress)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", info["AP"], err)
	}
	if !strings.EqualFold(dmgSum, info["AH"]) {
		os.Remove(dmgPath)
		return nil, fmt.Errorf("%s: sha256 %s does not match the server's %s", base+".dmg", dmgSum, info["AH"])
	}
	f, err := os.Open(dmgPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := VerifyImage(cl, f); err != nil {
		return nil, fmt.Errorf("%s vs chunklist: %w", base+".dmg", err)
	}
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return &FetchResult{
		Version:   ver,
		Product:   info["AP"],
		DMPath:    dmgPath,
		ChunkPath: chunkPath,
		DMSize:    st.Size(),
		ChunkSize: chunkData,
		Chunklist: cl,
		CachedDir: o.OutDir,
	}, nil
}

// session performs the initial GET and returns the "session=" cookie.
func (c *Client) session(ctx context.Context, hc *http.Client) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+"/", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Connection", "close")
	resp, err := hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("macrecovery session: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("macrecovery session: HTTP %s", resp.Status)
	}
	for _, v := range resp.Header.Values("Set-Cookie") {
		for _, cookie := range strings.Split(v, ";") {
			if s, ok := strings.CutPrefix(strings.TrimSpace(cookie), "session="); ok && s != "" {
				return "session=" + s, nil
			}
		}
	}
	return "", fmt.Errorf("macrecovery session: no session cookie in the response")
}

// payload POSTs the InstallationPayload/RecoveryImage query and parses the "KEY: value" response.
func (c *Client) payload(ctx context.Context, hc *http.Client, session, bid, mlb, osType string) (map[string]string, error) {
	rnd := rand.New(rand.NewSource(time.Now().UnixNano()))
	body := strings.Join([]string{
		"cid=" + randHex(rnd, 16),
		"sn=" + mlb,
		"bid=" + bid,
		"k=" + randHex(rnd, 64),
		"fg=" + randHex(rnd, 64),
		"os=" + osType,
		"",
	}, "\n")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL()+"/InstallationPayload/RecoveryImage", strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Connection", "close")
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Cookie", session)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("macrecovery payload: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("macrecovery payload: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("macrecovery payload: HTTP %s: %s", resp.Status, strings.TrimSpace(string(data)))
	}
	info := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if k, v, ok := strings.Cut(line, ": "); ok {
			info[k] = v
		}
	}
	for _, k := range []string{"AP", "AU", "AH", "AT", "CU", "CH", "CT"} {
		if info[k] == "" {
			return nil, fmt.Errorf("macrecovery payload: missing key %s (bid=%s os=%s): %s", k, bid, osType, strings.TrimSpace(string(data)))
		}
	}
	return info, nil
}

// download GETs url with the AssetToken cookie into path (atomic: <path>.part then rename), hashing while
// streaming. Returns (bytes written, hex sha256).
func (c *Client) download(ctx context.Context, hc *http.Client, url, token, path string, progress func(int64, int64)) (int64, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Connection", "close")
	req.Header.Set("Cookie", "AssetToken="+token)
	resp, err := hc.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("GET %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return 0, "", fmt.Errorf("GET %s: HTTP %s", url, resp.Status)
	}
	part := path + ".part"
	f, err := os.Create(part)
	if err != nil {
		return 0, "", err
	}
	h := sha256.New()
	buf := make([]byte, 1<<20)
	var total int64
	err = func() error {
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := f.Write(buf[:n]); werr != nil {
					return werr
				}
				h.Write(buf[:n])
				total += int64(n)
				if progress != nil {
					progress(total, resp.ContentLength)
				}
			}
			if rerr == io.EOF {
				return nil
			}
			if rerr != nil {
				return rerr
			}
		}
	}()
	if err != nil {
		f.Close()
		os.Remove(part)
		return total, "", err
	}
	if cerr := f.Close(); cerr != nil {
		os.Remove(part)
		return total, "", cerr
	}
	if err := os.Rename(part, path); err != nil {
		os.Remove(part)
		return total, "", err
	}
	sum := h.Sum(nil)
	return total, hex.EncodeToString(sum), nil
}

// randHex returns n uppercase hex characters (the macrecovery cid/k/fg values).
func randHex(rnd *rand.Rand, n int) string {
	const hexDigits = "0123456789ABCDEF"
	b := make([]byte, n)
	for i := range b {
		b[i] = hexDigits[rnd.Intn(16)]
	}
	return string(b)
}
