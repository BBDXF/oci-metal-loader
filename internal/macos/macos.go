// Package macos is the macOS-on-Linux guest support (stage 1 of docs/macos-on-linux.md): the version catalog
// (board-id/MLB/OS-type/CPU model per macOS version), the macrecovery protocol client (osrecovery.apple.com
// session -> InstallationPayload/RecoveryImage -> chunklist + BaseSystem.dmg download with SHA-256 verification),
// the Apple chunklist parser/verifier and a minimal FAT32 disk-image builder for the recovery media.
//
// Pure stdlib on purpose: internal/config imports CPUModelFor (the macos profile resolves its QEMU CPU model
// through the catalog), so this package must never import internal/config or anything else of omloader.
package macos

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is one catalog entry: a macOS release reachable through macrecovery.
type Version struct {
	Name        string // short name ("sequoia")
	Number      string // major version ("15")
	Label       string // display label ("macOS 15 Sequoia")
	BoardID     string // macrecovery board-id (bid=)
	MLB         string // logic board serial (sn=); the zero MLB asks for the generic recovery
	OSType      string // "default" (the version Apple ships by default) or "latest" (the newest point release)
	CPUModel    string // QEMU CPU model for this version (see docs/macos-on-linux.md §4.2)
	Recommended bool   // the stable pick for a first install
}

// catalog lists the x86_64-capable macOS versions (Big Sur 11 .. Tahoe 26). macOS 27 is Apple-silicon only
// and must not be listed. Board-ids/MLBs follow acidanthera's macrecovery (fetch-macOS-v2.py) product table.
var catalog = []Version{
	{Name: "big-sur", Number: "11", Label: "macOS 11 Big Sur", BoardID: "Mac-2BD1B31983FE1663", MLB: MLBZero, OSType: "default", CPUModel: "Penryn"},
	{Name: "monterey", Number: "12", Label: "macOS 12 Monterey", BoardID: "Mac-B809C3757DA9BB8D", MLB: MLBZero, OSType: "latest", CPUModel: "Penryn"},
	{Name: "ventura", Number: "13", Label: "macOS 13 Ventura", BoardID: "Mac-4B682C642B45593E", MLB: MLBZero, OSType: "latest", CPUModel: "Haswell"},
	{Name: "sonoma", Number: "14", Label: "macOS 14 Sonoma", BoardID: "Mac-827FAC58A8FDFA22", MLB: MLBZero, OSType: "default", CPUModel: "Haswell", Recommended: true},
	{Name: "sequoia", Number: "15", Label: "macOS 15 Sequoia", BoardID: "Mac-7BA5B2D9E42DDD94", MLB: MLBZero, OSType: "default", CPUModel: "Skylake-Client"},
	{Name: "tahoe", Number: "26", Label: "macOS 26 Tahoe", BoardID: "Mac-CFF7D910A743CAAF", MLB: MLBZero, OSType: "latest", CPUModel: "Skylake-Client"},
}

// MLBZero is the zero logic-board serial: macrecovery answers with the generic recovery image for the board-id.
const MLBZero = "00000000000000000"

// Versions returns the whole catalog (Big Sur .. Tahoe, oldest first).
func Versions() []Version { return catalog }

// Lookup finds a catalog version by name ("sequoia"), number ("15") or a dotted version whose major part
// matches ("15.2" -> Sequoia); case-insensitive. An error lists the accepted values.
func Lookup(version string) (Version, error) {
	v := strings.ToLower(strings.TrimSpace(version))
	if v == "" {
		return Version{}, fmt.Errorf("macOS version required (want one of: %s)", versionList())
	}
	for _, c := range catalog {
		if c.Name == v || c.Number == v {
			return c, nil
		}
	}
	// dotted versions: "14.7" -> major 14
	if i := strings.IndexByte(v, '.'); i > 0 {
		major := v[:i]
		for _, c := range catalog {
			if c.Number == major {
				return c, nil
			}
		}
	}
	return Version{}, fmt.Errorf("unknown macOS version %q (want one of: %s)", version, versionList())
}

func versionList() string {
	parts := make([]string, 0, len(catalog))
	for _, c := range catalog {
		parts = append(parts, c.Name)
	}
	return strings.Join(parts, ", ")
}

// CPUModelFor maps a macOS version (name, number or dotted version) to its QEMU CPU model. The mapping is the
// one documented in docs/macos-on-linux.md §4.2 (single source: zoxknez/macos-vm): Penryn for Big Sur/Monterey,
// Haswell for Ventura/Sonoma (AVX2 appears with Ventura and macOS 13+ requires it on the host), Skylake-Client
// for Sequoia/Tahoe. A named Intel model also makes the guest see vendor=GenuineIntel on an AMD host.
func CPUModelFor(version string) (string, error) {
	c, err := Lookup(version)
	if err != nil {
		return "", err
	}
	return c.CPUModel, nil
}

// ParseSize parses a byte size with an optional binary suffix (K/M/G/Ti, case-insensitive; bare = bytes).
func ParseSize(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty size")
	}
	i := 0
	for i < len(s) && (s[i] >= '0' && s[i] <= '9') {
		i++
	}
	if i == 0 {
		return 0, fmt.Errorf("invalid size %q", s)
	}
	n, err := strconv.ParseInt(s[:i], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid size %q: %w", s, err)
	}
	mult := int64(1)
	switch strings.ToUpper(strings.TrimSpace(s[i:])) {
	case "", "B":
	case "K", "KB", "KIB":
		mult = 1 << 10
	case "M", "MB", "MIB":
		mult = 1 << 20
	case "G", "GB", "GIB":
		mult = 1 << 30
	case "T", "TB", "TIB":
		mult = 1 << 40
	default:
		return 0, fmt.Errorf("invalid size %q (suffix K/M/G/T)", s)
	}
	if n*mult < 0 || n*mult/mult != n {
		return 0, fmt.Errorf("size %q overflows", s)
	}
	return n * mult, nil
}
