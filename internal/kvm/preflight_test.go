package kvm

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"omloader/internal/config"
)

// fake /proc/cpuinfo contents (tab-separated "key : value" like the real file, two cores for the Intel one).
const (
	intelCPUInfo = "processor\t: 0\nvendor_id\t: GenuineIntel\ncpu family\t: 6\nmodel\t\t: 167\nflags\t\t: fpu vme de pse tsc msr pae mce cx8 apic sep mtrr pge mca cmov pat pse36 clflush dts acpi mmx fxsr sse sse2 ss ht tm pbe syscall nx pdpe1gb rdtscp lm constant_tsc art arch_perfmon pebs bts rep_good nopl xtopology nonstop_tsc cpuid aperfmperf tsc_known_freq pni dtes64 monitor ds_cpl vmx est tm2 ssse3 sdbg cx16 xtpr pdcm sse4_1 sse4_2 x2apic movbe popcnt tsc_deadline_timer aes xsave avx f16c rdrand lahf_lm abm 3dnowprefetch cpuid_fault ssbd ibrs ibpb stibp ibrs_enhanced tpr_shadow vnmi flexpriority ept vpid ept_ad fsgsbase tsc_adjust bmi1 avx2 smep bmi2 erms invpcid rdseed adx smap clwb xsaveopt ptx\nprocessor\t: 1\nvendor_id\t: GenuineIntel\nflags\t\t: fpu vme vmx sse\n"
	amdCPUInfo   = "processor\t: 0\nvendor_id\t: AuthenticAMD\ncpu family\t: 25\nmodel\t\t: 80\nflags\t\t: fpu vme de pse tsc msr pae mce cx8 apic sep mtrr pge mca cmov pat pse36 clflush mmx fxsr sse sse2 ht syscall nx mmxext fxsr_opt pdpe1gb rdtscp lm constant_tsc rep_good nopl nonstop_tsc cpuid extd_apicid amd_dcm aperfmperf tsc_known_freq pni monitor ssse3 cx16 sse4_1 sse4_2 x2apic popcnt lahf_lm cmp_legacy svm extapic cr8_legacy abm sse4a missext msrext sse5 avx avx2 f16c fma3\n"
)

// amdNoSvm is amdCPUInfo with the svm flag removed (SVM disabled in the firmware).
var amdNoSvm = strings.ReplaceAll(amdCPUInfo, " svm ", " ")

// modRunner is a boot.Runner for the KVM module tests: records the commands; a successful `modprobe` may create
// <root>/dev/kvm (what a real module load brings up); fail maps a command line to its output when it fails.
type modRunner struct {
	root      string
	cmds      []string
	fail      map[string]string
	createDev bool
}

func (m *modRunner) Run(name string, args ...string) (string, error) {
	line := strings.TrimSpace(name + " " + strings.Join(args, " "))
	m.cmds = append(m.cmds, line)
	if out, bad := m.fail[line]; bad {
		return out, errors.New(name + ": exit status 1")
	}
	if name == "modprobe" && m.createDev {
		os.MkdirAll(filepath.Join(m.root, "dev"), 0o755)
		os.WriteFile(filepath.Join(m.root, "dev", "kvm"), nil, 0o644)
	}
	return "", nil
}

// mkFakeRoot writes a synthetic probe root ("" cpuinfo = no /proc/cpuinfo file; devKvm = an empty /dev/kvm;
// sysMod = a loaded /sys/module/<name> entry).
func mkFakeRoot(t *testing.T, cpuinfo string, devKvm bool, sysMod string) string {
	t.Helper()
	root := t.TempDir()
	w := func(rel, s string) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	if cpuinfo != "" {
		w("proc/cpuinfo", cpuinfo)
	}
	if devKvm {
		w("dev/kvm", "")
	}
	if sysMod != "" {
		w("sys/module/"+sysMod+"/initstate", "live\n")
	}
	return root
}

// preflightRig builds an Env over a fake probe root.
func preflightRig(t *testing.T, cpuinfo string, devKvm bool, r *modRunner) (*Env, *bytes.Buffer) {
	t.Helper()
	r.root = mkFakeRoot(t, cpuinfo, devKvm, "")
	buf := &bytes.Buffer{}
	e := &Env{Root: r.root, R: r, LookPath: func(string) (string, error) { return "", errors.New("not found") }, Out: buf, Err: buf}
	return e, buf
}

func checkOf(cs []Check, name string) (Check, bool) {
	for _, c := range cs {
		if c.Name == name {
			return c, true
		}
	}
	return Check{}, false
}

// ---- pure vendor detection ----

