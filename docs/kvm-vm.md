# kvm-vm — run real VMs with omloader

kvm-vm turns omloader into a minimal **KVM/QEMU host**: instead of (only) assembling LXD/OCI image
files and handing real hardware over via `kexec`/`switch-root`, it boots a real Linux, Windows or BSD
guest as a virtual machine under KVM on the same machine. You provide the guest disk image, omloader
manages the resources, the display, USB forwarding, host-folder sharing and offline snapshots around it.

- Type: `type: kvm-vm` in `image.yaml` (a first-class image type, listed `[VM]` in the TUI).
- Host defaults: `kvm:` in `configs/defaults.yaml` / your `boot.yaml`; each `image.yaml` `kvm:` block
  overrides the host defaults field by field.
- Chinese version: [kvm-vm.zh-CN.md](kvm-vm.zh-CN.md). Developer/contract notes: [kvm-vm-dev.md](kvm-vm-dev.md).

> Scope decisions that hold: there is **no macOS** profile and **no OpenGL/Mesa/GTK** in the local
> display stack. The local console is `cage` + pixman + QEMU `-display sdl,gl=off` (software
> rendering). GPU passthrough (`display.mode: vfio`) and TPM are **not implemented yet**.

## Profiles

The image declares a `profile`, which selects a hardware preset (firmware, machine, CPU model, disk
bus, NIC model, VGA). Anything you do not set explicitly falls back to the profile preset.

| profile  | firmware | machine | cpu     | disk bus | nic       | vga | hyperv |
|----------|----------|---------|---------|----------|-----------|-----|--------|
| `linux`  | uefi     | q35     | host    | virtio   | virtio-net | std | off    |
| `windows`| uefi     | q35     | host    | virtio   | virtio-net | std | **on** |
| `bsd`    | uefi     | q35     | host    | virtio   | virtio-net | std | off    |
| `legacy` | bios     | pc      | qemu64  | ide      | e1000      | std | off    |
| `custom` | = linux preset; you override the pieces you need | | | | | |

Other enums you can set per image (defaults come from the profile preset unless listed): `firmware:
uefi|bios`, `machine: q35|pc`, `cpu.model`, `disk.bus: virtio|virtio-scsi|nvme|sata|ide`,
`net.model: virtio-net|e1000e|e1000|e1000-82545em|rtl8139`, `display.local.vga: virtio|std|qxl`,
`secure_boot` (uefi only), `boot_order: disk|cdrom|net`, `net.mode: user|none` (nat/bridge are
rejected in the MVP), `memory` (`auto` or a size such as `8G`), `cpu.hyperv: auto|on|off`,
`qemu_args` (verbatim escape hatch appended to the QEMU command line).

Not implemented in the MVP (set, and validation rejects them): `display.mode: vfio`, TPM (`tpm:
tpm2|tpm1.2`), `hugepages: true`.

## Make a base image, then import

kvm-vm does **not** download or build guests for you. You produce the guest disk with your own VM
tooling (QEMU/VirtualBox/Ventoy-installer and so on), export it as a raw disk, then import it:

    omloader import kvm-vm DISK.raw --name NAME [--profile linux|windows|bsd|legacy|custom]
        [--firmware auto|uefi|bios] [--vars OVMF_VARS.fd]

- `DISK.raw` is a whole-disk image (partition table + the OS), copied as the immutable `base.raw`.
- `--firmware auto` probes the partition table (GPT+ESP → `uefi`, MBR → `bios`); `--vars` points at a
  4 MiB OVMF variable store, copied as `firmware/OVMF_VARS.base.fd` (the initial UEFI NVRAM).
- Import writes `<images-root>/<name>/{base.raw,image.yaml}` with the profile and sha256 filled in.
- To save space you can store the base compressed: `omloader import kvm-vm --compress` produces a
  single zstd squashfs `base.raw.sqfs` (the same `raw-squashfs` format as lxd-vm); QEMU then uses the
  raw inside it as the snapshot origin.

