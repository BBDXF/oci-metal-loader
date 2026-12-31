package main

// `omloader macos list|fetch|create|install`: macOS-on-Linux stage 1 (docs/macos-on-linux.md).
//
//	list     the version catalog (board-id / CPU model per macOS version)
//	fetch    download BaseSystem.dmg + BaseSystem.chunklist of a version through macrecovery
//	         (osrecovery.apple.com), sha256-verified against the server hashes and the Apple chunklist
//	create   build a kvm-vm image: empty raw base disk + image.yaml (profile macos) + OpenCore media
//	         (pinned LongQT-sea/OpenCore-ISO download by default; acidanthera OpenCorePkg zip with a
//	         generated config.plist, or a user-supplied file) + the recovery media FAT32 disk
//	install  boot the image with the OpenCore media AND the recovery disk attached (the installer
//	         phase); afterwards a plain boot (kvm run / boot) uses image.yaml alone and boots the
//	         installed system through OpenCore.
//
// The recovery media is built with internal/macos's FAT32 builder (no hdiutil/mtools): MBR + FAT32
// partition holding com.apple.recovery.boot/{BaseSystem.dmg,BaseSystem.chunklist}, the layout
// OpenCorePkg's build-image.sh produces and what OpenCore scans for.

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"omloader/internal/config"
	"omloader/internal/kvm"
	"omloader/internal/macos"
	"omloader/internal/snapmgr"
)

// Pinned OpenCore sources (docs/macos-on-linux.md §4.4): the primary media is the prebuilt
// LongQT-sea/OpenCore-ISO (a real ISO9660 image, MIT); the fallback is an acidanthera OpenCorePkg
// release zip (BOOTX64.EFI + OpenCore.efi + Drivers + a generated minimal config.plist) packed onto
// a FAT32 disk image.
const (
	opencoreISOURL  = "https://github.com/LongQT-sea/OpenCore-ISO/releases/download/v0.7/LongQT-OpenCore-v0.7.iso"
	opencoreISOName = "LongQT-OpenCore-v0.7.iso"
	opencoreISOSize = 15884288
	opencoreISOSha  = "287328995d4198f1b05166f087d85bf7ef66bedafe150d17ad112ac8de60051d"

	opencorePkgURL  = "https://github.com/acidanthera/OpenCorePkg/releases/download/1.0.8/OpenCore-1.0.8-RELEASE.zip"
	opencorePkgName = "OpenCore-1.0.8-RELEASE.zip"
	opencorePkgSha  = "2011e8b7216ecb2645d97ea710df965947edd406846e92050b9bc4190be6d27b"
)

const macosUsage = `usage: omloader macos <command>

  list [--json]                                  the macOS version catalog (macrecovery board-ids, QEMU CPU models)
  fetch VERSION [--os default|latest] [--cache DIR] [--refetch]
                                                 download + verify BaseSystem.dmg/.chunklist into the cache
  create NAME --version VERSION [--size 64G] [--opencore download|pkg|PATH] [--cache DIR] [--refetch]
            [--images-root DIR] [--snap-root DIR] [-c omloader.yaml] [--force]
                                                 create the kvm-vm image (raw base disk, image.yaml, OpenCore media,
                                                 recovery media); VERSION/fetch downloads land in the cache
  install NAME [--instance SFX] [--snapshot S] [--dry-run] [--images-root DIR] [--snap-root DIR] [-c omloader.yaml]
                                                 boot the installer phase (OpenCore media + recovery disk attached)

After the installer finishes, boot normally ('omloader kvm run NAME' / the TUI): image.yaml's
extra_disks (the OpenCore media) stays attached and the guest boots the installed system from the base
disk. See docs/macos-on-linux.md (stage 1: recovery BaseSystem media, unverified on real hardware).
`

var macosNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func runMacOS(args []string, out, errw io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(out, macosUsage)
		return 0
	}
	switch args[0] {
	case "list":
		return macosList(args[1:], out, errw)
	case "fetch":
		return macosFetch(args[1:], out, errw)
	case "create":
		return macosCreate(args[1:], out, errw)
	case "install":
		return macosInstall(args[1:], out, errw)
	}
	fmt.Fprintf(errw, "error: unknown macos command %q\n%s", args[0], macosUsage)
	return 1
}

func init() { m4Commands["macos"] = runMacOS }

// ---- list ----

