package kvm

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"omloader/internal/config"
)

// Check is one preflight/doctor line.
type Check struct {
	Name   string
	Status string // ok | warn | fail
	Detail string
}

func (c Check) String() string { return fmt.Sprintf("[%-4s] %-14s %s", c.Status, c.Name, c.Detail) }

// Failed reports whether any check failed.
func Failed(cs []Check) bool {
	for _, c := range cs {
		if c.Status == "fail" {
			return true
		}
	}
	return false
}

// Firmware search lists (Debian ovmf package layout first).
var (
	ovmfCode    = []string{"/usr/share/OVMF/OVMF_CODE_4M.fd", "/usr/share/OVMF/OVMF_CODE.fd", "/usr/share/edk2/ovmf/OVMF_CODE.fd", "/usr/share/qemu/OVMF_CODE.fd"}
	ovmfCodeSec = []string{"/usr/share/OVMF/OVMF_CODE_4M.secboot.fd", "/usr/share/OVMF/OVMF_CODE.secboot.fd", "/usr/share/edk2/ovmf/OVMF_CODE.secboot.fd"}
	ovmfVars    = []string{"/usr/share/OVMF/OVMF_VARS_4M.fd", "/usr/share/OVMF/OVMF_VARS.fd", "/usr/share/edk2/ovmf/OVMF_VARS.fd", "/usr/share/qemu/OVMF_VARS.fd"}
	ovmfVarsSec = []string{"/usr/share/OVMF/OVMF_VARS_4M.ms.fd", "/usr/share/OVMF/OVMF_VARS.ms.fd", "/usr/share/edk2/ovmf/OVMF_VARS.ms.fd"}
)

