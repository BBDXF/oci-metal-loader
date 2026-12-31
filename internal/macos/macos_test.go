package macos

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestCatalogCPUMapping is the version -> QEMU CPU model mapping of docs/macos-on-linux.md §4.2
// (single source: zoxknez/macos-vm): Penryn Big Sur/Monterey, Haswell Ventura/Sonoma (AVX2 appears
// with Ventura), Skylake-Client Sequoia/Tahoe. Tahoe 26 is the last x86 macOS (27 is Apple-silicon only).
func TestCatalogCPUMapping(t *testing.T) {
	want := map[string]string{
		"big-sur": "Penryn", "monterey": "Penryn",
		"ventura": "Haswell", "sonoma": "Haswell",
		"sequoia": "Skylake-Client", "tahoe": "Skylake-Client",
	}
	if len(Versions()) != len(want) {
		t.Fatalf("catalog has %d versions, want %d (Big Sur .. Tahoe, no Apple-silicon 27)", len(Versions()), len(want))
	}
	for name, cpu := range want {
		v, err := Lookup(name)
		if err != nil {
			t.Fatal(name, err)
		}
		if v.CPUModel != cpu {
			t.Errorf("%s: CPU model %q, want %q", name, v.CPUModel, cpu)
		}
		if v.BoardID == "" || v.MLB != MLBZero {
			t.Errorf("%s: board-id %q MLB %q", name, v.BoardID, v.MLB)
		}
		// the mapping also resolves by number and dotted version (the macos profile uses CPUModelFor)
		for _, q := range []string{v.Number, v.Number + ".7", strings.ToUpper(name)} {
			got, err := CPUModelFor(q)
			if err != nil || got != cpu {
				t.Errorf("CPUModelFor(%q) = %q, %v; want %q", q, got, err, cpu)
			}
		}
	}
	if _, err := CPUModelFor("27"); err == nil {
		t.Error("macOS 27 (Apple-silicon only) must not be in the catalog")
	}
	rec := 0
	for _, v := range Versions() {
		if v.Recommended {
			rec++
		}
	}
	if rec != 1 {
		t.Errorf("%d recommended versions, want 1", rec)
	}
}

// TestRecoveryPayload exercises the macrecovery session + InstallationPayload/RecoveryImage parsing
// against a local server (the protocol of fetch-macOS-v2.py).
func TestRecoveryPayload(t *testing.T) {
	body := "AP: 082-12345-001 com.apple.recovery\n" +
		"AU: http://updates.example/BaseSystem.dmg\n" +
		"AH: aabb\nAT: tok-image\n" +
		"CU: http://updates.example/BaseSystem.chunklist\n" +
		"CH: ccdd\nCT: tok-chunk\n"
	var postBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Add("Set-Cookie", "session=abc123; Path=/")
			w.Write([]byte("recovery server"))
		case "/InstallationPayload/RecoveryImage":
			b := make([]byte, r.ContentLength)
			r.Body.Read(b)
			postBody = string(b)
			if r.Header.Get("Cookie") != "session=abc123" {
				t.Errorf("cookie %q", r.Header.Get("Cookie"))
			}
			w.Write([]byte(body))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := &Client{Base: srv.URL}
	hc := c.httpClient()
	session, err := c.session(context.Background(), hc)
	if err != nil {
		t.Fatal(err)
	}
	if session != "session=abc123" {
		t.Fatalf("session %q", session)
	}
	info, err := c.payload(context.Background(), hc, session, "Mac-7BA5B2D9E42DDD94", MLBZero, "default")
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"AP": "082-12345-001 com.apple.recovery", "AU": "http://updates.example/BaseSystem.dmg", "AT": "tok-image", "CU": "http://updates.example/BaseSystem.chunklist", "CT": "tok-chunk"} {
		if info[k] != v {
			t.Errorf("%s = %q, want %q", k, info[k], v)
		}
	}
	if !strings.Contains(postBody, "bid=Mac-7BA5B2D9E42DDD94\n") || !strings.Contains(postBody, "sn="+MLBZero+"\n") || !strings.Contains(postBody, "os=default\n") {
		t.Errorf("payload body:\n%s", postBody)
	}
	// a response missing a required key is refused
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("AP: x\nAU: y\n"))
	}))
	defer srv2.Close()
	c2 := &Client{Base: srv2.URL}
	if _, err := c2.payload(context.Background(), c2.httpClient(), "session=x", "Mac-x", MLBZero, "default"); err == nil || !strings.Contains(err.Error(), "missing key") {
		t.Fatalf("missing-key error: %v", err)
	}
}