func macosList(args []string, out, errw io.Writer) int {
	fs := flag.NewFlagSet("macos list", flag.ContinueOnError)
	fs.SetOutput(errw)
	asJSON := fs.Bool("json", false, "JSON output")
	if pos, err := parse(fs, args); err != nil || len(pos) > 0 {
		return 1
	}
	vers := macos.Versions()
	if *asJSON {
		b, _ := json.MarshalIndent(vers, "", "  ")
		fmt.Fprintln(out, string(b))
		return 0
	}
	fmt.Fprintf(out, "%-10s %-6s %-22s %-22s %-14s %s\n", "VERSION", "CPU", "BOARD-ID", "OS TYPE", "RECOMMENDED", "LABEL")
	for _, v := range vers {
		rec := ""
		if v.Recommended {
			rec = "*"
		}
		fmt.Fprintf(out, "%-10s %-6s %-22s %-22s %-14s %s\n", v.Name, v.CPUModel, v.BoardID, v.OSType, rec, v.Label)
	}
	return 0
}

// ---- fetch ----

func macosFetch(args []string, out, errw io.Writer) int {
	fail := func(err error) int { fmt.Fprintln(errw, "error:", err); return 1 }
	fs := flag.NewFlagSet("macos fetch", flag.ContinueOnError)
	fs.SetOutput(errw)
	osType := fs.String("os", "", "default | latest (default: the catalog's os type for the version)")
	cacheFlag := fs.String("cache", "", "cache dir (default <cache.path>/macos/<version>)")
	refetch := fs.Bool("refetch", false, "re-download even when the cache has the files")
	cfgPath := fs.String("c", "", "global omloader.yaml (for the default cache path)")
	pos, err := parse(fs, args)
	if err != nil {
		return 1
	}
	if len(pos) != 1 {
		fmt.Fprint(errw, macosUsage)
		return 1
	}
	ver, err := macos.Lookup(pos[0])
	if err != nil {
		return fail(err)
	}
	c, err := loadCfg(*cfgPath)
	if err != nil {
		return fail(err)
	}
	cacheDir := macosCacheDir(c, *cacheFlag, ver.Name)
	_, chunk, err := ensureRecovery(context.Background(), cacheDir, ver.Name, *osType, *refetch, out, errw)
	if err != nil {
		return fail(fmt.Errorf("%s: %w", ver.Label, err))
	}
	fmt.Fprintln(out, filepath.Dir(chunk)+"/BaseSystem.dmg")
	fmt.Fprintln(out, chunk)
	return 0
}

// ---- cache / download helpers ----

// macosCacheDir is where fetch/create keep their downloads: <cache>/macos/<version>.
func macosCacheDir(c *config.Config, flagVal, version string) string {
	if flagVal != "" {
		return filepath.Join(flagVal, version)
	}
	base := c.Cache.Path
	if base == "" {
		base = "/OMLOADER/cache"
	}
	return filepath.Join(base, "macos", version)
}

func macosProgress(errw io.Writer) func(int64, int64) {
	var last time.Time
	return func(done, total int64) {
		if time.Since(last) < 300*time.Millisecond && done != total {
			return
		}
		last = time.Now()
		if total > 0 {
			fmt.Fprintf(errw, "\r  %s / %s (%d%%)   ", humanBytes(done), humanBytes(total), done*100/total)
		} else {
			fmt.Fprintf(errw, "\r  %s downloaded", humanBytes(done))
		}
	}
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// ensureRecovery returns (dmg, chunklist) of a version's recovery media in cacheDir, fetching when
// missing (or when refetch). osType "" = the catalog's os type.
func ensureRecovery(ctx context.Context, cacheDir, version, osType string, refetch bool, out, errw io.Writer) (string, string, error) {
	dmg := filepath.Join(cacheDir, "BaseSystem.dmg")
	chunk := filepath.Join(cacheDir, "BaseSystem.chunklist")
	if !refetch {
		if fi, e1 := os.Stat(dmg); e1 == nil && fi.Size() > 0 {
			if _, e2 := os.Stat(chunk); e2 == nil {
				return dmg, chunk, nil
			}
		}
	}
	c := &macos.Client{Progress: macosProgress(errw)}
	res, err := c.Fetch(ctx, macos.FetchOptions{Version: version, OutDir: cacheDir, OSType: osType})
	if err != nil {
		return "", "", err
	}
	fmt.Fprintf(errw, "\n  %s (%s, %s)\n", res.Version.Label, res.Product, humanBytes(res.DMSize))
	return res.DMPath, res.ChunkPath, nil
}

// downloadVerified GETs url into dst (atomic .part rename) and checks the sha256 (and size when given).
func downloadVerified(ctx context.Context, url, dst, wantSha string, wantSize int64, progress func(int64, int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "omloader")
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: HTTP %s", url, resp.Status)
	}
	part := dst + ".part"
	f, err := os.Create(part)
	if err != nil {
		return err
	}
	h := sha256.New()
	var total int64
	buf := make([]byte, 1<<20)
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
		return err
	}
	if cerr := f.Close(); cerr != nil {
		os.Remove(part)
		return cerr
	}
	got := hex.EncodeToString(h.Sum(nil))
	if wantSize > 0 && total != wantSize {
		os.Remove(part)
		return fmt.Errorf("%s: %d bytes, want %d", dst, total, wantSize)
	}
	if !strings.EqualFold(got, wantSha) {
		os.Remove(part)
		return fmt.Errorf("%s: sha256 %s, want %s", filepath.Base(dst), got, wantSha)
	}
	return os.Rename(part, dst)
}

