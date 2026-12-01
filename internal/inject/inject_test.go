package inject

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestFiles(t *testing.T) {
	fs := Files()
	if len(fs) != 4 || fs[0].Path != "scripts/casper-bottom/zz-omloader" || fs[0].Mode != 0o755 {
		t.Fatalf("unexpected hook files: %+v", fs)
	}
	h := string(fs[0].Data)
	for _, want := range []string{"prereqs", "/omloader-inject/root", "mode=live", "distro=", "omloader-injected"} {
		if !strings.Contains(h, want) {
			t.Errorf("hook lacks %q", want)
		}
	}
	if !strings.Contains(string(fs[1].Data), "casper-bottom/ORDER") {
		t.Error("conf.d shim does not register in ORDER")
	}
}

func TestBuild(t *testing.T) {
	root := filepath.Join("..", "..", "build", "live", "rootfs")
	b, err := Build(root, []byte("ELF"), false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("070701")) {
		t.Fatal("not newc / compressed")
	}
	for _, want := range []string{
		"scripts/casper-bottom/zz-omloader",
		"scripts/live-bottom/zz-omloader",
		"scripts/live-bottom/ORDER",
		"omloader-inject/root/usr/local/bin/omloader",
		"omloader-inject/root/usr/local/lib/omloader/mounts.sh",
		"omloader-inject/root/usr/local/lib/omloader/autoboot.sh",
		"omloader-inject/root/etc/systemd/system/multi-user.target.wants/omloader-autoboot.service",
		"TRAILER!!!",
	} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("archive lacks %s", want)
		}
	}
	gz, err := Build(root, []byte("ELF"), true)
	if err != nil || !bytes.HasPrefix(gz, []byte{0x1f, 0x8b}) {
		t.Fatalf("gzip: %v", err)
	}
	if _, err := Build(root, nil, false); err == nil {
		t.Error("empty binary accepted")
	}
	if _, err := Build(t.TempDir(), []byte("x"), false); err == nil {
		t.Error("missing rootfs accepted")
	}
}