func (e *Env) first(list []string) string {
	for _, p := range list {
		if st, err := os.Stat(e.path(p)); err == nil && st.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// OVMFCode returns the OVMF code file (secure-boot variant when requested; "" = not installed).
func (e *Env) OVMFCode(secure bool) string {
	if secure {
		return e.first(ovmfCodeSec)
	}
	return e.first(ovmfCode)
}

// OVMFVarsTemplate is the distro VARS template (last-resort NVRAM seed).
func (e *Env) OVMFVarsTemplate(secure bool) string {
	if secure {
		return e.first(ovmfVarsSec)
	}
	return e.first(ovmfVars)
}

// PreflightOpts selects which checks apply.
type PreflightOpts struct {
	Img       config.KVMImage // resolved
	Accel     string          // kvm | tcg
	Local     bool            // local cage+SDL display wanted
	SPICE     bool            // SPICE server wanted (overlay on local display, or sole backend when headless)
	Share     bool
	DryRun    bool // do not auto-attach the add-on
	NeedLibs  bool // run ldd checks (doctor)
	CheckDisk string
	// ExtraDisks is the BootArgs override (nil = Img.ExtraDisks); the macOS checks must see it.
	ExtraDisks []config.KVMExtraDisk
}

// ---- CPU vendor / KVM module (kvm_intel vs kvm_amd) ----

// cpuVirt is the KVM-relevant view of /proc/cpuinfo. parseCPUVirt is pure: tests parse a fake cpuinfo.
type cpuVirt struct {
	Vendor string // "intel" | "amd" | "" (unknown/missing vendor_id)
	Vmx    bool   // Intel VT-x flag present
	Svm    bool   // AMD SVM flag present
}

// parseCPUVirt parses /proc/cpuinfo content (one entry per core; vendor_id and flags are identical on all entries).
func parseCPUVirt(cpuinfo string) cpuVirt {
	var c cpuVirt
	for _, line := range strings.Split(cpuinfo, "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "vendor_id":
			switch strings.TrimSpace(v) {
			case "GenuineIntel":
				c.Vendor = "intel"
			case "AuthenticAMD":
				c.Vendor = "amd"
			}
		case "flags":
			for _, f := range strings.Fields(v) {
				switch f {
				case "vmx":
					c.Vmx = true
				case "svm":
					c.Svm = true
				}
			}
		}
	}
	return c
}

// VendorFlag reports the virtualization flag belonging to the CPU vendor (either flag when the vendor is unknown).
func (c cpuVirt) VendorFlag() bool {
	switch c.Vendor {
	case "intel":
		return c.Vmx
	case "amd":
		return c.Svm
	}
	return c.Vmx || c.Svm
}

// flagName is the vendor's virtualization flag name (the flag that is present when the vendor is unknown).
func (c cpuVirt) flagName() string {
	switch c.Vendor {
	case "intel":
		return "vmx"
	case "amd":
		return "svm"
	}
	switch {
	case c.Vmx && c.Svm:
		return "vmx/svm"
	case c.Vmx:
		return "vmx"
	case c.Svm:
		return "svm"
	}
	return "vmx/svm"
}

// firmwareHint is the firmware (BIOS) setting name that exposes the vendor's virtualization.
func (c cpuVirt) firmwareHint() string {
	switch c.Vendor {
	case "intel":
		return "Intel VT-x"
	case "amd":
		return "AMD SVM Mode"
	}
	return "Intel VT-x / AMD SVM Mode"
}

// KVMModule is the KVM module matching the CPU (vendor first, then whichever flag is present; "" = nothing to load).
func (c cpuVirt) KVMModule() string {
	switch c.Vendor {
	case "intel":
		return "kvm_intel"
	case "amd":
		return "kvm_amd"
	}
	if c.Vmx {
		return "kvm_intel"
	}
	if c.Svm {
		return "kvm_amd"
	}
	return ""
}

// cpuVirt reads and parses /proc/cpuinfo below the probe root.
func (e *Env) cpuVirt() (cpuVirt, error) {
	b, err := os.ReadFile(e.path("/proc/cpuinfo"))
	if err != nil {
		return cpuVirt{}, err
	}
	return parseCPUVirt(string(b)), nil
}

// LoadKVMModule loads the KVM module matching the CPU vendor early in the boot path: modules-load.d no longer
// lists kvm_intel/kvm_amd unconditionally, because on the wrong vendor the module probes every CPU and floods
// the kernel log ("VMX not supported on CPU 5"). /dev/kvm alone is not enough (kvm.ko creates it even when the
// vendor module is missing), so the gate is the vendor module's /sys/module entry. Best effort: Preflight
// reports a /dev/kvm failure in detail.
func (e *Env) LoadKVMModule() {
	cv, cerr := e.cpuVirt()
	if cerr != nil {
		e.warnf("/proc/cpuinfo unreadable (%v): cannot pick the KVM module (kvm_intel/kvm_amd)", cerr)
		return
	}
	if !cv.VendorFlag() {
		e.warnf("no %s CPU flag in /proc/cpuinfo: enable %s in the firmware (BIOS) (the preflight has the details)", cv.flagName(), cv.firmwareHint())
		return
	}
	mod := cv.KVMModule()
	if _, err := os.Stat(e.path("/sys/module/" + mod)); err == nil {
		return // already loaded
	}
	if out, err := e.R.Run("modprobe", mod); err != nil {
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = err.Error()
		}
		e.warnf("modprobe %s: %s", mod, msg)
	}
}