// ensureOpenCoreISO downloads (when missing or refetch) and verifies the pinned OpenCore-ISO; returns its path.
func ensureOpenCoreISO(ctx context.Context, cacheDir string, refetch bool, errw io.Writer) (string, error) {
	dst := filepath.Join(cacheDir, opencoreISOName)
	if !refetch {
		if fi, err := os.Stat(dst); err == nil && fi.Size() == opencoreISOSize {
			return dst, nil
		}
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	fmt.Fprintf(errw, "downloading OpenCore-ISO v0.7 (%s)\n", humanBytes(opencoreISOSize))
	if err := downloadVerified(ctx, opencoreISOURL, dst, opencoreISOSha, opencoreISOSize, macosProgress(errw)); err != nil {
		return "", fmt.Errorf("OpenCore-ISO: %w", err)
	}
	fmt.Fprintln(errw, "  sha256 verified")
	return dst, nil
}

// ensureOpenCorePkg downloads (when missing or refetch) and verifies the pinned OpenCorePkg zip.
func ensureOpenCorePkg(ctx context.Context, cacheDir string, refetch bool, errw io.Writer) (string, error) {
	dst := filepath.Join(cacheDir, opencorePkgName)
	if !refetch {
		if fi, err := os.Stat(dst); err == nil && fi.Size() > 0 {
			return dst, nil
		}
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	fmt.Fprintln(errw, "downloading OpenCorePkg 1.0.8 zip")
	if err := downloadVerified(ctx, opencorePkgURL, dst, opencorePkgSha, 0, macosProgress(errw)); err != nil {
		return "", fmt.Errorf("OpenCorePkg: %w", err)
	}
	fmt.Fprintln(errw, "  sha256 verified")
	return dst, nil
}

// ---- create ----

func macosCreate(args []string, out, errw io.Writer) int {
	fail := func(err error) int { fmt.Fprintln(errw, "error:", err); return 1 }
	fs := flag.NewFlagSet("macos create", flag.ContinueOnError)
	fs.SetOutput(errw)
	version := fs.String("version", "", "macOS version (catalog name or number, e.g. sequoia / 15)")
	size := fs.String("size", "64G", "base disk size")
	ocSrc := fs.String("opencore", "download", "OpenCore media source: download (pinned OpenCore-ISO) | pkg (OpenCorePkg zip + generated config.plist) | PATH (user-supplied ISO/disk image)")
	cacheFlag := fs.String("cache", "", "cache dir for downloads (default <cache.path>/macos/<version>)")
	refetch := fs.Bool("refetch", false, "re-download even when the cache has the files")
	ir := fs.String("images-root", "", "images root (default storage.images.path)")
	sr := fs.String("snap-root", "", "snapshots root (default storage.snapshots.path)")
	cfgPath := fs.String("c", "", "global omloader.yaml")
	force := fs.Bool("force", false, "replace an existing image")
	pos, err := parse(fs, args)
	if err != nil {
		return 1
	}
	if len(pos) != 1 {
		fmt.Fprint(errw, macosUsage)
		return 1
	}
	name := pos[0]
	if !macosNameRe.MatchString(name) {
		return fail(fmt.Errorf("invalid image name %q", name))
	}
	ver, err := macos.Lookup(*version)
	if err != nil {
		return fail(err)
	}
	diskSize, err := macos.ParseSize(*size)
	if err != nil {
		return fail(err)
	}
	c, err := loadCfg(*cfgPath)
	if err != nil {
		return fail(err)
	}
	if *ir == "" {
		*ir = resolveImagesRoot(c, "")
	}
	if *sr == "" {
		*sr = c.Storage.Snapshots.Path
	}
	// an image name that reads as an instance key of an existing image makes that key ambiguous (as in `import`).
	if err := snapmgr.CheckImageName(name, func(key string) (string, string, bool) {
		cl := cleaner{imagesRoot: *ir}
		return instanceOf(key, cl.imageSet())
	}); err != nil {
		return fail(err)
	}
	dir := filepath.Join(*ir, name)
	if _, err := os.Stat(dir); err == nil && !*force {
		return fail(fmt.Errorf("%s already exists (use --force to replace)", dir))
	}
	tmp := dir + ".creating"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return fail(err)
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmp)
		}
	}()

	ctx := context.Background()
	cacheDir := macosCacheDir(c, *cacheFlag, ver.Name)

	// 1. recovery media (fetch when the cache has no verified copy)
	dmgPath, chunkPath, err := ensureRecovery(ctx, cacheDir, ver.Name, "", *refetch, out, errw)
	if err != nil {
		return fail(fmt.Errorf("recovery media: %w", err))
	}
	fmt.Fprintf(out, "recovery media: %s + %s\n", humanBytes(fileSize(dmgPath)), humanBytes(fileSize(chunkPath)))
	if err := macos.BuildRecoveryImage(filepath.Join(tmp, "recovery.img"), dmgPath, chunkPath); err != nil {
		return fail(fmt.Errorf("recovery image: %w", err))
	}

	// 2. OpenCore media
	var extra []config.KVMExtraDisk
	switch src := strings.ToLower(*ocSrc); {
	case src == "download" || src == "":
		iso, err := ensureOpenCoreISO(ctx, cacheDir, *refetch, errw)
		if err != nil {
			return fail(err)
		}
		if err := copyInto(iso, filepath.Join(tmp, "opencore.iso")); err != nil {
			return fail(err)
		}
		extra = []config.KVMExtraDisk{{File: "opencore.iso", Media: "cdrom"}}
	case src == "pkg":
		z, err := ensureOpenCorePkg(ctx, cacheDir, *refetch, errw)
		if err != nil {
			return fail(err)
		}
		if err := buildOpenCorePkgImage(z, filepath.Join(tmp, "opencore.img")); err != nil {
			return fail(err)
		}
		extra = []config.KVMExtraDisk{{File: "opencore.img", Writable: true}}
		fmt.Fprintln(errw, "note: OpenCorePkg media: no VirtualSMC.kext in the release zip; macOS 15+ may complain about the SMC (docs/macos-on-linux.md)")
	default:
		st, err := os.Stat(src)
		if err != nil || !st.Mode().IsRegular() {
			return fail(fmt.Errorf("--opencore %s: not a readable file", *ocSrc))
		}
		dst := "opencore.iso"
		d := config.KVMExtraDisk{File: dst, Media: "cdrom"}
		if strings.HasSuffix(strings.ToLower(src), ".img") || strings.HasSuffix(strings.ToLower(src), ".raw") {
			dst = "opencore.img"
			d = config.KVMExtraDisk{File: dst, Writable: true}
		}
		if err := copyInto(src, filepath.Join(tmp, dst)); err != nil {
			return fail(err)
		}
		extra = []config.KVMExtraDisk{d}
	}

	// 3. empty raw base disk (the kvm-vm stack loop-attaches it: raw only, no qcow2)
	base := filepath.Join(tmp, "base.raw")
	f, err := os.OpenFile(base, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
	if err != nil {
		return fail(err)
	}
	if err := f.Truncate(diskSize); err != nil {
		f.Close()
		return fail(err)
	}
	f.Close()

	// 4. image.yaml
	edMap := map[string]any{"file": extra[0].File}
	if extra[0].Media != "" {
		edMap["media"] = extra[0].Media
	}
	if extra[0].Writable {
		edMap["writable"] = true
	}
	yml := map[string]any{
		"name": name, "type": config.TypeKVMVM, "format": "raw", "base": "base.raw",
		"snapshots": map[string]any{"mode": "dm-snapshot"},
		"kvm": map[string]any{
			"profile":     config.KVMProfileMacOS,
			"firmware":    "uefi",
			"macos":       map[string]any{"version": ver.Name},
			"extra_disks": []any{edMap},
		},
	}
	b, err := yaml.Marshal(yml)
	if err != nil {
		return fail(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "image.yaml"), b, 0o644); err != nil {
		return fail(err)
	}
	if *force {
		os.RemoveAll(dir)
	}
	if err := os.Rename(tmp, dir); err != nil {
		return fail(err)
	}
	ok = true
	fmt.Fprintf(out, "created: %s (%s, %s disk, OpenCore: %s)\n", dir, ver.Label, *size, extra[0].File)
	fmt.Fprintf(out, "next:    omloader macos install %s   (installer phase; afterwards boot normally)\n", name)
	return 0
}