**Ready-made images.** `DISK` may also be a qcow2/vmdk/vdi/vhd(x) file (or an LXD-style directory
with `disk.qcow2`); the importer sniffs the format and converts it (`qemu-img convert`). For a
Linux guest you usually do not need a kvm-vm image at all: the lxd-vm route already carries a
catalog of VM disks — `omloader images list --type vm` browses it, and
`omloader pull lxc:ubuntu/noble --source ubuntu-releases --vm` downloads the Ubuntu cloud qcow2
(sha256-verified; CN mirrors in `sources.yaml`) and imports it as an lxd-vm image in one step. It
boots natively (kexec hand-off): no QEMU, no add-on, no VM overhead. Keep kvm-vm for what no
catalog publishes and for the VM layer itself: Windows (Edge browser VMs, Server eval VHD/VHDX —
`--profile windows`, plus `disk.bus: sata` and `net.model: e1000e`, those images carry no virtio
drivers; Windows 11 also wants a vTPM, later), BSD, legacy/BIOS, disks you built yourself, USB
forwarding (devd), secure boot, virtiofs/SMB shares, vfio and TPM (later).

The add-on (`kvm.sqfs`, see below) is built **on top of the loader's Debian trixie live base**
(QEMU, OVMF, virtiofsd, cage + SDL; no Mesa/LLVM/GTK). A trimmed-down "mini" live base may already
be missing some of those base libraries, so the add-on is only guaranteed against the full live ISO.

## Immutable image vs. mutable `.state` sidecars

The image files themselves (`base.raw` / `base.raw.sqfs`, the firmware templates) are **immutable**
and shared by every snapshot. Per-boot mutable state lives in a **state sidecar** next to each
snapshot node, `<snap-root>/<image>/<node>.state/`:

- `OVMF_VARS.fd` — the per-snapshot UEFI variable store (inherited from the ancestor, else from
  `firmware/OVMF_VARS.base.fd` / the distro template), so each snapshot has its own boot variables.
- `tpm/` — reserved for a future per-snapshot TPM state (TPM is not in the MVP; the directory is the
  planned home).

The sidecar is deleted together with its `.cow` on snapshot delete/revert/ephemeral GC, is not treated
as an orphan by `verify`, and flatten writes the final node's NVRAM out as the new image's
`firmware/OVMF_VARS.base.fd`.

## Snapshots (offline)

kvm-vm reuses the existing **dm-snapshot** tree (the same snapshot model as lxd-vm images): a
read-only `base` plus labelled snapshot nodes and one live `current` node, each backed by a sparse
COW file. Manage them from the loader **before** the VM boots (shut the VM down, return to the loader,
then `omloader snapshot ...` or the TUI). `snapshot create|revert|delete|gc|prune|flatten|export` all
apply. There are **no hot snapshots** of a running VM in the MVP.

## Display

- `display.mode: local` (default) — omloader runs QEMU inside `cage`, a wayland compositor on the
  host console, with the QEMU window drawn via SDL (software rendering, `gl=off`). This is the only
  implemented mode.
- `display.mode: vfio` (GPU passthrough) — **not implemented in the MVP**: validation rejects it with
  an error. There is no such `vfio`/headless display yet.

Extra options: `display.local.toolkit: sdl` (only), `display.local.vga`, `display.local.resolution:
native|WxH`, `display.local.monitors: 1` (only 1 in the MVP), and a diagnostic `debug_vnc` VNC server
(testing/diagnostics).

## Resources (auto-detected, small host reserve)

`omloader kvm plan IMAGE` shows what the VM would get. The planner probes the host CPU topology and
memory and keeps a small reserve for the loader:

- **vCPUs**: default `host threads − reserve` (min 1). An explicit `resources.vcpus` above what fits
  is clamped (with a note) rather than failing.
- **reserve_threads**: default `auto` = **one physical core's SMT pair** stays with the loader
  (`Threads/Cores` threads). On a hybrid CPU the E-core threads serve as the reserve and the guest
  gets only the P-core threads (best effort).
- **memory**: default `auto` = `MemAvailable` minus the loader OS + a fixed QEMU/page-cache reserve,
  rounded down to a GiB, minimum 1 GiB.
- **governor**: default `performance`; recorded in `restore.json` and restored on exit (`keep` leaves
  it untouched).

`omloader kvm doctor` is a preflight: it checks `/dev/kvm`, CPU flags, the add-on, `qemu-system`,
the cage/SDL libs, OVMF and virtiofsd, and reports `ok` / `WARN` / `FAIL`.

## USB forwarding

