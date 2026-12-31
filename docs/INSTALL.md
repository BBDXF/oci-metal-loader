# Install, configure and operate OCI Metal Loader

English | [简体中文](INSTALL.zh-CN.md) · [README](../README.md) · [Developer notes](DEVELOPMENT.md)

> **Alpha.** Everything described here was verified in QEMU/OVMF (including Ventoy 1.1.17 booting the mini ISO and the F6 menu). **Nothing has been tested on real hardware yet**;
> statements about real machines below are marked *(untested on hardware)*.

Contents: [1 Requirements](#1-requirements) · [2 Download and verify](#2-download-and-verify) · [3 Install on a Ventoy stick](#3-install-on-a-ventoy-stick) ·
[4 First boot](#4-first-boot) · [5 Get images](#5-get-images) · [6 Default account](#6-default-account-and-security) · [7 TUI](#7-the-terminal-ui) · [8 Snapshots](#8-snapshots-workflow) ·
[9 Configuration reference](#9-configuration-reference) · [10 File and folder layout](#10-file-and-folder-layout) · [11 Kernel command line](#11-kernel-command-line-omloader) ·
[12 Environment variables](#12-environment-variables) · [13 CLI reference](#13-cli-reference) · [14 Troubleshooting / FAQ](#14-troubleshooting--faq) · [15 Limits](#15-limits) · [16 macOS guests](#16-macos-guests-stage-1-experimental)

## 1. Requirements

| | |
|---|---|
| Machine | x86_64 PC with **UEFI**. Legacy BIOS/CSM boot is not supported. |
| **Secure Boot** | **Must be turned off** in the firmware. The GRUB and the kernel in the ISOs are not signed for Secure Boot. |
| USB stick/disk | Any size that holds the bundle (mini ISO ~290 MB) plus your images. LXD VM images are 1–10 GiB each (raw), containers 100–500 MiB; snapshots and data need extra room (a 32 GiB stick is a comfortable start). |
| [Ventoy](https://github.com/ventoy/Ventoy) | Install it on the stick first (tested: 1.1.17). omloader is deliberately bound to Ventoy; there is no separate installer. |
| RAM | The loader runs from RAM (tmpfs overlay over the squashfs). The test VMs used 2 GiB; plan **4 GiB or more**, more when flattening big images. *(untested on hardware)* |
| Network (optional) | Wired DHCP only (`en*`/`eth*`). Wi-Fi tools are installed but nothing configures them. Needed only to pull images; you can copy images to the stick instead. |
| Guests | Linux only (LXD VM and container images). For Windows ISOs/VHD(x) use Ventoy itself on the same stick. |

## 2. Download and verify

Download from the [Releases page](https://github.com/BBDXF/oci-metal-loader/releases): `omloader-<version>.zip` (the single bundle; its root is the root of the Ventoy data partition: `omloader/omloader-mini.iso`, `omloader/inject/omloader-payload.cpio.gz`, commented `boot.yaml`, `sources.yaml`, `images/` `lives/` `firmware/` placeholders, `ventoy/ventoy_grub.cfg`, `ventoy.json.example`, examples, schemas, `README-FIRST.txt`), `omloader-<version>-linux-amd64.tar.gz` (static binary for scripting on other Linux hosts), `omloader-<version>-packages.txt` and `SHA256SUMS`. A development ISO can be built on demand with the manual *ISO (manual)* workflow (Actions → Run workflow → *Artifacts*).

    sha256sum -c --ignore-missing SHA256SUMS         # Linux/macOS (coreutils)
    Get-FileHash .\omloader-0.4.0.zip -Algorithm SHA256   # Windows PowerShell: compare with SHA256SUMS

Build it yourself instead: `make iso` (podman or docker; [build/README.md](../build/README.md)).

## 3. Install on a Ventoy stick

1. Install Ventoy on the stick (Ventoy2Disk). It creates a large data partition (exFAT by default) and a small `VTOYEFI` partition.
2. **Install:** extract `omloader-<version>.zip` into the **root** of the data partition (files, no version folder). The zip root *is* the partition root (built by `build/mk-bundle.sh`, `make bundle`). It never contains a `ventoy.json`: merge `ventoy/ventoy.json.example` into your own by hand (never overwrite an existing one, see [ventoy.md](ventoy.md)).
3. **Optional, a Debian live base:** copy an official Debian live ISO to `omloader/lives/` (any `*.iso` name, no spaces; Debian only): Debian 13 stable from <https://cdimage.debian.org/debian-cd/current-live/amd64/iso-hybrid/>, or the testing weekly `debian-live-testing-amd64-standard.iso` from <https://cdimage.debian.org/cdimage/weekly-live-builds/amd64/iso-hybrid/> (newest kernel/firmware; untested by omloader, name is overwritten weekly). Details and when it makes sense: [README, "Base: omloader-mini.iso vs. a Debian live ISO"](../README.md#best-practices).
4. Boot the PC from the stick (UEFI, Secure Boot off). In Ventoy's main menu press **F6**: the omloader menu lists `omloader mini (/omloader/omloader-mini.iso)` (the default; boots after 8 s) and one `omloader live: <path>` entry per ISO in `omloader/lives/`. With the `ventoy.json.example` settings (`VTOY_DEFAULT_IMAGE` = `F6>omloader mini (...)`) the F6 menu opens by itself after Ventoy's 5 s timeout. The F6 menu is a Ventoy GRUB menu; the Ventoy main list is untouched.
5. **Upgrade:** overwrite only `omloader/omloader-mini.iso`, `omloader/addons/kvm.sqfs` (version-pinned to the loader), `omloader/inject/` (the payload; always the same version as the mini ISO) and `ventoy/ventoy_grub.cfg` from the new zip. Keep `omloader/images/`, `omloader/store.img`, `omloader/boot.yaml`, `omloader/last-boot` and your `ventoy/ventoy.json`. `omloader/sources.yaml` is yours once edited (overwrite it only to take new built-in mirrors; `schema/` and `examples/` are reference copies, overwrite freely).

**Layout of the data partition after installing the bundle** (`[zip]` = comes from the bundle, `[you]` = created by you or by the loader):

```text
<data partition root>             exFAT / NTFS / ext4 / xfs / FAT32; label VTOYDATA preferred; mounted at /mnt/images in the loader
├── ventoy/
│   ├── ventoy_grub.cfg           [zip] F6 menu: mini (entry 0, default) + one entry per omloader/lives/*.iso
│   ├── ventoy.json.example       [zip] merge by hand (VTOY_DEFAULT_IMAGE "F6>omloader mini (/omloader/omloader-mini.iso)", timeout 5, VTOY_SECONDARY_BOOT_MENU 0)
│   └── ventoy.json               [you] Ventoy's own config (never in the zip)
├── omloader/                     EVERYTHING of the loader lives here
│   ├── omloader-mini.iso         [zip] pure base (Debian kernel, drivers, firmware, tools, stage 1; no omloader inside)
│   ├── inject/
│   │   └── omloader-payload.cpio.gz   [zip] the omloader payload (binary, units, scripts, TUI, extra tools); REQUIRED, same version as the mini ISO
│   ├── lives/                    [zip: README.txt] [you] optional Debian live ISOs (*.iso, no spaces in the name)
│   ├── images/                   [zip: README.txt] IMAGES ROOT
│   │   └── <name>/               [you] one folder per image: image.yaml + base.raw (lxd-vm) | base.squashfs (lxd-container); init.json after the first-boot dialog
│   ├── firmware/                 [zip: README.txt] [you] optional extra firmware, same paths as /lib/firmware
│   ├── boot.yaml                 [zip, everything commented out] global config (section 9)
│   ├── sources.yaml              [zip] image sources/mirrors (merged over the built-in catalog)
│   ├── console.conf              [you] optional: font=NAME for the Linux console
│   ├── last-boot                 [loader] last booted image/snapshot (3 lines), written by the TUI (`boot.remember_last`)
│   └── store.img                 [loader] ext4 store FILE (label OMLOADER), auto-created at first boot (background, 40G) when no store exists
├── schema/                       [zip] JSON schemas (omloader, image, sources)
├── examples/                     [zip] omloader.yaml, ubuntu-24.04/image.yaml
└── README-FIRST.txt              [zip]

Optional second partition: ext4/xfs/btrfs, label OMLOADER  ── mounted at /mnt/snap in the loader (snapshots, data, cache; see section 10)
```

Names and paths are fixed by the code: `ventoy_grub.cfg` hard-codes `/omloader/omloader-mini.iso`, `/omloader/inject/omloader-payload.cpio.gz` and `/omloader/lives/*.iso`; the F6 entry title and `VTOY_DEFAULT_IMAGE` must stay identical.

**Where do images, snapshots and config live?** Three options (the loader picks them automatically, see [section 10](#10-file-and-folder-layout)):

| Option | What you do | Notes |
|---|---|---|
| A. **Store file** (simplest) | Keep the single Ventoy partition. Put images in `omloader/images/`. Nothing else: at first boot the loader creates `omloader/store.img` in the background (`storage.snapshots.store_file.auto_create`, 40G). Or create it yourself in the loader: `omloader store create --path /mnt/images/omloader/store.img --size 40G` (or the TUI Storage tab). | No Linux partition needed. exFAT has no sparse files: the file is fully allocated. See [store-file.md](store-file.md). |
| B. **`OMLOADER` partition** (most robust) | Add an ext4 (xfs/btrfs also accepted) partition labelled `OMLOADER` (e.g. `mkfs.ext4 -L OMLOADER /dev/sdX3`, on the free space after reserving it in Ventoy2Disk *Option → Partition configuration → Preserve some space*). | One filesystem layer less; a real `OMLOADER` partition always wins over a store file. |
| C. **Nothing** | Auto-create disabled/impossible (`auto_create: false`, read-only host, too little space). | Snapshots/cache live in RAM and vanish at poweroff (`SNAPOK=0`). Fine for trying it out. |

**Sizing the `OMLOADER` partition / `store.img`.** Rule of thumb:

`size ≈ (VMs × vm_root_size + snapshot reserve) ÷ (1 − min_free_percent)`, with `vm_root_size` = 20G (default), reserve = 50% of the VM part (more if you keep many snapshots), `min_free_percent` = 10% (the loader refuses to create/boot below it). Containers add what their `upper` dirs grow to (usually hundreds of MB to a few GB each).

| VMs | VM disks (×20G) | + reserve 50% | ÷ 0.9 | Recommended |
|---|---|---|---|---|
| 1 | 20G | 30G | 34G | **40G** (minimum realistic: 30G) |
| 2 | 40G | 60G | 67G | **80G** |
| 4 | 80G | 120G | 134G | **150G** |

Why: each VM boots from a dm-snapshot whose COW file (`snapshots/<image>/<id>.cow`) can grow up to the grown virtual size (`vm_root_size`); every snapshot/branch keeps its own COW, and data volumes plus the download cache (`cache/`) live in the store too. COW files are sparse on ext4/xfs/btrfs, so 20G per VM is the worst case; light use needs far less. Base images (`base.raw`, `rootfs.squashfs`) live in `omloader/images/` on the *data* partition, not in the store (only with no data partition do they go to the store). `snapshot flatten` writes a new image (up to the grown size, e.g. 20G) into the images folder and `export --raw/--qcow2/--squashfs` writes to the path you give: budget that space on the target, not in the store. The auto-created `store.img` is **40G, enough for about one VM**. Make it bigger before first boot with `storage.snapshots.store_file.size: 80G` in `omloader/boot.yaml`, or create it by hand: `omloader store create --path /mnt/images/omloader/store.img --size 80G` (grow wizard in the TUI Storage tab; see [store-file.md](store-file.md)). On exFAT the file is fully allocated, so it needs that much free space on the stick.

**Which partition is the data partition?** 1. the one named by the kernel flag `omloader.data=LABEL=x|UUID=x|/dev/x`, 2. the partition labelled `VTOYDATA`, 3. otherwise **the partition that holds the ISO file**, whatever its label (e.g. `VHDX`). No relabelling is needed. (On an `OMLOADER` store without a data partition the images folder is `omloader/images/` there.)
**NTFS** works everywhere, including the partition holding the ISO: stage 1 mounts it with the in-kernel driver (`ntfs3`, else `ntfs` on 7.x) and falls back to ntfs-3g (FUSE). If Windows left the volume hibernated (Fast Startup) or dirty, it is mounted **read-only** (images stay usable, a store file on it does not).

## 4. First boot

In Ventoy's main menu press **F6** and pick `omloader mini` (or let the 8 s timeout do it). GRUB loop-mounts the ISO and loads kernel + initrd plus the payload (`omloader/inject/omloader-payload.cpio.gz`) as an extra initrd; stage 1 finds the ISO (the F6 entry passes `omloader.isofile=`), the Debian-based loader boots (usually under a minute, longer from slow USB) and the **TUI** opens on tty1 and on the serial console. Nothing is booted automatically unless you configure it.
A missing payload is an explicit error (the menu prints the path and a fix, or the base boots with a plain root login and no omloader): it is never silently skipped. A **Debian live** entry boots the same way (`boot=live findiso=...`, console only; the Debian desktop is not started) and the payload hook `zz-omloader` copies omloader into the live root. The base is chosen only by the F6 entry you pick: there is no `boot.mode` (or any other `boot.yaml` key) for it.

- **Auto-boot with a countdown** (the F6 entries have fixed kernel lines): create `omloader/boot.yaml` on the data partition:
  ```yaml
  boot:
    default_image: ubuntu-noble   # empty/absent = show the TUI; `last` = the image the TUI booted last
    default_snapshot: current     # current | base | a snapshot label (label/base = throwaway boot)
    timeout: 10                   # seconds; any key cancels the countdown and opens the TUI
  ```
  The TUI opens at once and shows a banner `Booting ubuntu-noble (current) in N s -- press any key to cancel` (the countdown starts once the first frame is drawn and is never shorter than 5 s; it does not wait for a viewer, so a VNC client that attaches later than that may miss it). Any key cancels and leaves you in the TUI; otherwise the pre-selected image+snapshot boots exactly as Enter would. With `boot.ui: shell` the shell prints the countdown on tty1/serial instead.
- `S` in the TUI (or leaving it with `q`) gives a root shell (autologin). `poweroff` / `reboot` work as usual; the loader unmounts its partitions cleanly.
- The status lines `OMLOADER_LOADER: snap=... images=...` (serial console / `journalctl -u omloader-mounts`) say which store and images partition were found.

### Unattended boot (boot a chosen image with no key presses)

Two independent countdowns chain together: **Ventoy** opens the F6 menu and boots `omloader mini`, then **omloader** picks the image.

1. **Ventoy side**: `ventoy/ventoy.json` on the data partition (Ventoy's own file; the bundle only ships `ventoy/ventoy.json.example`: merge it by hand and never overwrite an existing `ventoy.json`):
   ```json
   {
     "control": [
       { "VTOY_DEFAULT_IMAGE": "F6>omloader mini (/omloader/omloader-mini.iso)" },
       { "VTOY_MENU_TIMEOUT": "5" },
       { "VTOY_SECONDARY_BOOT_MENU": "0" }
     ]
   }
   ```
   The text after `F6>` must equal the title of the first entry in `ventoy/ventoy_grub.cfg` exactly (change both together). After 5 s without a key Ventoy opens the F6 menu, which boots the first entry (`omloader mini`) after its own 8 s.
2. **omloader side**: `omloader/boot.yaml` on the same partition:
   ```yaml
   boot:
     default_image: ubuntu-noble   # or `last` = the image the TUI booted last (needs remember_last, default true)
     default_snapshot: current     # current | base | a snapshot label (label/base = throwaway boot)
     timeout: 10                   # seconds
   ```
   After the loader is up it shows the countdown banner and then boots the image.

**Cancel:** in Ventoy's menu press any key (e.g. arrow keys) within the timeout to stop its countdown; in the F6 menu pick an entry by hand; during the omloader countdown press **any key** (keyboard or serial console) and the TUI opens instead.
**Kernel flags:** in the F6 menu press `e` on the entry and append e.g. `omloader.image=ubuntu-noble omloader.snapshot=current` to the `linux` line: it boots immediately with no countdown (it wins over `boot.yaml`). `boot.extra_cmdline_flags` lists more flags ([section 11](#11-kernel-command-line-omloader)).
**Troubleshooting:** *Ventoy shows its menu and waits* → `VTOY_DEFAULT_IMAGE` does not match the F6 entry title exactly (or `ventoy.json` is not in `ventoy/` of the first partition). *F6 shows nothing / no omloader menu* → `ventoy/ventoy_grub.cfg` is missing. *"omloader payload missing" in the F6 menu* → `omloader/inject/omloader-payload.cpio.gz` is missing. *No `omloader live` entry* → no `*.iso` in `omloader/lives/`. *The TUI opens instead of the image* → `boot.yaml` is not found/invalid (`omloader config validate -c boot.yaml`), `default_image` is empty, `last` has nothing recorded yet, or a key was pressed. Needs a store (section 3) for snapshots to persist. Booting `omloader-mini.iso` from Ventoy's main list also works (memdisk mode does not, see [ventoy.md](ventoy.md)): stage 1 then reads the payload file from the partition. *(Verified in QEMU only; real hardware untested.)*

### How the loader chooses ISO / data partition / config / store
| What | Order (first match wins) |
|---|---|
| Mini ISO (stage 1) | `omloader.live=`/label `OMLOADER_LIVE` > any block device holding `live/live.squashfs` (CD-ROM, `/dev/mapper/*`, disks) > iso-scan: Ventoy-looking partitions first; per partition `omloader.isofile=` (the F6 entry passes `/omloader/omloader-mini.iso`) > `VTOY_DEFAULT_SEARCH_ROOT` > `VTOY_DEFAULT_IMAGE` > `omloader/omloader.iso`, `omloader/omloader-*.iso`, `/omloader.iso`, `/ISO/omloader.iso` > any `*.iso` labelled `OMLOADER_LIVE` (see [ventoy.md](ventoy.md)) |
| Debian live | not stage 1: the F6 entry boots `omloader/lives/<name>.iso` with live-boot (`findiso=`); the partition holding it is the data partition |
| Payload | extra initrd from the F6 menu > (mini only) `<data>/omloader/inject/omloader-payload.cpio.gz` read by stage 1 from the partition holding the ISO > error, bare base |
| Data partition | `omloader.data=` > label `VTOYDATA` > the partition holding the ISO |
| `boot.yaml` | `omloader/boot.yaml` on the data partition > on the `OMLOADER` partition > on the ISO partition |
| Store | `OMLOADER`-labelled ext4/xfs/btrfs partition on **any** disk > store file under `omloader/` (see [store-file.md](store-file.md)) > RAM (not persistent) |

Warning: a `VTOYDATA` or `OMLOADER` label on an internal disk is picked up too, and several omloader mini ISOs on different partitions are ambiguous (the first in the order above is used; check the `OMLOADER_STAGE1: iso:` log line).

## 5. Get images

Images live in `omloader/images/<name>/` (`image.yaml` + `base.raw` for `lxd-vm` or `base.squashfs` for `lxd-container`). Three ways to get them there:

1. **Pull inside the loader** (needs network). In the TUI *Pull* tab (`2`) pick an image, or on the shell:
   ```sh
   omloader images list --os ubuntu --type vm            # browse the catalog (--type container|vm)
   omloader pull lxc:ubuntu/noble --vm --name ubuntu-noble --out /mnt/images/omloader/images
   omloader pull lxc:debian/bookworm --container --name debian-bookworm --out /mnt/images/omloader/images
   ```
   Sources and mirrors (official, USTC, NJU, TUNA, CERNET...): `omloader source list`, `omloader source test`, `--source S --mirror M|auto|official`, `mirror_policy.region_preset: cn`.
   Everything is described in [sources.md](sources.md). Downloads are sha256-checked and cached (`/mnt/snap/cache`, `omloader cache ls|gc`); `--offline` never touches the network.
2. **Import files you already have** (LXD export: a directory or `lxd.tar.xz` next to `rootfs.squashfs`; for VMs a `disk.qcow2`):
   ```sh
   omloader import lxd /path/to/lxd-container-dir --name mybox --out /mnt/images/omloader/images
   omloader import lxd-vm /path/to/disk.qcow2 --name myvm --out /mnt/images/omloader/images     # converts to base.raw; --no-probe skips the kernel probe
   omloader import lxd-vm /path/to/disk.qcow2 --name myvm --out /mnt/images/omloader/images --compress   # stores base.raw.sqfs (zstd squashfs), see below
   ```
   Imports can be run on any Linux PC with the `omloader` binary from the release tarball (`--out` = `omloader/images/` folder of the mounted stick), except the VM kernel probe which needs root; use `--no-probe` there and write `kernel:` in `image.yaml` yourself.
3. **Copy a ready image folder** (`image.yaml` + base file, see [section 9.3](#93-imageyaml-per-image-config)) into `omloader/images/` of the stick.

#### Saving space: compressed VM images (`format: raw-squashfs`)

A plain `base.raw` costs its full virtual size on exFAT/vfat (no sparse files). With `--compress` the disk is stored as `base.raw.sqfs`: a zstd squashfs (256K blocks) that holds exactly one file, `base.raw`; typically 15-50 % of the disk size, empty blocks cost nothing (a fresh 1 GiB Debian fixture: 159 MiB). The loader mounts it read-only and uses the inner `base.raw` as the dm-snapshot origin; snapshots, revert, flatten and export work unchanged. `image.yaml` gets `format: raw-squashfs`, `base: base.raw.sqfs`, `raw_size: <bytes of the disk>`, and `sha256` is the checksum of the `.sqfs` file. Raw stays the default; both formats can sit side by side.

```sh
omloader import lxd-vm disk.qcow2 --name myvm --out DIR --compress      # at import (also: omloader pull lxc:... --vm --compress)
omloader images compress myvm --images-root /mnt/images/omloader/images # convert an existing raw image in place (offline; base.raw is removed after success, --keep-raw keeps it)
omloader snapshot flatten myvm V1 --name myvm-v1 --compress             # flatten into a compressed image
```

Notes: needs `mksquashfs` (in the Debian loader; on another PC `apt install squashfs-tools`). The guest kernel needs the `squashfs` module (any Debian/Ubuntu kernel ships it; it is added to the guest initramfs automatically); the loader mounts the data partition's filesystem in the guest, so it must be mounted rather than the FIEMAP window used for plain raw bases. Random reads decompress a 256K block (sequential read of the fixture: ~650-720 MB/s vs ~2.4 GB/s raw in QEMU; a VM boots and runs normally, installs/IO-heavy loads feel slightly slower on slow CPUs). Converting a 10+ GiB image takes minutes and needs free space for the output (the tool estimates it first and checks the result; if compression gains nothing it keeps the raw file). Do not convert an image that is running or in use.

**Before importing a VM disk: zero or trim free space in the guest**, so the free blocks compress to nothing and the raw/qcow2 stays small. Linux guest: `sudo fstrim -av` (if the disk is thin/discard-capable), otherwise fill free space with zeros once: `sudo zerofree -v /dev/vdaX` (filesystem unmounted/read-only) or `dd if=/dev/zero of=/zero bs=1M; rm /zero; sync`. Then export/convert (`qemu-img convert -O qcow2 -c ...` or `--compress` here).

**Best practice: one base, many branches.** Do not import the same OS several times. Import it once and use snapshots/branches of that one base (`omloader snapshot create/revert`, `--snapshot LABEL`); each branch only stores its own changes in a COW layer. Use `snapshot flatten` only when you really need a standalone image (e.g. a long chain), ideally with `--compress`.

Desktop environments (which sources have ready desktop VMs, how to add one to a server image): [desktops.md](desktops.md).

**What is inside the ISO:** `omloader-mini.iso` is a pure Debian stable live base (kernel, drivers, firmware, base tools, stage 1); the `omloader` binary, scripts, units and TUI come from the payload `omloader/inject/omloader-payload.cpio.gz`. See which with `omloader version --long` (reads `/etc/omloader-release`; also shown in the TUI `?` help), or without booting: `omloader-release` and `packages.txt` at the ISO root (the Release also has `omloader-<ver>-packages.txt`).

Validate a hand-written config: `omloader config validate -c omloader.yaml -i omloader/images/NAME/image.yaml`; `omloader config show --resolved` shows every value and the layer/line it came from.

## 6. Default account and security

Every image — LXD container, LXD VM and experimental OCI — gets a **public default login** at boot: user **`oci`**, password **`Oci123`** (sudo with password), `root` with the same password, and console autologin as `oci` (tty1 and serial).
**Anyone who can reach the console or a network service of your guest knows this password. Change it** before exposing a guest to a network:

```yaml
# omloader/boot.yaml on VTOYDATA (applies to all images)
guest_defaults:
  autologin: false
  root_password_hash: "!"        # lock root; or a $6$... hash (preferred over plaintext root_password)
  users:
    - {name: alice, password_hash: "$6$...", sudo: true, ssh_authorized_keys: ["ssh-ed25519 AAAA... alice@pc"]}
```
Per image, `runtime.users` / `runtime.root_password_hash` / `runtime.autologin` in `image.yaml` win over `guest_defaults` (merge rules in [DEVELOPMENT.md](DEVELOPMENT.md#default-accounts-guest_defaults-all-image-types)).
The loader only writes into the image's own COW layer, never into the base image. Generate a hash with `openssl passwd -6`.

## 7. The terminal UI

`omloader tui` starts by default. Keys: `1`–`5` tabs (Images, Pull, Storage, Network, Settings), arrows/`j`/`k`, Enter, Esc, `?` or `F1` help for the current screen, `S` shell, `P` reboot/power off, `q`/Esc leave to the shell, `Ctrl+C` cancels the running operation (never quits the TUI).

**One-key boot** (no submenus, no confirmation unless data would be lost):

| Where | Key | Does |
|---|---|---|
| Images | `Enter` / `n` | the base image row is the template: opens the new-instance form (optional name, empty = next free number); on an instance row `Enter` boots that instance (continues its own `current`); the image booted last is preselected |
| Images | `o` / `→`, `Space`/`m` | open the snapshot tree (of the selected image or instance), action menu; on an instance row `d` deletes it (confirmation) |
| Snapshot tree | `Enter` on `current` | boot it now (also on the snapshot the live state sits on) |
| Snapshot tree | `Enter` on a frozen snapshot or `base` | revert the live state to it and boot. **If the live state has changes, one dialog says they will be LOST** (`Enter`/`y` = revert + boot, **`K` = save them as a snapshot first** — label prompt, default `snap-YYYYMMDD-HHMM`, `Enter` accepts — `Esc`/`n` = cancel). No live changes (never booted / created lazily) = no dialog |
| Snapshot tree | `s`, `r`, `d`, `Space`/`m` | create snapshot, revert without booting (same dialog), delete (asks), action menu (also `Alt+Enter`/`Ctrl+Enter` where the terminal sends them) |

Delete, prune/GC, store and instance operations keep their confirmations; booting and reverting have the single dialog above.
Instances — one base image, many instances: [section 8](#8-snapshots-workflow).
Full key and screen reference, colour/ASCII fallbacks and console-font rules: [tui.md](tui.md). The UI is English only. `boot.ui: shell` or the kernel flag `omloader.ui=shell` boots to a shell instead.

## 8. Snapshots workflow

Model (like a VM): **`base`** is the original read-only image; **`current`** is your single live state; labelled **snapshots** are frozen points. Booting `current` *continues* it (no new layer per boot).

```sh
omloader snapshot list ubuntu-noble --tree
omloader snapshot create ubuntu-noble before-upgrade --note "clean install"   # freeze current under a label, continue on a fresh layer
omloader snapshot revert ubuntu-noble before-upgrade [--keep experiment]      # throw current away (or --keep it as a snapshot) and continue from the label (or "base")
omloader snapshot delete ubuntu-noble before-upgrade                          # overlay (container) images merge it into its child; dm-snapshot (VM) images refuse: use flatten
omloader boot --image ubuntu-noble                                            # continue current
omloader boot --image ubuntu-noble --snapshot before-upgrade                  # ephemeral: a throwaway layer on top, nothing is kept
omloader boot --image ubuntu-noble --ephemeral                                # throwaway boot on top of current
```
**Snapshots are managed only from the loader (CLI/TUI) before the image is booted.** A running system cannot be snapshotted or reverted: shut it down, return to the loader, then manage snapshots (no hot snapshots).
Also available: `snapshot tag|untag|note|gc|prune|df|verify|export|flatten` (see [section 13](#13-cli-reference)). Data volumes declared `snapshot: false` live outside the layers and survive `revert`.
VM guests are `kexec`'d and cannot unmount the store at poweroff, so the store ext4 may need a journal replay at the next loader boot (automatic).

### Instances (one base image, many instances)

One base image spawns several **instances**, each a separate system: its own snapshot tree (`<snap-root>/<image>-<suffix>/`), its own data volumes and its own hostname. A key is `<image>-<suffix>`: the suffix is **empty** (the default instance — the image itself), a **number** >= 1 (the lowest free one is allocated automatically) or a **custom name** (`[A-Za-z0-9]{1,24}`, no `-`/`_`/`.`). Image names may contain `-` (e.g. `ubuntu-24-04`), so a key is resolved by exact image match first, else split at its last `-`.

```sh
omloader instance create ubuntu-noble                # the next free number
omloader instance create ubuntu-noble dev            # a custom name
omloader instance list [--image ubuntu-noble]        # alias: ls
omloader instance rm ubuntu-noble dev [--with-data]  # its snapshot tree (--with-data: its data volumes too)
omloader boot --image ubuntu-noble --instance 1      # boot instance 1
omloader boot --image ubuntu-noble --instance dev    # boot the named instance
omloader snapshot list ubuntu-noble --instance dev   # that instance's tree
```

- The default instance **is** the image itself: `instance rm` only deletes suffixed instances; delete the default one with `images rm` (it lists the dependent instances and orphan snap dirs; `--with-data` takes the data volumes too).
- **TUI**: the Images list shows each image's instances indented below it (`#0` = the default instance, `#1`, ... or named). The base image row is the template: `Enter`/`n` opens the new-instance form (optional name, empty = next free number, prefilled from the base/default `init.json`). On an instance row: `Enter` boots it, `o` opens its own snapshot tree, `d` deletes it ([tui.md](tui.md)).
- **Not parallel**: metal `kexec`s — booting replaces the running OS, so only one instance runs at a time (boots are serialised by `/run/omloader/boot.lock`, and a running instance is detected best-effort via its `in-use.json` marker). Instances are separate systems, not concurrent ones. (The WSL loader, sharing the kernel, runs them in parallel.)
- Each instance has its own `init.json` in its snap dir; the first-boot wizard prefills it from the base/default one (hostname default: the sanitized key). `snapshot flatten` of an instance's snapshot defaults to `<key>-flat-<label>`.

## 9. Configuration reference

Three file families, all YAML, all optional (everything has a built-in default):

| File | Where | Schema |
|---|---|---|
| Global config `omloader.yaml` / **`boot.yaml`** (same format and keys; `boot.yaml` is the name used on the stick) | `<data partition>/omloader/boot.yaml`, `<OMLOADER>/omloader/boot.yaml`, `<ISO host partition>/omloader/boot.yaml` (first found wins); CLI: `-c FILE` | [`schema/omloader.schema.json`](../schema/omloader.schema.json) |
| Built-in defaults `configs/defaults.yaml` | embedded in the binary; shown in [9.1](#91-global-config-omloaderyaml--bootyaml) | same schema |
| `sources.yaml` (catalog of image sources and mirrors) | embedded copy `configs/sources.yaml`, `/etc/omloader/sources.yaml` in the ISO, then your copy at `<data partition>/omloader/sources.yaml`... | [`schema/sources.schema.json`](../schema/sources.schema.json), [sources.md](sources.md) |
| Per-image `image.yaml` | `<images>/<name>/image.yaml` | [`schema/image.schema.json`](../schema/image.schema.json) |

Layers: built-in defaults < `omloader.yaml`/`boot.yaml` < `image.yaml`, deep-merged per key. Unknown keys are errors (file and line are reported). Sizes accept `512M`, `20G`, `1.5G`, bytes.
Keys marked **reserved** are accepted and validated but nothing in the current code reads them yet.

### 9.1 Global config (`omloader.yaml` / `boot.yaml`)

**`storage`**

| Key | Type | Default | Meaning |
|---|---|---|---|
| `storage.images.label` | list of string | `[VTOYDATA, OMLOADER]` | **Reserved.** The loader scripts look for fs label `VTOYDATA` (images) and `OMLOADER` (store) themselves. |
| `storage.images.path` | string | `/omloader/images` | Default for `--images-root` of the CLI. In the loader it passes `/mnt/images/omloader/images` explicitly. |
| `storage.snapshots.label` | string | `OMLOADER` | **Reserved** (the label `OMLOADER` is fixed in `mounts.sh`). |
| `storage.snapshots.path` | string | `/snapshots` | Default for `--snap-root`/`--root` of the CLI. In the loader: `/mnt/snap/snapshots`. |
| `storage.snapshots.fs_required` | list | `[ext4, btrfs, xfs]` | **Reserved** (the loader accepts exactly these filesystems on the `OMLOADER` partition). |
| `storage.snapshots.fallback` | `tmpfs` \| `none` | `tmpfs` | **Reserved** (without a store the loader always uses RAM). |
| `storage.snapshots.store_file.enabled` | bool | `true` | Look for an ext4 store file on the host partition ([store-file.md](store-file.md)). |
| `…store_file.path` | string | `""` | Exact path of the file inside the host partition, checked first. |
| `…store_file.glob` | list | `[/omloader/store.img, /omloader/*.dat, /omloader/*.img, /ventoy/*.dat]` | Patterns inside the host partition, in this order, first match wins; only files whose ext4 label is `OMLOADER` count (`e2label`, or `CreatePersistentImg.sh -l OMLOADER`); Ventoy `vtoycow` files are ignored. |
| `…store_file.auto_create` | bool | `true` | No OMLOADER partition/file found and host writable → create `omloader/store.img` at boot (skipped when read-only, `omloader.store=off`, or < size+1 GiB free; shrinks to fit if ≥ 4G). |
| `…store_file.host_match.label` / `.uuid` | string | `""` / `""` | Optionally restrict which data partition may hold the file (empty = the data partition: VTOYDATA, else the one holding the ISO; uuid wins over label; mismatch = no store file search). |
| `…store_file.size` | size | `40G` | Size of the auto-created store and default of `omloader store create` (not `cache.max_size_gb`, the download cache). |
| `…store_file.prealloc` | `auto`\|`yes`\|`no` | `auto` | `auto` = fully allocate on exFAT/vfat (no sparse files), sparse elsewhere. |

**`snapshot`, `verify`**

| Key | Type | Default | Meaning |
|---|---|---|---|
| `snapshot.max_chain_depth` | int ≥ 1 | `5` | Maximum layers under an image (seeds `image.yaml snapshots.max_chain_depth`); boot/create refuse deeper chains. |
| `snapshot.persistent` | bool | `true` | **Reserved.** |
| `snapshot.retention.keep_last` | int ≥ 1 | `10` | `snapshot prune` keeps this many newest snapshots. |
| `snapshot.retention.min_free_percent` | int 0–99 | `10` | Space guard: refuse create/boot when the store has less than this % free. |
| `snapshot.retention.keep_tagged` | bool | `true` | `prune` never deletes tagged snapshots. |
| `verify.base_checksum` | `sha256`\|`skip` | `sha256` | Verify the base image against `image.yaml sha256` at boot; `skip` disables it. |

**`boot`**

| Key | Type | Default | Meaning |
|---|---|---|---|
| `boot.default_image` | string | `""` | Image to boot automatically after `timeout` seconds when the kernel line has no `omloader.image=`. Empty = TUI/shell. `last` = the image the TUI booted last (needs `remember_last`; nothing recorded yet = TUI). |
| `boot.timeout` | int ≥ 0 | `10` | Countdown seconds, shown as a banner inside the TUI (any key cancels; the TUI never counts down less than 5 s). |
| `boot.remember_last` | bool | `true` | The TUI records the last booted image/snapshot in `<data partition>/omloader/last-boot` (3 lines: image, snapshot, `ephemeral`); it preselects them next time and `default_image: last` boots it. Not writable = silently skipped. |
| `boot.default_snapshot` | string | `current` | `current`, `base` or a snapshot label (labels/base boot a throwaway layer). Also the default of `omloader boot --snapshot`. |
| `boot.kernel_cmdline_extra` | string | `""` | Appended to a **VM** guest's kernel command line (after `image.yaml kernel.cmdline`). |
| `boot.extra_cmdline_flags` | list | `[]` | `omloader.*` flags without prefix applied as if on the kernel line, e.g. `[poweroff_on_fail=1, experimental=oci]`. |
| `boot.vm_fix_esp_fstab` | bool | `true` | VM guests: mark the guest's `/boot/efi` fstab entry `nofail` (the ESP is not mapped; avoids a 90 s emergency-mode timeout). |
| `boot.ui` | `tui`\|`shell` | `tui` | Console when nothing boots automatically. The `omloader.ui=` kernel flag wins. |

There is no `boot.mode`: it was removed (unknown key = error). The base (mini or a Debian live ISO) is chosen in the Ventoy F6 menu, see [section 3](#3-install-on-a-ventoy-stick).

**`data`, `devices`** — all **reserved** (accepted, validated, not acted on today; data volumes are declared per image, see 9.3):
`data.default_backend` (`dir`; one of `dir ext4-file partition disk network`), `data.default_vm_backend` (`ext4-file`), `data.default_location` (`/OMLOADER/data`), `data.auto_home_volume` (`true`),
`data.fallback_if_missing` (`system-layer`; `fail`, `tmpfs`), `devices.policy` (`isolate`; `passthrough`, `hide`), `devices.windows_ntfs` (`ro_or_hide`; `ro`, `hide`, `rw`), `devices.hibernated_fs` (`refuse`; `ro`, `ignore`).

**`network`, `mirror_policy`, `cache`, `policy`**

| Key | Type | Default | Meaning |
|---|---|---|---|
| `network.timeout_sec` | int ≥ 1 | `15` | HTTP timeout. |
| `network.retries` | int ≥ 0 | `3` | Retries per request. |
| `network.proxy` | URL | `""` | `http://`, `https://` or `socks5://` proxy for all downloads. |
| `network.no_proxy` | string | `""` | Comma separated hosts, domain suffixes (`.lan`) or CIDRs that bypass the proxy. |
| `network.extra_ca` | path | `""` | PEM file with extra CA certificates (e.g. a corporate proxy CA). |
| `network.dns` | list | `[]` | **Reserved** (informational; the resolver is systemd-resolved with DHCP DNS). |
| `mirror_policy.strategy` | `fallback`\|`fastest`\|`mirror-only` | `fallback` | `fallback`: official first, then mirrors; `fastest`: probe and pick the fastest; `mirror-only`: never use the official server. |
| `mirror_policy.health_check` | bool | `true` | **Reserved.** |
| `mirror_policy.cache_ttl_hours` | int ≥ 0 | `24` | How long a cached catalog index is considered fresh (`cache.offline: auto`). |
| `mirror_policy.region_preset` | string | `global` | `cn`: also try every `region: cn` server of every source as fallback. |
| `cache.path` | path | `/OMLOADER/cache` | Download cache; this default means `/mnt/snap/cache` in the loader when the store is mounted. |
| `cache.max_size_gb` | int ≥ 0 | `20` | Default limit of `omloader cache gc`. |
| `cache.offline` | `auto`\|`on`\|`off` | `auto` | `on` = never go online (cache only); `off` = always check upstream; `auto` = use a fresh cache, else go online. |
| `policy.allow_online` | bool | `true` | `false` = offline mode everywhere. |
| `policy.allowed_sources` | list | `[]` | Restrict to these source names (empty = all). |

**`sources`, `default_source`** — same keys as `sources.yaml` (see [sources.md](sources.md)); `default_source` defaults to `lxc-images`. Per source: `type` (`simplestreams`\|`oci-registry`\|`http`\|`local`),
`url`, `mirrors` (plain URL list), `proxy` (`direct` = none), `rewrite` (`[{from, to}]`), `title`, `note`, `enabled`, `mirror` (`official`\|`auto`\|server id), `servers.<id>` (`title`, `url`, `path`, `region`, `note`, `enabled`, `rewrite`).

**`experimental`**: `experimental.oci_images` (bool, **`true`**) — EXPERIMENTAL Docker/OCI image import, pull and boot; set `false` to switch it off (also `OML_EXPERIMENTAL=off`, `omloader.experimental=off`; `oci` / `--experimental-oci` force it on).

**`guest_defaults`** (public defaults, see [section 6](#6-default-account-and-security))

| Key | Type | Default | Meaning |
|---|---|---|---|
| `guest_defaults.hostname` | string | `image` | `image` = image name as RFC 1123 label (`vm-ubuntu-noble`), `keep` = leave the guest's, or a literal name. `runtime.hostname` wins. |
| `guest_defaults.autologin` | bool | `true` | Console autologin (tty1 and ttyS0). |
| `guest_defaults.autologin_user` | string | `oci` | Autologin account (falls back to root if it is not in the user list). |
| `guest_defaults.root_password` | string | `Oci123` | Plaintext root password (hashed by the loader). Not both with `root_password_hash`. `root_password_hash: '!'` locks root. |
| `guest_defaults.root_password_hash` | string | – | `$6$…` crypt hash, `!` or `*`. |
| `guest_defaults.users[]` | list | one user `oci` | Accounts created offline: `name`, `password` or `password_hash`, `groups`, `shell` (absolute path), `sudo` (bool), `ssh_authorized_keys`. Default: `{name: oci, password: Oci123, sudo: true, groups: [sudo]}`. |

Examples: [`examples/omloader.yaml`](../examples/omloader.yaml) and the shipped [`configs/defaults.yaml`](../configs/defaults.yaml).

### 9.2 `sources.yaml`

Defines where images come from. Built in: `lxc-images` (images.linuxcontainers.org with mirrors TUNA, NJU, USTC, CERNET...), `lxd-images`, `ubuntu-releases`, `ubuntu-daily`, `dockerhub` (experimental).
The bundle ships `<data>/omloader/sources.yaml` (edit it in place); it is merged on top of the built-in one (later files win; `enabled: false` switches a source off). Only `sources` and `default_source` are allowed at top level.
Full format, merge rules and the verified mirror list: [sources.md](sources.md).

### 9.3 `image.yaml` (per-image config)

Located at `<images>/<name>/image.yaml`; written by `pull`/`import`, hand-editable. Required: `name`, `type`, `format`, `base`.

| Key | Type | Default | Meaning |
|---|---|---|---|
| `name` | string | – | Image name (= folder name; no path separators). |
| `type` | `lxd-vm` \| `lxd-container` \| `oci` | – | `lxd-vm`: whole-disk image booted with its own kernel via `kexec` (**not** virtualised; the old spelling `vm` is rejected). `lxd-container`: root filesystem on the loader's kernel. `oci`: EXPERIMENTAL (on by default). |
| `format` | `raw` \| `raw-squashfs` \| `squashfs` | – | `lxd-vm` requires `raw` or `raw-squashfs` (zstd squashfs holding one `base.raw`, needs `raw_size`; see section 5); containers/oci require `squashfs`. |
| `raw_size` | bytes | – | `raw-squashfs` only: size of the disk image inside the squashfs (written by `--compress` / `images compress` / `flatten --compress`). |
| `base` | path | – | Base file: relative to the image folder (`base.raw` / `base.raw.sqfs` / `base.squashfs`, as written by pull/import) or an absolute path on the loader's filesystem. `://` URLs are not supported by `boot`. |
| `sha256` | 64 hex | – | Checksum of the base file (for `raw-squashfs`: of the `.sqfs` file), verified at boot (`verify.base_checksum`). |
| `kernel.path` | path in guest | – | VM: kernel inside the guest root (e.g. `/boot/vmlinuz`). Required for VM boot. |
| `kernel.initrd` | path in guest | – | VM: initrd (requires `kernel.path`). |
| `kernel.cmdline` | string | – | VM: kernel command line (`root=`/`ro`/`rw` are replaced by the loader; `boot.kernel_cmdline_extra` is appended). |
| `kernel.root_partition` | int ≥ 0 | `0` = auto | VM: root partition number (auto-detects the first ext4/xfs root). |
| `kernel.inject_modules` | list | – | VM: extra guest kernel modules to put in the injected initrd (e.g. `[dm_snapshot, overlay]`). |
| `snapshots.mode` | `dm-snapshot`\|`overlayfs` | by type | `lxd-vm` = `dm-snapshot`, containers = `overlayfs` (other values rejected). |
| `snapshots.path` | path | `<snap-root>/<name>` | Where the tree and layers live. |
| `snapshots.max_chain_depth` | int ≥ 1 | from `snapshot.max_chain_depth` | Per-image limit. |
| `runtime.hostname` | string | `guest_defaults.hostname` | Literal name, or `keep`. |
| `runtime.network` | string | – | Containers: `dhcp` installs a DHCP client config, `none` leaves networking alone. |
| `runtime.env` | map string→string | – | Environment for the container init/entrypoint. |
| `runtime.entrypoint` / `runtime.cmd` / `runtime.workdir` | list / list / path | – | What to run (OCI-style images); LXD containers use their own init. |
| `runtime.autologin` / `runtime.autologin_user` | bool / string | `guest_defaults` | Console autologin; if you set either, both come from the image (empty user = root). |
| `runtime.users[]` | list | `guest_defaults.users` | Accounts (`name`, `password`\|`password_hash`, `groups`, `shell`, `sudo`, `ssh_authorized_keys`). Setting it (even `[]`) replaces the default list. |
| `runtime.root_password` / `runtime.root_password_hash` | string | `guest_defaults` | Replaces the default root password pair. |
| `runtime.shell` | `auto`\|`image`\|`busybox` | `auto` | Containers: console shell when the guest has no login/getty or no init: `auto` = the image's own shell if it has one, else the loader's static busybox is bind-mounted (never stored in a snapshot); `image` = never busybox; `busybox` = force it. `debug_shell: always\|never` is the old spelling. Override for one boot: `omloader.shell=` kernel flag, `omloader boot --shell`, TUI menu *Boot with the busybox shell*. The shell sees the whole guest (all processes, no namespaces); busybox applets are only a PATH fallback and have fewer options than GNU tools. |
| `runtime.shutdown_sync` | bool | `true` | Containers: install hooks that remount the loader partitions read-only at poweroff. |
| `data[]` | list | – | Persistent data volumes (containers only): `name`, `mount` (absolute path in guest), `backend`, `path`, `size`, `snapshot`, `shared`. |
| `data[].backend` | `dir`\|`ext4-file`\|… | – | **Implemented: `dir`** (bind mount of `<data-root>/<image>/<name>`, default data root `/mnt/snap/data`) **and `ext4-file`** (`<path>` or `<data-root>/<image>/<name>.img`, created at `size`, default 1G). `partition`, `disk`, `network` are accepted but skipped with a warning. |
| `data[].snapshot` | bool | `false` | `true` is not implemented (treated as persistent, with a warning). |
| `data[].shared` | bool | `false` | Accepted; **reserved**. |

Full example: [`examples/ubuntu-24.04/image.yaml`](../examples/ubuntu-24.04/image.yaml). `omloader import … --data name:/mount:backend[:size[:snapshot]]` declares volumes at import time.

### 9.4 Host disks in guests (`guest_defaults.host_disks`)

**On by default** (mode `rw`, like Ventoy where the data partition is plainly read-write; nothing is mounted until accessed). The machine's own disks show up in guests as `<mount_root>/<disk>/<name>` (e.g. `/mnt/disks/nvme0n1/VHDX`), including the Ventoy NTFS data partition with the ISO/VHDX and your other files.

```yaml
guest_defaults:
  host_disks:
    mode: rw            # rw (default) | ro | off
    disks: boot         # boot = only the disk holding the loader data partition | all
    mount_root: /mnt/disks
    automount: true     # x-systemd.automount fstab entries (VMs)
    force_rw_data: true   # default; false keeps the omloader data/store partition read-only
```

- `<name>` = filesystem LABEL, else GPT partition name, else `p<N>`; sanitised to `[A-Za-z0-9._-]` (max 32 chars); duplicates on one disk get `_p<N>`. `README.txt` in the mount root lists everything.
- Mountable: ntfs, exfat, vfat, ext2/3/4, xfs, btrfs. BitLocker, LUKS, swap, LVM members and unknown filesystems are skipped.
- VMs (kexec): the loader reads the GPT/MBR and the guest initramfs maps the whole disk as one dm-linear (`oml-<disk>`) plus one per partition (`oml-<disk>p<N>`); the store-file mapping uses the same whole-disk device, so there is no partition-vs-disk claim conflict. fstab entries (`noauto,x-systemd.automount,nofail`) are written into the guest. Containers get the loader's own mounts bind-mounted.
- The omloader data/store partition is read-write by default (like Ventoy); set `force_rw_data: false` (or `mode: ro`) to keep it read-only, `mode: off` to hide all host disks. Never delete or move `omloader/store.img` or anything under `omloader/`.
- NTFS needs a guest driver (`ntfs3` module or `ntfs-3g`); many distro VM kernels ship neither (install `ntfs-3g` in the image). If Windows used Fast Startup/hibernation the volume is dirty and ntfs3 refuses read-write: shut Windows down fully (or disable Fast Startup).
- VMs: if the guest kernel lacks the module for a mapped filesystem (e.g. exfat in Ubuntu cloud kernels without `linux-modules-extra`), the loader prints a warning before kexec and adds the same hint to `README.txt` (only README is touched; boot is never blocked).
- Global setting only (no per-image override).

### 9.5 VM root size (`vm_root_size`)

An `lxd-vm` guest's root is a dm-snapshot as large as the image's disk (e.g. Ubuntu desktop: 4G, ~full). At boot the loader extends the snapshot origin (the base file is never modified; the COW stays sparse) to `vm_root_size` (default `20G`), moves the GPT backup header, grows the last partition and, for ext4 runs `e2fsck -fp` + `resize2fs` (xfs: `xfs_growfs`, btrfs: `btrfs filesystem resize`; MBR logical partitions are skipped with a warning). Set in `guest_defaults.vm_root_size` or per image in `image.yaml` (`vm_root_size:`, wins); the first-boot dialog's `disk` row (lxd-vm images) overrides both for that image (`keep` = the image's own size). `0`/`off`/`keep` = unchanged; a base already >= the size is left alone. Containers are not affected.

Limits: the root partition must be the last one and a primary partition (GPT, or MBR/dos primary 1-4; extended containers and logical partitions are skipped with a warning). Filesystems: ext2/3/4 (`e2fsck` + `resize2fs`), xfs (mounted temporarily read-write in the loader, `xfs_growfs`) and btrfs (`btrfs filesystem resize max`); any other fs: the partition is extended but the fs is not (warning). Any failure only warns and boots unchanged. Do not switch to `off` on an image whose snapshots were already booted grown (the fs would exceed the device). The size is only virtual; real space is used as the guest writes (COW in the store).

### 9.6 First-boot init dialog and clock (`guest:`, `clock:`)

Every image (each snapshot lineage rooted at `base`) must be confirmed once before it boots: the TUI shows a form with timezone, hostname, locale, keymap, user and password, each labelled with its source (`image` = the image's own LXD `metadata.yaml` templates, `default config` = `guest:` / `guest_defaults`). Fields marked `image` that you leave unchanged keep the image's own value. The result is stored as `<images>/<image>/init.json`; later boots (all snapshots) do not ask again, `snapshot revert base` clears it. Images without a confirmed init are **not** eligible for the autoboot countdown: the TUI opens the form with "Image not initialised, confirm to boot.". `omloader boot` refuses such an image unless `--accept-defaults` (or `omloader.init=accept` on the kernel command line, or `guest.init: accept-defaults`).

Applying: cloud-init images get a NoCloud seed in `/var/lib/cloud/seed/nocloud/` (`user-data`, `meta-data` and -- when the guest has no network configuration of its own, as the LXD Ubuntu images have none -- a `network-config` with DHCP on every `e*` NIC); systemd images get `localtime`, `timezone`, `locale.conf`, `vconsole.conf` (what `systemd-firstboot` would write, so it has nothing to ask); others (Alpine/OpenRC) get `/etc/localtime`, `/etc/timezone`, `/etc/TZ`. `/etc/adjtime` follows `clock.rtc`. VM images always take the wizard's hostname (the `/etc/hostname` an LXD VM image provides is a template only LXD fills, so the guest would keep its build-time name), and the incus-agent/lxd-agent units LXD VM images ship are masked (`/etc/systemd/system/<unit> -> /dev/null`): with no Incus agent drive they would otherwise fail in a restart loop.

```yaml
guest:
  timezone: Asia/Shanghai   # IANA name (UTC+8, the default); e.g. UTC, Europe/Berlin
  hostname: "{image}"    # {image} = the sanitised image name
  locale: en_US.UTF-8
  keymap: us
  init: confirm          # confirm | accept-defaults (no dialog) | skip (no init; systemd-firstboot stays masked)
clock:
  rtc: localtime         # localtime (default, like Windows) | utc
```

`guest.timezone` and `clock.rtc` also set the loader's own time zone and RTC mode (`timedatectl`).

**Windows dual-boot:** Windows keeps the hardware clock in *local time*; the default `clock.rtc: localtime` matches it, so no change is needed in Windows. On a Linux-only machine set `clock.rtc: utc`; or, to keep `utc` with Windows, make Windows use UTC: `reg add "HKLM\SYSTEM\CurrentControlSet\Control\TimeZoneInformation" /v RealTimeIsUniversal /t REG_DWORD /d 1 /f`.

## 10. File and folder layout

**Repository** (for developers; details in [DEVELOPMENT.md](DEVELOPMENT.md#repository-layout)):

```
oci-metal-loader/
├── cmd/omloader/  internal/        Go sources (CLI, config, snapshots, boot, fetch, TUI)
├── configs/        defaults.yaml, sources.yaml   (embedded into the binary)
├── schema/         omloader / image / sources JSON schemas
├── examples/       omloader.yaml, ubuntu-24.04/image.yaml
├── build/          Containerfile, build-iso.sh, mk-iso-inner.sh, stage1-init, grub.cfg, base/rootfs/ + payload/rootfs/ (units, scripts), mk-bundle.sh, config-pkg/ (bundle skeleton: ventoy_grub.cfg, boot.yaml, ...)
├── test/           QEMU end-to-end suites and fixtures
├── docs/           this guide, ventoy.md, store-file.md, sources.md, tui.md, DEVELOPMENT.md
└── .github/workflows/   ci.yml, release.yml
```

**On the Ventoy stick** (what the bundle and the loader create): the full annotated tree of the Ventoy data partition is in [section 3](#3-install-on-a-ventoy-stick). In short:

```text
Data partition (label VTOYDATA preferred, else the partition holding the ISO)  ── /mnt/images in the loader
├── ventoy/        ventoy_grub.cfg (F6 menu), ventoy.json.example, your ventoy.json
├── omloader/      omloader-mini.iso, inject/omloader-payload.cpio.gz, lives/, images/<name>/, firmware/,
│                  boot.yaml, sources.yaml, console.conf, last-boot, store.img
└── schema/  examples/  README-FIRST.txt

OMLOADER partition (ext4/xfs/btrfs, optional)  ── /mnt/snap in the loader
```

**The store** (`/mnt/snap`, either the `OMLOADER` partition or the store file):

```
/mnt/snap/
├── snapshots/<image>/   SNAP ROOT: tree.json, <id>.cow (VM dm-snapshot layers) or <id>/{upper,work} (container overlay layers), in-use.json — one per instance: <image>-<suffix>/ (section 8)
├── data/<image>/<vol>   persistent data volumes (dir) or <vol>.img (ext4-file)
├── cache/               download cache (blobs, catalog indexes, tmp/*.part)
├── omloader/            optional config copies (boot.yaml, sources.yaml, console.conf) — also read here
└── omloader/images/     images when there is no data partition (store partition only)

(data partition) omloader/firmware/  optional extra firmware, same paths as /lib/firmware (see FAQ)
```

**Inside the live ISO** (read-only squashfs layers + RAM overlay; nothing persists except on the two partitions above):

```
/usr/local/bin/omloader                the static binary
/etc/omloader/sources.yaml             built-in catalog copy (lowest priority)
/usr/local/lib/omloader/*.sh           mounts.sh, autoboot.sh, console-font.sh, tui-launch.sh, switch-root.sh
/etc/systemd/system/omloader-*.service mounts, console, autoboot
/run/omloader/{env,ui,uicfg,medium.env}  runtime state: IMAGES_ROOT, SNAPDEV, SNAPOK, STOREFILE, chosen config file, ISO host mount
/mnt/images  /mnt/snap                 mount points of VTOYDATA and the store
ISO: /boot/{vmlinuz,initrd.img,grub/grub.cfg,efiboot.img}  /live/{live.squashfs,omloader.squashfs}   volume label OMLOADER_LIVE
The ISO is a pure base; the omloader payload (`make payload` -> `<data>/omloader/inject/omloader-payload.cpio.gz`, loaded by the Ventoy F6 menu for mini and Debian live; mini can also read it from the partition) adds omloader: see docs/ventoy.md.
```

Config lookup order for the loader's boot decisions (first existing, valid file): `/mnt/images/omloader/boot.yaml`, `/mnt/snap/omloader/boot.yaml`, `<ISO host partition>/omloader/boot.yaml`.
Cache location: `/mnt/snap/cache` (RAM-only without a store). Layers of `sources.yaml`: see [sources.md](sources.md).

## 11. Kernel command line (`omloader.*`)

Ventoy's own menu cannot pass kernel parameters; use `boot.yaml` (`boot.extra_cmdline_flags`) instead, or press `e` on an F6 menu entry and append flags to its `linux` line. When the ISO's own GRUB menu runs (booting `omloader-mini.iso` from Ventoy's main list), flags can also go in `/boot/grub/extra.cfg` (`set omloader_args="..."`).

| Flag | Meaning |
|---|---|
| `omloader.image=NAME` | Boot that image automatically (no TUI). |
| `omloader.snapshot=S` | With `omloader.image`: `current` (default), `base` or a snapshot label. |
| `omloader.ui=tui\|shell` | Console UI when nothing boots automatically (wins over `boot.ui`). |
| `omloader.poweroff_on_fail=1` | Power off if the automatic boot fails. |
| `omloader.shell=auto\|image\|busybox` | Console shell policy of container/OCI boots (overrides `runtime.shell`). |
| `omloader.experimental=off\|oci` | `off` switches the experimental (default-on) OCI support off; `oci` forces it on (same as `OML_EXPERIMENTAL`). |
| `omloader.store=off` | Do not attach a store file (maintenance: offline check/grow). |
| `omloader.font=NAME\|auto\|default` | Linux console font ([tui.md](tui.md)). |
| `omloader.gfx=WxH\|off` | GRUB video mode (via `omloader_args` of the ISO's own GRUB menu; not in the F6 menu or under Ventoy GRUB2 mode). |
| `omloader.data=LABEL=x\|UUID=x\|/dev/x` | Data partition override (default: label `VTOYDATA`, else the partition holding the ISO). |
| `omloader.live=/dev/X`, `omloader.isofile=/path.iso`, `omloader.isodev=LABEL=…\|UUID=…\|/dev/…` | Stage 1: pin the live medium / the ISO file location (the F6 mini entry sets `omloader.isofile=/omloader/omloader-mini.iso`). |
| `omloader.selftest=1`, `omloader.hook=1`, `omloader.marker=NAME` | Test helpers (mount check + poweroff; run `hook.sh` from an `OMLSTAGE` disk; marker for the test guests). |

The loader's own kernel line is `console=tty0 console=ttyS0,115200 loglevel=4 systemd.show_status=auto`.

## 12. Environment variables

| Variable | Used by | Meaning |
|---|---|---|
| `OML_EXPERIMENTAL` | `omloader` | Comma separated experimental features; `off` disables the experimental OCI images (on by default), `oci` forces them on. |
| `OML_SOURCES` | `omloader` | Extra `sources.yaml` file merged above the stick/ISO copies. |
| `OMLOADER_VERSION` | TUI | Version shown in the header when the binary was built without a version. |
| `OML_VERSION` | `build/version.sh`, `make` | Override the build version (default: git tag, else `VERSION`). |
| `CONTAINER_ENGINE`, `DEBIAN_MIRROR`, `SOURCE_DATE_EPOCH` | `build/build-iso.sh` | `podman`/`docker`; Debian mirror (default `http://deb.debian.org/debian`); timestamp for stable output. |
| `OML_REMOTE`, `OML_REMOTE_PASS`, `OML_RDIR` | `Makefile` remote test targets | Optional ssh test host (no default); never commit credentials. |

## 13. CLI reference

Output of `omloader` without arguments (v0.1.x):

```
usage:
  omloader version
  omloader config validate [-c omloader.yaml] [-i image.yaml]
  omloader config show --resolved [-c omloader.yaml] [-i image.yaml]
  omloader config get [-c omloader.yaml] KEY   (print one resolved value, e.g. boot.default_image; for scripts)
  omloader boot --image NAME [--snapshot current|base|LABEL] [--ephemeral] [--instance SFX] [-c global.yaml]
            [--images-root DIR] [--snap-root DIR] [--dry-run] [--no-kexec] [--exec-cmd-log FILE]
            [--force] [--ro] [--no-inject] [--data-root DIR]
  omloader tui [-c omloader.yaml] [--images-root DIR] [--snap-root DIR] [--data-root DIR] [--ascii]   (interactive terminal UI; docs/tui.md)
  omloader guest-assemble --plan /omloader/plan.json   (runs inside the guest initramfs)
  omloader snapshot <op> ...   (run 'omloader snapshot' for the operations)
  omloader store create|info|check|grow|find ...   (ext4 store FILE on exFAT/NTFS: see docs/store-file.md)
  omloader import lxd PATH --name N --out IMAGES_ROOT [--force] [--autologin] [--data SPEC]...
  omloader images list [--source S] [--mirror M] [--type container|vm] [--os X] [--release R] [--variant V] [--arch amd64] [--offline] [-c omloader.yaml]
  omloader pull lxc:<os>/<release>[/<variant>] [--vm|--container] [--arch amd64] [--name N] [--out IMAGES_ROOT] [--source S] [--mirror M] [--variant V]
  omloader pull docker:<image[:tag]> [--mirror auto|ID|official] [--name N] [--out IMAGES_ROOT] [--experimental-oci]   # EXPERIMENTAL, on by default; uses the bundled crane (sources.md)
            [-c omloader.yaml] [--offline] [--force] [--no-probe] [--compress] [--tmp DIR]
  omloader import lxd-vm PATH --name N --out IMAGES_ROOT [--no-probe] [--compress]   (disk.qcow2 | dir with disk.qcow2 [+lxd.tar.xz])
  omloader images compress NAME [--images-root DIR] [--snapshots-root DIR] [--keep-raw]   (lxd-vm: base.raw -> base.raw.sqfs in place)
  omloader images rm NAME [--with-data] [--images-root D] [--snap-root D] [--data-root D] [-c omloader.yaml]   (refuses while it runs or has snapshots/instances, unless --with-data)
  omloader instance create IMAGE [NAME] [--images-root D] [--snap-root D] [-c omloader.yaml]   (no NAME: the next free number; each instance has its own snapshot tree)
  omloader instance list [--image X] [--images-root D] [--snap-root D] [-c omloader.yaml]   (alias: ls)
  omloader instance rm IMAGE SUFFIX [--with-data] [--images-root D] [--snap-root D] [-c omloader.yaml]   (deletes the instance's snapshot tree; --with-data: its data volumes too)
  omloader source list|test [NAME] [--mirror M] [-c omloader.yaml] [--offline]   (M: official | auto | a server id from sources.yaml; docs/sources.md)
  omloader source ref IMAGE [--source dockerhub] [--mirror M] [-c omloader.yaml]    (Docker Hub image reference rewritten for a proxy mirror; experimental)
  omloader cache ls|gc [--max-size-gb N] [-c omloader.yaml]
  omloader net status [-c omloader.yaml] [--offline]
  EXPERIMENTAL Docker/OCI images (on by default; switch off with experimental.oci_images: false, OML_EXPERIMENTAL=off or omloader.experimental=off):
    omloader import oci-dir|oci-archive|docker-archive PATH --name N --out IMAGES_ROOT ...   and  boot of type: oci images
```

`omloader snapshot` (no arguments):

```
usage: omloader snapshot <op> [flags] <image> [args]   common flags: --root SNAPROOT --images-root IMGROOT --instance SFX -c omloader.yaml
Snapshots are managed here, in the loader, before the image is booted (no hot snapshots).
Model: base = the original image (read-only), current = your live state; snapshots are labelled frozen points in between.
--instance SFX operates on that instance's snapshot tree ("" the default instance = the image itself, a number, or a custom name).
  list <image> [--tree] [--sizes]
  create <image> <label> [--note TEXT] [--tag T]...       freeze the live state as <label>
  revert <image> <label|base> [--keep LABEL]              discard the live state, continue from <label>/base (alias: rollback)
  delete <image> <label> [--recursive] [--force]          leaf: removed; one child: merged into it (overlay only); --recursive: subtree
  gc <image> [--ephemeral] [--dry-run]                    remove leftovers of ephemeral boots
  prune <image> [--dry-run]                               snapshot.retention.keep_last / keep_tagged
  tag <image> <label> <tag>...   untag <image> <label> <tag>...   note <image> <label> <text>
  df <image>        verify <image> [--deep]
  export <image> <label> --squashfs OUT (overlay) | --raw OUT | --qcow2 OUT (dm; root, run in the loader)
  flatten <image> <label> [--name NEW] [--compress]                new image NEW (default <image>-flat-<label>); needs root; raw: the target fs must hold the full origin size
Boot: omloader boot --image <image> [--snapshot current|base|<label>] [--ephemeral] [--instance SFX]   (current continues the live state)
```

Store file commands: see [store-file.md](store-file.md). `omloader version` prints the embedded version. Exit codes: 0 ok, 1 error. Commands that mount, loop-attach or `kexec` need root (the loader shell is root).

## 14. Troubleshooting / FAQ

- **Black screen / no menu after choosing the omloader entry.** Secure Boot is probably on: disable it. Ventoy's menu is VGA only; the loader's boot log also goes to the serial console
  (`console=ttyS0,115200`). The framebuffer console picks a font to fit the resolution (`omloader.font=`, `console.conf`). *Real-hardware behaviour is untested.*
- **AMD iGPU machine (e.g. Ryzen 5600G): the VM screen stays black after kexec.** `amdgpu` cannot re-initialise the GPU after kexec (known upstream issue). For VM guests boot with `nomodeset`: in the F6 menu press `e` on the entry and append `nomodeset` to the `linux` line (or boot `omloader-mini.iso` from Ventoy's main list and pick "Safe display" in its GRUB menu): `amdgpu` never touches the GPU in the loader, so the guest kernel initialises it once and the display works. Cost: the loader TUI runs at a fixed lower resolution. Containers / Docker-OCI images use the normal entry. `nomodeset` in the guest's `kernel_cmdline_extra` is not needed.
- **"live medium not found" / rescue shell in stage 1.** The loader could not find its ISO: it may be on exFAT, NTFS, ext4, xfs or FAT32, normally at `/omloader/omloader-mini.iso`; boot through the F6 menu (it pins the path with `omloader.isofile=`) or pin it yourself.
- **The console resolution drops after boot in a VM (e.g. 1920x1080 -> 1280x800).** The VM's display driver replaced the firmware framebuffer. Boot with `nomodeset` (see the AMD item above), or set a fixed video mode in the VM; on real hardware the native driver picks the mode. Details: [ventoy.md](ventoy.md#console-resolution-tty1--vnc).
- **GPU init error / black screen (e.g. `fatal error during GPU init` on AMD).** The ISO bundles amdgpu (`firmware-amd-graphics`), Intel i915 GuC/HuC (`firmware-intel-graphics`), bnx2/bnx2x NIC, Realtek and misc firmware in the live rootfs; NVIDIA uses the free nouveau/efifb without extra blobs. Workaround: add `nomodeset` / `amdgpu.modeset=0` to the kernel line (F6 menu: `e` on the entry; or the "Safe display" entry of the ISO's own GRUB menu). The console keeps working on the firmware framebuffer. To report: open the shell (`S`) and send `dmesg | grep -i -E 'amdgpu|firmware'`.
- **Secure Boot.** Not supported (no signed shim/kernel). Disable it in the firmware setup.
- **NTFS.** NTFS partitions (also the one holding the ISO) are mounted by stage 1 with the in-kernel driver (`ntfs3`, else `ntfs`), falling back to ntfs-3g (FUSE). If Windows left the volume hibernated (Fast Startup) or dirty, it is mounted **read-only**: images are readable, but a store file on it is not usable (snapshots stay in RAM). Fully shut Windows down (`shutdown /s /t 0`) or run `chkdsk`.
- **exFAT and sparse files.** A raw `base.raw` costs its full size there: convert VM images with `omloader images compress` (section 5). exFAT cannot create sparse files, so `store create` and `ext4-file` data volumes allocate their whole size immediately (slow for 20G+); vfat files are limited to < 4 GiB. Pick a smaller `--size`, or use an `OMLOADER` ext4 partition.
- **Snapshots vanish at poweroff.** No store was found (`SNAPOK=0` in the log): create a store file or an `OMLOADER` partition ([section 3](#3-install-on-a-ventoy-stick)).
- **VM guest: `update-grub`/ESP errors.** The guest's `/boot/efi` is deliberately not mounted (`boot.vm_fix_esp_fstab`): the guest is started by `kexec` and never uses the ESP; tools that write there have nothing to write to.
- **A VM image does not boot / "no ext4/xfs root partition".** Supported: UEFI/GPT disk, ext4 or xfs root with the kernel and initrd under `/boot` (set `kernel.path`/`kernel.initrd`, `kernel.root_partition`); no LVM/LUKS root; verified only on Debian-style (initramfs-tools) guests.
- **Pull is slow or fails.** Use a mirror: `omloader source test`, `omloader pull … --mirror auto`, `mirror_policy.region_preset: cn`, or set `network.proxy`. Details in [sources.md](sources.md). `--offline` uses only the cache.
- **Network does not come up.** DHCP is configured for wired `en*`/`eth*` only; check `networkctl`, `omloader net status`. Wi-Fi is not configured and no Wi-Fi firmware is bundled: put firmware files in `omloader/firmware/` on the data partition (same paths as `/lib/firmware`, e.g. `iwlwifi-cc-a0-77.ucode`, `rtw88/*.bin`; get them from Debian's `firmware-iwlwifi`/`firmware-atheros`/... via `apt download` + `dpkg -x`, or https://git.kernel.org/pub/scm/linux/kernel/git/firmware/linux-firmware.git). They are overlaid on /lib/firmware at boot and drivers that failed for missing firmware are reloaded (marker `OMLOADER_LOADER: user firmware: N files`). Does not work for GPU firmware (needed at early boot; bundled). Connect by hand with `iwctl` in the shell.
- **Forgot the login / want it gone.** See [section 6](#6-default-account-and-security).
- **`Docker/OCI images are experimental and have been disabled here`.** Docker/OCI support is experimental and on by default; something switched it off (`experimental.oci_images: false`, `OML_EXPERIMENTAL=off` or `omloader.experimental=off`). Remove that, or force it with `--experimental-oci`.
- **Where are the logs?** Serial console and `journalctl`; `OMLOADER_LOADER:` and `OMLOADER_STAGE1:` lines summarise detection.

## 15. Limits

Alpha, QEMU/OVMF-tested only. UEFI x86_64 only; no Secure Boot; Linux guests only; VM guests: ext4/xfs root with `/boot`, no LVM/LUKS, verified on Debian-style guests only, no independent data volumes, no clean unmount of the store at poweroff;
container console login is implemented for systemd guests (others get a busybox debug shell); no hot snapshots; dm-snapshot VM snapshots cannot be merge-deleted (use `flatten`); Wi-Fi unconfigured; pull supports Simplestreams sources only (sha256, no GPG);
Docker/OCI images are EXPERIMENTAL (on by default; need systemd-or-shell images, no port mapping, uneven proxy support; switch off with `experimental.oci_images: false`). The complete list is in [DEVELOPMENT.md](DEVELOPMENT.md#known-limitations).

### FAQ: the TUI says "store RAM only"

When the TUI opens in this state it shows a one-time "RAM mode" popup (Enter or Esc closes it; not shown during an auto-boot countdown). Snapshots are then in RAM and lost at power-off. Precedence: `OMLOADER` partition > store file (`omloader/store.img`, `omloader/*.dat|*.img`, `ventoy/*.dat`, ext4 label must be `OMLOADER`) > RAM. By default the loader auto-creates `omloader/store.img` (`storage.snapshots.store_file.size`, 40G) on first boot, in the background (TUI is not delayed; snapshots are RAM-only until the next boot; booting an image cancels it). It does not when: the host is read-only (NTFS from Windows fast startup/hibernation → shut down fully), free space is < 4G + 1G, `auto_create: false`, or `omloader.store=off`. See the Storage page / loader log for the reason; details in [store-file.md](store-file.md).

## 16. macOS guests (stage 1, experimental)

`omloader macos` registers a `kvm-vm` image with the `macos` profile: the version catalog comes from **macrecovery** (osrecovery.apple.com — BaseSystem.dmg + chunklist, sha256 + chunklist verified), the recovery media is a FAT32 MBR disk image holding `com.apple.recovery.boot/{BaseSystem.dmg,BaseSystem.chunklist}`, plus an OpenCore media and an empty raw base disk (default 64 GiB). No Apple files are bundled. The OpenCore media is a pinned, sha256-verified download (LongQT-sea/OpenCore-ISO v0.7, MIT), or `--opencore PATH` (a user ISO), or `pkg` (OpenCorePkg 1.0.8 release zip + a generated minimal config.plist on a writable FAT32 disk image).

    omloader macos list [--json]                 # version catalog (Big Sur 11 .. Tahoe 26; macOS 27 is Apple-silicon only)
    omloader macos fetch VERSION                 # recovery files into the cache (verified; create reuses them)
    omloader macos create NAME --version V [--size 64G] [--opencore download|pkg|PATH] [--force]
    omloader macos install NAME [--instance S] [--snapshot N] [--dry-run]   # the installer phase

Installer phase: boots with the OpenCore media **and** the recovery disk; run the macOS installer (target = the base disk, media = the recovery disk). After it finishes, boot the image normally (`omloader boot NAME`): image.yaml keeps the OpenCore ISO attached. Cache: `<config cache.path>/macos/<version>/`. Preflight checks `/dev/kvm`, OVMF, the OpenCore media and `kvm.ignore_msrs` on AMD hosts (fix: `modprobe -r kvm_amd && modprobe kvm_amd ignore_msrs=1`). TUI: `M` on the Images screen. The CPU model follows the version (Penryn 11–12, Haswell 13–14, Skylake-Client 15–26; Ventura+ needs AVX2 — fine on a Ryzen 5600G). **Unverified on real hardware** — details and limitations (stage 1 installs from the recovery BaseSystem, not the full installer; the `pkg` OpenCore has no VirtualSMC; no SMBIOS/OSK generation) in [macos-on-linux.md](macos-on-linux.md).