func fileSize(p string) int64 {
	if st, err := os.Stat(p); err == nil {
		return st.Size()
	}
	return 0
}

// copyInto copies src into the directory dst names (dst = full target path); sparse-friendly plain copy.
func copyInto(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// buildOpenCorePkgImage packs an OpenCorePkg release zip into a FAT32 disk image:
// EFI/BOOT/BOOTX64.EFI, EFI/OC/{OpenCore.efi,config.plist,Drivers/*,Tools/*}. OVMF skips the macOS base
// and the recovery disk on this one and finds \EFI\BOOT\BOOTX64.EFI. Best effort / unverified.
func buildOpenCorePkgImage(zipPath, dst string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()
	var files []macos.Fat32File
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() {
			continue
		}
		name := strings.TrimPrefix(zf.Name, "/")
		if !strings.HasPrefix(name, "X64/EFI/") {
			continue
		}
		if b := filepath.Base(name); strings.HasPrefix(b, ".") {
			continue // .contentFlavour/.contentVisibility resource-fork metadata
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		// Fat32File streams lazily from Src; the zip entries are read into memory (the drivers are small, < 2 MiB each).
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return err
		}
		files = append(files, macos.Fat32File{Path: strings.TrimPrefix(name, "X64/"), Data: data})
	}
	files = append(files, macos.Fat32File{Path: "EFI/OC/config.plist", Data: []byte(minimalOpenCoreConfig)})
	_, err = macos.BuildFat32Image(dst, "OPENCORE", files)
	return err
}