USB forwarding is **only active while a kvm-vm runs**. `omloader devd` is **not a service**: no
systemd unit, no udev rule, no autostart, nothing at boot. The launcher starts `omloader devd run` as
a child of the VM session **after** QEMU's QMP socket is ready; it refuses to run without a live QMP
socket and exits (undoing its tunings) shortly after QEMU does. Before QEMU exists it touches no USB
or evdev node. Read-only commands (`devd ports`, `devd learn`, `devd plan`, `devd status`) work
without a VM.

- **Policy `all`** (default): forward every USB device to the guest, **except** the boot stick, hubs,
  and host-mounted storage. Pure-HID devices stay on the host (`window` = cage/libinput feeds the QEMU
  window) unless you set `hid: usb-host`.
- **Policy `table`**: only the devices in the configured port table are forwarded. A port table present
  for the current machine (keyed by DMI machine id) implies `table` even if the policy says `all`.
- **Opt-out under `all`**: `kvm.ports.excludes.<machine-id>` (config file) lists the host port paths
  (sysfs USB paths such as `1-6`) never forwarded on that machine; the TUI assign wizard writes tables
  only, so excludes is set in the config. (`optout: true` on a table entry opts that port out while a
  table is in effect.)

`omloader devd learn` lists the machine's physical USB connectors (HS+SS pairs) with what is plugged
in; the TUI VM ports screen uses it for the assign wizard and writes the table to `boot.yaml`
`kvm.ports.tables.<machine-id>`.

## Host disk / folder sharing

- **virtiofs** is the primary host-folder share: one folder `<data>/omloader/share/`, off by default
  (`kvm.shares.folder.enabled: true` turns it on; `tag` default `hostshare`, `readonly` optional).
- **SMB** is planned for later; it is not in the MVP.

## Exit actions

After the VM exits, omloader does what `kvm.exit.action` (image) / `kvm.exit.action` (host) says —
`poweroff`, `reboot`, or `tui` (return to the TUI menu). On an unexpected QEMU crash `kvm.exit.on_crash`
applies (`tui|poweroff|reboot`). Cleanup runs in reverse order and always happens: devd stops +
`devd restore`, QEMU force-kill fallback, virtiofsd, dm/loop teardown, squashfs unmount, governor
restore — then the exit action.

## Commands

    omloader kvm run IMAGE [--snapshot S] [--ephemeral] [--ro] [--dry-run]
                                 # boot a kvm-vm (same as 'omloader boot --image IMAGE');
                                 # --dry-run prints the plan, snapshot stack, QEMU command line and devd.json, changes nothing
    omloader kvm plan IMAGE      # resource plan (vCPUs, topology, memory, governor) for this host
    omloader kvm doctor          # preflight: /dev/kvm, CPU flags, add-on, qemu, cage/SDL libs, OVMF, virtiofsd
    omloader kvm addon attach|detach|status   # mount/unmount the kvm.sqfs add-on onto /usr

    omloader devd run --config <run>/devd.json --pid QEMU_PID   # started by the launcher while a VM runs
    omloader devd restore (--run-dir DIR | --config devd.json | --name VM)   # idempotent cleanup
    omloader devd status [--json] ...    omloader devd ports [--json] ...    omloader devd learn ...

TUI: images of type `kvm-vm` are marked `[VM]`; `K` opens the **KVM screen** (add-on state, doctor
lines, plan preview, display mode) and the **VM ports screen** (assign wizard, opt-out). See
[tui.md](tui.md).

## The add-on (`kvm.sqfs`)

KVM/QEMU binaries and libraries are **not** baked into the loader ISO. They ship as a single
read-only squashfs, `omloader/addons/kvm.sqfs` (~25 MiB, no Mesa/LLVM/GTK), loop-mounted and
overlaid onto `/usr` by `omloader kvm addon attach`. `kvm run` / `doctor` auto-attach it once if QEMU
is missing. The add-on is built against the full Debian trixie live base; a mini base may miss base
libraries it expects.

The release zip ships the add-on at exactly that path (version-pinned to the bundle); the release
page also carries it standalone as `omloader-kvm-<version>.sqfs` if you only want to update the
add-on.

## Not in the MVP (planned later)

- macOS support, GPU passthrough (`vfio`), TPM (needed for Windows 11), hugepages, hot snapshots,
  SMB host sharing, port tables keyed beyond the current machine, a `kvm` section in `sources.yaml`
  (the lxd-vm catalog already covers the Linux cloud disks; this would matter for Windows/BSD disk
  catalogs).
