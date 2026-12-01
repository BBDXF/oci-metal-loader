// Package inject builds omloader-init.cpio: an uncompressed newc archive that
// GRUB appends as an extra initrd to an Ubuntu (casper) live ISO. A casper-bottom
// hook copies the omloader payload into the live root. Ubuntu-only prototype.
package inject

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"omloader/internal/cpio"
)

//go:embed files/zz-omloader
var hook []byte

//go:embed files/omloader-hook.conf
var hookConf []byte

// PayloadDir is where the payload sits inside the initramfs; the hook copies
// PayloadDir/root/. into ${rootmnt}.
const PayloadDir = "omloader-inject"

// File is one archive member (Path relative to the initramfs root).
type File struct {
	Path string
	Mode uint32 // permission bits; ignored for symlinks
	Data []byte
	Link string // symlink target if non-empty
}

// Files returns the embedded initramfs hook files.
func Files() []File {
	return []File{
		{Path: "scripts/casper-bottom/zz-omloader", Mode: 0o755, Data: hook},
		{Path: "conf/conf.d/zz-omloader-hook", Mode: 0o644, Data: hookConf},
	}
}

// rootfs paths (relative to build/live/rootfs) copied into the live root.
var rootfsFiles = []string{
	"usr/local/lib/omloader/mounts.sh",
	"usr/local/lib/omloader/autoboot.sh",
	"usr/local/lib/omloader/store-create.sh",
	"usr/local/lib/omloader/switch-root.sh",
	"usr/local/lib/omloader/tui-launch.sh",
	"etc/systemd/system/omloader-mounts.service",
	"etc/systemd/system/omloader-autoboot.service",
	"etc/systemd/system/omloader-store-create.service",
	"etc/systemd/system/getty@tty1.service.d/omloader-autologin.conf",
	"etc/systemd/system/serial-getty@ttyS0.service.d/omloader-autologin.conf",
	"etc/profile.d/omloader-banner.sh",
}

var wants = []string{"omloader-mounts.service", "omloader-autoboot.service"}

// Payload collects the live-root payload from rootfs (build/live/rootfs) plus
// the omloader binary.
func Payload(rootfs string, bin []byte) ([]File, error) {
	if len(bin) == 0 {
		return nil, fmt.Errorf("empty omloader binary")
	}
	root := PayloadDir + "/root/"
	out := []File{{Path: root + "usr/local/bin/omloader", Mode: 0o755, Data: bin}}
	for _, p := range rootfsFiles {
		src := filepath.Join(rootfs, p)
		st, err := os.Stat(src)
		if err != nil {
			return nil, fmt.Errorf("payload: %w", err)
		}
		b, err := os.ReadFile(src)
		if err != nil {
			return nil, err
		}
		out = append(out, File{Path: root + p, Mode: uint32(st.Mode().Perm()), Data: b})
	}
	for _, u := range wants {
		out = append(out, File{Path: root + "etc/systemd/system/multi-user.target.wants/" + u, Link: "../" + u})
	}
	return out, nil
}

// Build returns the newc archive (hook + payload), uncompressed unless gz.
// GRUB/Ventoy users should keep it uncompressed.
func Build(rootfs string, bin []byte, gz bool) ([]byte, error) {
	p, err := Payload(rootfs, bin)
	if err != nil {
		return nil, err
	}
	all := append(Files(), p...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].Path < all[j].Path })
	w := cpio.New()
	for _, f := range all {
		if f.Link != "" {
			w.Symlink(f.Path, f.Link)
		} else {
			w.File(f.Path, f.Mode, f.Data)
		}
	}
	if gz {
		return w.Gzip()
	}
	return w.Bytes(), nil
}
