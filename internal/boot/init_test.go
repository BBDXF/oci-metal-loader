package boot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"omloader/internal/config"
)

func testCfg(t *testing.T) *config.Config {
	r, err := config.Load("", "")
	if err != nil {
		t.Fatal(err)
	}
	return &r.Config
}

func TestInitPrefillAndMerge(t *testing.T) {
	c := testCfg(t)
	c.Guest.Timezone = "Asia/Shanghai"
	f := InitPrefill(c, ImageHints{Templates: []string{"/etc/hostname"}}, "My.Image")
	got := map[string]InitField{}
	for _, x := range f {
		got[x.Key] = x
	}
	if got[FTimezone].Value != "Asia/Shanghai" || got[FTimezone].Source != SrcDefault {
		t.Errorf("tz %+v", got[FTimezone])
	}
	if got[FHostname].Value != "my-image" || got[FHostname].Source != SrcImage {
		t.Errorf("host %+v", got[FHostname])
	}
	if got[FUser].Value != "oci" || got[FPassword].Value != "Oci123" {
		t.Errorf("user %+v %+v", got[FUser], got[FPassword])
	}
	// unchanged image-sourced field is kept; an edited one overrides
	ed := append([]InitField{}, f...)
	st := MergeInit(f, ed, "utc")
	if !st.keep(FHostname) || st.keep(FTimezone) {
		t.Errorf("keep %v", st.Keep)
	}
	ed[1].Value = "box"
	if st = MergeInit(f, ed, "utc"); st.keep(FHostname) || st.Hostname != "box" {
		t.Errorf("edited %+v", st)
	}
}

func TestNoCloudSeed(t *testing.T) {
	st := InitState{Timezone: "Asia/Shanghai", Hostname: "h", Locale: "en_US.UTF-8", Keymap: "us", Keep: []string{FLocale}}
	ud, md := NoCloudSeed(st, false)
	for _, w := range []string{"#cloud-config", "hostname: h", "timezone: Asia/Shanghai", "layout: us"} {
		if !strings.Contains(ud, w) {
			t.Errorf("user-data lacks %q:\n%s", w, ud)
		}
	}
	if strings.Contains(ud, "locale:") || !strings.Contains(md, "instance-id: omloader-") {
		t.Errorf("seed %q %q", ud, md)
	}
	// the hostname row left on what the image provides (Keep): a container keeps the image value, a VM image does not
	// (its /etc/hostname is an LXD template nothing else fills)
	st.Keep = append(st.Keep, FHostname)
	ud, _ = NoCloudSeed(st, false)
	if strings.Contains(ud, "hostname:") {
		t.Errorf("container keep still writes the hostname:\n%s", ud)
	}
	ud, md = NoCloudSeed(st, true)
	if !strings.Contains(ud, "hostname: h\nmanage_etc_hosts: true") {
		t.Errorf("VM keep lost the hostname:\n%s", ud)
	}
	if !strings.Contains(md, "local-hostname: h") {
		t.Errorf("meta-data: %q", md)
	}
}

func TestInitHostname(t *testing.T) {
	st := InitState{Hostname: "box", Keep: []string{FHostname}}
	if got := st.InitHostname("imageown", true); got != "box" {
		t.Errorf("VM keep: %q", got) // the image-provided one is an LXD template: always the wizard's
	}
	if got := st.InitHostname("imageown", false); got != "imageown" {
		t.Errorf("container keep: %q", got)
	}
	st.Keep = nil
	if got := st.InitHostname("imageown", false); got != "box" {
		t.Errorf("container edited: %q", got)
	}
	if got := (InitState{}).InitHostname("imageown", true); got != "imageown" {
		t.Errorf("no hostname: %q", got)
	}
}

func TestApplyInitNetworkConfig(t *testing.T) {
	st := InitState{Timezone: "Asia/Shanghai", Hostname: "h", Keymap: "us", RTC: "utc"}
	nc := filepath.Join("var/lib/cloud/seed/nocloud/network-config")
	// LXD VM image: no network config of its own -> the seed gets the DHCP network-config
	root := t.TempDir()
	if err := ApplyInit(root, st, GuestCaps{CloudInit: true, Systemd: true}, true, nil); err != nil {
		t.Fatal(err)
	}
	if b := rf(root, nc); b != NoCloudNetworkConfig {
		t.Errorf("network-config %q", b)
	}
	if !strings.Contains(NoCloudNetworkConfig, "version: 2") || !strings.Contains(NoCloudNetworkConfig, `name: "e*"`) || !strings.Contains(NoCloudNetworkConfig, "dhcp4: true") {
		t.Errorf("network-config shape:\n%s", NoCloudNetworkConfig)
	}
	// the guest has its own netplan config: not overridden
	r2 := t.TempDir()
	os.MkdirAll(filepath.Join(r2, "etc/netplan"), 0o755)
	os.WriteFile(filepath.Join(r2, "etc/netplan/50-cloud-init.yaml"), []byte("network:\n  version: 2\n"), 0o644)
	ApplyInit(r2, st, GuestCaps{CloudInit: true, Systemd: true}, true, nil)
	if _, err := os.Stat(filepath.Join(r2, nc)); err == nil {
		t.Error("network-config overridden a guest with netplan")
	}
	if rf(r2, filepath.Join("var/lib/cloud/seed/nocloud/user-data")) == "" {
		t.Error("user-data missing next to the guest's own netplan config")
	}
	// systemd-networkd unit of its own: not overridden either
	r3 := t.TempDir()
	os.MkdirAll(filepath.Join(r3, "etc/systemd/network"), 0o755)
	os.WriteFile(filepath.Join(r3, "etc/systemd/network/20-wired.network"), []byte("[Match]\nName=e*\n"), 0o644)
	ApplyInit(r3, st, GuestCaps{CloudInit: true, Systemd: true}, true, nil)
	if _, err := os.Stat(filepath.Join(r3, nc)); err == nil {
		t.Error("network-config overridden a guest with systemd-networkd config")
	}
}