// minimalOpenCoreConfig is the generated config.plist of the OpenCorePkg fallback (all keys optional
// for OpenCore; this covers what an OVMF boot of the recovery media needs). Unverified: see docs.
const minimalOpenCoreConfig = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- generated by omloader macos create --opencore pkg (minimal config; docs/macos-on-linux.md) -->
<plist version="1.0">
<dict>
	<key>ACPI</key>
	<dict>
		<key>Quirks</key>
		<dict/>
	</dict>
	<key>BootProtect</key>
	<dict>
		<key>BootstrapShort</key>
		<array/>
	</dict>
	<key>DeviceProperties</key>
	<dict>
		<key>Add</key>
		<dict/>
		<key>Delete</key>
		<dict/>
	</dict>
	<key>Kernel</key>
	<dict>
		<key>Block</key>
		<array/>
		<key>Force</key>
		<array/>
		<key>Patch</key>
		<array/>
		<key>Quirks</key>
		<dict>
			<key>AppleCpuPmCfgLock</key>
			<false/>
			<key>AppleXcpmCfgLock</key>
			<false/>
			<key>DisableIoMapper</key>
			<false/>
			<key>PanicNoKextChecksum</key>
			<true/>
		</dict>
	</dict>
	<key>Misc</key>
	<dict>
		<key>Boot</key>
		<dict>
			<key>ShowMenu</key>
			<true/>
			<key>Timeout</key>
			<integer>-1</integer>
		</dict>
		<key>Debug</key>
		<dict>
			<key>Apple</key>
			<false/>
			<key>Target</key>
			<integer>0</integer>
		</dict>
		<key>PickHeadless</key>
		<dict>
			<key>Hide</key>
			<false/>
			<key>ShowKeep</key>
			<false/>
		</dict>
		<key>Security</key>
		<dict>
			<key>ActivateHotkeys</key>
			<false/>
			<key>AllowSetDefault</key>
			<false/>
			<key>BootProtectionTimeout</key>
			<integer>0</integer>
			<key>ReadNvram</key>
			<true/>
			<key>ReleaseDelay</key>
			<integer>0</integer>
			<key>ShowSkip</key>
			<false/>
			<key>SupportTpms</key>
			<false/>
			<key>Timeout</key>
			<integer>-1</integer>
		</dict>
	</dict>
	<key>NVRAM</key>
	<dict>
		<key>Add</key>
		<dict>
			<key>4D1EDE0B-6D2F-4A9E-9E8D-1A67D2EBA54A</key>
			<dict>
				<key>AllowUpdateTask</key>
				<true/>
				<key>Flavor</key>
				<integer>3</integer>
			</dict>
		</dict>
		<key>Delete</key>
		<dict/>
		<key>LegacyOverwrite</key>
		<false/>
		<key>WriteDiscrete</key>
		<false/>
	</dict>
	<key>PlatformInfo</key>
	<dict>
		<key>Generic</key>
		<dict>
			<key>UpdateDataHub</key>
			<true/>
			<key>UpdateNVRAM</key>
			<true/>
			<key>UpdateSMBIOS</key>
			<true/>
			<key>UpdateSMBIOSForeground</key>
			<true/>
		</dict>
	</dict>
	<key>UEFI</key>
	<dict>
		<key>APFS</key>
		<dict>
			<key>EnableJumpstart</key>
			<true/>
			<key>GlobalConnect</key>
			<false/>
			<key>HideVerbose</key>
			<true/>
			<key>JumpstartHotPlug</key>
			<false/>
			<key>MinDate</key>
			<integer>0</integer>
			<key>MinVersion</key>
			<integer>0</integer>
		</dict>
		<key>Quirks</key>
		<dict>
			<key>EnableReverseVideoPolicy</key>
			<false/>
			<key>IgnoreTextInForeground</key>
			<false/>
		</dict>
	</dict>
