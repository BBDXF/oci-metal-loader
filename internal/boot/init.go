package boot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"omloader/internal/config"
)

// InitFile is the confirmed first-boot init. Default instance: <images root>/<image>/init.json (shared by every snapshot,
// they all descend from `base`; reverting to base removes it so the next boot asks again). A numbered/named instance keeps
// its own copy in its snap dir (<snap root>/<image>-<suffix>/init.json), prefilled from the image's; the image's own copy
// stays the fallback read and the prefill source for a new instance's wizard.
const InitFile = "init.json"

// InitMarker in the guest root records which init state was applied (so a later boot of the same layer does not rewrite it).
const InitMarker = "/.omloader-init"

// Init field keys.
const (
	FTimezone = "timezone"
	FHostname = "hostname"
	FLocale   = "locale"
	FKeymap   = "keymap"
	FUser     = "user"
	FPassword = "password"
	FVMDisk   = "disk" // VM images only: the virtual root disk size ("20G"; keep = the image's own size)
)

// Source labels shown next to each field of the init form.
const (
	SrcImage   = "image"
	SrcDefault = "default config"
)

// InitField is one row of the init form.
type InitField struct{ Key, Value, Source string }

// InitState is the confirmed init. Keep lists the fields the image provides itself and the user left unchanged: they are not written.
type InitState struct {
	Timezone string   `json:"timezone"`
	Hostname string   `json:"hostname"`
	Locale   string   `json:"locale"`
	Keymap   string   `json:"keymap"`
	User     string   `json:"user"`
	Password string   `json:"password"`
	Keep     []string `json:"keep,omitempty"`
	RTC      string   `json:"rtc"` // utc | localtime
	Time     string   `json:"time,omitempty"`
	VMDisk   string   `json:"vm_disk,omitempty"` // lxd-vm: the virtual root disk size the confirmed wizard chose ("20G"; "keep" = the image's own size)
}

func (s InitState) keep(k string) bool {
	for _, x := range s.Keep {
		if x == k {
			return true
		}
	}
	return false
}