func TestParseCPUVirt(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want cpuVirt
	}{
		{"intel", intelCPUInfo, cpuVirt{Vendor: "intel", Vmx: true}},
		{"amd", amdCPUInfo, cpuVirt{Vendor: "amd", Svm: true}},
		{"amd without svm", amdNoSvm, cpuVirt{Vendor: "amd"}},
		{"no vendor_id", "flags\t\t: fpu vmx svm sse\n", cpuVirt{Vmx: true, Svm: true}},
		{"empty", "", cpuVirt{}},
		{"no vendor/flags keys", "processor\t: 0\ncpu family\t: 6\nmodel name\t: AMD Ryzen 5 5600G with Radeon Graphics\n", cpuVirt{}},
		{"vmx as a substring only", "vendor_id\t: AuthenticAMD\nflags\t\t: fpu xvmx sse\n", cpuVirt{Vendor: "amd"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := parseCPUVirt(tc.in); got != tc.want {
				t.Fatalf("parseCPUVirt = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestCPUVirtHelpers(t *testing.T) {
	for _, tc := range []struct {
		cv     cpuVirt
		vflag  bool
		flag   string
		hint   string
		module string
	}{
		{cpuVirt{Vendor: "intel", Vmx: true}, true, "vmx", "Intel VT-x", "kvm_intel"},
		{cpuVirt{Vendor: "intel"}, false, "vmx", "Intel VT-x", "kvm_intel"},
		{cpuVirt{Vendor: "amd", Svm: true}, true, "svm", "AMD SVM Mode", "kvm_amd"},
		{cpuVirt{Vendor: "amd"}, false, "svm", "AMD SVM Mode", "kvm_amd"},
		{cpuVirt{Vmx: true}, true, "vmx", "Intel VT-x / AMD SVM Mode", "kvm_intel"},
		{cpuVirt{Svm: true}, true, "svm", "Intel VT-x / AMD SVM Mode", "kvm_amd"},
		{cpuVirt{Vmx: true, Svm: true}, true, "vmx/svm", "Intel VT-x / AMD SVM Mode", "kvm_intel"},
		{cpuVirt{}, false, "vmx/svm", "Intel VT-x / AMD SVM Mode", ""},
	} {
		if got := tc.cv.VendorFlag(); got != tc.vflag {
			t.Errorf("%+v: VendorFlag = %v, want %v", tc.cv, got, tc.vflag)
		}
		if got := tc.cv.flagName(); got != tc.flag {
			t.Errorf("%+v: flagName = %q, want %q", tc.cv, got, tc.flag)
		}
		if got := tc.cv.firmwareHint(); got != tc.hint {
			t.Errorf("%+v: firmwareHint = %q, want %q", tc.cv, got, tc.hint)
		}
		if got := tc.cv.KVMModule(); got != tc.module {
			t.Errorf("%+v: KVMModule = %q, want %q", tc.cv, got, tc.module)
		}
	}
}

// ---- early module load ----

func TestLoadKVMModule(t *testing.T) {
	newEnv := func(t *testing.T, cpuinfo, sysMod string, mr *modRunner) *Env {
		t.Helper()
		root := mkFakeRoot(t, cpuinfo, true, sysMod)
		mr.root = root
		return &Env{Root: root, R: mr, Err: &bytes.Buffer{}}
	}
	t.Run("vendor module already loaded", func(t *testing.T) {
		mr := &modRunner{}
		e := newEnv(t, amdCPUInfo, "kvm_amd", mr)
		e.LoadKVMModule()
		if len(mr.cmds) != 0 {
			t.Fatalf("no modprobe expected: %v", mr.cmds)
		}
	})
	t.Run("/dev/kvm alone is not enough (vendor module missing)", func(t *testing.T) {
		mr := &modRunner{}
		e := newEnv(t, amdCPUInfo, "", mr) // devKvm=true, but no /sys/module/kvm_amd
		e.LoadKVMModule()
		if len(mr.cmds) != 1 || mr.cmds[0] != "modprobe kvm_amd" {
			t.Fatalf("cmds = %v, want [modprobe kvm_amd]", mr.cmds)
		}
	})
	for _, tc := range []struct{ name, cpuinfo, mod string }{
		{"amd", amdCPUInfo, "modprobe kvm_amd"},
		{"intel", intelCPUInfo, "modprobe kvm_intel"},
		{"unknown vendor, svm flag", "flags\t\t: fpu svm sse\n", "modprobe kvm_amd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mr := &modRunner{}
			e := newEnv(t, tc.cpuinfo, "", mr)
			e.LoadKVMModule()
			if len(mr.cmds) != 1 || mr.cmds[0] != tc.mod {
				t.Fatalf("cmds = %v, want [%s]", mr.cmds, tc.mod)
			}
		})
	}
	t.Run("no vendor flag: firmware hint, no modprobe", func(t *testing.T) {
		mr := &modRunner{}
		e := newEnv(t, amdNoSvm, "", mr)
		e.LoadKVMModule()
		if len(mr.cmds) != 0 {
			t.Fatalf("modprobe must not run without the flag: %v", mr.cmds)
		}
		if !strings.Contains(e.Err.(*bytes.Buffer).String(), "AMD SVM Mode") || !strings.Contains(e.Err.(*bytes.Buffer).String(), "firmware (BIOS)") {
			t.Fatalf("warning lacks the firmware hint: %q", e.Err.(*bytes.Buffer).String())
		}
	})
	t.Run("modprobe failure is a warning", func(t *testing.T) {
		mr := &modRunner{fail: map[string]string{"modprobe kvm_amd": "modprobe: FATAL: Module kvm_amd not found in directory /lib/modules/6.12.0\n"}}
		e := newEnv(t, amdCPUInfo, "", mr)
		e.LoadKVMModule()
		if !strings.Contains(e.Err.(*bytes.Buffer).String(), "FATAL: Module kvm_amd not found") {
			t.Fatalf("warning lacks the modprobe error: %q", e.Err.(*bytes.Buffer).String())
		}
	})
}

// ---- preflight: /dev/kvm diagnosis ----

func TestPreflightKVMCheck(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cpuinfo string // "" = no /proc/cpuinfo
		devKvm  bool
		modFail bool
		modDev  bool // modprobe succeeds and creates /dev/kvm
		wantSt  string
		wantIn  []string // substrings of the kvm check detail
		noMod   bool     // no modprobe may run
		cpuSt   string   // expected cpu-flags status ("" = check absent)
		cpuIn   string   // substring of the cpu-flags detail
	}{
		{name: "dev-kvm usable", cpuinfo: amdCPUInfo, devKvm: true, wantSt: "ok", wantIn: []string{"/dev/kvm accessible"}, noMod: true, cpuSt: "ok", cpuIn: "(svm)"},
		{name: "amd: modprobe fixes it", cpuinfo: amdCPUInfo, modDev: true, wantSt: "ok", wantIn: []string{"/dev/kvm accessible", "loaded kvm_amd during the check"}, cpuSt: "ok"},
		{name: "amd: modprobe ok but no device", cpuinfo: amdCPUInfo, wantSt: "fail", wantIn: []string{"/dev/kvm not usable", "succeeded but the device did not appear"}, cpuSt: "ok"},
		{name: "amd: modprobe fails", cpuinfo: amdCPUInfo, modFail: true, wantSt: "fail", wantIn: []string{"/dev/kvm not usable", "kvm_amd is not loaded", "FATAL: Module kvm_amd not found"}, cpuSt: "ok"},
		{name: "amd: no svm flag", cpuinfo: amdNoSvm, wantSt: "fail", wantIn: []string{"/dev/kvm not usable", "no svm CPU flag", "AMD SVM Mode", "firmware (BIOS)"}, noMod: true, cpuSt: "fail", cpuIn: "AMD SVM Mode"},
		{name: "intel: no vmx flag", cpuinfo: strings.ReplaceAll(intelCPUInfo, " vmx ", " "), wantSt: "fail", wantIn: []string{"no vmx CPU flag", "Intel VT-x", "firmware (BIOS)"}, noMod: true, cpuSt: "fail", cpuIn: "Intel VT-x"},
		{name: "no cpuinfo: generic", wantSt: "fail", wantIn: []string{"/dev/kvm not usable", "kvm_intel", "kvm_amd"}, cpuSt: ""},
		{name: "unknown vendor, svm flag", cpuinfo: "flags\t\t: fpu svm sse\n", wantSt: "fail", wantIn: []string{"succeeded but the device did not appear"}, cpuSt: "ok", cpuIn: "(svm)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mr := &modRunner{createDev: tc.modDev}
			if tc.modFail {
				mr.fail = map[string]string{"modprobe kvm_amd": "modprobe: FATAL: Module kvm_amd not found in directory /lib/modules/6.12.0\n", "modprobe kvm_intel": "modprobe: FATAL: Module kvm_intel not found in directory /lib/modules/6.12.0\n"}
			}
			e, _ := preflightRig(t, tc.cpuinfo, tc.devKvm, mr)
			cs := e.Preflight(PreflightOpts{Img: config.KVMImage{Firmware: "bios"}.Resolved(), Accel: "kvm", DryRun: true})
			k, ok := checkOf(cs, "kvm")
			if !ok {
				t.Fatalf("no kvm check: %v", cs)
			}
			if k.Status != tc.wantSt {
				t.Fatalf("kvm status = %q, want %q (%s)", k.Status, tc.wantSt, k.Detail)
			}
			for _, s := range tc.wantIn {
				if !strings.Contains(k.Detail, s) {
					t.Fatalf("kvm detail lacks %q: %s", s, k.Detail)
				}
			}
			if tc.noMod && len(mr.cmds) != 0 {
				t.Fatalf("no modprobe expected: %v", mr.cmds)
			}
			if c, ok := checkOf(cs, "cpu-flags"); ok != (tc.cpuSt != "") {
				t.Fatalf("cpu-flags check present = %v, want %q", ok, tc.cpuSt)
			} else if tc.cpuSt != "" {
				if c.Status != tc.cpuSt {
					t.Fatalf("cpu-flags status = %q, want %q (%s)", c.Status, tc.cpuSt, c.Detail)
				}
				if tc.cpuIn != "" && !strings.Contains(c.Detail, tc.cpuIn) {
					t.Fatalf("cpu-flags detail lacks %q: %s", tc.cpuIn, c.Detail)
				}
			}
		})
	}
}