func TestInitHintsAndVMRows(t *testing.T) {
	c := testCfg(t)
	c.GuestDefaults.VMRootSize = ""
	img := config.Image{Name: "u", Type: "lxd-vm", LXDTemplates: []string{"/etc/hostname"}}
	h := InitHints(c, img)
	if !h.IsVM || h.VMDisk != "" || h.VMDiskOwn {
		t.Errorf("hints %+v", h)
	}
	rows := InitPrefill(c, h, "u")
	if len(rows) != 7 || rows[6].Key != FVMDisk || rows[6].Value != config.DefaultVMRootSize || rows[6].Source != SrcDefault {
		t.Errorf("disk row %+v (rows %d)", rows[len(rows)-1], len(rows))
	}
	// image.yaml vm_root_size wins and makes the row image-sourced; a container gets no disk row
	c.GuestDefaults.VMRootSize = "40G"
	img.VMRootSize = "30G"
	h = InitHints(c, img)
	if h.VMDisk != "30G" || !h.VMDiskOwn {
		t.Errorf("hints %+v", h)
	}
	rows = InitPrefill(c, h, "u")
	if got := rows[len(rows)-1]; got != (InitField{FVMDisk, "30G", SrcImage}) {
		t.Errorf("disk row %+v", got)
	}
	img.VMRootSize = ""
	if h = InitHints(c, img); h.VMDisk != "40G" || h.VMDiskOwn {
		t.Errorf("guest_defaults hint %+v", h)
	}
	img.Type = "lxd-container"
	if rows = InitPrefill(c, InitHints(c, img), "u"); len(rows) != 6 {
		t.Errorf("container rows: %d", len(rows))
	}
}

func TestApplyInit(t *testing.T) {
	root := t.TempDir()
	st := InitState{Timezone: "Asia/Shanghai", Hostname: "h", Locale: "en_US.UTF-8", Keymap: "us", RTC: "localtime"}
	if err := ApplyInit(root, st, GuestCaps{CloudInit: true, Systemd: true}, false, nil); err != nil {
		t.Fatal(err)
	}
	if l, _ := os.Readlink(filepath.Join(root, "etc/localtime")); l != "/usr/share/zoneinfo/Asia/Shanghai" {
		t.Errorf("localtime -> %q", l)
	}
	for f, w := range map[string]string{"etc/timezone": "Asia/Shanghai", "etc/locale.conf": "LANG=en_US.UTF-8", "etc/vconsole.conf": "KEYMAP=us",
		"etc/adjtime": "LOCAL", "var/lib/cloud/seed/nocloud/user-data": "timezone:"} {
		b, _ := os.ReadFile(filepath.Join(root, f))
		if !strings.Contains(string(b), w) {
			t.Errorf("%s = %q", f, b)
		}
	}
	// idempotent: the marker stops a rewrite
	os.WriteFile(filepath.Join(root, "etc/timezone"), []byte("X\n"), 0o644)
	ApplyInit(root, st, GuestCaps{Systemd: true}, false, nil)
	if b, _ := os.ReadFile(filepath.Join(root, "etc/timezone")); string(b) != "X\n" {
		t.Error("applied twice")
	}
	// non-systemd, non-cloud-init: /etc/TZ, no locale.conf, no seed
	r2 := t.TempDir()
	ApplyInit(r2, st, GuestCaps{}, false, nil)
	if _, err := os.Stat(filepath.Join(r2, "etc/TZ")); err != nil {
		t.Error("no /etc/TZ")
	}
	if _, err := os.Stat(filepath.Join(r2, "etc/locale.conf")); err == nil {
		t.Error("locale.conf on non-systemd")
	}
}

