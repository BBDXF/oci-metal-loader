# OCI Metal Loader — development notes

Architecture, status, roadmap, limitations and test suites. For an overview see the [README](../README.md) ([简体中文](../README.zh-CN.md)); to install and configure, see [INSTALL.md](INSTALL.md) ([中文](INSTALL.zh-CN.md)).

A Ventoy-style UEFI x86_64 bare-metal (“metal”) loader for **LXD images**: put LXD images on a USB stick/disk, boot the loader ISO and run them
directly on the hardware, without installing anything.

- **LXD VM images** (disk images): `dm-snapshot` stack over the read-only base + `kexec` into the guest's own kernel.
- **LXD container images** (`rootfs.squashfs`): squashfs + overlayfs on the loader's kernel, then `switch-root` into the container's init.
- Snapshots (VM-style tree: base + labelled snapshots + one live "current"; create, revert, delete, prune, flatten, export), persistent data volumes, and online pull (M4) with mirrors/proxy, a content-addressed cache and an offline mode.

> **Terminology: "VM" means the image format, not virtualisation — for the LXD image path.** `type: lxd-vm` (the CLI flags `pull --vm` and `images list --type vm` keep LXD's own spelling) follows LXD's name for *virtual-machine images*:
> a whole-disk image (EFI partition + kernel + root filesystem) as published for LXD VMs. Here omloader does **not** run a virtual machine: it assembles the image with its snapshot layers
> and hands the real hardware over to the image's own kernel with `kexec`. `type: lxd-container` images contain only a root filesystem and boot on the loader's kernel.
> QEMU appears only in the tests (to emulate a PC) and `qemu-img` only converts disk formats.
> This is **not** true of kvm-vm: `type: kvm-vm` images (see [kvm-vm.md](kvm-vm.md)) are booted as **real virtual machines** under KVM/QEMU, including Windows guests.

**Docker/OCI images are EXPERIMENTAL** (enabled by default, labelled experimental everywhere): the code exists (import of oci-dir/oci-archive/docker-archive, `pull docker:`, boot as a container) but it is
not part of the project focus and not planned to be extended (there will be no registry client). Reason: Docker/OCI images are
application-centric (no init system, no users/login/network setup, one process), whereas LXD images are full systems that boot like a distribution.
Known limits: needs images with systemd or a shell, no port mapping, proxy handling uneven.
Gating: `experimental.oci_images` defaults to `true`. To switch off: `experimental.oci_images: false` in `omloader.yaml`, `OML_EXPERIMENTAL=off` (also `none`/`0`/`false`) in the environment, or
`omloader.experimental=off` on the loader kernel command line; then `type: oci` images are rejected by config validation and `omloader import oci-*|docker-archive`, `pull docker:` and `omloader boot` refuse.
`OML_EXPERIMENTAL=oci` / `omloader.experimental=oci` / `--experimental-oci` force it on (override a config `false`); the flag is otherwise a compatibility no-op.

> Disclaimer: this project is not an official Open Container Initiative (OCI) project and is not affiliated with or endorsed by the OCI
> (or by the LXD/Canonical projects). "OCI" in the name is historical; the supported focus is LXD images.

## Project status / roadmap

| Milestone | Scope | State |
|---|---|---|
| M0 | config layers, schemas, validation, snapshot tree metadata | ✅ done |
| M1 | VM boot: dm-snapshot + kexec, guest-side reassembly | ✅ done (QEMU/OVMF-tested) |
| M2 | snapshot management: list/create/revert/delete/gc/prune/verify/flatten/export, space guard, container data volumes | ✅ done |
| M3 | container boot: squashfs + overlayfs, firstboot adapter, `systemctl switch-root` handoff | ✅ done (the OCI part is now experimental, off by default) |
| Live loader | Debian trixie live system (systemd, networkd, resolved, tools, firmware), 294 MiB ISO | ✅ done |
| M4 | online pull for LXD: simplestreams client, mirrors/proxy, cache/offline mode, LXD VM import (qcow2 → raw) | ✅ done (QEMU-tested: `make e2e-pull`) |
| Usability | container console login (tty1 + ttyS0 autologin, users/passwords/sudo/ssh keys, busybox debug-shell fallback) and clean shutdown of the OMLOADER/VTOYDATA partitions | ✅ done for containers (VM: see limitations) |
| Ventoy | `omloader.iso` boots through Ventoy 1.1.17 (normal + GRUB2 mode, UEFI): stage-1 iso-scan, `boot.yaml` default image with countdown, see [docs/ventoy.md](ventoy.md) | ✅ done (QEMU-tested: `make e2e-ventoy`) |
| Store file | the OMLOADER store as an ext4 image file (Ventoy `.dat` convention) on exFAT/NTFS/…, containers and VMs, `omloader store create|info|check|grow`, see [docs/store-file.md](store-file.md) | ✅ done (QEMU-tested: `make e2e-store`) |
| M5 | device isolation, LUKS (real-hardware testing postponed; Secure Boot and an installer are out of scope) | ⬜ |
| TUI | keyboard-only terminal UI (`omloader tui`, boots by default; see [tui.md](tui.md)) | ✅ done (QEMU-tested: `make e2e-tui`) |
| Windows | not a goal for the LXD/OCI image path: use Ventoy's native Windows ISO/WIM/VHD(x) boot on the same drive; run Windows as a real VM via **kvm-vm** (`type: kvm-vm`, `profile: windows`, see [kvm-vm.md](kvm-vm.md)) | ✅ kvm-vm |

Rough overall estimate: M0–M4, the Debian live loader, container usability, Ventoy compatibility and the store-file mode are done; about **85 %** of the planned
scope. What is left is M5, polish and optimisations; real-hardware testing is postponed.

### Next steps (queued, not started)

1. **Optimisations** (deliberately postponed until the core is finished): COW size margin (dm-snapshot needs ~0.4 % more than the base size in the worst case; currently the COW is sized exactly to the base) and usage warnings; VM data volumes; hot snapshots from a running guest; more LXD images in a compatibility matrix (currently one container and one VM fixture only); LXD template rendering / cloud-init.
2. M5 (device isolation, LUKS). Real-hardware testing: later.

Out of scope by decision: Secure Boot, and an `omloader install` installer (omloader is deliberately bound to Ventoy: put the ISO on a Ventoy stick).

Known limits of the Ventoy/store-file work: the loader does not rely on the kernel `ntfs3` driver: NTFS is mounted with ntfs-3g/FUSE, also in stage 1 (initramfs carries `ntfs-3g` as `@ntfs-3g` + `fuse.ko`), so an ISO on an NTFS Ventoy partition is found (`make e2e-ntfs`); layout: everything under `omloader/` of the data partition (`omloader.data=` > label `VTOYDATA` > the partition holding the ISO);
VM + NTFS store is not verified end to end.

### Windows

Windows is out of scope for the **LXD/OCI image path** (which boots image files on the real hardware via kexec, not a VM). Ventoy already boots Windows ISO/WIM/VHD(x) natively, and `omloader.iso` lives on the same Ventoy drive, so both coexist.
There are no ready-to-boot Windows images for LXD or OCI: LXD ships no Windows images (licensing; you repack your own ISO with `distrobuilder repack-windows` and get a virtio-based VM disk
meant for virtualisation), and Windows container images share the Windows host kernel, so they cannot boot on Linux. Our VM path (dm-snapshot + kexec) cannot start a Windows kernel.
To run Windows as a real virtual machine, use the **kvm-vm** type (`type: kvm-vm`, `profile: windows`): omloader boots it under QEMU/KVM (see [kvm-vm.md](kvm-vm.md)).

## Repository layout

    cmd/omloader/        CLI entry point (main, boot/import/pull/snapshot/store/tui commands) and its tests
    internal/            config (types, layers, validation), snapmgr (tree.json, snapshots, store file), boot (VM/container boot, firstboot adapter),
                         fetch + imgsearch + cache (simplestreams, mirrors), imgimport, snapshot, tui, cpio, ...
    configs/             defaults.yaml + sources.yaml (embedded into the binary; sources.yaml is also installed at /etc/omloader in the ISO)
    schema/              JSON schemas: omloader.schema.json, image.schema.json, sources.schema.json
    examples/            example omloader.yaml and an image.yaml
    build/               ISO build: Containerfile (live + builder targets), build-iso.sh, mk-iso-inner.sh, stage1-init, grub.cfg,
                         base/rootfs (generic base tweaks), payload/rootfs (omloader units + scripts, built into out/omloader-payload.cpio.gz), version.sh, THIRD-PARTY.md, README.md
    test/                QEMU/KVM end-to-end suites (e2e-*.sh), fixtures, smoke-local.sh (local/CI boot check), validate-schemas.py
    docs/                this file, INSTALL(.zh-CN).md, ventoy.md, store-file.md, sources.md, tui.md
    .github/workflows/   ci.yml (fast checks), iso.yml (manual ISO build), release.yml (tag -> GitHub Release)
    build/config-pkg/    skeleton of the bundle zip (commented boot.yaml, omloader/images/ placeholder, ventoy.json.example, README-FIRST.txt); sources.yaml, schema/, examples/ are copied in at build time
    VERSION              fallback version when git has no tag (the real version comes from the git tag, see build/version.sh)
    bin/ out/ work/ cache/   build outputs and scratch space (git-ignored)

## Building, CI and releases

    make test            # gofmt check + go vet + go test ./...
    make bin             # static linux/amd64 binary -> bin/omloader (version embedded)
    make iso             # out/omloader-<version>.iso + out/SHA256SUMS (podman or docker; see build/README.md)
    make bundle          # out/omloader-<version>.zip: the ONE user-facing bundle = Ventoy data partition root (ISO + payload + config; build/mk-bundle.sh; needs out/omloader.iso and `make payload`)
    make e2e-live-local  # boot the ISO under QEMU+OVMF and wait for OMLOADER_SHELL_READY (test/smoke-local.sh)

CI (`.github/workflows/ci.yml`, on push and pull requests) is deliberately minimal (< 3 min): gofmt, `go vet`, `go test ./...` and a static `CGO_ENABLED=0` build, with the Go module cache.
The ISO is **not** built on pushes. Build it on demand with the manual workflow `.github/workflows/iso.yml` (Actions → *ISO (manual)* → *Run workflow*; optional QEMU smoke test; the ISO + `SHA256SUMS` are uploaded as artifacts),
or locally with `make iso`. Script syntax and schema checks are run locally: `bash -n test/*.sh build/*.sh`, `python3 test/validate-schemas.py` (needs `jsonschema`, `pyyaml`).
Release (`.github/workflows/release.yml`): pushing a tag `0.1.0` or `v0.1.0` builds the binary and the ISO and publishes a GitHub Release (pre-release while the major version is 0)
with `omloader-<version>.zip` (the bundle), `omloader-<version>-linux-amd64.tar.gz`, `omloader-<version>-packages.txt` and `SHA256SUMS` (which covers all of them). The workflow can be re-run from the *Actions* tab
(*Re-run jobs*, or *Run workflow* with a tag name for an existing tag). The ISO build and the smoke test have **not run on GitHub runners yet** — treat the first manual/tag run as the test.

### Updating the Debian base

Every build uses the latest packages of one Debian stable release (`DEBIAN_RELEASE`, default `trixie`, in `build/Containerfile`; override with the env var of the same name for `build/build-iso.sh`). The build records the result in `/etc/omloader-release` and `packages.txt` (also at the ISO root and as the Release asset `omloader-<ver>-packages.txt`). `make update-base` compares the last build's base (`out/omloader-release`) with the current point release and kernel and says whether a rebuild is advised. The kernel (7.3) and `firmware-*` come from `trixie-backports` by default (`KERNEL_SUITE=backports`); `KERNEL_SUITE=stable` (env for `build/build-iso.sh`, or `make iso-remote KERNEL_SUITE=stable`) builds the Debian 13 6.12 flavour instead. On 7.x the in-kernel NTFS driver is `ntfs` (no `ntfs3`; stage 1 and the loader try ntfs3, ntfs, then ntfs-3g) and exFAT/NTFS dirty flags are cleared only on umount/remount-ro, not on sync. Rebuild on a kernel security fix or a new Debian point release, and always before a tag (bump `VERSION`, `make iso`, run `make e2e-live`); the Release notes point to the base info.

## Contributing

Keep changes small and tested: `make test` must pass; run the relevant `e2e-*` suite (remote harness or a local KVM host) for boot/snapshot changes.
User-visible strings live in `internal/tui/strings.go`; configuration keys must be added to `internal/config/types.go`, `schema/*.json`, `configs/defaults.yaml`
and the key reference in [INSTALL.md](INSTALL.md)/[INSTALL.zh-CN.md](INSTALL.zh-CN.md) together (`test/validate-schemas.py` catches schema drift). Never commit passwords, host names of private test machines or ISO/disk images.

## Known limitations

- **VM guests: only the default accounts are provisioned, and there is no clean unmount of the OMLOADER partition.** `guest_defaults` / `runtime.users` / `root_password` / `autologin` are applied to VMs too (see "Default accounts"); `debug_shell` and `shutdown_sync` stay container-only: a VM boots its own
  disk image through kexec and the loader only writes the account files into the live COW layer. Its COW files live on the OMLOADER partition that the guest's *initramfs* mounted (`/omlmnt-*`); that mount is
  kept busy by the loop/dm-snapshot stack under the guest root, so it can be neither unmounted nor remounted read-only by the guest at poweroff (the loader does not install a shutdown hook in VM guests). After a VM poweroff the OMLOADER ext4 is therefore left needing journal replay (the next loader mount replays it; the guest's own `sync` at
  shutdown makes data loss unlikely, an abrupt power cut can still lose the last writes). Workaround: `poweroff` from the guest's normal shutdown path, then boot the loader once (it replays the journal).
- **Container console login is only implemented for systemd guests** (autologin drop-ins); sysvinit/busybox-init/OpenRC guests get the busybox debug shell (`debug_shell`) and best-effort shutdown hooks
  (sysvinit `K99omloader-sync`, busybox-init `::shutdown:`; OpenRC: none). The tty1 console is only useful with a display; with `console=tty0 console=ttyS0,115200` (the loader's grub.cfg) the guest's `/dev/console` is ttyS0.
  Removing a user from `runtime.users` does not delete the account (accounts are only created/updated); passwords in the image config are only hashed on the loader (prefer `password_hash`).
- **Real Docker/OCI images (experimental; tried 2026-11-24 with `test/e2e-ocireal.sh`, images fetched with podman):** `busybox` (2.3 MB) and `alpine:3.20` (3.7 MB) import and
  boot (busybox: `sh` via the entrypoint wrapper, DHCP lease 10.0.2.15; alpine: `/sbin/init` = busybox init, but `/sbin/openrc` is not in the image so every sysinit line fails and only the inittab login runs; the
  `oci` autologin/sudo account is not applied to non-systemd images, a warning says so). `nginx:alpine` (30 MB) runs its entrypoint (`/docker-entrypoint.sh nginx -g daemon off;`) as the only process: no shell on the console, ports are not mapped or
  reachable from outside. `jrei/systemd-debian:12` (63 MB): systemd boots to `graphical.target` but showed **no login at all** (it was not a hang): the image's `multi-user.target.wants` is empty, so `getty.target` was never started;
  the autologin adapter now also enables `getty.target`, `getty@tty1` then runs (VNC/screen login). **Still open:** `serial-getty@ttyS0` waits 90 s for `dev-ttyS0.device` because the image has no udev, so the serial console gets no login prompt.
  Docker Hub proxies (2026-11-24): `1ms` serves manifests but answers blob requests with 403, `daocloud` denies some namespaces (`jrei/*`), the official registry and `xuanyuan` worked; a registry client does not exist (use skopeo/podman).
- **VM path has no independent data volumes**: all guest data lives in the COW layer of the snapshot node (data volumes exist for containers only).
- **VM path (lxd-vm) is verified only on the Debian/initramfs-tools fixture.** The `rdinit` guest reassembly is generic in principle but untested elsewhere; no Windows guests in this path (see "Windows" above; Windows runs as a real VM via kvm-vm), no LVM or encrypted (LUKS) root.
- **Secure Boot is not supported**: UEFI Secure Boot must be disabled.
- **Only QEMU/OVMF has been tested, real-hardware testing is postponed** (NIC/disk/USB enumeration timing, firmware quirks and kexec on real drivers are unknown).
- **The live system's upper layer is tmpfs (RAM)**: `/tmp`, flatten staging and the like use memory, so flattening big images needs enough RAM.
- **Wi-Fi is not configured**: iwd and wireless-regdb are installed, nothing sets them up; wired DHCP only.
- **Online pull**: only Simplestreams sources (images.linuxcontainers.org layout); SHA256 verification only (no GPG: the index/catalog is not signed-checked, blobs are digest-checked against it; a malicious *mirror* could therefore lie in the index when the primary is unreachable — a warning is printed). No Wi-Fi, no registry/Docker pull. The VM kernel probe needs root (losetup/kpartx/mount) — inside the loader, or use `--no-probe`.
- **Data persistence rules**: data persists in the live state ("current") when the OMLOADER partition is writable. `--snapshot base|<label>` and `--ephemeral` boot a throwaway
  child (removed automatically before the next boot/snapshot operation, or by `snapshot gc`); volumes declared `snapshot: false` live outside the layers and survive revert.
- **No hot snapshots, snapshots only before boot.** Snapshots are created, reverted and deleted from the loader (CLI/TUI) before the image is booted; a running system cannot be snapshotted or reverted —
  shut it down, return to the loader, then manage snapshots. As a best-effort guard, a container boot leaves `<snap-root>/<image>/in-use.json` (kernel boot id); mutating snapshot commands refuse while it matches the running kernel's boot id.
- **dm-snapshot images cannot merge-delete**: deleting a snapshot that has a child would merge COW layers, which is not supported; use `snapshot flatten` or delete the whole branch (`--recursive`).

## Architecture of the loader ISO

    UEFI -> GRUB -> kernel + stage-1 initramfs (busybox + modules)          build/stage1-init
              -> live medium (label OMLOADER_LIVE): live/live.squashfs (Debian trixie userspace, zstd)
                                                    live/omloader.squashfs (base layer: generic tweaks; omloader itself is the separate payload)
              -> overlay (squashfs layers + tmpfs upper) -> switch_root -> systemd (PID 1)
    systemd: omloader-mounts.service   (OMLOADER ext4 -> /mnt/snap, VTOYDATA -> /mnt/images, <=15 s wait if omloader.* flags)
             omloader-autoboot.service (omloader.hook / selftest / image= : `omloader boot` -> kexec (VM) or systemctl switch-root (container))
             systemd-networkd (DHCP on en*/eth*) + systemd-resolved, serial-getty/getty autologin root + banner  (iwd installed, not configured yet)

The loader is a real minimal Debian 13 system (systemd, udev, kmod, e2fsprogs, exfatprogs, xfsprogs, lvm2/dmsetup/kpartx, cryptsetup, parted/gdisk,
kexec-tools, qemu-utils, iproute2, curl + ca-certificates, iwd + wireless-regdb, kernel + firmware), so networking/TLS/mirrors (M4), Wi-Fi, a TUI and
diagnostics have a proper userspace. Kernel command line flags (all optional): `omloader.image=NAME`, `omloader.snapshot=S`, `omloader.poweroff_on_fail=1`,
`omloader.selftest=1`, `omloader.hook=1` (test helper: runs `hook.sh` from an `OMLSTAGE` ext4 disk, then powers off), `omloader.live=/dev/X` (stage 1 medium override).
Without `omloader.image=` you get the autologin root shell with a banner. Details: [build/README.md](../build/README.md); the Debian package set and
licensing: [build/THIRD-PARTY.md](../build/THIRD-PARTY.md) (`make licenses`).

## Related projects

No existing project covers the whole idea (Ventoy-style boot of OCI / LXD / VM image files on bare metal, no install, with snapshots and data volumes).
Closest ones: [Ventoy](https://github.com/ventoy/Ventoy) and [vtoyboot](https://github.com/ventoy/vtoyboot) (boot disk image files from USB, no OCI/snapshots),
[Kairos](https://github.com/kairos-io/kairos), [bootc](https://github.com/bootc-dev/bootc) and [ABRoot](https://github.com/Vanilla-OS/ABRoot) (OCI images as OS with A/B rollback, but installed to disk),
[LinuxKit](https://github.com/linuxkit/linuxkit) and [u-root](https://github.com/u-root/u-root) (in-memory initramfs / kexec).

## License

GPL-3.0-or-later, the same license family as Ventoy. See [LICENSE](../LICENSE). Copyright (C) 2026 the oci-metal-loader authors.

## Config layers
`built-in defaults (configs/defaults.yaml, embedded)` < `omloader.yaml` < `image.yaml`,
deep-merged per field. `snapshot.max_chain_depth` seeds `snapshots.max_chain_depth` of the image.
Validation errors include `file:line`. Schemas: `schema/*.schema.json`.

## Usage
    go run ./cmd/omloader config validate -c examples/omloader.yaml -i examples/ubuntu-24.04/image.yaml
    go run ./cmd/omloader config show --resolved -c examples/omloader.yaml   # value  # layer (file:line)

    go run ./cmd/omloader snapshot list --root /tmp/r ubuntu --tree

Tree is stored at `<root>/<image>/tree.json` (format below). Exit codes: 0 ok, 1 error.

## Test
    gofmt -l . && go vet ./... && go test ./...

## Boot (M1: VM, dm-snapshot, UEFI x86_64)
    omloader boot --image NAME [--snapshot current|base|LABEL] [--ephemeral] [-c global.yaml]
        [--images-root DIR] [--snap-root DIR] [--dry-run] [--no-kexec] [--exec-cmd-log FILE]

Image dir `<images-root>/<name>/image.yaml`; tree at `<snap-root>/<name>/tree.json` (created on first boot).
Flow: verify base sha256 (skipped if `verify.base_checksum: skip` or no sha256) -> `losetup -r` base ->
per chain node (node ids `n1`, `n2`, ...): sparse COW file (truncate to base size if missing) + `losetup` + `dmsetup create oml-<image>-<node>`
(`0 <sectors> snapshot <origin> <cow> P 8`, origin = previous layer) -> `kpartx -a` -> pick root partition
(`kernel.root_partition` N, else first ext4/xfs via blkid) -> mount ro -> `kexec -l` (`{ROOT}` in cmdline is
replaced by the root partition device) -> `kexec -e` unless `--no-kexec`/`--dry-run`.
`--dry-run` prints the exact command list; `--exec-cmd-log` appends executed commands to a file.
Booting `current` continues the live node (its COW file is created at the first boot after create/revert). `--snapshot base --ro` uses the read-only loop device directly.

### Snapshot model, boot targets and writability
Every image has a tree rooted at `base` (the original read-only image, always present, never modified or deletable). Nodes are layers with a stable id (`n1`, `n2`, ...; never reused) that names
their files (`<id>.cow` / `<id>/{upper,work}`). A node with a **label** is a *snapshot* (frozen). The single writable **live state** is the node `current` (unlabelled, a leaf below some snapshot or base);
if none exists yet (fresh image, after `create` or `revert`) it is created lazily as the first empty child of its parent at the next boot (`live_parent` in tree.json says where). Only the live node is ever written.
- `boot` (default `--snapshot current`) **continues** the live node: no new layer per boot.
- `--snapshot <label>` boots a frozen snapshot without modifying it: an `ephemeral` child is added on top. `--snapshot base` does the same on the original image (`--ro` mounts it read-only with no COW).
  `--ephemeral` with `current` is a throwaway boot on top of the live state. Ephemeral nodes are deleted automatically at the start of the next boot/create/revert/delete/prune, or with `snapshot gc [--dry-run]`;
  `verify` only notes them. `--dry-run` never changes anything on disk.
- `snapshot create <image> <label> [--note] [--tag]...` freezes the live state under the label (labels are unique; `base` and `current` are reserved; refused when the live state has no changes since its parent). Costs one extra sparse layer per snapshot, not per boot.
- `snapshot revert <image> <label|base> [--keep NAME]` (alias `rollback`) discards the live state (its files are deleted) and continues from the target; `--keep NAME` first freezes it as a sibling branch.
- `snapshot delete <image> <label> [--recursive] [--force]`: a leaf snapshot is removed; a snapshot with exactly one child is **merged into that child** (overlay: entries of the snapshot's upper are moved into the child's upper unless the child
  overrides them; whiteouts and opaque directories are handled, ownership/xattrs are preserved because entries are renamed, not copied); in dm-snapshot mode this is refused with a hint to use `flatten`; several children need `--recursive`
  (removes the subtree, `--force` if the live state is inside or based on it). `base` cannot be deleted.
- **Limits**: hot snapshots are not supported (snapshots are managed from the loader before boot, see above); dm delete-with-merge is not supported; `snapshot.auto_snapshot_on_boot` was removed.

#### tree.json (version 2)
```json
{"version": 2, "image": "ubuntu", "base_sha256": "...", "current": "n3", "live_parent": "", "next_id": 4,
 "nodes": {"n1": {"parent": "", "label": "clean", "file": "n1.cow", "created": "...", "note": "...", "tags": ["keep"]},
           "n2": {"parent": "n1", "label": "upgraded", "file": "n2.cow", "created": "..."},
           "n3": {"parent": "n2", "file": "n3.cow", "created": "..."}}}
```
`current` = id of the live node ("" = none yet; then `live_parent` is the id it will be created under, "" = base). `ephemeral: true` marks throwaway nodes. Version 1 files are rejected with a message (delete the file and the layers, or recreate).
Guest-side reassembly (`plan.json`) uses node ids as file keys; dm devices are `oml-<image>-<id>`.

### Surviving kexec: guest-side reassembly (v1: Debian/Ubuntu, initramfs-tools)
The loader's loop/dm devices die at `kexec -e`, so `boot` appends an extra gzip'd newc cpio to the guest initrd
(concatenated archives are supported by the kernel) and rewrites the cmdline: `root=/dev/mapper/<part> rw|ro rdinit=/omloader/preinit omloader.plan=/omloader/plan.json`
(any `root=`/`ro`/`rw` from the image cmdline is replaced). `--no-inject` disables this.
The extra initrd contains `/omloader/omloader` (copy of the running static binary), `dmsetup kpartx losetup blkid insmod`
with their shared libs and ld.so (run via the bundled loader, so guest libc is irrelevant), kernel modules
(loop, dm-mod, dm-snapshot, ext4, xfs, exfat, vfat, nvme/virtio/sd/ahci/usb storage and deps) taken from the guest's
`/lib/modules/<kver>`, `/omloader/plan.json` and `/omloader/preinit`. `preinit` (kernel `rdinit=`) runs
`omloader guest-assemble --plan /omloader/plan.json` and then `exec /init`, i.e. it runs *before* the guest's own
initramfs scripts (deviation from an init-premount hook: initramfs-tools `ORDER` files are generated per image and
cannot be safely extended from a second cpio). `guest-assemble` loads the modules, finds the storages by UUID/label
(`blkid -U/-L`), mounts them (rw if they hold a COW file, else ro), recreates the loop + dm-snapshot stack with the same
names, runs `kpartx` and waits for the root partition node. Before `kexec -e` the loader tears down its own
mount/kpartx/dm/loop devices and syncs so COW headers are consistent.
dracut-based guests are not supported yet (the `rdinit` approach would likely work but is untested).
Kernel/initrd paths are resolved *inside* the image root (absolute symlinks like `/boot/vmlinuz -> /boot/vmlinuz-X` work; no escaping the root).
`kernel.inject_modules` is ignored (warning). Storage filesystems stay mounted in the initramfs after switch_root (not cleanly unmounted at poweroff; see Known limitations: nothing on the guest disk may be changed, so the VM path has no shutdown hook).

`cache.offline`: `auto` | `on` (never go online) | `off` (always check upstream).

## Compressed VM base: `format: raw-squashfs` (done)
`base.raw.sqfs` = zstd squashfs (256K blocks, level 12; `internal/boot/sqraw.go`) with exactly one file `base.raw`; `image.yaml` carries `raw_size` (virtual disk bytes, so planning needs no mount) and `sha256` is of the `.sqfs`.
Loader (`boot.Execute`, `FlattenDM`/`ExportDM`): `losetup -r` the sqfs, `mount -t squashfs -o ro` on `/run/omloader/base-<image>`, then `losetup -r` the inner `base.raw` as the dm-snapshot origin; teardown is dm -> inner loop -> umount -> sqfs loop.
Guest initramfs (`GuestAssemble`, `plan.json` `base_squash`): the host fs holding the `.sqfs` is mounted (a dm-linear FIEMAP window is not possible), the sqfs is loop-mounted on `/omlmnt-base`, the `squashfs` module is added to the injected modules. A guest kernel without squashfs cannot boot such an image (error from `mount`).
Creation: `import lxd-vm --compress` / `pull --compress` (raw -> `mksquashfs base.raw`), `snapshot flatten --compress` (the top device is streamed as a tar into `mksquashfs - -tar`, no raw temp file), `omloader images compress NAME` (in place; updates `image.yaml` and `tree.json` `base_sha256`, removes `base.raw`). Space: estimate 50 % of raw (or the source ratio) + 64 MiB before, size verified after (no gain = error, raw kept). Opt-in; raw remains the default. Measured on the 1 GiB Debian fixture in QEMU: 159 MiB (15.5 %), sequential read 650-720 MB/s vs 2.4 GB/s raw (page-cache hit on the host). Covered by `test/e2e-snap.sh` (flatten --compress, in-place convert, boot, snapshot + revert, verify --deep).

## Containers: `type: lxd-container` (and experimental `type: oci`) (M3: squashfs + overlayfs, loader kernel, no kexec)
`omloader boot --image NAME` dispatches on `image.yaml` `type`. `lxd-vm` = M1 above. Container images (`format: squashfs`,
`snapshots.mode: overlayfs`) run on **the loader's own kernel**; there is no kexec and no kernel/initrd in the image.

Flow: verify sha256 -> `mount -t squashfs -o loop,ro base.squashfs /run/omloader/base` -> per tree node
`<snap-root>/<image>/<node>/{upper,work}` (on the ext4 OMLOADER partition; `work` must be on the same fs as `upper`) ->
`mount -t overlay -o lowerdir=<parent uppers newest-first>:/run/omloader/base,upperdir=<node>/upper,workdir=<node>/work /newroot`
-> firstboot adapter -> bind loader modules -> write `/run/omloader-switch` and return 0 (line 1 = new root, then init and args, one per line).
The loader is a systemd system, so `omloader-autoboot.service` (`build/payload/rootfs/usr/local/lib/omloader/autoboot.sh`) does the root switch:
it writes a tiny wrapper `/.omloader/switch-init` into the new root (`#!/.omloader/busybox sh` + `exec <init> <args>`), mounts a fresh tmpfs on `<newroot>/run`
and calls `systemctl switch-root /newroot /.omloader/switch-init`. PID 1 kills the live system's processes, moves /proc /sys /dev into the new root,
pivots (the old live root is detached; the overlay holds private clones of its lower/upper mounts, so the OMLOADER partition stays in use) and execs the wrapper,
which execs the guest's init. Using a wrapper as "init" makes systemd start the guest init *fresh* (otherwise a systemd guest would `--deserialize` the live system's state).
Snapshot semantics are the same as M1 (see "Snapshot model"): `current` continues the live upper, labels/`base` boot an ephemeral child, `--ro` with base boots the squashfs read-only.
Limits: kernel allows 500 lower layers and the mount option string must fit one page: `omloader` refuses (> `snapshots.max_chain_depth`,
> 500 lowers or > 4000 option bytes) and suggests `omloader snapshot flatten`.
`data:` entries with `backend: dir` are bind-mounted from `<snap-root>/<image>/data/<name>` (other backends: TODO).

### Firstboot adapter (marker `/.omloader-adapted`, written into the node's upper; skipped when already present in the stack)
`/etc/hostname` (runtime.hostname, else image name), `/etc/hosts` (if missing), `/etc/fstab` (no entries), `/etc/resolv.conf`
(loader's if it has nameservers, else 1.1.1.1/8.8.8.8; an existing symlink is replaced, never followed outside the root),
`runtime.network: dhcp`: systemd guests get `/etc/systemd/network/80-omloader-dhcp.network` (Type=ether, DHCP=ipv4) and
systemd-networkd enabled; others get `/.omloader/net.sh` (loader busybox `udhcpc`) + a sysv `omloader-net` script (best effort).
`runtime.env` -> systemd `DefaultEnvironment`. Console login, accounts, debug shell and shutdown hooks: next section.
`/.omloader/busybox` (copy of the loader's static busybox, ~1MB) is installed for the wrapper below.
Init selection: `runtime.entrypoint` (+`cmd`) -> `/sbin/init` -> `runtime.cmd` -> `/bin/sh` (warning). If the chosen command's basename is
`init`/`systemd` it is exec'd directly; otherwise it is wrapped by `/.omloader/entrypoint` (static-busybox shell script: mounts
proc/sys/dev/devpts/run, applies `runtime.env`/`workdir` from `/.omloader/env`, starts DHCP, `exec "$@"`; the app becomes PID 1).
Guest `/proc /sys /dev` are moved from the loader; systemd/sysv mount the rest themselves.

### VM guests and the ESP (`boot.vm_fix_esp_fstab`)
**Problem.** LXD VM images have `LABEL=UEFI /boot/efi vfat ...` in `/etc/fstab`. The guest sees its partitions as kpartx *device-mapper* devices (`/dev/mapper/oml-<image>-n1p1`, ...) created in the
initramfs without libdm cookies. The guest's `55-dm.rules` sets `DM_UDEV_DISABLE_DISK_RULES_FLAG` on every dm "add" event without the primary-source flag, and the initramfs udev database is cleaned before
switch-root, so `/dev/disk/by-label/UEFI` never appears; systemd waits 90 s for the device and drops to emergency mode.
**Why the ESP is not mounted, and why that is fine.** The guest is started with `kexec` from the loader's UEFI session, so it never reads the ESP: the kernel and initrd come from the root partition and the loader's
UEFI variables/boot entries are irrelevant to it. A guest that cannot mount `/boot/efi` only loses bootloader/kernel-hook updates to the ESP (e.g. `update-grub`, `fwupd`), which are not used for booting here.
**Fix.** When the loader provisions a VM guest (root mounted read-write on the final snapshot device, before `kexec -e`) it adds `nofail,x-systemd.device-timeout=1s` to the options of every vfat `/boot/efi` fstab
entry (`LABEL=`, `UUID=`, `PARTLABEL=` or a path; existing options are kept and not duplicated; comments, other lines and whitespace stay; the original is kept once as `/etc/fstab.omloader-orig`). The ESP then simply stays unmounted
after a 1 s wait instead of blocking boot for 90 s. It runs once per live layer (marker `/var/lib/omloader/esp-fstab-fixed`) and independently of `guest_defaults` (it also applies when the accounts are disabled); only the COW layer is written.
Switch: `boot.vm_fix_esp_fstab: true` (default; `false` leaves the guest's fstab alone).
**Rejected alternatives.** *udev rule injection* into the guest (a rule that re-enables the disk rules for `oml-*` devices): needs a rule file in the guest root and in the initramfs and depends on the guest's udev rule layout. *`losetup -P`* on the final dm
device instead of kpartx (real partition devices with normal udev links): changes the root device name (`root=` is fixed in the kexec command line before the loop number is known) and the whole assemble/teardown path. *Kernel cmdline mask*
(`systemd.mask=boot-efi.mount`): used as a test workaround before, but a global cmdline hack that also hides the mount for guests where the by-label link would work, and is not per-fstab-entry.

### Guest hostname (`guest_defaults.hostname`, all image types)
LXD images bake in a long builder name (`distrobuilder-<uuid>`); LXD itself would override it with the instance name through its agent/cloud-init, which the loader does not have. Rule for every image type:
`image.yaml runtime.hostname` (a literal name; `keep` = leave the guest alone) wins; else `guest_defaults.hostname`: `image` (default, also `""`) = the **image name sanitised to an RFC 1123 label**
(lowercase, anything but `[a-z0-9-]` becomes `-`, runs collapse, no leading/trailing `-`, max 63, nothing usable -> `omloader`; `vm-ubuntu-noble` stays, `Ubuntu_Noble.24` -> `ubuntu-noble-24`), `keep`, or a literal label.
It writes `/etc/hostname` and updates `/etc/hosts` (the old name is removed from alias lists, every `127.0.1.1` entry becomes one `127.0.1.1<TAB>name` line, other lines stay).
Containers: by the firstboot adapter on every (re)application (the name is part of the config hash); busybox-init guests (Alpine) additionally get a `::sysinit:` line that runs `hostname -F /etc/hostname`.
lxd-vm: with the other provisioning steps, before `kexec -e`, in the COW layer; marker `/var/lib/omloader/hostname` holds the applied name (a changed name is applied on the next boot of the layer).
`omloader import` no longer writes `runtime.hostname` into new images (older images keep theirs, which wins by the rule above).

### Default accounts (`guest_defaults`, all image types)
One global config section gives **every** image (lxd-container, lxd-vm, experimental oci) a console account at boot. Built-in defaults (`configs/defaults.yaml`):
user `oci`, password `Oci123`, `sudo: true` (drop-in `/etc/sudoers.d/90-omloader-oci` = `oci ALL=(ALL:ALL) ALL`, password required; the `sudo` group is created/joined),
**root enabled with the same password `Oci123`**, console autologin (tty1 + ttyS0) as `oci`. **The password is public by design** - change it.
Where to override: `guest_defaults:` in the loader config file, i.e. `omloader/boot.yaml` on the data partition, else on OMLOADER, else on the Ventoy/ISO partition
(`<data partition>/omloader/boot.yaml`; the first valid file is the global config of `omloader boot`, the TUI and the pull commands), or `-c FILE` on the command line. To switch off globally:
`guest_defaults: {autologin: false, root_password: "", root_password_hash: "", users: []}`. Per image (`image.yaml`, the image always wins):
- `runtime.users` set (even `users: []`) replaces the default user list; unset takes the defaults;
- `runtime.root_password` / `root_password_hash` set replaces the default root password (`root_password_hash: '!'` locks root);
- `runtime.autologin` or `autologin_user` set: both come from the image (empty user = root); unset: both from the defaults (a default `autologin_user` that is not in the final user list falls back to root).
Containers/OCI: applied by the firstboot adapter (re-applied when the effective config changes). **lxd-vm**: after the dm-snapshot stack of the live layer is assembled and `kexec -l` has
loaded kernel+initrd, the loader remounts the guest root partition (`kernel.root_partition`, ext4/xfs) read-write **on the final snapshot device**, creates the user (passwd/shadow/group, home,
`/etc/skel`, sudoers drop-in, group), sets the root hash (this unlocks root), writes the `getty@tty1`/`serial-getty@ttyS0` autologin drop-ins (systemd guests with `agetty`), adds
`/etc/ssh/sshd_config.d/00-omloader.conf` (`PasswordAuthentication yes`) when `/usr/sbin/sshd` exists and `sshd_config` includes `sshd_config.d` (best effort), writes the marker
`/var/lib/omloader/provisioned` and unmounts. Writes go to the COW layer only (the base is never opened read-write); it happens once per live layer (the marker), so later changes in the guest
survive reboots, and a fresh layer (after a revert, an ephemeral boot) is provisioned again. If the root cannot be mounted read-write it only logs a warning and boots on. Not done for VMs: debug shell, shutdown sync,
sysvinit/busybox-init autologin, LVM/LUKS roots (not supported at all). Cloud-init in a guest may still manage users/ssh itself.

### Console login and clean shutdown (containers; part of the firstboot adapter)
Written offline into the node's upper (symlink-safe: every path is resolved inside the new root and never escapes it) and **re-applied whenever the hash of these keys changes**
(the hash is stored as `ui-config=` in `/.omloader-adapted`; unchanged config => no-op, so accounts are never duplicated; editing the config and booting again updates them).

    runtime:
      autologin: true            # getty@tty1 AND serial-getty@ttyS0 autologin (systemd guests); default false
      autologin_user: alice      # default root
      root_password_hash: '$6$...'   # or root_password: plain text (hashed with SHA-512 crypt by the loader, warned about, never logged)
      users:
        - name: alice
          password_hash: '$6$salt$...'   # `openssl passwd -6`; or password: <plain> (discouraged)
          groups: [sudo, users]          # missing groups are created; members are added in /etc/group (+gshadow)
          shell: /bin/bash               # default /bin/bash if present, else /bin/sh
          sudo: true                     # /etc/sudoers.d/90-omloader-alice (0440): NOPASSWD if no password is configured, else password required
          ssh_authorized_keys: ["ssh-ed25519 AAAA... alice@host"]   # ~/.ssh/authorized_keys 0600 (rewritten from the config)
      shell: auto                # auto | image | busybox: console shell when there is no getty/login or no init (see below); debug_shell is the old spelling
      shutdown_sync: true        # default true

Accounts: `/etc/passwd`, `/etc/shadow`, `/etc/group`, `/etc/gshadow` are edited in place (modes/owners kept; uid/gid allocated from 1000, a same-named private group is created,
`/etc/skel` is copied, home directory and keys are chowned by numeric id). Existing users keep uid/gid/home and only get the changed fields.
Autologin uses the guest's own `agetty` (`--autologin <user>`); a `getty.target.wants/getty@tty1.service` link is added so tty1 always has a getty; ttyS0 is spawned by systemd's getty generator
because the loader passes `console=tty0 console=ttyS0,115200` (the guest shares the loader kernel command line).
**Console shell (`runtime.shell`: auto | image | busybox)**: used when the guest has no usable getty+login (a guest `busybox` counts for both), or no init at all (entrypoint-only images such as `nginx:alpine`).
`auto` runs the image's own shell (`/bin/bash`, `/bin/sh`, `/bin/ash`) when it has one, otherwise the loader's static busybox; `image` never uses busybox; `busybox` forces it. The loader's busybox is
**bind-mounted** (read-only) over an empty `/.omloader/busybox` placeholder at every boot and its applets are symlinked in a tmpfs at `/.omloader/bin`, so no binary lands in a snapshot layer;
`/.omloader/bin` is only a PATH fallback for the console shell. For one boot the setting can be overridden with the `omloader.shell=` kernel flag, `omloader boot --shell` or the TUI menu entry *Boot with the busybox shell*.
The shell is `/.omloader/dbgshell` as a respawning job: a `omloader-debug-shell.service` for systemd, a `::respawn:` line for busybox init, a `respawn` line for sysvinit, and with the entrypoint wrapper (no init)
a background loop on `/dev/console` and `/dev/tty1` (the wrapper mounts /proc, /sys, /dev, /run, /tmp itself). It sees the whole guest (all processes, no namespaces) and prints `OMLOADER_DEBUG_SHELL ...`.
Images without udev (e.g. `jrei/systemd-debian`) get an own `omloader-serial-getty.service` for ttyS0 (the stock `serial-getty@ttyS0` waits for a device unit that never appears) and `getty.target` is pulled into `multi-user.target`.
**Clean shutdown**: before `switch-root`, `autoboot.sh` bind-mounts the OMLOADER and VTOYDATA partitions at `/.omloader/snap` and `/.omloader/images` inside the new root and records
`<name> <device> <fstype>` in `/.omloader/devs`. The adapter installs `/.omloader/sync.sh` (`sync`, `mount -o remount,ro`, `sync` per partition; if systemd-shutdown already detached the bind
mounts it mounts the device again, which shares the same superblock, and remounts that read-only) and runs it: systemd = `/usr/lib/systemd/system-shutdown/omloader-sync.sh`
(very end of poweroff/reboot) + `omloader-sync.service` (`ExecStop`, after all normal services are stopped); busybox init = `::shutdown:`; sysvinit = `/etc/init.d/omloader-sync` + `K99` links; OpenRC: none.
The remount marks the ext4 journal clean (`needs_recovery` cleared) and clears the exfat dirty flag. The loader's own poweroff paths in `autoboot.sh` (hook/selftest/failure) do `sync` + remount-ro too.
`shutdown_sync: false` disables the guest hooks (tests use it to reproduce the old behaviour).

### Kernel modules in the guest
The guest runs the loader kernel, so it needs the loader's modules to `modprobe`. The live system has the complete Debian kernel module tree
(plus firmware under `/lib/firmware`); `omloader` bind-mounts `/lib/modules/<uname -r>` **read-only** on `<newroot>/lib/modules/<uname -r>` (no copy).
The bind mountpoint dir is created in the upper layer. Other kernel versions in the guest are not supported.
After the root switch the OMLOADER ext4 stays in use by the overlay, so it can never be *unmounted* while the guest runs; instead it is made clean by remounting read-only (see "Console login and clean shutdown").

### Import (rootless, build-time helper; `oci-*`/`docker-archive` need the experimental opt-in)
    omloader import oci-dir|oci-archive|docker-archive|lxd PATH --name N --out IMAGES_ROOT [--force] [--autologin]
Writes `<out>/<name>/{base.squashfs,image.yaml}` (sha256 filled). OCI/docker layers (gzip or plain tar; zstd/xz layers are rejected) are merged
in Go (whiteouts `.wh.*`, opaque `.wh..wh..opq`, dir<->file replacement, hardlinks, symlinks, devices, uid/gid + xattr PAX records preserved)
and piped as a tar to `mksquashfs - OUT -tar` (no `-all-root`, so it runs unprivileged). Image config -> `runtime.{entrypoint,cmd,env,workdir}`
and `data:` (declared VOLUMEs -> `backend: dir`). `lxd`: PATH = directory (or `lxd.tar.xz`) next to `rootfs.squashfs`; the squashfs is copied and
`metadata.yaml` is read (architecture check; `.tar.xz` is read through `tar -xJOf`).

## Snapshot management (M2, both modes)
`snapshot` operations work on `<snap-root>/<image>/tree.json` **and** the real layers; the mode comes from `image.yaml` (`--images-root`):
dm-snapshot = `<node>.cow` sparse files (sized to the base), overlayfs = `<node>/{upper,work}`. If no `image.yaml` is found only the metadata is managed.
Common flags: `--root SNAPROOT --images-root IMGROOT -c omloader.yaml` (defaults from `storage.*.path`).

    omloader snapshot list <image> [--tree] [--sizes]     # base (original image) root, labels, '● current (you are here)', tags, note, ephemeral, sizes
    omloader snapshot create <image> <label> [--note T] [--tag X]...   # freeze the live state; the next boot continues in a fresh layer
    omloader snapshot revert <image> <label|base> [--keep LABEL]       # alias: rollback
    omloader snapshot delete <image> <label> [--recursive] [--force]   # leaf: remove; one child: merge into it (overlay only)
    omloader snapshot gc <image> [--ephemeral] [--dry-run]             # ephemeral boot leftovers
    omloader snapshot prune <image> [--dry-run]     # keep_last newest tip snapshots + tagged (keep_tagged) + the live node/head + all their ancestors survive; ephemerals are gc's business
    omloader snapshot tag|untag <image> <label> <tag>...    omloader snapshot note <image> <label> <text>
    omloader snapshot df <image>      omloader snapshot verify <image> [--deep]
    omloader snapshot export <image> <label> --squashfs OUT | --raw OUT | --qcow2 OUT
    omloader snapshot flatten <image> <label> [--name NEW]

**Snapshots are created, reverted and deleted from the loader (CLI/TUI) before the image is booted; a running system cannot be snapshotted or reverted — shut it down, return to the loader, then manage snapshots (hot snapshots are not supported).**

- **Frozen snapshots**: a labelled node is a lower layer of what sits on it and is never written; booting one uses an ephemeral child.
- **Chain depth**: `create` (the new live layer) and boot refuse beyond `max_chain_depth` and suggest `flatten`/prune.
- **Space guard**: `create` and `boot` (not `--dry-run`) refuse when the snapshot partition has less than `snapshot.retention.min_free_percent` free (statfs); nothing is created before the check. `snapshot df` shows the numbers.
  (The config key is the existing `snapshot.retention.min_free_percent`; there is no separate `snapshot.min_free_percent`.)
- **verify** (read-only, exit 1 on any problem): tree consistency (ids, parents, cycles, unique labels, live node), `tree.json base_sha256` vs `image.yaml sha256` (`--deep` also hashes the base),
  missing/orphan layers, leftover ephemeral nodes (a note, not a failure), and for dm the COW header (`SnAp` magic, version 1, valid=1, power-of-two chunk size; an all-zero header is a fresh COW).
  `boot` runs a lite check first (base sha consistency + existence of all frozen ancestor layers) and refuses with a hint.
- **flatten** (needs root: loop/dm/mount, run it in the loader shell or via the hook mechanism): overlay = read-only overlay of base+uppers -> `mksquashfs`;
  dm = loop+dm snapshot stack (`oml-x-<image>-<node>`) -> sparse copy of the top device (Go, skips zero blocks; the loader's busybox `dd` has no `conv=sparse`) -> `base.raw`.
  Both create a NEW image `<images-root>/<image>-flat-<label>` (or `--name`) with a copy of `image.yaml` (new name + sha256) and an empty snapshot tree; the original is untouched.
- **export**: overlay -> squashfs of the snapshot's own upper; dm -> raw disk image of base+chain, or qcow2 via `qemu-img convert` (shipped in the Debian loader; without it: clear error with a hint).

### Data volumes (containers)
`data:` entries of `type: oci|lxd-container` images are mounted into the new root *after* the overlay, outside the snapshot layers, so they survive revert, delete, prune and flatten
(`snapshot: false`; `snapshot: true` is not implemented and warns). Backends: `dir` (bind of `<data-root>/<image>/<name>/`) and `ext4-file` (sparse `<data-root>/<image>/<name>.img`,
`mkfs.ext4` on first use, size from `size`, default 1G, loop-mounted). `<data-root>` = `--data-root`, default `<dirname snap-root>/data` (same partition). A flattened image gets its own, new data volumes.
`import --data name:/mount:backend[:size[:snapshot]]` declares/overrides volumes. **VM images: data volumes are not implemented (TODO)** (the boot warns): the guest is kexec'd
and the loader's loop devices die with it; it would need a guest-assemble post-hook that attaches the file and edits the guest fstab.

## Online pull (M4)
Commands (all CLI, `-c omloader.yaml` optional):

    omloader images list [--source S] [--type container|vm] [--os ubuntu] [--release noble] [--variant default]
    omloader pull lxc:ubuntu/noble[/variant] [--vm|--container] [--name N] [--out IMAGES_ROOT] [--offline] [--force] [--no-probe]
    omloader import lxd-vm DISK.qcow2|DIR [--name N --out ROOT] [--no-probe]
    omloader source list|test [NAME]      omloader cache ls|gc [--max-size-gb N]      omloader net status

- `pull` reads `streams/v1/index.json` + `images.json`, picks the latest version for amd64 (variant `default` unless given), downloads `lxd.tar.xz` + `rootfs.squashfs`
  (container) or `disk.qcow2` (VM) into the cache, verifies SHA256, and produces `<images-root>/<name>/{image.yaml,base.*}` (default name `<os>-<release>[-variant][-vm]`).
  Default `--out` inside the loader is the mounted images partition (`IMAGES_ROOT` from `/run/omloader/env`).
- VM import: `qemu-img convert -O raw`, then (unless `--no-probe`) the raw disk is attached read-only (`losetup`, `kpartx`), the ext4/xfs partition holding `/boot/vmlinuz*` is mounted
  read-only, and `kernel.path`/`initrd`/`root_partition` are written (symlinks resolved only inside the image). With `--no-probe` fill those fields by hand.
- Cache: `cache.path` (default `/OMLOADER/cache`; inside the loader that means `cache/` on the OMLOADER partition, mounted at `/mnt/snap`), blobs by sha256 (`blobs/aa/<sha>`), atomic rename,
  `Range` resume of `tmp/<sha>.part`, `cache gc` evicts least recently used blobs above `cache.max_size_gb`.
  `cache.offline`: `auto` (use cached index/catalog younger than `mirror_policy.cache_ttl_hours`, fall back to stale on network failure), `on` (never touch the network; also `--offline`,
  and implied by `policy.allow_online: false`), `off` (always re-check upstream metadata).
- Mirrors: `sources.<n>.mirrors` + `mirror_policy.strategy` = `fallback` (primary then mirrors), `fastest` (HEAD timing probe, health-checked order) or `mirror-only`; `sources.<n>.rewrite`
  (`from`/`to` URL prefix rules). **Mirrors are never trusted for content**: every blob is checked against the SHA256 from the index, a mismatch is discarded and the next server tried.
  `mirror_policy.region_preset: cn` adds the **unverified** presets `mirrors.tuna.tsinghua.edu.cn/lxc-images` and `mirror.nju.edu.cn/lxc-images` to `lxc-images`.
- Network: `network.proxy` (http/https/socks5), `no_proxy`, per-source `proxy` (`direct` disables), `extra_ca` (PEM added to the system pool), `timeout_sec`, `retries`. `policy.allowed_sources` restricts usable sources.

```yaml
network: {proxy: "socks5://127.0.0.1:1080", no_proxy: "10.0.0.0/8,.lan", extra_ca: /OMLOADER/corp-ca.pem, retries: 3}
mirror_policy: {strategy: fastest, region_preset: cn}
sources:
  lxc-images:
    type: simplestreams
    url: https://images.linuxcontainers.org
    mirrors: [https://mirror.example.org/lxc-images]
    rewrite: [{from: "https://images.linuxcontainers.org", to: "https://cache.lan/lxc"}]
cache: {path: /OMLOADER/cache, max_size_gb: 20, offline: auto}
policy: {allow_online: true, allowed_sources: [lxc-images]}
```
`make e2e-pull` (`test/e2e-pull.sh`): fake simplestreams tree on the remote host (python http.server, guest sees it as 10.0.2.2), dead primary + working mirror, pull + boot of a container and a VM,
then server stopped and `--offline` / `cache.offline: on` pulls from the cache that boot again.

### Real public images (`make e2e-real`)
`test/e2e-real.sh` pulls real images from images.linuxcontainers.org (or `REAL_SOURCE_URL`, a mirror) with `omloader pull` inside the loader, boots each under QEMU/OVMF
until a login/multi-user marker appears on the serial console, powers off via the QEMU monitor, and does snapshot create/boot/revert on one container and one VM.
Default list: containers ubuntu/noble, debian/bookworm, alpine/3.21; VMs ubuntu/noble, debian/bookworm (`REAL_IMAGES`). Skipped (exit 0) without network.
`REAL_OCI=<registry path>` adds an experimental OCI image (fetched with skopeo on the host, since omloader has no registry pull). `REAL_KEEP=1` keeps `out/real-usb.raw`;
`test/manual-run.sh start|stop|console|status|reset` runs a persistent **libvirt** domain `omloader-manual` (qemu:///system, UEFI/OVMF with persistent NVRAM, serial pty + VNC, default NAT network, 4 GiB) on a copy of that store (`out/manual-usb.raw`). It is visible in Cockpit (`https://<host>:9090` → Virtual machines; the host's libvirt group lets the test user manage it) and via `virsh -c qemu:///system console omloader-manual` (Ctrl-] detaches). The automated suites keep using raw `qemu` through `test/run-kvm.sh` (serial log files and hard timeouts); only manual VMs are libvirt-managed.
Real-image findings: LXD VM images mount `LABEL=UEFI` at `/boot/efi`; this needed a loader fix, see "VM guests and the ESP" below (no workaround any more). Alpine containers
expect `eth0` (the loader kernel names NICs `en*`) and have no acpid, so ACPI power-off is forced.

## Test tiers

Remote KVM harness (set `OML_REMOTE=user@host`, `OML_REMOTE_PASS` or ssh keys; optional `OML_RDIR` = your own work dir on the host). `make help` lists every target with a one-line description; every e2e target prints `DURATION <script>: N s`.

| Tier | When | Command | Suites | Approx. time |
|---|---|---|---|---|
| 1 unit | every change | `make test` | gofmt, vet, `go test ./...` (TUI frames, config, snapshots, pull) | seconds |
| 2 quick | boot/ISO/base changes, before pushing | `make e2e-quick` | `e2e-live` (ISO boots to TUI/shell, network, CA/TLS, tools, `version --long`) | ~1 min |
| per module | the area you touched | `make e2e-tui` / `e2e-autoboot` / `e2e-ventoy` / `e2e-snap` / `e2e-store` / `e2e-pull` | one suite | tui ~1.5 min, autoboot ~4 min, ventoy ~10 min, others: not re-measured |
| 3 full (release gate) | before a tag | `make e2e-full` | live, snap, tui, ventoy, autoboot, store, pull, real (ubuntu container + ubuntu VM only) | sequential sum, roughly 1 h+ (snap/store/pull/real not re-measured) |

`e2e-full` runs `test/run-suites.sh` on the host: suites one after another, a failure does not stop the run, summary table with seconds per suite at the end.
**Dropped from the full gate (overlap), still available on their own:** `e2e` (VM fixture, 3 boots; covered by the VM parts of e2e-snap/e2e-store/e2e-pull), `e2e-oci` (OCI fixture boots; covered by e2e-snap and e2e-store A), `e2e-ui` (console login/users/sudo, busybox fallback, clean fs after poweroff; the clean-fs check is also in e2e-store), and the other `e2e-real` images (debian/alpine; only `ct:ubuntu/noble vm:ubuntu/noble` stay).
Parallel runs (distinct `OML_RDIR` per suite, e.g. `make -j`) are possible on a big host but not wired up: each directory needs its own ISO/fixture build, so the gain is small for the quick suites.
Measured on the 12-core / 46 GB test host (qemu with KVM, 2 vCPU guests): e2e-live 56 s, e2e-tui 73 s, e2e-autoboot 223 s, e2e-ventoy 595 s (dominated by Ventoy: ~28 s OVMF/menu wait per boot plus the exFAT population VM for `ventoy.raw`, 6 Ventoy boots).

## Tests (optional remote KVM harness)
`make e2e-snap` (`test/e2e-snap.sh`): snapshot management on the OCI fixture (continue-current (no new layer per boot)/create/list/stacking/delete with overlay merge/revert + --keep/ephemeral boots and gc/prune/verify/export/space guard/overlay flatten + boot of the flattened image/data volumes surviving revert)
and on the VM fixture (continue-current/create/list/verify/dm delete-merge refusal/revert/ephemeral base boot/qcow2 export/dm flatten + boot of the flattened VM). Snapshot commands that need root run in the loader through the `omloader.hook=1` stage disk.

## Usability test (remote harness)
    make e2e-ui      # test/e2e-ui.sh: users/autologin on tty1+ttyS0, password+sudo checks, 2nd boot idempotency, busybox-only image (debug shell), ext4/exfat clean-state check, shutdown_sync:false baseline
The clean-state check reads the ext4 superblock (`s_state`, `needs_recovery`) and the exfat `VolumeDirty` flag straight from the disk image after the guest powered off.

## M3 test (remote harness)
    export OML_REMOTE=user@host   # + OML_REMOTE_PASS or ssh keys; never stored in the repo
    make e2e-oci                # builds ISO, OCI fixture (podman, rootless), disk, then boots 4 times
See `test/make-fixture-oci.sh` and `test/e2e-oci.sh`; assertions: guest kernel == loader kernel, overlay root, counter 1 / 2 (current continued) / 1 (ephemeral base) / 3 (current again), adapter applied once, DHCP lease, modules visible.
