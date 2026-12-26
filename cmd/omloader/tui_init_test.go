package main

import (
	"os"
	"path/filepath"
	"testing"

	"omloader/internal/boot"
)

// initSvc sets up a realSvc over a temp images root with one image.yaml.
func initSvc(t *testing.T, imageYaml string) *realSvc {
	t.Helper()
	d := t.TempDir()
	s := &realSvc{imagesRoot: filepath.Join(d, "images")}
	if err := os.MkdirAll(s.imageDir("u"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.imageDir("u"), "image.yaml"), []byte(imageYaml), 0o644); err != nil {
		t.Fatal(err)
	}
	return s
}

func rowOf(rows []boot.InitField, key string) (boot.InitField, bool) {
	for _, r := range rows {
		if r.Key == key {
			return r, true
		}
	}
	return boot.InitField{}, false
}

// vmImageYaml is a minimal valid lxd-vm image.yaml.
const vmImageYaml = "name: u\nbase: base.raw\nkernel:\n  path: /boot/vmlinuz\n  cmdline: root={ROOT} ro\ntype: lxd-vm\nformat: raw\nsnapshots:\n  mode: dm-snapshot\n"

func TestInitFieldsVMRows(t *testing.T) {
	base := "name: u\nbase: base.raw\nkernel:\n  path: /boot/vmlinuz\n  cmdline: root={ROOT} ro\n"
	vm := base + "type: lxd-vm\nformat: raw\nsnapshots:\n  mode: dm-snapshot\n"
	// lxd-vm: the disk row, prefilled from image.yaml vm_root_size (image-sourced)
	s := initSvc(t, vm+"vm_root_size: 30G\n")
	_, f, err := s.initFields("u", "")
	if err != nil {
		t.Fatal(err)
	}
	d, ok := rowOf(f, boot.FVMDisk)
	if !ok || d.Value != "30G" || d.Source != boot.SrcImage {
		t.Errorf("disk row %+v (found %v)", d, ok)
	}
	// an unchanged image-sourced disk row is a Keep; an edited one is the state's value
	_, ed, _ := s.initFields("u", "")
	for i := range ed {
		if ed[i].Key == boot.FVMDisk {
			ed[i].Value = "keep"
		}
	}
	st := boot.MergeInit(f, ed, "utc")
	if st.VMDisk != "keep" {
		t.Errorf("state %+v", st)
	}
	// no vm_root_size: guest_defaults / 20G default, default-sourced
	s2 := initSvc(t, vm)
	_, f2, err := s2.initFields("u", "")
	if err != nil {
		t.Fatal(err)
	}
	d, ok = rowOf(f2, boot.FVMDisk)
	if !ok || d.Value != "20G" || d.Source != boot.SrcDefault {
		t.Errorf("default disk row %+v (found %v)", d, ok)
	}
	// a container has no disk row
	s3 := initSvc(t, base+"type: lxd-container\nformat: squashfs\nsnapshots:\n  mode: overlayfs\n")
	_, f3, err := s3.initFields("u", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rowOf(f3, boot.FVMDisk); ok {
		t.Error("container got a disk row")
	}
}

func TestInitSaveVMdisk(t *testing.T) {
	s := initSvc(t, vmImageYaml)
	rows := s.InitPrefill("u", "")
	vals := make([]string, len(rows))
	for i, r := range rows {
		vals[i] = r.Value
	}
	if len(rows) > 0 && rows[len(rows)-1].Key != boot.FVMDisk {
		t.Fatalf("last row %q", rows[len(rows)-1].Key)
	}
	vals[len(vals)-1] = "8G" // the user picked 8G in the wizard
	if err := s.InitSave("u", "", vals); err != nil {
		t.Fatal(err)
	}
	st, err := boot.LoadInit(s.imageDir("u"))
	if err != nil || st == nil {
		t.Fatal(err, st)
	}
	if st.VMDisk != "8G" {
		t.Errorf("saved disk %q", st.VMDisk)
	}
}
