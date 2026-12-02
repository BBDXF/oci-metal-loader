# Using omloader with Ventoy

The bundle's `omloader/omloader-mini.iso` (+ payload) boots from a Ventoy stick (UEFI x86_64) through the **F6 menu** (`ventoy/ventoy_grub.cfg`); the mini ISO itself also boots from Ventoy's main list in **normal mode and GRUB2 mode** (stage 1 then reads the payload file from the partition). Tested with Ventoy 1.1.17 in QEMU/OVMF
(`make e2e-ventoy`; the test builds a rootless Ventoy-layout disk, see `test/make-ventoy-disk.sh`).

## Setup
1. Install Ventoy as usual (Ventoy2Disk). The first (exFAT/NTFS/ext4/XFS/FAT32) partition holds the files; NTFS is fine (stage 1 mounts it with ntfs3 → ntfs, ntfs-3g as fallback).
2. Extract the release bundle `omloader-<version>.zip` into the root of the Ventoy data partition (the zip root = the partition root; built by `build/mk-bundle.sh` = `make bundle`, after `make iso payload`). Resulting tree (the loader keeps everything in the one folder `omloader/`; the full annotated tree is in [INSTALL.md section 3](INSTALL.md#3-install-on-a-ventoy-stick)):
   ```text
   ventoy/ventoy_grub.cfg  ventoy/ventoy.json.example
   omloader/omloader-mini.iso  omloader/inject/omloader-payload.cpio.gz
   omloader/boot.yaml  omloader/sources.yaml  omloader/{images,lives,firmware}/README.txt
   schema/  examples/  README-FIRST.txt
   ```
   Upgrade: overwrite only `omloader/omloader-mini.iso`, `omloader/inject/`, `ventoy/ventoy_grub.cfg`; keep `images/`, `store.img`, `boot.yaml`, `last-boot`, `ventoy/ventoy.json`.
3. Optional `ventoy/ventoy.json` (the bundle only ships `ventoy.json.example`; merge by hand, never overwrite yours):
   ```json
   {
     "control": [
       { "VTOY_DEFAULT_IMAGE": "F6>omloader mini (/omloader/omloader-mini.iso)" },
       { "VTOY_MENU_TIMEOUT": "5" },
       { "VTOY_SECONDARY_BOOT_MENU": "0" }
     ]
   }
   ```
   The text after `F6>` is the fixed title of the first F6 entry and must match `ventoy_grub.cfg`. (The example's `menu_alias` image path says `omloader-<version>.iso`; the real file is `omloader-mini.iso`.)
4. Loader data, all inside `omloader/` of the data partition: `omloader-mini.iso`, `inject/omloader-payload.cpio.gz`, `lives/*.iso` (optional Debian live), `boot.yaml`, `sources.yaml`, `images/<name>/image.yaml`, `firmware/`, `console.conf`, `last-boot`, `store.img`.
   The **data partition** is, in order: `omloader.data=LABEL=x|UUID=x|/dev/x` (kernel flag), the partition labelled `VTOYDATA`, otherwise **the partition holding the ISO** (whatever its label, e.g. `VHDX`; no relabelling needed).
   An `OMLOADER` ext4 partition (snapshots) is looked up by label. `ventoy/ventoy.json` is Ventoy's own file and the only loader-related thing outside `omloader/` (besides `ventoy/ventoy_grub.cfg` and the reference folders).

## How the loader finds the ISO
Ventoy cannot pass kernel parameters and (for an unknown distribution) does not inject a hook, so the kernel never sees the ISO as a CD-ROM.
Stage 1 (`build/stage1-init`) therefore searches, in order: (a) `omloader.live=`/label `OMLOADER_LIVE`, (b) any block device
holding `live/live.squashfs` (`/dev/sr*`, `/dev/mapper/*`, disks), (c) **iso-scan**: every partition (exfat, **ntfs**, vfat, ext2/3/4, xfs)
is mounted read-only and searched for `omloader/omloader.iso`, `omloader/omloader-*.iso` (the bundle's `omloader-mini.iso`), `/omloader.iso`, `/ISO/omloader.iso`, then for any `*.iso` within two directory levels whose volume label is
`OMLOADER_LIVE`. `omloader.isofile=/path.iso` [`omloader.isodev=LABEL=…|UUID=…|/dev/…`] pins it (the F6 mini entry passes `omloader.isofile=/omloader/omloader-mini.iso`; in GRUB2 mode the ISO's `grub.cfg` passes it itself
when Ventoy exports `vt_chosen_path`). The ISO is loop-mounted; the host file system stays mounted (`/run/medium-host`, details in `/run/omloader/medium.env`) so the
loop device stays valid. The serial/tty log says how: `OMLOADER_STAGE1: live medium /dev/nvme0n1p1 (iso-scan: dev=… fs=exfat file=/omloader/omloader-mini.iso)`.
If the host partition is the data partition (see 4.) or labelled `OMLOADER` it is switched to read-write in stage 1 so `omloader-mounts` can use it as images/snapshot store without a conflicting second mount.
(NTFS cannot be remounted: stage 1 releases the ISO, mounts ntfs-3g read-write again and re-attaches the ISO; a dirty or hibernated volume — Windows Fast Startup — stays **read-only**, images remain usable.) A partition holding the ISO while a different `VTOYDATA`/`omloader.data=` partition exists stays read-only. At shutdown `mounts.sh stop` unmounts the data partitions in the right order.

### iso-scan order (stage 1)
Partitions that look like Ventoy (label `Ventoy`/`VTOYDATA`, or a `ventoy/` directory) are tried first, then the rest. On each partition the steps are:
pinned `omloader.isofile=` > `ventoy/ventoy.json` `VTOY_DEFAULT_SEARCH_ROOT` (ISOs below that directory, up to 3 levels; same meaning as in Ventoy) >
`VTOY_DEFAULT_IMAGE` (an absolute path; Ventoy also requires it inside the search root) > `omloader/omloader.iso`, `omloader/omloader-*.iso`, `/omloader.iso`, `/ISO/omloader.iso` > any `*.iso` labelled `OMLOADER_LIVE`.
The first hit wins. The log shows `OMLOADER_STAGE1: iso: <dev> (<fs>, label <l>) <path> via <step>` and, if other partitions hold `omloader*.iso` too,
`iso: skipped other candidates: …`. Avoid several omloader mini ISOs on different partitions: only the first is used.

## Default image without kernel parameters
Fully unattended (Ventoy default entry + omloader countdown): see [INSTALL.md, Unattended boot](INSTALL.md#unattended-boot-boot-a-chosen-image-with-no-key-presses).
Create `omloader/boot.yaml` on the data partition (next to the ISO; also read from an OMLOADER partition):
```yaml
boot:
  default_image: myimage        # empty/absent = just the shell
  default_snapshot: current    # optional (default "current"; a snapshot label boots it ephemerally)
  timeout: 10                   # countdown seconds (min. 5), shown in the TUI; press any key to cancel
  extra_cmdline_flags: [poweroff_on_fail=1]   # omloader.<flag> equivalents: poweroff_on_fail=1, experimental=oci, ...
```
Without `omloader.image=` on the kernel command line `autoboot.sh` reads this file (`omloader config get boot.default_image` etc.), prints the countdown, then runs
`omloader boot` as if `omloader.image=` had been given. A kernel `omloader.image=` always wins. `omloader config get [-c FILE] KEY` prints any resolved config value (lists one per line).

## F6 menu: mini / live (dual-layer boot, Debian only)
Architecture: `omloader-mini.iso` is a pure **base** (kernel, drivers, firmware, base tools, stage 1; like a Debian live). Everything omloader-specific
(binary, `mounts.sh`, `autoboot.sh`, units, autologin, banner; `build/payload/rootfs`) is one **payload** overlay, `omloader-payload.cpio.gz`
(`make payload`; gzip newc cpio), applied identically on the mini base and on a Debian live. Only **Debian** live ISOs are supported as third-party live.
The bundle installs `ventoy/ventoy_grub.cfg` (source: `build/config-pkg/ventoy/ventoy_grub.cfg`) to `<data>/ventoy/ventoy_grub.cfg`. It only opens on **F6**; the Ventoy main menu is unchanged.
```text
<data>/ventoy/ventoy_grub.cfg
<data>/omloader/omloader-mini.iso                   # entry 0 (default, timeout 8 s: edit "set timeout")
<data>/omloader/lives/*.iso                         # Debian live ISOs, one entry per ISO found at menu time
<data>/omloader/inject/omloader-payload.cpio.gz     # make payload -> out/omloader-payload.cpio.gz
```
- **mini** (first F6 entry): GRUB loop-mounts the ISO, loads `/boot/vmlinuz` + `/boot/initrd.img` with `omloader.isofile=<path>` and the payload as an extra initrd.
  Stage 1 finds the ISO, and before `switch_root` copies `/omloader-payload/root` into the new root. Booting the ISO *without* GRUB's help (plain Ventoy normal mode)
  still works: stage 1 then reads `<data>/omloader/inject/omloader-payload.cpio.gz` from the partition holding the ISO (busybox gunzip+cpio).
- **live** (one F6 entry per ISO; Debian live-boot): `/live/vmlinuz` + `/live/initrd.img` with `boot=live components findiso=<path>`, payload as extra initrd.
  The payload carries `scripts/live-bottom/{zz-omloader,ORDER}`; the hook copies `root/.` into the live root and writes `/etc/omloader-injected` (`mode=live`, `base=debian|mini`).
  The Debian desktop is not started (`systemd.unit=multi-user.target`): tty1 shows the omloader TUI.
  Debian live has no `kexec`: `make payload` (after `make iso`, or `ISO=/path/omloader.iso make payload`) extracts kexec + its libs (not glibc) from the mini ISO into `out/payload-extra/` (`build/payload-extra.sh`, rootless; needs xorriso or bsdtar, unsquashfs, readelf) and adds them to the single `out/omloader-payload.cpio.gz` (`omloader payload --add`), used for both the mini ISO and Debian lives.
- The payload also carries add-on tools for bases lacking them (`kexec`, `qemu-img`, `kpartx`, `sgdisk`), copied per file and never overwriting base files.
  Ubuntu casper live ISOs are not supported (their initrd lacks exfat). Container guests use the base kernel; VM guests use their own kernel. The loader sets console loglevel 4 before switch-root.
- **Missing payload is an error, never a silent fallback.** GRUB: path + fix hint, wait for Enter, return. Stage 1 (no payload anywhere): message on the console and in `/etc/issue`/`/etc/motd`,
  then the bare base boots with a plain getty (root, empty password, **no autologin**, no omloader). The payload adds the autologin drop-ins.
- `build/config-pkg/ventoy/ventoy.json.example` opens the F6 menu automatically: `"VTOY_DEFAULT_IMAGE": "F6>omloader mini (/omloader/omloader-mini.iso)"` + `VTOY_MENU_TIMEOUT` + `"VTOY_SECONDARY_BOOT_MENU": "0"`.
  The text after `F6>` is the **fixed** title of the first menu entry in `ventoy_grub.cfg` and must stay in sync with it (change both together).
- Bare base without payload: root has an **empty password** (plain getty, no autologin) so the base is a usable debug shell when the payload is missing.
- The last entry (`VTOY_RET`, or Esc) returns to the Ventoy main menu.

## Findings (Ventoy 1.1.17, OVMF)
- **Normal mode: works.** Ventoy loads the ISO's EFI bootloader (our standalone GRUB), which loads kernel+initrd from the virtual CD. The kernel sees only the real disk; stage 1 iso-scan finds the ISO file.
- **GRUB2 mode: works.** Ventoy's GRUB loop-mounts the ISO and runs our `/boot/grub/grub.cfg`; same iso-scan.
- No `injection` archive or hook is needed. Parameters can only come from `boot.yaml` (or by editing the GRUB entry with `e`).
- Menu: after Enter on the image Ventoy shows "Boot in normal mode / grub2 mode / memdisk"; with `VTOY_SECONDARY_BOOT_MENU: 0` it boots directly in normal mode. Memdisk mode is not supported (UEFI).
- Ventoy's menu is graphical (VGA) only; the loader's own GRUB menu and the whole boot log are on the serial console and tty.
- **Secure Boot** is not supported: disable it in the firmware.
- Limits: the data partition that holds the ISO cannot be unmounted while the loader runs; an ISO on an NTFS partition **is** found: stage 1 tries the in-kernel `ntfs3`, then `ntfs` (7.x), and falls back to ntfs-3g (FUSE), so the initramfs carries `ntfs-3g` + `fuse.ko` (about +1 MB; the FUSE daemon is named `@ntfs-3g` so systemd keeps it alive across switch-root; `make e2e-ntfs`); ISO path with spaces is found by scan only (not passed via `omloader.isofile=`); `omloader-mounts` waits for USB data partitions only when an `omloader.*` flag is on the command line, so `boot.yaml` on a slow USB VTOYDATA may be missed (put it on the Ventoy partition, which stage 1 already mounted).

## Display
In Ventoy's GRUB2 mode `grub.cfg` does not touch the video mode (no `gfxmode`/`gfxterm`, no resolution submenu): Ventoy drives the display. The Linux console font is still sized to the framebuffer by `omloader-console.service` (see `docs/tui.md`, *Console font and resolution*).

**AMD iGPU (e.g. Ryzen 5600G):** `amdgpu` cannot re-init after kexec (upstream known issue). For VM guests boot with `nomodeset` (F6 menu: `e` on the entry, append `nomodeset` to the `linux` line; or boot `omloader-mini.iso` from the Ventoy main list and use the "safe display" entry of the ISO's own GRUB menu) (`nomodeset`), so the guest kernel initialises the GPU once and the display works; the loader TUI then has a fixed lower resolution. Containers use the normal entry. Guest `nomodeset` in `kernel_cmdline_extra` is not needed.

## Console resolution (tty1 / VNC)

GRUB switches to the best mode of the firmware (up to 1920x1080) and keeps it for the Linux console (`gfxpayload=keep`). In **VMs** (QEMU/libvirt virtio or
bochs video) the kernel's display driver is loaded about 3 s after boot, replaces the firmware framebuffer and picks its own preferred mode, usually
1280x800: the screen "drops" when the TUI appears. The default entry keeps the native drivers on purpose (container guests run on the loader kernel and keep
native GPU drivers, multi-monitor and acceleration). Options:

- In the F6 menu press `e` on the entry and append `nomodeset` to the `linux` line, or (booting `omloader-mini.iso` from the Ventoy main list) choose the ISO's own GRUB entry **"OCI Metal Loader - Safe display (nomodeset; use for VM guests on AMD iGPU)"** (it also works from Ventoy's GRUB2 mode menu), or add `nomodeset`
  to the kernel arguments (`/boot/grub/extra.cfg`: `set omloader_args="nomodeset"`; libvirt: `OML_ARGS=nomodeset test/manual-run.sh start`).
- Or fix the video mode of the VM (libvirt: `<video><model type='virtio' heads='1'><resolution x='1920' y='1080'/></model></video>`, which `test/manual-run.sh` does).
- On real hardware the native driver normally chooses the panel's native mode; no action needed.

Inside a booted guest the resolution is the guest's business: change it in the desktop (Settings -> Displays, `xrandr`). A VM guest's kernel line can carry
`video=...` through `boot.kernel_cmdline_extra` in boot.yaml (appended to the VM guest's command line; see INSTALL.md); containers run on the loader kernel and
have no kernel line of their own. Under Ventoy the framebuffer mode before the Linux console is whatever Ventoy's menu set.


## Host disks in guests

By default guests see the data partition (and the other partitions of its disk) under `/mnt/disks/<disk>/<label>`, read-write like on a plain Ventoy stick; nothing is mounted until accessed. Never delete or move `omloader/` (it holds `store.img`). Windows Fast Startup/hibernation makes ntfs3 refuse read-write. Switch off with `guest_defaults.host_disks.mode: off`; details in INSTALL.md 9.4.