// Hash fingerprints the state (without its timestamp).
func (s InitState) Hash() string {
	s.Time = ""
	s.VMDisk = "" // the disk size is not part of the guest's identity (no cloud-init re-run when it changes)
	b, _ := json.Marshal(s)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

// ImageHints says which of the init fields the image itself defines (from its LXD metadata.yaml templates, see imgimport).
type ImageHints struct {
	Templates []string // guest paths templated by the image: /etc/hostname, /var/lib/cloud/seed/..., ...
	// IsVM marks a VM image whose root disk can be grown (lxd-vm): the form gets the disk row. VMDisk is the effective
	// default shown in that row; VMDiskOwn when image.yaml sets vm_root_size (then an unchanged row is a Keep).
	IsVM      bool
	VMDisk    string
	VMDiskOwn bool
}

// InitHints builds the ImageHints of an image: its LXD templates plus the VM machine row data (the disk row is for lxd-vm,
// whose root the loader grows via vm_root_size; the kvm-vm add-on has its own image.yaml `kvm:` spec and no grow).
func InitHints(c *config.Config, img config.Image) ImageHints {
	h := ImageHints{Templates: img.LXDTemplates}
	if img.Type == "lxd-vm" {
		h.IsVM = true
		if v := strings.TrimSpace(img.VMRootSize); v != "" {
			h.VMDisk, h.VMDiskOwn = v, true
		} else {
			h.VMDisk = strings.TrimSpace(c.GuestDefaults.VMRootSize)
		}
	}
	return h
}

func (h ImageHints) has(prefix string) bool {
	for _, t := range h.Templates {
		if strings.HasPrefix(t, prefix) {
			return true
		}
	}
	return false
}

// CloudInitHint reports whether the image templates cloud-init data.
func (h ImageHints) CloudInitHint() bool { return h.has("/var/lib/cloud/") || h.has("/etc/cloud/") }

// InitPrefill builds the form rows: the image's own settings (hints) first, then the guest.* / guest_defaults values.
func InitPrefill(c *config.Config, hints ImageHints, image string) []InitField {
	g := c.Guest
	or := func(v, d string) string {
		if v == "" {
			return d
		}
		return v
	}
	host := or(g.Hostname, "{image}")
	if host == "{image}" || host == "image" {
		host = config.SanitizeHostname(image)
	}
	user, pw := "oci", "Oci123"
	if len(c.GuestDefaults.Users) > 0 {
		user, pw = c.GuestDefaults.Users[0].Name, c.GuestDefaults.Users[0].Password
	}
	src := func(own bool) string {
		if own {
			return SrcImage
		}
		return SrcDefault
	}
	rows := []InitField{
		{FTimezone, or(g.Timezone, "Asia/Shanghai"), src(hints.has("/etc/timezone") || hints.has("/etc/localtime"))},
		{FHostname, host, src(hints.has("/etc/hostname"))},
		{FLocale, or(g.Locale, "en_US.UTF-8"), src(hints.has("/etc/locale.conf") || hints.has("/etc/default/locale"))},
		{FKeymap, or(g.Keymap, "us"), src(hints.has("/etc/vconsole.conf") || hints.has("/etc/default/keyboard"))},
		{FUser, user, SrcDefault},
		{FPassword, pw, SrcDefault},
	}
	return vmRows(rows, hints)
}

// vmRows appends the VM machine rows (the disk row) to the prefill.
func vmRows(rows []InitField, hints ImageHints) []InitField {
	if !hints.IsVM {
		return rows
	}
	disk := hints.VMDisk
	if disk == "" {
		disk = config.DefaultVMRootSize
	}
	src := SrcDefault
	if hints.VMDiskOwn {
		src = SrcImage
	}
	return append(rows, InitField{FVMDisk, disk, src})
}

// MergeInit turns the (possibly edited) form rows into the state: an unchanged row whose source is the image goes to Keep.
func MergeInit(prefill, edited []InitField, rtc string) InitState {
	st := InitState{RTC: rtc, Time: time.Now().UTC().Format(time.RFC3339)}
	for i, f := range prefill {
		v := f.Value
		if i < len(edited) {
			v = edited[i].Value
		}
		if f.Source == SrcImage && v == f.Value {
			st.Keep = append(st.Keep, f.Key)
		}
		switch f.Key {
		case FTimezone:
			st.Timezone = v
		case FHostname:
			st.Hostname = v
		case FLocale:
			st.Locale = v
		case FKeymap:
			st.Keymap = v
		case FUser:
			st.User = v
		case FPassword:
			st.Password = v
		case FVMDisk:
			st.VMDisk = v
		}
	}
	return st
}

// InitHostname resolves the hostname a boot writes for a guest from the confirmed init: VM images always take the wizard's
// hostname (the /etc/hostname an LXD VM image provides is a template only LXD/Incus fills, so the guest would otherwise keep
// its build-time name or fall back to localhost); containers keep the image's own when the wizard row was left on it (Keep).
// current is returned when the init has no hostname of its own, or a container keeps the image value.
func (s InitState) InitHostname(current string, isVM bool) string {
	if s.Hostname == "" {
		return current
	}
	if isVM || !s.keep(FHostname) {
		return s.Hostname
	}
	return current
}

// InitFromFields is MergeInit without an edit: the prefilled values are accepted as they are.
func InitFromFields(f []InitField, rtc string) InitState { return MergeInit(f, nil, rtc) }

// value returns the stored state's value of a form field (ok=false for a key the form does not have).
func (s InitState) value(key string) (string, bool) {
	switch key {
	case FTimezone:
		return s.Timezone, true
	case FHostname:
		return s.Hostname, true
	case FLocale:
		return s.Locale, true
	case FKeymap:
		return s.Keymap, true
	case FUser:
		return s.User, true
	case FPassword:
		return s.Password, true
	case FVMDisk:
		return s.VMDisk, true
	}
	return "", false
}

// OverlayInit copies the confirmed values of a stored init (the base image's default instance) onto the prefill rows of a
// NEW instance: its wizard starts from what the default instance confirmed instead of the raw config defaults. Empty stored
// values leave the row alone; a Keep-marked field keeps the SrcImage marking, so an unchanged confirmation round-trips the
// Keep set. The template-default hostname needs no special case: scaleInitHostname scales it onto the instance key at boot.
func OverlayInit(rows []InitField, st InitState) []InitField {
	out := make([]InitField, len(rows))
	copy(out, rows)
	for i := range out {
		v, ok := st.value(out[i].Key)
		if !ok || v == "" {
			continue
		}
		out[i].Value = v
		if st.keep(out[i].Key) {
			out[i].Source = SrcImage
		}
	}
	return out
}

// LoadInit reads <imageDir>/init.json (nil, nil when the image is not initialised).
func LoadInit(imageDir string) (*InitState, error) {
	b, err := os.ReadFile(filepath.Join(imageDir, InitFile))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st InitState
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Join(imageDir, InitFile), err)
	}
	return &st, nil
}

