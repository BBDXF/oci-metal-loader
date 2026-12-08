package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootKVMVMReachesRunBoot(t *testing.T) {
	root := t.TempDir()
	d := filepath.Join(root, "t")
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	y := "name: t\ntype: kvm-vm\nformat: raw\nbase: base.raw\nsnapshots: {mode: dm-snapshot}\nkvm: {profile: linux}\n"
	if err := os.WriteFile(filepath.Join(d, "image.yaml"), []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errw bytes.Buffer
	rc := runBoot([]string{"--image", "t", "--images-root", root, "--snap-root", t.TempDir()}, &out, &errw)
	if rc != 1 || !strings.Contains(errw.String(), "not implemented yet") {
		t.Fatalf("rc=%d err=%q", rc, errw.String())
	}
}
