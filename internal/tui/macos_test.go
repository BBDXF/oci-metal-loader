package tui

import (
	"context"
	"fmt"
	"io"
	"testing"
)

// macosFake adds a macOS image and a fake MacOSService to the generic fake; nothing is executed.
type macosFake struct {
	*fakeSvc
	vers       []MacOSVersion
	fetched    []string
	created    [][]string
	createdErr error
	noImage    bool
}

func newMacOSFake() *macosFake {
	f := &macosFake{fakeSvc: newFake()}
	f.vers = []MacOSVersion{
		{Name: "big-sur", Number: "11", Label: "macOS 11 Big Sur", BoardID: "Mac-2BD1B31983FE1663", OSType: "default", CPUModel: "Penryn"},
		{Name: "sonoma", Number: "14", Label: "macOS 14 Sonoma", BoardID: "Mac-827FAC58A8FDFA22", OSType: "default", CPUModel: "Haswell", Recommended: true},
		{Name: "sequoia", Number: "15", Label: "macOS 15 Sequoia", BoardID: "Mac-7BA5B2D9E42DDD94", OSType: "default", CPUModel: "Skylake-Client"},
	}
	f.trees["macos-sequoia"] = &TreeInfo{Image: "macos-sequoia", Mode: "dm-snapshot", Type: "kvm-vm"}
	return f
}

func (f *macosFake) Images() ([]ImageInfo, error) {
	l, _ := f.fakeSvc.Images()
	if f.noImage {
		return l, nil
	}
	return append(l, ImageInfo{Name: "macos-sequoia", Type: "kvm-vm", Mode: "dm-snapshot", Size: 64 << 30, BaseOK: "-", Profile: "macos", Firmware: "uefi"}), nil
}
func (f *macosFake) MacOSVersions() ([]MacOSVersion, error) { return f.vers, nil }
func (f *macosFake) MacOSFetch(ctx context.Context, version string, w io.Writer) error {
	f.fetched = append(f.fetched, version)
	fmt.Fprintln(w, "  BaseSystem.dmg verified")
	return nil
}
func (f *macosFake) MacOSFetchBytes(string) int64 { return 0 }
func (f *macosFake) MacOSCreate(ctx context.Context, version, name, size, oc string, w io.Writer) error {
	f.created = append(f.created, []string{version, name, size, oc})
	fmt.Fprintln(w, "created: "+name)
	return f.createdErr
}

func newMacOS(t *testing.T) (*Model, *macosFake) {
	t.Helper()
	f := newMacOSFake()
	m := New(f, Theme{ASCII: true})
	m.Init()
	return m, f
}

func TestMacOSScreen(t *testing.T) {
	m, _ := newMacOS(t)
	m.Update(R('M'))
	if m.Screen != ScrMacOS {
		t.Fatal("M opens the macOS screen")
	}
	mustHave(t, m, "macOS (OpenCore", "macOS 14 Sonoma", "Skylake-Client", "IMAGES (profile macos)", "macos-sequoia", "64.0 GiB")
	if v, _ := m.selVersion(); v.Name != "sonoma" { // the recommended version is preselected
		t.Fatalf("sel %q", v.Name)
	}
	mustHave(t, m, "board=Mac-827FAC58A8FDFA22", "cpu=Haswell")
	m.Update(R('j')) // sequoia
	if v, _ := m.selVersion(); v.Name != "sequoia" {
		t.Fatalf("sel %q", v.Name)
	}
	mustHave(t, m, "cpu=Skylake-Client")
	if got := m.macNameFor("macos-sequoia"); got != "macos-sequoia-2" { // the image exists: the suggestion steps aside
		t.Fatalf("name %q", got)
	}
	m.Update(N("esc"))
	if m.Screen != ScrImages {
		t.Fatal("esc back")
	}
}

func TestMacOSNoSvc(t *testing.T) {
	m, _ := newModel(t, true) // plain fake: no MacOSService
	m.Update(R('M'))
	if m.Screen != ScrImages {
		t.Fatal("M must not open without the service")
	}
	mustHave(t, m, "no macOS support")
}

func TestMacOSFetch(t *testing.T) {
	m, f := newMacOS(t)
	m.Update(R('M'))
	m.Update(R('j')) // sequoia
	m.Update(R('f'))
	mustHave(t, m, "Fetch recovery files", "macOS 15 Sequoia")
	m.Update(R('y'))
	waitOp(t, m)
	if len(f.fetched) != 1 || f.fetched[0] != "sequoia" {
		t.Fatalf("fetched %v", f.fetched)
	}
	m.Update(N("enter")) // dismiss the result panel
	mustHave(t, m, "fetched the sequoia recovery files")
}

func TestMacOSCreateFlow(t *testing.T) {
	m, f := newMacOS(t)
	m.Update(R('M')) // sonoma preselected, no image of that name yet
	m.Update(N("enter"))
	mustHave(t, m, "Create macOS image", "Base disk size", "OpenCore media")
	keys(m, "\n\n\n") // the three fields accept their defaults
	mustHave(t, m, "Create macOS image")
	m.Update(R('y'))
	waitOp(t, m)
	if len(f.created) != 1 {
		t.Fatalf("created %v", f.created)
	}
	if c := f.created[0]; c[0] != "sonoma" || c[1] != "macos-sonoma" || c[2] != "64G" || c[3] != "download" {
		t.Fatalf("create args %v", c)
	}
}

func TestMacOSInstall(t *testing.T) {
	m, _ := newMacOS(t)
	m.Update(R('M'))
	m.Update(R('i'))
	mustHave(t, m, "macOS installer phase", "macos-sequoia")
	m.Update(R('y'))
	if !m.Done() || m.Result().Boot.Image != "macos-sequoia" || !m.Result().Boot.Install || m.Result().Boot.Snapshot != "current" {
		t.Fatalf("%+v", m.Result())
	}
}

func TestMacOSInstallNoImage(t *testing.T) {
	m, f := newMacOS(t)
	f.noImage = true
	m.RefreshImages()
	m.Update(R('M'))
	m.Update(R('i'))
	if m.Done() {
		t.Fatal("install without an image must warn")
	}
	mustHave(t, m, "No macOS image yet")
}