// SaveInit stores the confirmed init (the directory is created when missing: an instance's snap dir may not exist yet).
func SaveInit(imageDir string, st InitState) error {
	if err := os.MkdirAll(imageDir, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(st, "", "  ")
	return os.WriteFile(filepath.Join(imageDir, InitFile), append(b, '\n'), 0o600)
}

// ClearInit forgets the init (reset to base); a missing file is fine.
func ClearInit(imageDir string) error {
	if err := os.Remove(filepath.Join(imageDir, InitFile)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// InitReady reports whether the image may boot unattended: it is initialised, or the policy is skip / accept-defaults.
func InitReady(mode, imageDir string) bool {
	if mode == "skip" || mode == "accept-defaults" {
		return true
	}
	st, _ := LoadInit(imageDir)
	return st != nil
}

// ApplyRuntime overrides the default accounts (not an image's own) with the user/password of the init.
func (s InitState) ApplyRuntime(rt config.Runtime) config.Runtime {
	if !rt.FromDefaults || s.User == "" {
		return rt
	}
	rt.Users = []config.User{{Name: s.User, Password: s.Password, Sudo: true, Groups: []string{"sudo"}}}
	if s.User != "root" {
		rt.RootPassword, rt.RootPasswordHash = s.Password, ""
	}
	if rt.AutologinUser != "" {
		rt.AutologinUser = s.User
	}
	return rt
}

// GuestCaps is what the guest root supports.
type GuestCaps struct{ CloudInit, Systemd bool }

// DetectGuest looks at the guest root.
func DetectGuest(root string, hints ImageHints) GuestCaps {
	ci := hints.CloudInitHint() || guestExists(root, "/etc/cloud/cloud.cfg") || guestExists(root, "/usr/bin/cloud-init")
	return GuestCaps{CloudInit: ci, Systemd: isSystemd(root)}
}

// NoCloudNetworkConfig is the NoCloud network-config: DHCP on every ethernet NIC. LXD/Incus VM images ship no network
// configuration of their own, so without it the guest has no network at all.
const NoCloudNetworkConfig = "version: 2\nethernets:\n  all:\n    match:\n      name: \"e*\"\n    dhcp4: true\n"

// NoCloudSeed renders the NoCloud user-data and meta-data for the state. vm: a VM image always gets the hostname, even when
// the wizard row was left on what "the image provides" (Keep): for an LXD VM image that is a template LXD fills, which
// nothing else ever does.
func NoCloudSeed(s InitState, vm bool) (userData, metaData string) {
	var b strings.Builder
	b.WriteString("#cloud-config\n")
	if vm || !s.keep(FHostname) {
		fmt.Fprintf(&b, "hostname: %s\nmanage_etc_hosts: true\n", s.Hostname)
	}
	if !s.keep(FTimezone) {
		fmt.Fprintf(&b, "timezone: %s\n", s.Timezone)
	}
	if !s.keep(FLocale) {
		fmt.Fprintf(&b, "locale: %s\n", s.Locale)
	}
	if !s.keep(FKeymap) {
		fmt.Fprintf(&b, "keyboard:\n  layout: %s\n", s.Keymap)
	}
	return b.String(), fmt.Sprintf("instance-id: omloader-%s\nlocal-hostname: %s\n", s.Hash(), s.Hostname)
}

// guestHasOwnNetConfig reports whether the guest root configures its own network (netplan /etc/netplan/*.yaml|*.yml or
// systemd-networkd /etc/systemd/network/*.network). The NoCloud network-config is only written when it does not: a guest
// with its own config must not be overridden.
func guestHasOwnNetConfig(root string) bool {
	for _, d := range []struct{ dir, ext string }{
		{"/etc/netplan", ".yaml"}, {"/etc/netplan", ".yml"}, {"/etc/systemd/network", ".network"},
	} {
		hp, err := ResolveInRoot(root, d.dir)
		if err != nil {
			continue
		}
		ents, err := os.ReadDir(hp)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if !e.IsDir() && strings.HasSuffix(e.Name(), d.ext) {
				return true
			}
		}
	}
	return false
}

// ApplyInit writes the confirmed init into the guest root (idempotent: the marker holds the state hash). The hostname and the
// account are handled by the adapter / provisioner; this writes time zone, locale, keymap, the RTC mode and the cloud-init
// seed (user-data, meta-data and -- when the guest has no network config of its own -- network-config). vm: see NoCloudSeed.
func ApplyInit(root string, s InitState, caps GuestCaps, vm bool, warn io.Writer) error {
	if m, _ := readGuest(root, InitMarker); strings.TrimSpace(m) == s.Hash() {
		return nil
	}
	W := func(rel, data string) error { return guestWrite(root, rel, []byte(data), 0o644) }
	var errs []error
	do := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	if !s.keep(FTimezone) && s.Timezone != "" {
		do(guestSymlink(root, "/etc/localtime", "/usr/share/zoneinfo/"+s.Timezone))
		do(W("/etc/timezone", s.Timezone+"\n"))
		if !caps.Systemd {
			do(W("/etc/TZ", s.Timezone+"\n"))
		}
	}
	if caps.Systemd {
		if !s.keep(FLocale) && s.Locale != "" {
			do(W("/etc/locale.conf", "LANG="+s.Locale+"\n"))
			do(W("/etc/default/locale", "LANG="+s.Locale+"\n"))
		}
		if !s.keep(FKeymap) && s.Keymap != "" {
			do(W("/etc/vconsole.conf", "KEYMAP="+s.Keymap+"\n"))
		}
	}
	mode := "UTC"
	if s.RTC == "localtime" {
		mode = "LOCAL"
	}
	do(W("/etc/adjtime", "0.0 0 0\n0\n"+mode+"\n"))
	if caps.CloudInit {
		ud, md := NoCloudSeed(s, vm)
		do(W("/var/lib/cloud/seed/nocloud/user-data", ud))
		do(W("/var/lib/cloud/seed/nocloud/meta-data", md))
		if !guestHasOwnNetConfig(root) {
			do(W("/var/lib/cloud/seed/nocloud/network-config", NoCloudNetworkConfig))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("first-boot init: %v", errs[0])
	}
	return guestWrite(root, InitMarker, []byte(s.Hash()+"\n"), 0o644)
}

// ErrNotInitialised is returned for an image without a confirmed first-boot init.
type ErrNotInitialised struct{ Image string }

func (e ErrNotInitialised) Error() string {
	return fmt.Sprintf("image %q is not initialised: confirm its first-boot settings in the TUI (omloader tui), or pass --accept-defaults / set guest.init: accept-defaults", e.Image)
}

// ResolveInit decides the init for a boot: skip -> (nil, true); a stored init.json; accept (flag, omloader.init=accept or
// guest.init: accept-defaults) -> the prefilled values, stored unless dry. image is the snapshot KEY (the hostname default
// resolves to it); imageDir is the image's own directory; initDir is where this boot's confirmed init lives and is stored:
// <snap root>/<key> for an instance, imageDir for the default instance. An instance without its own init.json starts from
// the image's (OverlayInit) when the values are accepted without a wizard.
func ResolveInit(c *config.Config, hints ImageHints, image, imageDir, initDir string, accept, dry bool) (*InitState, bool, error) {
	mode := c.Guest.InitMode()
	if mode == "skip" {
		return nil, true, nil
	}
	if st, err := LoadInit(initDir); err != nil || st != nil {
		return st, false, err
	}
	if !accept && mode != "accept-defaults" {
		return nil, false, ErrNotInitialised{image}
	}
	rows := InitPrefill(c, hints, image)
	if initDir != imageDir {
		if st, err := LoadInit(imageDir); err == nil && st != nil {
			rows = OverlayInit(rows, *st)
		}
	}
	st := InitFromFields(rows, c.Clock.EffRTC())
	if !dry {
		if err := SaveInit(initDir, st); err != nil {
			return &st, false, nil // read-only images root: apply for this boot only
		}
	}
	return &st, false, nil
}