// kvmDiagnose explains a missing/unusable /dev/kvm (open error + parsed cpuinfo) and tries to fix it:
// no vendor virtualization flag -> the firmware must enable it; flag present -> the module load is the
// problem: modprobe the vendor module and report its error (modprobe is idempotent, so doctor and the run
// path may both do it; DryRun does not gate this — the modprobe error IS the diagnosis).
func (e *Env) kvmDiagnose(openErr error, cv cpuVirt, cpuErr error) (string, string) {
	if cpuErr == nil && !cv.VendorFlag() {
		return "fail", fmt.Sprintf("/dev/kvm not usable (%v): no %s CPU flag in /proc/cpuinfo: enable %s in the firmware (BIOS), reboot and run again (or kvm.debug.accel: tcg for tests without KVM)", openErr, cv.flagName(), cv.firmwareHint())
	}
	mod := cv.KVMModule()
	if mod == "" {
		return "fail", fmt.Sprintf("/dev/kvm not usable (%v): load the KVM module matching the CPU vendor (`modprobe kvm_intel` or `modprobe kvm_amd`), enable %s in the firmware, or set kvm.debug.accel: tcg for tests", openErr, cv.firmwareHint())
	}
	out, merr := e.R.Run("modprobe", mod)
	if merr != nil {
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = merr.Error()
		}
		return "fail", fmt.Sprintf("/dev/kvm not usable (%v): the CPU has the %s flag but %s is not loaded: `modprobe %s` failed: %s", openErr, cv.flagName(), mod, mod, msg)
	}
	if f, err := os.OpenFile(e.path("/dev/kvm"), os.O_RDWR, 0); err == nil {
		f.Close()
		return "ok", fmt.Sprintf("/dev/kvm accessible (loaded %s during the check)", mod)
	}
	return "fail", fmt.Sprintf("/dev/kvm not usable (%v): `modprobe %s` succeeded but the device did not appear: check `dmesg | grep -i %s` (the module may have failed to probe)", openErr, mod, mod)
}

