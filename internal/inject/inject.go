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
// liveOrder is Debian live-boot's scripts/live-bottom/ORDER (the Debian initrd
// has no such directory; scripts/live runs run_scripts /scripts/live-bottom).
const liveOrder = "/scripts/live-bottom/zz-omloader \"$@\"\n[ -e /conf/param.conf ] && . /conf/param.conf\n"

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
		{Path: "scripts/live-bottom/zz-omloader", Mode: 0o755, Data: hook},
		{Path: "scripts/live-bottom/ORDER", Mode: 0o644, Data: []byte(liveOrder)},
	}
}

// rootfs paths (relative to build/live/rootfs) copied into the live root.
var rootfsFiles = []string{
	"usr/local/lib/omloader/mounts.sh",
	"usr/local/lib/omloader/autoboot.sh",
	"usr/local/lib/omloader/store-create.sh",
	"usr/local/lib/omloader/switch-root.sh",
	"usr/local/lib/omloader/tui-launch.sh",
	"usr/local/lib/omloader/firmware.sh",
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
func Build(rootfs string, bin []byte, gz bool, extra ...File) ([]byte, error) {
	p, err := Payload(rootfs, bin)
	if err != nil {
		return nil, err
	}
	p = append(p, extra...)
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

// ExtraFiles reads dir and returns its files as live-root payload members
// (e.g. usr/sbin/kexec), preserving modes and symlinks.
func ExtraFiles(dir string) ([]File, error) {
	var out []File
	root := PayloadDir + "/root/"
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if d.Type()&os.ModeSymlink != 0 {
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			out = append(out, File{Path: root + rel, Link: l})
			return nil
		}
		if d.IsDir() {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out = append(out, File{Path: root + rel, Mode: uint32(st.Mode().Perm()), Data: b})
		return nil
	})
	return out, err
}
