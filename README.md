# OCI Metal Loader (`omloader`)

[![CI](https://github.com/BBDXF/oci-metal-loader/actions/workflows/ci.yml/badge.svg)](https://github.com/BBDXF/oci-metal-loader/actions/workflows/ci.yml) [![Release](https://img.shields.io/github/v/release/BBDXF/oci-metal-loader?include_prereleases)](https://github.com/BBDXF/oci-metal-loader/releases) [![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-blue)](LICENSE)

**Boot LXD images on bare metal from a USB drive — with snapshots.**

English | [简体中文](README.zh-CN.md)

> 📖 **Full install & configuration guide: [docs/INSTALL.md](docs/INSTALL.md)** ([中文](docs/INSTALL.zh-CN.md)) — every config key, file layout, CLI, FAQ.

## Download

Get the single bundle `omloader-<version>.zip` (+ `SHA256SUMS`, `omloader-<version>-packages.txt`, the static `linux-amd64` tarball) from the [Releases page](https://github.com/BBDXF/oci-metal-loader/releases) and verify it with `sha256sum -c --ignore-missing SHA256SUMS`. The zip root = the root of the Ventoy data partition (UEFI, Secure Boot off): **install** = extract it there and merge `ventoy/ventoy.json.example` into `ventoy/ventoy.json`; **upgrade** = overwrite only `omloader/omloader-mini.iso`, `omloader/addons/kvm.sqfs`, `omloader/inject/` and `ventoy/ventoy_grub.cfg` (never `images/`, `store.img`, `boot.yaml`). Or build it: `make iso payload bundle` ([build/README.md](build/README.md)).

`omloader` is a UEFI loader (base ISO `omloader-mini.iso` + one payload, see [docs/ventoy.md](docs/ventoy.md)) that sits on a [Ventoy](https://github.com/ventoy/Ventoy) drive (or boots on its own). Put **LXD VM (whole-disk) and container images** on the drive,
pick one, and it runs directly on the real hardware: **no installation, no hypervisor**, with VM-style snapshots and data that survives reboots.

> **Alpha.** Everything is tested in QEMU/OVMF only — not on real hardware yet. See [Status](#status).

## Why it is different

- **Real bare metal, nothing is virtualised.** There is no QEMU/KVM/Hyper-V layer. "LXD VM image" only names the *image format* (a whole-disk image with its own kernel, as LXD publishes for VMs): the loader prepares it and hands the hardware over to that kernel with `kexec`, so it runs natively. Container images (rootfs only) boot as full systems on the loader's kernel. Native drivers, GPU and disks.
- **Snapshots are built in.** VM-style: create, revert, delete, tag, prune, flatten and export. Base images stay read-only and checksummed.
  VMs use `dm-snapshot`, containers use `overlayfs`.
- **Your data survives.** Snapshots and data volumes live in a persistent store; container data volumes are independent of the system layer, so rolling back the OS keeps your files.
- **Windows-friendly drive.** Images sit on exFAT or NTFS (everything in one `omloader/` folder). The store can be an *ext4 file* on an exFAT/NTFS partition (Ventoy's `.dat` convention) — no extra Linux partition needed.
- **Plays well with Ventoy.** It is just another entry in the Ventoy menu; Ventoy keeps booting your Windows/Linux ISOs and VHD(x) files natively.
- **Online or fully offline.** Pull from `images.linuxcontainers.org`-style (simplestreams) sources with mirrors, proxy and a content-addressed cache; SHA-256 verified. Offline mode never touches the network.
- **Simple to operate.** One static Go binary, plain YAML config, a keyboard-only terminal UI and a scriptable CLI.

## How it works

```
Ventoy → F6 menu (ventoy_grub.cfg): base ISO (mini, or Debian live 13) + omloader payload → loader (systemd, networkd, tools)
                          ├─ LXD VM image        → dm-snapshot stack over base.raw → kexec → the guest's own kernel
                          └─ LXD container image → squashfs + overlayfs upper       → switch-root → the container's init
snapshots / data / cache → ext4 store (a partition, or an ext4 file on exFAT/NTFS)
```

## Quick start

1. **Get the ISO** from [Releases](https://github.com/BBDXF/oci-metal-loader/releases) (see *Download*), or build it with `make iso`. Step-by-step: [docs/INSTALL.md](docs/INSTALL.md).
2. **Put it on a Ventoy drive** and boot it from the Ventoy menu ([docs/ventoy.md](docs/ventoy.md)).
3. **Get images** (inside the loader, or copy them to `omloader/images/` on the data partition):
   ```sh
   omloader images list --os ubuntu --type vm
   omloader pull lxc:ubuntu/noble --vm --name ubuntu-noble --out /mnt/images/omloader/images
   ```
4. **Boot one** (continues your live state, "current"):
   ```sh
   omloader boot --image ubuntu-noble
   omloader boot --image ubuntu-noble --snapshot base     # throwaway boot of the original image
   ```
5. **Manage snapshots:**
   ```sh
   omloader snapshot list ubuntu-noble --tree
   omloader snapshot create ubuntu-noble before-upgrade --note "clean install"
   omloader snapshot revert ubuntu-noble before-upgrade     # or: revert ubuntu-noble base [--keep experiment]
   omloader snapshot delete ubuntu-noble before-upgrade
   ```

**Snapshots work like VM snapshots.** `base` is the original, read-only image. `current` is your one writable live state: booting always *continues* it (no new layer per boot).
`snapshot create` freezes the live state under a label and continues on a fresh empty layer on top; `revert <label|base>` throws the live state away and continues from that point
(`--keep NAME` first saves it as a snapshot); `delete` removes a snapshot — a snapshot between two others is merged into its child (overlay images; dm-snapshot VM images refuse and suggest `flatten`).
`--snapshot <label>` or `--ephemeral` boots a throwaway layer on top (nothing is kept, the snapshot is never modified).
**Snapshots are created, reverted and deleted from the loader (CLI/TUI) before the image is booted; a running system cannot be snapshotted or reverted — shut it down, return to the loader, then manage snapshots (hot snapshots are not supported).**
Mind the names: the CLI flags `--vm` and `images list --type vm` keep LXD's image-type spelling; in `image.yaml` the type is `lxd-vm`.
6. **Auto-boot** a default image with a countdown (Ventoy cannot pass kernel parameters) via `omloader/boot.yaml` on the data partition:
   ```yaml
   boot:
     default_image: ubuntu-noble
     timeout: 10     # any key cancels the countdown; `default_image: last` = what the TUI booted last
   ```

In the TUI, **Enter boots at once** (image, or `current`); Enter on an older snapshot or `base` reverts to it and boots after one "your current state will be lost" dialog (`K` saves it as a snapshot first).

Fully unattended (Ventoy default entry + this countdown): [docs/INSTALL.md](docs/INSTALL.md#unattended-boot-boot-a-chosen-image-with-no-key-presses).

Prefer menus? Run `omloader tui` ([docs/tui.md](docs/tui.md)).

## Supported image types

| `type` | What it is | Kernel | Snapshots | Main limits |
|---|---|---|---|---|
| `lxd-vm` | LXD *VM* image: a whole-disk image (`disk.qcow2` is converted to `base.raw` on import). "VM" names the format — nothing is virtualised. | the image's own (`kexec`) | `dm-snapshot` COW files | UEFI + GPT, root filesystem ext4 or xfs with `/boot` holding the kernel and initrd; no LVM/LUKS root; guest must use an initramfs the loader can extend (verified only on Debian/initramfs-tools guests); no independent data volumes; default accounts only (`oci`/`Oci123`, sudo, root, autologin — public password, see below), no clean unmount |
| `lxd-container` | LXD *container* image: `rootfs.squashfs` (+ `metadata.yaml`) | the loader's (mini: 7.3, trixie-backports), modules bind-mounted into the guest | `overlayfs` upper layers | needs a Linux root with an init; hardware support is whatever the loader's kernel offers; default console accounts are provisioned at boot (autologin: systemd and busybox-init guests; others get a busybox debug shell); data volumes `dir` / `ext4-file` |
| `oci` | Docker/OCI image — **EXPERIMENTAL, on by default** (switch off: `experimental.oci_images: false`) | the loader's | `overlayfs` | needs images with systemd or a shell; no port mapping; proxy support uneven; application images usually have no init or login |
| `kvm-vm` | whole-disk guest image (raw/qcow2/vmdk/vdi/vhd(x) in, `base.raw` out), run as a real QEMU/KVM VM | the guest's own (QEMU emulates the hardware) | `dm-snapshot` COW files | needs the `kvm.sqfs` add-on + `/dev/kvm`; local console is cage + SDL software rendering, with an optional SPICE server alongside it for remote virt-viewer (no vfio/TPM/hot snapshots yet); stock Windows images want `disk.bus: sata` + `net.model: e1000e`; USB forwarding only while a VM runs |

Common to all types: the base image is read-only and checksummed, snapshots are never modified by booting (a snapshot boots as a throwaway layer), x86_64 only — UEFI for the kexec types (the kvm-vm `legacy` profile also runs BIOS/MBR). `lxd-vm`/`lxd-container`/`oci` guests are Linux; `kvm-vm` also runs Windows and BSD. Details: [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md), [docs/kvm-vm.md](docs/kvm-vm.md).

## How it compares

| | **omloader** | Ventoy | Kairos / bootc | LinuxKit |
|---|---|---|---|---|
| Boots from a USB drive without installing | ✅ | ✅ | ❌ (installs to disk) | ✅ (in RAM) |
| LXD VM / container images | ✅ | ❌ | ❌ | ❌ |
| Runs a disk image natively with its own kernel (no hypervisor) | ✅ (LXD VM images) | ✅ (ISO/vDisk) | ✅ | ✅ |
| Snapshots and revert | ✅ | ❌ | ✅ (A/B) | ❌ |
| Persistent data volumes | ✅ | ✅ (`.dat`) | ✅ | ❌ |
| Windows ISO / VHD(x) boot | ✅ as a kvm-vm guest | ✅ | ❌ | ❌ |
| Online pull with mirrors/proxy and offline mode | ✅ | ❌ | ✅ | ➖ |

omloader complements Ventoy rather than replacing it.

## Screenshots

| | |
|---|---|
| ![Images](docs/img/tui-images.png) | ![Snapshot tree](docs/img/tui-tree.png) |
| ![Revert confirmation](docs/img/tui-revert.png) | ![Pull search](docs/img/tui-pull.png) |

*Rendered from the real TUI code with sample data at 80x25 (regenerate: `make screenshots`) — not photos of real hardware.*

## Status

Alpha. What works: LXD VM and container boot, **kvm-vm** (real QEMU/KVM guests — Windows/BSD/legacy, add-on, USB forwarding, secure boot, host-folder sharing), snapshots, data volumes, online pull, store file, Ventoy booting, TUI — verified by the end-to-end suites in QEMU/OVMF.
What is missing or unverified: real hardware (testing postponed), LUKS/LVM guests, Windows guests (kvm-vm imports and runs them per the docs, but they are not in the e2e suites — Ventoy remains the proven fallback), public-server testing (pull is tested against a local simplestreams server), non-Debian VM guests.
**Default login (public password!):** every image — LXD container, LXD VM and experimental OCI — gets the account `oci` / `Oci123` (sudo with password), root enabled with the same password, and console autologin as `oci`. The password is public: change or disable it with `guest_defaults:` in `omloader/boot.yaml` on the data partition, or per image with `runtime.users` / `root_password_hash` / `autologin` in `image.yaml` (details: [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md#default-accounts-guest_defaults-all-image-types)). The loader only writes into the image's own COW layer.

**VM guests and the ESP:** the guest's `/boot/efi` (ESP) is deliberately not mounted — the loader marks that fstab entry `nofail` (`boot.vm_fix_esp_fstab`, default on); the guest is started by `kexec` and never needs the ESP, but tools that write to it (e.g. `update-grub`) have nothing to write to.

**First boot:** every image is confirmed once (timezone, hostname, locale, keymap, user; prefilled from the image or `guest:` defaults) before it boots; un-initialised images get no autoboot countdown (docs/INSTALL.md 9.5).

**Hostname:** every guest (container, VM, OCI) gets the image name as hostname (`vm-ubuntu-noble`, not `distrobuilder-<uuid>`); change or disable it with `guest_defaults.hostname` (`image` | `keep` | a name) or `runtime.hostname` in `image.yaml`.

**Limitations:** UEFI **Secure Boot is not supported** and must be disabled. omloader is deliberately bound to Ventoy: install the bundle on a Ventoy stick (there is no `omloader install`).
Docker/OCI images (`pull docker:`, `import oci-*`, `type: oci`) are **EXPERIMENTAL and on by default**: they need images with systemd or a shell, there is no port mapping, and proxy handling is uneven (they are application images, not systems). Switch it off with `experimental.oci_images: false` in `omloader.yaml`, `OML_EXPERIMENTAL=off`, or `omloader.experimental=off` on the kernel command line. Details and the full list of limitations: [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md).

## Best practices

Recommendations, not hard rules. Real-hardware statements are marked *(untested)*.

**Which image type: container, lxd-vm, or kvm-vm**

| Type | How it runs | Use it for | Not for |
|---|---|---|---|
| `lxd-container` / `oci` | container on the loader's kernel (overlayfs) | Linux services, CLI/CI boxes; fastest boot, smallest store footprint | full systems, non-Linux guests |
| `lxd-vm` | whole disk `kexec`'d onto bare metal — no hypervisor | a full Linux system; cloud images via `omloader pull ... --vm` (catalog, CN mirrors, sha256) | non-Linux kernels; the VM layer (USB forwarding, secure boot, shares); running alongside the loader (it takes the whole machine) |
| `kvm-vm` | QEMU/KVM guest (the `kvm.sqfs` add-on) | Windows/BSD/legacy-BIOS guests, disks you build yourself, USB forwarding, secure boot, host-folder sharing, per-VM snapshots | minimal footprint (QEMU + ~30 MiB add-on; one VM on the local console at a time, or remote via SPICE) |

Rule of thumb: a Linux cloud image goes **lxd-vm** (`omloader images list --type vm`); Windows,
BSD, legacy/BIOS or a self-built disk goes **kvm-vm** (tutorial: [docs/kvm-vm.md](docs/kvm-vm.md));
a Linux service that fits a container stays a **container**.

**Size the store**: about `VMs × 20G × 1.5 ÷ 0.9` (1 VM ≈ 40G, 2 ≈ 80G, 4 ≈ 150G); the auto-created `store.img` defaults to 40G. See [docs/INSTALL.md](docs/INSTALL.md) "Sizing the `OMLOADER` partition".

**Layout of the stick** (full reference: [docs/INSTALL.md](docs/INSTALL.md) section "On the Ventoy stick"):

```text
Partition 1: data partition (exFAT/NTFS, label VTOYDATA)  -> /mnt/images in the loader
├── ventoy/
│   ├── ventoy.json                  Ventoy config: VTOY_DEFAULT_IMAGE "F6>omloader mini (...)", VTOY_SECONDARY_BOOT_MENU "0"
│   └── ventoy_grub.cfg              F6 menu: mini (default) + Debian live ISOs
└── omloader/                        everything of the loader
    ├── omloader-mini.iso            pure base (Debian 13 kernel/drivers/tools + stage 1)
    ├── addons/kvm.sqfs              kvm-vm add-on (QEMU/OVMF/virtiofsd/cage; ships in the release zip)
    ├── inject/omloader-payload.cpio.gz   the omloader payload (binary, scripts, units, TUI, extra tools); required
    ├── lives/*.iso                  optional Debian live 13 ISOs (alternative base; no Ubuntu)
    ├── boot.yaml                    global config (default_image, guest_defaults, ...)
    ├── sources.yaml                 your image sources / mirrors
    ├── console.conf                 optional console font
    ├── firmware/                    optional extra firmware (same paths as /lib/firmware)
    ├── last-boot                    last booted image/snapshot (written by the TUI)
    ├── images/<name>/               one folder per image
    │   ├── image.yaml               image definition
    │   └── base.raw | base.squashfs base file: lxd-vm = raw disk, lxd-container = squashfs (read-only, never modified)
    └── store.img                    optional ext4 store FILE (label OMLOADER) when there is no OMLOADER partition

Partition 2 (optional, recommended): ext4, label OMLOADER   -> /mnt/snap in the loader
├── snapshots/<image>/               tree.json, <id>.cow (VM layers) or <id>/{upper,work} (container layers), in-use.json
├── data/<image>/<vol>               persistent data volumes (dir, or <vol>.img)
├── cache/                           download cache (blobs, catalog indexes, *.part)
└── omloader/                        optional config copies (boot.yaml, sources.yaml, console.conf)
```

**Base: omloader-mini.iso vs. a Debian live ISO**

Releases ship one bundle zip (`omloader-mini.iso` + payload + config); a Debian live ISO is downloaded by you. Mechanics: [docs/ventoy.md](docs/ventoy.md).

| | omloader-mini.iso (default) | Debian live 13 ISO (your download) |
|---|---|---|
| Size / boot | ~290 MB, fast, low RAM | larger, slower boot, more RAM |
| Testing | our own base, covered by the e2e suites | manual only (tested: `debian-live-13.8.0-amd64-xfce.iso`) |
| Start from | Ventoy main menu or F6 | F6 menu only |
| Payload | GRUB (F6) or read by stage 1 from the data partition | GRUB (F6) only |
| Tools | ships kexec, qemu-img, kpartx, sgdisk | payload adds them where missing |
| Kernel | 7.3 from trixie-backports | Debian 13, 6.12 (older than mini's) |
| Firmware | selected set only, 20260916 from trixie-backports: firmware-linux-free, amd/intel graphics, bnx2/bnx2x, misc-nonfree, realtek (no iwlwifi/atheros/brcm Wi-Fi) | Debian live's own firmware set |
| NTFS data partition | in-kernel driver (`ntfs3`, else `ntfs` on 7.x; ntfs-3g fallback) | ntfs-3g early in boot (store mapping untested) |

*Missing firmware in mini:* put the files into `<data>/omloader/firmware/` (same paths as `/lib/firmware`). At boot they are overlaid read-only on `/lib/firmware` and drivers that logged `Direct firmware load ... failed` are reloaded once. GPU drivers (amdgpu, i915, nouveau, xe, radeon) are never reloaded, so their firmware must be in the ISO, not in this folder.

*When to use a Debian live ISO:* hardware is not detected in mini (NIC, Wi-Fi, GPU, storage controller; `dmesg | grep -i firmware` shows failed loads) and `omloader/firmware/` did not help; you want to compare against stock Debian when troubleshooting *(real hardware untested)*.

*How:*
1. Download an official amd64 live ISO (see "Three base choices" below) and verify it against `SHA256SUMS`. Other flavours than xfce are expected to work but untested.
2. Copy it to `<data>/omloader/lives/` (any `*.iso` name, no spaces). Make sure `ventoy/ventoy_grub.cfg` is installed and `omloader/inject/omloader-payload.cpio.gz` exists (without it the menu prints the path and a fix and waits).
3. Boot, press **F6** in Ventoy (waiting boots mini, the default), pick `omloader live: <path>`. It boots to the console (desktop not started); the omloader TUI is on tty1/serial.
4. The base is selected by the Ventoy F6 menu entry you pick; there is no `boot.yaml` setting for it.

*Limits:* Debian only (Ubuntu casper is unsupported: its initrd lacks exfat); F6 only, not in the Ventoy main list.

**Three base choices**

| Base | Source | Kernel / firmware | Use when |
|---|---|---|---|
| omloader mini (default) | release zip | 7.3.x (trixie-backports) / 20260916 | best compatibility; start here |
| Debian live 13 (stable) | <https://cdimage.debian.org/debian-cd/current-live/amd64/iso-hybrid/> | 6.12 | you want the stable, older kernel, or the broader stock firmware set |
| Debian testing weekly live | <https://cdimage.debian.org/cdimage/weekly-live-builds/amd64/iso-hybrid/> | as of 2026-11-30: 7.3.6 / 20261019 (live-boot 1:20250815) | brand-new hardware that needs the newest kernel/firmware |

Testing weekly: official Debian Images team builds. Take `debian-live-testing-amd64-standard.iso` (text, ~2.6 GB); desktop flavours work the same but are larger. Caveats: rebuilt weekly and the file name has no date and is overwritten, so keep a copy that works; it can occasionally be broken; no security support; **not verified by omloader tests**. Ubuntu and other distributions remain unsupported.

The F6 menu lists every `omloader/lives/*.iso` (glob, any name, no spaces), so `debian-live-testing-amd64-standard.iso` shows up as `omloader live: /omloader/lives/debian-live-testing-amd64-standard.iso`. Several ISOs can sit side by side.

**Choosing the base**
- Use **mini** (default): it is the tested base and carries the newer kernel (7.3, trixie-backports; `KERNEL_SUITE=stable` builds 6.12) and firmware 20260916. Switch to a Debian live 13 ISO only when hardware needs firmware mini lacks (live has the broader firmware set, but an older 6.12 kernel). The base is picked in the F6 menu; there is no `boot.yaml` setting.
- One payload file `omloader/inject/omloader-payload.cpio.gz`, same version as the mini ISO (a missing payload is an explicit error). Verify downloads with `sha256sum`. Upgrade = overwrite only `omloader-mini.iso`, `addons/kvm.sqfs`, `inject/`, `ventoy_grub.cfg`.

**Storage layout**
- Best for robustness: an **`OMLOADER` ext4 partition** (journal, power loss, no preallocation); keep ISOs/base images on the exFAT/NTFS data partition. Create it by reserving space in Ventoy2Disk, then `mkfs.ext4 -L OMLOADER /dev/sdX3`; the loader finds it by label.
- `store.img` on exFAT/NTFS is fine for **both VMs and containers** (mapped via FIEMAP→FIBMAP + dm-linear) and needs no repartitioning, but it must stay **non-sparse** (preallocated; the default) and must not be moved or deleted.
- NTFS mount order: `ntfs3` → `ntfs` (7.x driver) → ntfs-3g. Turn Windows Fast Startup/hibernation off, or the volume is mounted read-only.

**Free space**
- exFAT has no sparse files: a base image or `store.img` costs its full virtual size. Count VM images at full disk size (or store them compressed: `omloader import lxd-vm ... --compress` / `omloader images compress NAME` -> `format: raw-squashfs`, a zstd squashfs holding `base.raw`, often 15-50 % of the size), containers at squashfs size, plus snapshot growth and 20-30 % headroom.
- Before importing a VM disk, zero or trim free space in the guest (`fstrim -av`, `zerofree`); and prefer snapshot branches of one base over importing the same OS several times. See docs/INSTALL.md section 5.
- `vm_root_size` (default 20G) grows the last primary GPT/MBR partition (ext4/xfs/btrfs) inside the COW layer; MBR logical partitions are skipped with a warning, failures only warn. Flatten/export use the grown size (`origin_bytes` in `tree.json`), so budget for it.
- Downloads, conversions and unpacking check free space first; boot warns when the store has < 1 GiB or < 5 % free. Never let a COW layer fill up: the guest breaks.
- Example, 64 GB stick *(illustrative, untested)*: data ~28 GB, OMLOADER ext4 ~32 GB, ~4 GB spare.

**Clean shutdown**
- Shut guests down (or return to the loader) normally. At the end of shutdown the loader detaches the store loop and remounts the host partition read-only, which clears the exFAT dirty flag (a direct bit write is only the last resort); ntfs-3g is terminated cleanly. A power cut leaves dirty flags that Windows may want to check.
- Do not touch `omloader/` files while a guest is running.

**Guests and host disks**
- VM images are `kexec`'d onto bare metal (no hypervisor). Host partitions appear under `/mnt/disks`, but the guest kernel needs its own exfat/ntfs3 driver (Ubuntu cloud images: `linux-modules-extra`); omloader only prints a hint before booting (intended; boot is not blocked). Containers use the base kernel and need nothing.

**Backups**
- Back up `omloader/` (images, `boot.yaml`, `store.img`) with the guest shut down. Use `snapshot create` before risky changes, `flatten`/`export` to get a standalone image, and keep a copy of anything that matters off the stick.

**Secure Boot**
- Keep it **off**. kexec under lockdown is unverified. Everything is tested in QEMU only; no real hardware yet.

**Kernel requirements: who needs which module**
- The base kernel (mini: 7.3 from trixie-backports; Debian live 13: 6.12) provides `exfat`, `ntfs3`/`ntfs` (or ntfs-3g), `dm` and `loop`. **Container guests run on the base kernel** and cannot add modules themselves, so they rely entirely on it; with the shipped bases they handle `store.img` and Windows (exFAT/NTFS) host partitions fine (`store.img`: verified by `make e2e-store`).
- **VM guests** use their own kernel: `store.img` is mapped via FIEMAP, falling back to FIBMAP (exFAT on 6.12 has no FIEMAP), + dm-linear, so it does not depend on the guest kernel. Reading Windows partitions (`host_disks`) inside a VM does depend on it: newer kernels ship exfat in the base modules; older/cloud kernels may not. omloader prints which module is missing before booting the VM. Upstream: exfat is in mainline since 5.7, ntfs3 since 5.15, but whether a distro packages them in the base modules varies.

| Scenario | Kernel used | Status |
|---|---|---|
| Container + `store.img` / Windows partitions | base (7.3) | works (store.img verified by e2e-store) |
| VM + `store.img` | not needed (FIEMAP/FIBMAP + dm-linear) | works, independent of the guest kernel |
| VM + Windows partitions, Ubuntu 26.10 (kernel 7.x) | guest | exfat present, verified |
| VM + Windows partitions, Ubuntu 24.04 cloud (6.8) | guest | exfat missing: `sudo apt install linux-modules-extra-$(uname -r)` (ntfs-3g for NTFS), verified |
| VM, other distros | guest | untested |

## Documentation

- [docs/INSTALL.md](docs/INSTALL.md) ([中文](docs/INSTALL.zh-CN.md)) — install, config reference, layout, CLI, FAQ
- [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) — architecture, status, roadmap, limitations, tests
- [docs/ventoy.md](docs/ventoy.md) · [docs/store-file.md](docs/store-file.md) · [docs/tui.md](docs/tui.md) · [build/README.md](build/README.md)
- Sources, mirrors (USTC/NJU/TUNA/CERNET/official), the `cloud-images` source (official cloud qcow2 VMs), Deepin/Mint status: [docs/sources.md](docs/sources.md) — `omloader source list|test`, `pull --source S --mirror M`.
- Desktop environments (Ubuntu GNOME / openSUSE KDE VMs, Mint, Deepin, ...) and where to get them: [docs/desktops.md](docs/desktops.md).

## License

[GPL-3.0](LICENSE), like Ventoy. Not an official Open Container Initiative project and not affiliated with or endorsed by the OCI, Canonical or the LXD project.
