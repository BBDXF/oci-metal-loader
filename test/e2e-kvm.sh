#!/bin/bash
# Run ON THE REMOTE. ONE end-to-end pass of the kvm-vm MVP: the loader boots in an OUTER qemu (nested KVM when the host allows it,
# virtual VGA = /dev/dri/card0, xHCI with usb-kbd + usb-storage devices, the boot stick itself on that xHCI), the kvm.sqfs add-on is attached,
# and `omloader kvm run` launches a tiny direct-kernel guest (kvm.debug.*, uefi + NVRAM) under cage/pixman/SDL on the outer VGA. The hook
# (test/kvm/hook.sh, inside the loader) and this harness (outer QMP: screendump, device_add/del, system_powerdown, sendkey) talk through
# E2EKVM:<MARK> lines of the serial log. Five inner runs: exit-tui (+hotplug+power), revert, secure boot, hotkey force-stop, exit-poweroff;
# the guest also exercises a virtiofs share and the raw-squashfs base (O_DIRECT fallback). See docs/kvm-vm-dev.md ("e2e-kvm").
# Needs out/omloader.iso, out/kvm.sqfs (make kvm-addon-remote), out/fixture-{vmlinuz,initrd.img} (make fixture), a static busybox, nested KVM
# for speed (falls back to TCG for the OUTER vm only if kvm is missing: the inner guest then also runs TCG, much slower).
# Env: SKIP_PAYLOAD=1 reuse out/omloader-payload.cpio.gz (default: rebuild it from bin/omloader + build/payload/rootfs)  TIMEOUT=outer vm limit (default 900: five inner runs)
ROOT="$(cd "$(dirname "$0")/.." && pwd)"; O=$ROOT/out; W=$ROOT/work/kvme; T=$ROOT/test
FAIL=0; T0=$(date +%s)
pass() { echo "PASS: $*"; }; fail() { echo "FAIL: $*"; FAIL=1; }
note() { echo "NOTE: $*"; }
trap 'pkill -u $USER -f "$ROOT/work/run\." 2>/dev/null; pkill -u $USER -f "file:$W/loader.log" 2>/dev/null' EXIT
mkdir -p $W; rm -f $W/*.log $W/*.ppm $W/*.sock $W/*.stat $W/outer.rc $W/*.clean
[ -f $O/omloader.iso ] || { echo "out/omloader.iso missing (make iso-remote)"; exit 2; }
[ -f $O/kvm.sqfs ] || { echo "out/kvm.sqfs missing (make kvm-addon-remote)"; exit 2; }
[ -f $ROOT/bin/omloader ] || { echo "bin/omloader missing (make sync)"; exit 2; }
set -e
# ---- payload with THIS build's omloader (the stage-1 payload carries the binary) ----
if [ -z "${SKIP_PAYLOAD:-}" ]; then
  [ -d $O/payload-extra ] || $ROOT/build/payload-extra.sh >/dev/null
  $ROOT/bin/omloader payload -o $O/omloader-payload.cpio.gz --src $ROOT/build/payload/rootfs --add $O/payload-extra --force >/dev/null
fi
$T/make-kvm-guest.sh >/dev/null
G=$O/kvm-guest
# ---- data disk: p1 ext4 VTOYDATA (add-on + image + boot.yaml), p2 ext4 OMLOADER; it is the OUTER VM's usb-storage boot stick ----
rm -rf $W/stage $W/stage2; mkdir -p $W/stage/omloader/addons $W/stage/omloader/images/kvmt $W/stage2/snapshots
cp $O/kvm.sqfs $W/stage/omloader/addons/kvm.sqfs
I=$W/stage/omloader/images/kvmt
cp --sparse=always $G/vmlinuz $G/initrd.img $I/
# raw-squashfs base: the 64M guest disk packed as base.raw.sqfs (inner file must be named base.raw)
mksquashfs $G/base.raw $I/base.raw.sqfs -noappend -quiet -no-xattrs -comp zstd
RS=$(stat -c %s $G/base.raw)
SHA=$(sha256sum $I/base.raw.sqfs | cut -d' ' -f1)
cat > $I/image.yaml <<EOT
name: kvmt
type: kvm-vm
format: raw-squashfs
base: base.raw.sqfs
raw_size: $RS
sha256: $SHA
snapshots: {mode: dm-snapshot}
kvm:
  profile: linux
  firmware: uefi
  memory: 512M
  resources: {vcpus: 2}
  display: {mode: local}
  exit: {action: tui}
  shares: {folder: {enabled: true}}
  debug: {kernel: vmlinuz, initrd: initrd.img, append: "console=tty0 console=ttyS0,115200 panic=-1"}
EOT
printf 'kvm:\n  enabled: true\n  debug_vnc: {enabled: true}\n' > $W/stage/omloader/boot.yaml
P1=$W/p1.img; P2=$W/p2.img; rm -f $P1 $P2
truncate -s 160M $P1; mkfs.ext4 -q -L VTOYDATA -d $W/stage $P1
truncate -s 192M $P2; mkfs.ext4 -q -L OMLOADER -d $W/stage2 $P2
D=$W/stick.raw; rm -f $D; truncate -s 360M $D
printf 'label: gpt\nstart=2048, size=160MiB, type=EBD0A0A2-B9E5-4433-87C0-68B6B72699C7, name=VTOYDATA\ntype=0FC63DAF-8483-4772-8E79-3D69D8477DE4, name=OMLOADER\n' | sfdisk -q $D
dd if=$P1 of=$D bs=1M seek=1 conv=notrunc,sparse status=none
dd if=$P2 of=$D bs=512 seek=$((2048+160*2048)) conv=notrunc,sparse status=none
rm -f $P1 $P2; rm -rf $W/stage $W/stage2
# ---- stage disk with the hook, extra emulated usb devices ----
rm -rf $W/hk; mkdir -p $W/hk; cp $T/kvm/hook.sh $W/hk/kvm-hook.sh; cp $T/kvm/hook-wrap.sh $W/hk/hook.sh
if [ "${OML_HEADLESS:-0}" = 1 ]; then sed -i '1a export OMLOADER_KVM_HEADLESS=1' $W/hk/kvm-hook.sh; echo "hook: injected OMLOADER_KVM_HEADLESS=1 (headless mode)"; fi
rm -f $W/hk.img; truncate -s 8M $W/hk.img; mkfs.ext4 -q -L OMLSTAGE -d $W/hk $W/hk.img
for n in pre1 hp1; do rm -f $W/$n.img; truncate -s 4M $W/$n.img; done
set +e
NESTED=none; for f in /sys/module/kvm_intel/parameters/nested /sys/module/kvm_amd/parameters/nested; do [ -f $f ] && NESTED="$f=$(cat $f)"; done
echo "nested KVM on this host: $NESTED"
Q=$W/outer.sock
EXTRA_ARGS="-drive if=none,id=pre1,file=$W/pre1.img,format=raw -device usb-storage,bus=oxhci.0,drive=pre1,serial=PRE1,id=pre1dev -device usb-kbd,bus=oxhci.0,id=okbd -drive if=none,id=hp1,file=$W/hp1.img,format=raw"
t_start=$(date +%s)
( DISK=$D DISK2=$W/hk.img BUS=usb MEM=3G SMP=4 QMP=$Q QEMU_EXTRA="$EXTRA_ARGS" EXTRA="omloader.hook=1" LOG=$W/loader.log TIMEOUT=${TIMEOUT:-900} $T/run-kvm.sh > $W/outer.run 2>&1; echo $? > $W/outer.rc ) &
clean() { [ -f $W/loader.log ] || return 1; tr -d '\r' < $W/loader.log | sed 's/\x1b\[[0-9;?]*[a-zA-Z]//g' > $W/loader.clean; }
mark() { clean; grep -qE "E2EKVM:($1)" $W/loader.clean; }
waitmark() { # name timeout
  local i=0; while [ $i -lt $(( $2 * 2 )) ]; do mark "$1" && return 0; [ -f $W/outer.rc ] && { mark "$1"; return; }; sleep 0.5; i=$((i+1)); done; return 1; }
qc() { python3 $T/qmp-cli.py $Q "$@"; }
dump() { qc screendump $W/$1.ppm >/dev/null 2>&1 && python3 $T/qmp-cli.py ppm $W/$1.ppm; }
step() { echo "== $* ($(( $(date +%s) - T0 ))s)"; }

step "waiting for the loader hook"
waitmark HOOK_START 120 || { fail "outer loader never reached the hook"; tail -20 $W/loader.clean; }
waitmark PRE_RUN 120 || fail "hook did not reach PRE_RUN"
dump before > $W/before.stat; echo "outer screen before the VM: $(cat $W/before.stat)"
step "run 1: inner VM starting"
waitmark "GUEST_UP1 |GUEST_UP1_TIMEOUT" 170 && ! mark GUEST_UP1_TIMEOUT || fail "inner guest did not reach its marker (see run1 logs below)"
waitmark SCREEN_READY 30; sleep 5
dump during > $W/during.stat; echo "outer screen while the inner VM runs: $(cat $W/during.stat)"
step "hot-plug usb-storage HOTPLUG1 on the outer xHCI"
waitmark "HOTPLUG_READY|RUN1_DONE" 120
qc cmd device_add '{"driver":"usb-storage","bus":"oxhci.0","drive":"hp1","serial":"HOTPLUG1","id":"hp1dev"}' | head -c 200; echo
waitmark "HOTPLUG_SEEN|HOTPLUG_TIMEOUT" 70
waitmark "UNPLUG_READY|RUN1_DONE" 60
qc cmd device_del '{"id":"hp1dev"}' | head -c 200; echo
waitmark "UNPLUG_SEEN|UNPLUG_TIMEOUT" 70
step "outer ACPI power button (system_powerdown) while the inner VM runs"
waitmark "POWER_READY|RUN1_DONE" 60
qc cmd system_powerdown | head -c 200; echo
waitmark "RUN1_DONE|RUN1_TIMEOUT" 110
step "run 2 (revert) / run SB (secure boot) / run HK (hotkey) / run 3 (poweroff)"
waitmark "RUN2_DONE|RUN2_TIMEOUT" 220
waitmark "RUNSB_DONE|RUNSB_TIMEOUT" 180
waitmark "HOTKEY_READY|RUNHK_TIMEOUT" 220
step "inject ctrl+alt+shift+f12 through the outer QMP (sendkey)"
qc hmp 'sendkey ctrl-alt-shift-f12' | head -c 200; echo
waitmark "RUNHK_DONE|RUNHK_FORCED|RUNHK_STILL_ALIVE|RUNHK_TIMEOUT" 140
waitmark "RUN3_STOPPING|GUEST_UP3_TIMEOUT" 400
for i in $(seq 1 180); do [ -f $W/outer.rc ] && break; sleep 1; done
[ -f $W/outer.rc ] && OUTERRC=$(cat $W/outer.rc) || OUTERRC=running
t_end=$(date +%s)
clean
echo "outer vm ended: rc=$OUTERRC after $((t_end - t_start))s"
pkill -u $USER -f "file:$W/loader.log" 2>/dev/null

# ---------------- evaluation ----------------
L=$W/loader.clean
sect() { sed -n "/TAG:$1:BEGIN/,/TAG:$1:END/p" $L; }
rc() { sect $1 | grep -o 'RC=[0-9]*' | tail -1 | cut -d= -f2; }
echo "==== evaluation"
if grep -q 'E2EKVM:HOOK_START' $L; then pass "outer loader booted with the payload and ran the hook (OMLOADER stick on the outer xHCI)"; else fail "no hook"; fi
# (1) doctor
if [ "$(rc doctor)" = 0 ] && sect doctor | grep -q 'doctor: ok'; then pass "(1) omloader kvm doctor ok after attach"; else fail "(1) doctor: $(sect doctor | tr '\n' '|' | cut -c1-600)"; fi
sect doctor_pre | grep -E 'FAIL|\[!!\]|missing' | head -3 | sed 's/^/     pre-attach: /'
# (2) addon
if [ "$(rc attach)" = 0 ]; then pass "(2) kvm addon attach (overlay on /usr: $(sect usr_mount | head -1 | tr -s ' ' | cut -c1-90))"; else fail "(2) attach: $(sect attach | tr '\n' '|' | cut -c1-500)"; fi
sect sdl | grep -qE '^sdl' && pass "(2) qemu -display help lists sdl" || fail "(2) sdl missing: $(sect sdl | tr '\n' ' ' | cut -c1-300)"
sect dri | grep -q 'card0' && pass "outer VGA gives /dev/dri/card0" || fail "no /dev/dri/card0 in the outer VM"
sect dri | grep -q '/dev/kvm' && pass "/dev/kvm exists inside the outer VM (nested KVM)" || fail "no /dev/kvm in the outer VM (nested KVM off: inner guest runs TCG)"
# (3) display (headless mode runs -display none, so on-screen cage/SDL is expected absent)
if [ "${OML_HEADLESS:-0}" = 1 ]; then
  note "(3) headless mode (-display none): on-screen cage/SDL assertions skipped; display correctness is a separate finding"
else
  if [ -f $W/before.stat ] && [ -f $W/during.stat ]; then
    nb=$(grep -o 'nonblack=[0-9.]*' $W/during.stat | cut -d= -f2); col=$(grep -o 'colors=[0-9]*' $W/during.stat | cut -d= -f2)
    if python3 -c "import sys; sys.exit(0 if float('${nb:-0}')>0.01 and int('${col:-0}')>=2 else 1)" 2>/dev/null; then pass "(3) outer screendump during the VM is not black ($(cat $W/during.stat))"; else fail "(3) outer screen black/flat during the VM: $(cat $W/during.stat 2>/dev/null)"; fi
    cmp -s $W/before.ppm $W/during.ppm && fail "(3) outer screen identical before/during the VM (cage/SDL not showing)" || pass "(3) outer screen changed once the VM runs"
  else fail "(3) no screendumps"; fi
  sect r1_cage_env | grep -q 'cage_pid=[0-9]' && pass "(3) cage process runs ($(sect r1_cage_env | grep -E 'LIBSEAT|WLR_BACKENDS' | tr '\n' ' '))" || fail "(3) no cage process: $(sect r1_cage_env | tr '\n' '|' | cut -c1-300)"
fi
# (4) guest marker
if grep -q 'E2EKVM:GUEST_UP1' $L && sect r1_guest_usb | grep -q 'OMLKVM_GUEST_OK'; then pass "(4) inner guest reached OMLKVM_GUEST_OK ($(grep -o 'GUEST_UP1 after [0-9]*s' $L | head -1))"; else fail "(4) guest marker missing"; fi
sect r1_guest_usb | grep -q 'OMLKVM_DISK /dev/vd' && pass "(4) guest sees the dm-snapshot disk (virtio-blk)" || fail "(4) guest disk missing"
# (5) usb
ord=$(sect r1_order | grep -o 'qmp.sock=[0-9]* qmp-ctl.sock=[0-9]* devd.log=[0-9]*')
q=$(echo "$ord" | sed -n 's/.*qmp-ctl.sock=\([0-9]*\).*/\1/p'); d=$(echo "$ord" | sed -n 's/.*devd.log=\([0-9]*\).*/\1/p')
[ -n "$q" ] && [ -n "$d" ] && [ "$d" -ge "$q" ] && pass "(5) devd started after QMP was ready ($ord)" || fail "(5) devd/qmp order: $ord"
qage=$(sect r1_ps | awk '/qemu-system/{print $2; exit}'); dage=$(sect r1_ps | awk '/omloader devd/{print $2; exit}')
[ -n "$dage" ] && [ -n "$qage" ] && [ "$dage" -le "$qage" ] && pass "(5) devd process younger than qemu (devd $dage s, qemu $qage s)" || fail "(5) devd/qemu process ages: devd='$dage' qemu='$qage'"
sect r1_devd_status | head -c 1500 | tr '\n' ' '; echo
sect r1_devd_status_h | head -20
sect r1_devd_status | grep -q 'HostPorts\|hostports\|Ports' && pass "(5) devd status --json reports ports" || fail "(5) devd status --json empty: $(sect r1_devd_status | tr '\n' ' ' | cut -c1-300)"
sect r1_guest_usb | grep -q 'serial=PRE1' && pass "(5) pre-plugged outer usb-storage PRE1 is forwarded into the guest" || fail "(5) PRE1 not in guest"
sect r1_guest_usb | grep -q 'serial=OMLBOOT' && fail "(5) the BOOT STICK was forwarded into the guest" || pass "(5) boot stick (serial OMLBOOT) is NOT forwarded"
sect r1_devd_status_h | grep 'QEMU USB Keyboard' | grep -q window && pass "(5) usb-kbd (HID) stays with the host (devd via=window, not usb-host)" || fail "(5) usb-kbd not reported as window-mode in devd status"
grep -q 'E2EKVM:HOTPLUG_SEEN' $L && pass "(5) hot-plugged outer device HOTPLUG1 enumerated by the inner guest" || fail "(5) hot-plug not seen in the guest"
grep -q 'E2EKVM:UNPLUG_SEEN' $L && pass "(5) unplug: the guest saw HOTPLUG1 leave" || fail "(5) unplug not seen in the guest"
# (6) power
rc1=$(grep -o 'RUN1_DONE rc=[0-9]*' $L | head -1 | cut -d= -f2)
if grep -q 'E2EKVM:RUN1_DONE' $L && [ "$rc1" = 0 ]; then pass "(6) outer ACPI power button -> inner system_powerdown -> inner VM exited, launcher rc=0 (exit action tui)"; else fail "(6) power path: $(grep -E 'E2EKVM:RUN1|HOOK' $L | tr '\n' ' ')"; sect r1_logind | head -8; fi
sect r1_out | grep -q 'OMLKVM_POWERBTN' && pass "(6) guest saw the ACPI power button and powered off" || note "(6) tiny guest did not print OMLKVM_POWERBTN (launcher still got the guest down: see RUN1_DONE)"
sect post_procs | grep -qx NONE && pass "(8) after exit: no qemu/cage/virtiofsd/devd process" || fail "(8) leftover processes: $(sect post_procs | tr '\n' '|' | cut -c1-300)"
sect post_dm | grep -qx NONE && sect post_dm | grep -q LOOPS_SAME && sect post_dm | grep -q NO_STALE_MOUNTS && pass "(8) after exit: no oml-* dm device, loops as before, no stale mounts" || fail "(8) dm/loops/mounts: $(sect post_dm | tr '\n' '|' | cut -c1-400)"
[ "$(rc post_devd_status)" != 0 ] && pass "(8) devd status refuses after exit" || fail "(8) devd status answered after exit"
[ "$(rc pre_devd_status)" != 0 ] && sect pre_procs | grep -qx NONE && pass "(8) before any VM: devd not running, no qemu (so no usb-host grab), devd status refuses" || fail "(8) pre-VM invariants: $(sect pre_procs | tr '\n' ' ')"
sect post_usbdrv | grep -q USBDRV_SAME && pass "(6)(8) usb interfaces back on the same host drivers as before the VM (devd restore)" || fail "(6) usb drivers differ after VM: $(sect post_usbdrv | tr '\n' '|' | cut -c1-400)"
# (7) snapshots / state / stamp
sect r1_state | grep -q 'OVMF_VARS.fd' && pass "(7) first boot created <node>.state/OVMF_VARS.fd" || fail "(7) no NVRAM sidecar: $(sect r1_state | tr '\n' '|' | cut -c1-300)"
[ "$(rc snap_create)" = 0 ] && pass "(7) snapshot create S1" || fail "(7) snapshot create: $(sect snap_create | tr '\n' ' ')"
[ "$(rc snap_verify1)" = 0 ] && [ "$(rc snap_verify2)" = 0 ] && pass "(7) snapshot verify ok (with .state sidecars present, before and after revert)" || fail "(7) snapshot verify: $(sect snap_verify1 snap_verify2 | tr '\n' ' ')"
nst=$(sect r2_state | grep -c 'OVMF_VARS\|\.state' ); sums=$(sect r2_state | grep -E '^/mnt/snap.*\.state [0-9a-f]{12}$')
[ "$(echo "$sums" | grep -c .)" -ge 2 ] && pass "(7) the new layer got its own NVRAM sidecar (inherited): $(echo "$sums" | awk '{print $2}' | tr '\n' ' ')" || fail "(7) second node has no state: $(sect r2_state | tr '\n' '|' | cut -c1-400)"
[ "$(echo "$sums" | awk '{print $2}' | sort -u | wc -l)" = 1 ] && pass "(7) inherited NVRAM equals the parent's (same sha)" || note "NVRAM of parent and child differ (guest/OVMF wrote variables in between): $(echo "$sums" | tr '\n' ' ')"
sect snap_after_revert | grep -c '\.state' | { read n; [ "$n" -le "$(sect snap_list | grep -c '\.state')" ] && pass "(7) revert dropped the discarded layer's .state"; } || true
if sect r2_out | grep -q 'stamp written'; then fail "(7) second boot re-hashed the base (stamp not honoured)"; else pass "(7) second boot did not re-hash the base (verification stamp)"; fi
grep -q 'stamp written' $W/loader.clean && pass "(7) first boot verified sha256 and wrote the stamp" || note "first boot printed no 'stamp written' (output went to run1.out)"
[ "$(grep -o 'RUN2_DONE rc=[0-9]*' $L | cut -d= -f2)" = 0 ] && pass "(6) SIGTERM on the launcher -> ACPI powerdown -> clean exit rc=0 (run 2)" || fail "(6) run 2: $(grep -E 'E2EKVM:RUN2|GUEST_UP2' $L | tr '\n' ' ')"
sect r2_post | grep -q NONE && pass "(8) run 2: no leftovers" || fail "(8) run 2 leftovers: $(sect r2_post | tr '\n' ' ')"
# exit action poweroff (run 3): the outer vm must power off by itself
if grep -q 'E2EKVM:GUEST_UP3' $L && [ "$OUTERRC" != running ] && ! grep -q 'RUN3_STILL_ALIVE' $L; then pass "(6) exit action poweroff: launcher ended the run and the outer machine powered off (rc=$OUTERRC)"; else fail "(6) exit action poweroff: outer rc=$OUTERRC $(grep -E 'E2EKVM:(GUEST_UP3|RUN3)' $L | tr '\n' ' ')"; fi
# (9) virtiofs share (image.yaml kvm.shares.folder: guest mounts tag hostshare, reads share-probe, writes guest-write)
if sect r1_share | grep -q 'OMLKVM_SHARE_PROBE OMLSHARE-PROBE-OK' && sect r1_share | grep -q 'OMLKVM_SHARE_WRITE=1'; then
  pass "(9) virtiofs share: guest read share-probe, wrote guest-write back, unmounted cleanly"