// Preflight runs the checks. It may auto-attach the add-on once when the qemu binary is missing (unless DryRun).
func (e *Env) Preflight(o PreflightOpts) []Check {
	var cs []Check
	add := func(n, st, f string, a ...any) { cs = append(cs, Check{n, st, fmt.Sprintf(f, a...)}) }

	if o.Accel == "kvm" {
		cv, cpuErr := e.cpuVirt()
		if f, err := os.OpenFile(e.path("/dev/kvm"), os.O_RDWR, 0); err != nil {
			st, detail := e.kvmDiagnose(err, cv, cpuErr)
			add("kvm", st, "%s", detail)
		} else {
			f.Close()
			add("kvm", "ok", "/dev/kvm accessible")
		}
		if cpuErr == nil {
			if cv.VendorFlag() {
				add("cpu-flags", "ok", "hardware virtualization flag present (%s)", cv.flagName())
			} else {
				add("cpu-flags", "fail", "no %s CPU flag: virtualization is disabled in the firmware (enable %s in the BIOS; or this is a VM without nested virtualization)", cv.flagName(), cv.firmwareHint())
			}
		}
	} else {
		add("kvm", "warn", "accel=tcg (software emulation, test only)")
	}
	if o.Img.Profile == config.KVMProfileMacOS {
		cs = append(cs, e.macosChecks(o)...)
	}
	if b, err := os.ReadFile(e.path("/proc/sys/kernel/io_uring_disabled")); err == nil && strings.TrimSpace(string(b)) == "2" && o.Img.Disk.AIO == "io_uring" {
		add("io_uring", "warn", "io_uring is disabled by the kernel: aio falls back to native")
	}
	if g, _ := filepathGlob(e.path("/sys/class/iommu/*")); len(g) > 0 {
		add("iommu", "ok", "IOMMU present (informational; passthrough is not part of this release)")
	} else {
		add("iommu", "ok", "no IOMMU (not needed)")
	}

	qemu, err := e.LookPath("qemu-system-x86_64")
	if err != nil && !o.DryRun && e.AttachAddon != nil {
		e.printf("omloader: qemu not found, attaching the kvm add-on\n")
		if aerr := e.AttachAddon(); aerr != nil {
			add("addon", "fail", "auto-attach failed: %v (run `omloader kvm addon attach`)", aerr)
		} else {
			qemu, err = e.LookPath("qemu-system-x86_64")
		}
	}
	if err != nil {
		if !Failed(cs) || !hasName(cs, "addon") {
			add("qemu", "fail", "qemu-system-x86_64 not found: attach the add-on (`omloader kvm addon attach`)")
		}
	} else {
		add("qemu", "ok", "%s", qemu)
		if o.NeedLibs {
			e.libsCheck(&cs, "qemu", qemu)
		}
	}
	if o.Img.Firmware == "uefi" {
		if c := e.OVMFCode(o.Img.SecureBoot); c == "" {
			add("ovmf", "fail", "OVMF firmware not found (secure_boot=%v): the add-on must ship the ovmf package", o.Img.SecureBoot)
		} else {
			add("ovmf", "ok", "%s", c)
		}
	}
	if o.SPICE {
		if g, _ := filepathGlob(e.path("/usr/lib/*/qemu/ui-spice-core.so")); len(g) == 0 {
			add("spice-ui", "warn", "QEMU SPICE UI module (ui-spice-core.so) not found: `-spice` needs the SPICE modules in the add-on")
		} else {
			add("spice-ui", "ok", "%s", g[0])
			if o.NeedLibs {
				e.libsCheck(&cs, "spice-ui", g[0])
			}
		}
	}
	if o.Local {
		if g, _ := filepathGlob(e.path("/dev/dri/card*")); len(g) == 0 {
			add("drm", "warn", "no /dev/dri/card*: no local display; the VM runs headless (SPICE/debug_vnc/QMP only)")
		} else {
			add("drm", "ok", "%d DRM device(s) (pixman renderer on dumb buffers; no GL needed)", len(g))
			if cage, err := e.LookPath("cage"); err != nil {
				add("cage", "fail", "cage not found: attach the add-on")
			} else {
				add("cage", "ok", "%s", cage)
				if o.NeedLibs {
					e.libsCheck(&cs, "cage", cage)
				}
			}
			if _, err := os.Stat(e.path("/usr/bin/Xwayland")); err != nil {
				add("xwayland", "fail", "/usr/bin/Xwayland missing: QEMU's SDL runs on cage's Xwayland (SDL's Wayland backend hangs without Mesa); attach the add-on")
			} else {
				if o.NeedLibs {
					e.libsCheck(&cs, "xwayland", "/usr/bin/Xwayland")
				}
				if _, err := e.LookPath("xkbcomp"); err != nil {
					add("xkbcomp", "fail", "xkbcomp missing (x11-xkb-utils): Xwayland cannot start")
				}
			}
			if st, err := os.Stat(e.path("/usr/share/X11/xkb")); err != nil || !st.IsDir() {
				add("xkb", "warn", "xkb data (/usr/share/X11/xkb) missing: cage cannot map keys (xkb-data must be in the add-on)")
			}
			if o.NeedLibs {
				if g, _ := filepathGlob(e.path("/usr/lib/*/qemu/ui-sdl.so")); len(g) > 0 {
					e.libsCheck(&cs, "sdl-ui", g[0])
				} else {
					add("sdl-ui", "warn", "QEMU SDL UI module (ui-sdl.so) not found: `-display sdl` needs it")
				}
			}
		}
	}
	if o.Share {
		if v := e.findVirtiofsd(); v == "" {
			add("virtiofsd", "warn", "virtiofsd not found (only needed when shares.folder.enabled)")
		} else {
			add("virtiofsd", "ok", "%s", v)
		}
	}
	return cs
}

func hasName(cs []Check, n string) bool {
	for _, c := range cs {
		if c.Name == n {
			return true
		}
	}
	return false
}