func TestInitLifecycleAndEligibility(t *testing.T) {
	c := testCfg(t)
	dir := t.TempDir()
	if InitReady("confirm", dir) || !InitReady("accept-defaults", dir) || !InitReady("skip", dir) {
		t.Error("eligibility before init")
	}
	if _, _, err := ResolveInit(c, ImageHints{}, "img", dir, dir, false, false); err == nil {
		t.Fatal("expected refusal")
	} else if _, ok := err.(ErrNotInitialised); !ok {
		t.Fatalf("err %v", err)
	}
	st, skip, err := ResolveInit(c, ImageHints{}, "img", dir, dir, true, false)
	if err != nil || skip || st.Hostname != "img" {
		t.Fatalf("accept: %+v %v %v", st, skip, err)
	}
	if !InitReady("confirm", dir) {
		t.Error("not ready after accept")
	}
	if got, _, err := ResolveInit(c, ImageHints{}, "img", dir, dir, false, false); err != nil || got.Hash() != st.Hash() {
		t.Error("stored state not reused")
	}
	ClearInit(dir) // reset to base
	if InitReady("confirm", dir) {
		t.Error("ready after reset")
	}
	c.Guest.Init = "skip"
	if _, skip, _ := ResolveInit(c, ImageHints{}, "img", dir, dir, false, false); !skip {
		t.Error("skip")
	}
}

// TestResolveInitInstance: an instance boots with its own init.json in its snap dir; without one, the accepted values
// start from the image's default init.json (OverlayInit) and are stored in the instance's dir — the image's copy stays.
func TestResolveInitInstance(t *testing.T) {
	c := testCfg(t)
	img, inst := t.TempDir(), t.TempDir() // imageDir, instance snap dir
	if _, _, err := ResolveInit(c, ImageHints{}, "img-1", img, inst, false, false); err == nil {
		t.Fatal("expected refusal for the un-initialised instance")
	}
	// the default instance confirms timezone + a literal hostname
	def := InitState{Timezone: "Europe/Berlin", Hostname: "mybox", Keymap: "de", RTC: c.Clock.EffRTC()}
	if err := SaveInit(img, def); err != nil {
		t.Fatal(err)
	}
	st, skip, err := ResolveInit(c, ImageHints{}, "img-1", img, inst, true, false)
	if err != nil || skip {
		t.Fatalf("accept: %+v %v %v", st, skip, err)
	}
	if st.Timezone != "Europe/Berlin" || st.Hostname != "mybox" || st.Keymap != "de" {
		t.Errorf("not prefilled from the default init.json: %+v", st)
	}
	got, err := LoadInit(inst)
	if err != nil || got == nil || got.Hash() != st.Hash() {
		t.Fatalf("instance init.json not stored: %v %+v", err, got)
	}
	if got2, _ := LoadInit(img); got2 == nil {
		t.Error("the image's own init.json was consumed")
	}
	// a stored instance init wins over the image's
	def.Hostname = "other"
	if err := SaveInit(img, def); err != nil {
		t.Fatal(err)
	}
	got, _, err = ResolveInit(c, ImageHints{}, "img-1", img, inst, false, false)
	if err != nil || got.Hash() != st.Hash() {
		t.Fatalf("stored instance state not reused: %v %+v", err, got)
	}
}

func TestApplyRuntimeOnlyDefaults(t *testing.T) {
	st := InitState{User: "bob", Password: "pw"}
	rt := st.ApplyRuntime(config.Runtime{FromDefaults: true, AutologinUser: "oci"})
	if rt.Users[0].Name != "bob" || rt.RootPassword != "pw" || rt.AutologinUser != "bob" {
		t.Errorf("%+v", rt)
	}
	own := config.Runtime{Users: []config.User{{Name: "x"}}}
	if got := st.ApplyRuntime(own); got.Users[0].Name != "x" {
		t.Error("image's own users overridden")
	}
}

func TestBuildPlanInitDisk(t *testing.T) {
	f, res := setup(t, "good", nil, "") // image.yaml: vm_root_size: off
	// the wizard's disk row overrides the config
	f.o.Init = &InitState{VMDisk: "8G"}
	p, err := BuildPlan(f.o, res, f.dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.GrowSectors != (8<<30)/512 {
		t.Errorf("GrowSectors %d", p.GrowSectors)
	}
	if f.o.Init.VMDisk != "8G" {
		t.Error("init mutated")
	}
	// keep / unset: the image's own size (off here)
	f.o.Init = &InitState{VMDisk: "keep"}
	if p, err = BuildPlan(f.o, res, f.dir); err != nil || p.GrowSectors != 0 {
		t.Errorf("keep: %d %v", p.GrowSectors, err)
	}
	f.o.Init = nil
	if p, err = BuildPlan(f.o, res, f.dir); err != nil || p.GrowSectors != 0 {
		t.Errorf("no init: %d %v", p.GrowSectors, err)
	}
	// garbage: a boot error, not a panic
	f.o.Init = &InitState{VMDisk: "bogus"}
	if _, err := BuildPlan(f.o, res, f.dir); err == nil {
		t.Error("bogus disk size accepted")
	}
}