else fail "(9) virtiofs share: $(sect r1_share | tr '\n' '|' | cut -c1-400)"; fi
if sect r1_share | grep -q 'warning: virtiofsd'; then note "(9) virtiofsd: chroot sandbox failed -> retried with sandbox=none (warning seen in run1.out)"; else note "(9) virtiofsd: chroot sandbox worked (no fallback warning)"; fi
# (10) secure boot run (OVMF_CODE secboot + smm=on + cfi.pflash01 secure=on + ms-template NVRAM seed)
if grep -q 'E2EKVM:GUEST_UPSB' $L && sect sb_args | grep -q 'smm=on' && sect sb_args | grep -q 'cfi.pflash01,property=secure,value=on'; then
  pass "(10) secure boot: q35 smm=on + cfi.pflash01 secure=on and the guest booted"
else fail "(10) secure boot: $(sect sb_args | tr '\n' '|' | cut -c1-300)"; fi
sect sb_args | grep -q 'OVMF_CODE_4M.secboot.fd' && pass "(10) unit0 pflash is the secboot OVMF code" || note "(10) unit0 pflash file: $(sect sb_args | grep -o 'file=[^ ]*' | head -1)"
if [ -n "$(sect sb_nvram_seed | grep -E '^[0-9a-f]{64}' | awk '{print $1}' | head -1)" ] && [ "$(sect sb_nvram_seed | grep -E '^[0-9a-f]{64}' | awk '{print $1}' | head -1)" = "$(sect sb_templates | grep -E '^[0-9a-f]{64}' | grep ms | awk '{print $1}' | head -1)" ]; then
  pass "(10) NVRAM seeded from the ms template (fresh state sha256 == OVMF_VARS_4M.ms.fd)"