// macosChecks are the macOS-profile preflight checks: the OpenCore media (extra disks) and kvm.ignore_msrs.
func (e *Env) macosChecks(o PreflightOpts) []Check {
	var cs []Check
	add := func(n, st, f string, a ...any) { cs = append(cs, Check{n, st, fmt.Sprintf(f, a...)}) }
	disks := o.Img.ExtraDisks
	if o.ExtraDisks != nil {
		disks = o.ExtraDisks
	}
	attached := 0
	for _, d := range disks {
		if d.File != "" {
			attached++
		}
	}
	if attached == 0 {
		add("opencore", "fail", "no OpenCore media attached: the macOS boot needs the OpenCore ISO/disk in kvm.extra_disks (recreate the image with `omloader macos create`)")
	} else {
		add("opencore", "ok", "%d extra disk(s) attached (OpenCore media)", attached)
	}
	if cv, err := e.cpuVirt(); err == nil {
		mod := cv.KVMModule()
		if b, rerr := os.ReadFile(e.path("/sys/module/kvm/parameters/ignore_msrs")); rerr == nil {
			if v := strings.TrimSpace(string(b)); v != "Y" && v != "1" {
				if mod == "" {
					mod = "kvm_intel"
				}
				add("ignore-msrs", "warn", "kvm.ignore_msrs is off: macOS guests (especially on AMD hosts) can fail to boot: `modprobe -r %s && modprobe %s ignore_msrs=1` (persist in /etc/modprobe.d/kvm.conf: `options %s ignore_msrs=1`)", mod, mod, mod)
			}
		}
	}
	return cs
}

// libsCheck runs `ldd` and reports "not found" libraries.
func (e *Env) libsCheck(cs *[]Check, name, bin string) {
	out, _ := e.R.Run("ldd", bin)
	var missing []string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "not found") {
			missing = append(missing, strings.Fields(l)[0])
		}
	}
	if len(missing) > 0 {
		*cs = append(*cs, Check{name + "-libs", "fail", "missing libraries: " + strings.Join(missing, ", ")})
	} else {
		*cs = append(*cs, Check{name + "-libs", "ok", "all shared libraries resolve"})
	}
}

// ---- base verification stamp (<snaproot>/<image>/base.verified) ----

// Stamp is the already-verified record of a base file.
type Stamp struct {
	Size    int64  `json:"size"`
	MTimeNS int64  `json:"mtime_ns"`
	SHA256  string `json:"sha256"`
}

// VerifyBase implements the kvm-vm base check: mode "skip" or an image without sha256 verifies nothing; otherwise a stamp whose
// size+mtime+sha match is trusted (no re-hash of a 15-60 GB file on every boot); a missing/changed stamp triggers one sha256
// pass, and success rewrites the stamp. Returns a note for the user ("" = nothing to say).
func VerifyBase(stampPath, base, wantSHA, mode string, hash func(path string) (string, error)) (note string, err error) {
	if mode == "skip" {
		return "", nil
	}
	if wantSHA == "" {
		return "base has no sha256 in image.yaml: integrity not checked", nil
	}
	st, err := os.Stat(base)
	if err != nil {
		return "", err
	}
	cur := Stamp{Size: st.Size(), MTimeNS: st.ModTime().UnixNano(), SHA256: strings.ToLower(wantSHA)}
	if b, e := os.ReadFile(stampPath); e == nil {
		var old Stamp
		if json.Unmarshal(b, &old) == nil && old == cur {
			return "", nil
		}
	}
	if hash == nil {
		hash = fileSHA256
	}
	got, err := hash(base)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(got, wantSHA) {
		return "", fmt.Errorf("base %s: sha256 %s does not match image.yaml %s", base, got, wantSHA)
	}
	b, _ := json.Marshal(cur)
	os.MkdirAll(filepath.Dir(stampPath), 0o755)
	if werr := os.WriteFile(stampPath, b, 0o644); werr != nil {
		return "base verified, but the stamp could not be written: " + werr.Error(), nil
	}
	return "base verified (sha256), stamp written", nil
}

func fileSHA256(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// virtiofsdPaths: Debian installs virtiofsd under /usr/libexec (not in PATH); /usr/lib/qemu is the legacy location.
var virtiofsdPaths = []string{"/usr/libexec/virtiofsd", "/usr/lib/qemu/virtiofsd"}

// findVirtiofsd returns the virtiofsd command to run ("" = not installed): "virtiofsd" when PATH has it, else a known absolute path.
func (e *Env) findVirtiofsd() string {
	if _, err := e.LookPath("virtiofsd"); err == nil {
		return "virtiofsd"
	}
	for _, p := range virtiofsdPaths {
		if st, err := os.Stat(e.path(p)); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}