</dict>
</plist>
`

// ---- install ----

func macosInstall(args []string, out, errw io.Writer) int {
	fail := func(err error) int { fmt.Fprintln(errw, "error:", err); return 1 }
	fs := flag.NewFlagSet("macos install", flag.ContinueOnError)
	fs.SetOutput(errw)
	inst := fs.String("instance", "", "instance suffix")
	snap := fs.String("snapshot", "", "current | base | <snapshot label>")
	dry := fs.Bool("dry-run", false, "print the plan and command line; change nothing")
	ir := fs.String("images-root", "", "images root (default storage.images.path)")
	sr := fs.String("snap-root", "", "snapshots root (default storage.snapshots.path)")
	cfgPath := fs.String("c", "", "global omloader.yaml")
	pos, err := parse(fs, args)
	if err != nil {
		return 1
	}
	if len(pos) != 1 {
		fmt.Fprint(errw, macosUsage)
		return 1
	}
	name := pos[0]
	g, err := config.Load(*cfgPath, "")
	if err != nil {
		return fail(err)
	}
	if *ir == "" {
		*ir = resolveImagesRoot(&g.Config, "")
	}
	if *sr == "" {
		*sr = g.Config.Storage.Snapshots.Path
	}
	imageDir := filepath.Join(*ir, name)
	res, err := config.Load(*cfgPath, filepath.Join(imageDir, "image.yaml"))
	if err != nil {
		return fail(err)
	}
	if res.Image == nil || res.Image.Type != config.TypeKVMVM {
		return fail(fmt.Errorf("image %s is not a kvm-vm image", name))
	}
	img := res.Image.KVMOrDefault()
	if img.Profile != config.KVMProfileMacOS {
		return fail(fmt.Errorf("image %s is profile %q, not macos (create it with `omloader macos create`)", name, img.Profile))
	}
	// installer phase = the image's OpenCore media + the recovery disk on top.
	ed := append([]config.KVMExtraDisk{}, img.ExtraDisks...)
	if _, err := os.Stat(filepath.Join(imageDir, "recovery.img")); err != nil {
		return fail(fmt.Errorf("%s/recovery.img: %w (recreate with `omloader macos create --force`)", imageDir, err))
	}
	ed = append(ed, config.KVMExtraDisk{File: "recovery.img"})
	fmt.Fprintf(errw, "installer phase: OpenCore media %s + recovery.img attached\n", strings.Join(extraNames(img.ExtraDisks), ", "))
	return kvm.RunBoot(kvm.BootArgs{Image: name, Instance: *inst, Snapshot: *snap, DryRun: *dry, ConfigPath: *cfgPath, ImagesRoot: *ir, SnapRoot: *sr, ImageCfg: res.Image, ExtraDisks: ed}, out, errw)
}

func extraNames(ds []config.KVMExtraDisk) []string {
	var s []string
	for _, d := range ds {
		s = append(s, d.File)
	}
	return s
}