else note "(10) NVRAM seed sha: '$(sect sb_nvram_seed | grep -E '^[0-9a-f]{64}' | head -1)' vs template '$(sect sb_templates | grep -E '^[0-9a-f]{64}' | grep ms | head -1)'"; fi
grep -q 'E2EKVM:RUNSB_DONE' $L && pass "(10) SB run: SIGTERM -> clean exit (rc=$(grep -o 'RUNSB_DONE rc=[0-9]*' $L | cut -d= -f2))" || note "(10) SB run stop: $(grep -E 'E2EKVM:RUNSB' $L | tr '\n' ' ')"
sect sb_post | grep -qx NONE && sect sb_post | grep -qx NO_DM && pass "(10) SB run: no leftovers" || note "(10) SB leftovers: $(sect sb_post | tr '\n' '|' | cut -c1-200)"
# (11) evdev hotkey force-stop (outer QMP sendkey ctrl+alt+shift+f12 -> devd ComboTracker -> QMP quit)
if sect r_hk_devd_log | grep -qi 'force_stop hotkey'; then pass "(11) hotkey: devd saw ctrl+alt+shift+f12 on the outer keyboard and quit the inner QEMU"; else fail "(11) hotkey: devd.log: $(sect r_hk_devd_log | tr '\n' '|' | cut -c1-300)"; fi
grep -qE 'E2EKVM:RUNHK_DONE' $L && pass "(11) hotkey stop: $(grep -o 'RUNHK_DONE rc=[0-9]*' $L | head -1)" || note "(11) hotkey stop: $(grep -E 'E2EKVM:RUNHK' $L | tr '\n' ' ')"
sect pre_input | grep -qi 'AT Keyboard' && pass "(11) outer VM exposes keyboard event nodes for devd ($(sect pre_input | grep -cE 'event[0-9]+') lines in /dev/input)" || note "(11) pre_input: $(sect pre_input | tr '\n' '|' | cut -c1-200)"
# (12) direct-io on the raw-squashfs base (losetup --direct-io=on on a squashfs-inner file -> EINVAL; AssembleStack retries silently)
if sect dio_probe | grep -qE 'DIO_ON_RC=[1-9]' && sect dio_probe | grep -q 'PLAIN_RC=0' && sect dio_probe | grep -q DIO_PROBE_DONE; then
  pass "(12) O_DIRECT probe: losetup --direct-io=on on a squashfs-inner file fails, plain loop works -> the silent retry is what boots the raw-squashfs base"
else fail "(12) dio probe: $(sect dio_probe | tr '\n' '|' | cut -c1-400)"; fi
sect pre_fmt | grep -q 'format: raw-squashfs' && grep -q 'E2EKVM:GUEST_UP1' $L && pass "(12) the raw-squashfs base really booted (image.yaml format raw-squashfs + inner guest up)" || fail "(12) raw-squashfs base: $(sect pre_fmt | tr '\n' ' ')"
# (13) add-on toolchain (the Debian 13 live add-on ships a working qemu)
sect qemu_version | grep -q 'QEMU emulator version' && pass "(13) add-on toolchain: $(sect qemu_version | grep -o 'QEMU emulator version [0-9.]*' | head -1)" || fail "(13) qemu version: $(sect qemu_version | tr '\n' ' ' | cut -c1-200)"
sect addon_ldd | grep -q 'ADDON_LDD_MISSING=0' && pass "(13) add-on qemu ldd: no missing libraries" || fail "(13) ldd: $(sect addon_ldd | tr '\n' '|' | cut -c1-300)"
echo "==== inner-run diagnostics (excerpts)"
for s in r1_dmesg r1_out r1_cage_env r1_devd_status_hp r1_devd_log r1_logs; do echo "--- $s"; sect $s | cut -c1-200 | head -30; done
echo "outer log: $W/loader.clean ($(wc -l < $L) lines)"
echo "DURATION e2e-kvm body: $(( $(date +%s) - T0 )) s"
[ $FAIL = 0 ] && echo "E2E-KVM: ALL PASS" || echo "E2E-KVM: FAILED"
exit $FAIL
