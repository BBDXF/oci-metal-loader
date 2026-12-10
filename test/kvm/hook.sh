#!/bin/bash
# Runs INSIDE the outer loader VM (omloader.hook=1 -> /mnt/stage/hook.sh -> this file). Talks to the harness (test/e2e-kvm.sh) only through
# the serial log: "E2EKVM:<MARK>" lines (the harness then acts through the OUTER qmp: screendump/device_add/device_del/system_powerdown) and
# "TAG:<name>:BEGIN/RC=/END" sections with command output. Everything the inner VM does is real: cage+DRM on the outer VGA, devd, QEMU.
export PATH=/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
unset DM_DISABLE_UDEV   # autoboot.service sets it; a normal shell/TUI session does not have it
E=/run/e2e; RUN=/run/omloader/kvm/kvmt; IMG=/mnt/images/omloader/images/kvmt; SNAP=/mnt/snap/snapshots/kvmt
S="--root /mnt/snap/snapshots --images-root /mnt/images/omloader/images"
KR="--images-root /mnt/images/omloader/images --snap-root /mnt/snap/snapshots -c /mnt/images/omloader/boot.yaml"
mkdir -p $E
m() { echo "E2EKVM:$*"; }
t() { local n=$1; shift; echo "TAG:$n:BEGIN"; "$@" 2>&1; echo "TAG:$n:RC=$?"; echo "TAG:$n:END"; }
tsh() { local n=$1; shift; t $n bash -c "$*"; }
usbdrv() { for i in /sys/bus/usb/devices/*:*; do [ -e $i ] && echo "${i##*/} $(basename "$(readlink $i/driver 2>/dev/null)")"; done | sort; }
procs() { pgrep -af 'qemu-system|(^|/)cage( |$)|virtiofsd|omloader devd' | grep -v pgrep; }
waitfor() { # file regex seconds [abort-file: give up as soon as it exists]
  local i=0; while [ $i -lt $3 ]; do grep -qE "$2" $1 2>/dev/null && return 0; [ -n "$4" ] && [ -f "$4" ] && return 1; sleep 1; i=$((i+1)); done; return 1; }
# start `omloader kvm run` the way the TUI/a shell does: as a child owning the console VT (cage needs a VT for its DRM session).
# OML_VT=none runs it detached instead (diagnostics only).
startvm() { # tag [args...]
  local tag=$1; shift
  rm -f $E/$tag.rc $E/$tag.out
  : > $E/$tag.out
  cat > $E/$tag.sh <<SH
#!/bin/bash
export PATH=$PATH
${OMLOADER_KVM_HEADLESS:+export OMLOADER_KVM_HEADLESS=$OMLOADER_KVM_HEADLESS}
omloader kvm run kvmt $KR $* > $E/$tag.out 2>&1
echo \$? > $E/$tag.rc
SH
  chmod +x $E/$tag.sh
  if [ "${OML_VT:-1}" = none ]; then $E/$tag.sh < /dev/null & else openvt -c 1 -f -w -- $E/$tag.sh > $E/$tag.openvt 2>&1 & fi
}
guestwait() { local i=0; while [ $i -lt ${2:-120} ]; do grep -q OMLKVM_GUEST_OK $E/$1.out 2>/dev/null && return 0; [ -f $E/$1.rc ] && return 1; sleep 1; i=$((i+1)); done; return 1; }

m HOOK_START
t doctor_pre omloader kvm doctor
t attach omloader kvm addon attach
t addon_status omloader kvm addon status
tsh usr_mount 'findmnt -n -o TARGET,FSTYPE,OPTIONS /usr | head -3; findmnt -n -o TARGET,FSTYPE / | head -1'
tsh sdl 'qemu-system-x86_64 -display help; command -v cage qemu-system-x86_64'
t doctor omloader kvm doctor
tsh dri 'ls -l /dev/dri/ /dev/kvm; cat /sys/class/drm/card*/device/driver/../../uevent 2>/dev/null | head -0; ls /sys/class/drm/'
tsh qemu_version 'qemu-system-x86_64 --version | head -2; command -v qemu-system-x86_64'
tsh addon_ldd 'Q=$(command -v qemu-system-x86_64); echo "bin=$Q"; echo "ADDON_LDD_MISSING=$(ldd "$Q" 2>&1 | grep -c "not found")"; ldd "$Q" 2>&1 | grep "not found" | head -3'
tsh plan_dry "omloader kvm run kvmt $KR --dry-run | cut -c1-230"
# ---- invariants before any VM ----
tsh pre_procs 'procs() { pgrep -af "qemu-system|(^|/)cage( |$)|virtiofsd|omloader devd" | grep -v pgrep; }; procs || echo NONE'
t pre_devd_status omloader devd status --name kvmt
usbdrv > $E/usbdrv.before; losetup -a | sort > $E/loops.before; dmsetup ls 2>&1 | sort > $E/dm.before
tsh pre_usbdrv "cat $E/usbdrv.before"
tsh pre_loops "cat $E/loops.before; echo ---; cat $E/dm.before"
# ---- direct-io probe: a file inside a squashfs mount refuses O_DIRECT (EINVAL) -> the silent
#      retry in boot.AssembleStack is the only way a raw-squashfs base can loop-attach.
#      Uses the image's own base.raw.sqfs (no mksquashfs needed inside the loader). ----
tsh dio_probe "M=/run/e2e/diom; rm -rf \$M; mkdir -p \$M
mount -o loop,ro $IMG/base.raw.sqfs \$M || echo DIO_PROBE_MOUNT_FAIL
echo '--- losetup -r --direct-io=on on the squashfs-inner file (must fail):'
losetup -r -f --show --direct-io=on \$M/base.raw; echo \"DIO_ON_RC=\$?\"
echo '--- plain losetup on the same file (must work):'
L=\$(losetup -r -f --show \$M/base.raw); echo \"PLAIN_RC=\$?\"
[ -n \"\$L\" ] && losetup -d \"\$L\"
# cleanup: a plain umount can leave the mount busy (the loop on the inner file); lazy-umount
# and then detach every loop still referencing the probe paths, or post_dm flags the leak
umount \$M 2>/dev/null || umount -l \$M 2>/dev/null
sleep 1
losetup -a 2>/dev/null | grep -E \"$IMG/base.raw.sqfs|\$M/\" | cut -d: -f1 | while read -r d; do losetup -d \"\$d\" 2>/dev/null; done
rmdir \$M 2>/dev/null
echo DIO_PROBE_DONE"
# ---- input topology (the hotkey path): devd watches the keyboard event nodes of the LIVE loader system ----
tsh pre_input "grep -B1 -A4 -iE 'Keyboard|Power Button' /proc/bus/input/devices | grep -E 'Name:|Handlers:'; echo ---; ls -l /dev/input/ | head -12"
# ---- virtiofs share dir + probe file (the guest reads it and writes guest-write back) ----
mkdir -p /mnt/images/omloader/share && echo OMLSHARE-PROBE-OK > /mnt/images/omloader/share/share-probe
tsh pre_fmt "grep -E 'format:|raw_size:|shares:|secure_boot' $IMG/image.yaml"
m PRE_RUN
sleep 3

# ================= run 1: exit action tui, uefi + NVRAM =================
T0=$(date +%s)
startvm run1
if guestwait run1 150; then m "GUEST_UP1 after $(( $(date +%s) - T0 ))s"; else m GUEST_UP1_TIMEOUT; fi
tsh r1_ps 'ps -eo pid,etimes,args | grep -E "qemu-system|cage|omloader devd|kvm run" | grep -v grep | cut -c1-150'
tsh r1_order "echo qmp.sock=\$(stat -c %W $RUN/qmp.sock) qmp-ctl.sock=\$(stat -c %W $RUN/qmp-ctl.sock) devd.log=\$(stat -c %W $RUN/devd.log); ls -l --time-style=full-iso $RUN | cut -c1-120"
tsh r1_cage_env "p=\$(pgrep -x cage | head -1); echo cage_pid=\$p; tr '\\0' '\\n' < /proc/\$p/environ | grep -E 'XDG|LIBSEAT|WLR|SDL'; ls -l /proc/\$p/fd | grep -E 'dri|tty|input' | head; cat /sys/class/tty/tty0/active"
m SCREEN_READY
sleep 10
t r1_devd_status omloader devd status --json --run-dir $RUN
t r1_devd_status_h omloader devd status --run-dir $RUN
tsh r1_host_usb "lsusb 2>/dev/null || for d in /sys/bus/usb/devices/*; do [ -f \$d/idVendor ] && echo \${d##*/} \$(cat \$d/idVendor):\$(cat \$d/idProduct) \$(cat \$d/serial 2>/dev/null) \$(cat \$d/speed); done"
tsh r1_host_drv "$(declare -f usbdrv); usbdrv"
tsh r1_guest_usb "grep -E 'OMLKVM_(USB|DISK|FB0|GUEST)' $E/run1.out"
tsh r1_logind 'systemctl show -p HandlePowerKey systemd-logind 2>/dev/null; loginctl show-session 2>&1 | head -0; grep -rE "^HandlePowerKey" /etc/systemd/logind.conf /etc/systemd/logind.conf.d 2>/dev/null; echo; systemd-inhibit --list --no-pager 2>&1 | head'
tsh r1_state "ls -la $SNAP $SNAP/*.state 2>&1; cat $SNAP/tree.json 2>/dev/null | head -30; ls -la $SNAP/base.verified"
tsh r1_dm 'dmsetup table 2>&1 | grep oml- ; losetup -a -l | cut -c1-160; ls /sys/class/input | head -0; grep -c . /proc/bus/input/devices'
tsh r1_qemu_args "tr '\\0' ' ' < /proc/\$(cat $RUN/qemu.pid)/cmdline | fold -w 200"
m HOTPLUG_READY
if waitfor $E/run1.out 'OMLKVM_USB .*serial=HOTPLUG1' 50 $E/run1.rc; then m HOTPLUG_SEEN; else m HOTPLUG_TIMEOUT; fi
t r1_devd_status_hp omloader devd status --run-dir $RUN
tsh r1_guest_usb2 "grep -E 'OMLKVM_USB' $E/run1.out"
m UNPLUG_READY
if waitfor $E/run1.out 'OMLKVM_USB_GONE .*serial=HOTPLUG1' 50 $E/run1.rc; then m UNPLUG_SEEN; else m UNPLUG_TIMEOUT; fi
tsh r1_devd_log "tail -30 $RUN/devd.log"
tsh r1_pb 'grep -B1 -A5 "Power Button" /proc/bus/input/devices | head -12; for p in $(pgrep -f "omloader kvm run"); do echo pid $p; ls -l /proc/$p/fd | grep -c input; done'
tsh r1_share "grep -E 'OMLKVM_SHARE' $E/run1.out; echo ---guest-write---; cat /mnt/images/omloader/share/guest-write 2>&1; echo ---vfs---; ls -la $RUN/virtiofsd.sock 2>&1; tail -3 $RUN/virtiofsd.log 2>/dev/null; grep -i 'warning: virtiofsd' $E/run1.out | head -2"
m POWER_READY   # harness: outer QMP system_powerdown (the ACPI power button of the OUTER machine)
if waitfor $E/run1.rc . 60; then m "RUN1_DONE rc=$(cat $E/run1.rc)"; else m RUN1_TIMEOUT; fi
tsh r1_dmesg "dmesg | grep -iE 'segfault|trap|Xwayland|general prot' | tail -5 | cut -c1-250"
tsh r1_out "grep -v OMLKVM_HEARTBEAT $E/run1.out | cut -c1-220 | tail -40"
# full cage/qemu stderr (no truncation): the SDL/cage segfault message is usually here and cut off by the tail above
tsh r1_out_full "cat $E/run1.out"
tsh r1_logs "for f in $RUN/qemu.log $RUN/devd.log; do echo == \$f; tail -n 8 \$f | cut -c1-200; done"
sleep 2
# ---- invariants after the VM ----
tsh post_procs 'pgrep -af "qemu-system|(^|/)cage( |$)|virtiofsd|omloader devd" | grep -v pgrep || echo NONE'
tsh post_dm "dmsetup ls 2>&1 | grep -c oml- ; dmsetup ls | grep oml- || echo NONE; losetup -a | sort | diff - $E/loops.before && echo LOOPS_SAME; mount | grep -E 'omloader/base-|kvmt' || echo NO_STALE_MOUNTS"
t post_devd_status omloader devd status --name kvmt
tsh post_usbdrv "$(declare -f usbdrv); usbdrv | diff - $E/usbdrv.before && echo USBDRV_SAME"
tsh post_logs "ls $RUN; tail -15 $RUN/devd.log | cut -c1-200"

# ================= snapshot + NVRAM sidecar =================
t snap_create omloader snapshot create kvmt S1 $S
tsh snap_list "omloader snapshot list kvmt --tree $S; ls -la $SNAP $SNAP/*.state 2>&1"
t snap_verify1 omloader snapshot verify kvmt $S

# ================= run 2: boot "current" (new layer on S1): stamp, state inherited, revert =================
startvm run2
if guestwait run2 150; then m GUEST_UP2; else m GUEST_UP2_TIMEOUT; fi
tsh r2_state "ls -la $SNAP $SNAP/*.state 2>&1; cat $SNAP/tree.json | tr -d ' \\n' | cut -c1-400; echo; for d in $SNAP/*.state; do echo \$d \$(sha256sum < \$d/OVMF_VARS.fd | cut -c1-12); done"
tsh r2_out "grep -E 'verified|stamp|omloader:' $E/run2.out | head; echo ---; grep -E 'OMLKVM_DISK' $E/run2.out"
pkill -TERM -f 'omloader kvm run kvmt'   # SIGTERM = what a console ^C/systemd stop sends: must become ACPI powerdown
if waitfor $E/run2.rc . 90; then m "RUN2_DONE rc=$(cat $E/run2.rc)"; else m RUN2_TIMEOUT; fi
tsh r2_post "pgrep -af 'qemu-system|(^|/)cage( |$)|omloader devd' | grep -v pgrep || echo NONE; dmsetup ls | grep oml- || echo NO_DM"
tsh r2_out_tail "grep -v OMLKVM_HEARTBEAT $E/run2.out | cut -c1-200 | tail -12"
t snap_revert omloader snapshot revert kvmt S1 $S
tsh snap_after_revert "omloader snapshot list kvmt --tree $S; ls -la $SNAP $SNAP/*.state 2>&1"
t snap_verify2 omloader snapshot verify kvmt $S

# ================= run SB: UEFI secure boot (OVMF_CODE secboot + VARS ms template) =================
sed -i '/^  firmware: uefi/a\  secure_boot: true' $IMG/image.yaml
tsh sb_cfg "grep -n -A1 -E 'firmware|secure_boot' $IMG/image.yaml | head -4"
# fresh NVRAM seed so the SB run gets the ms template (not an inherited non-SB state)
rm -rf $SNAP/*.state
tsh sb_templates "ls -l /usr/share/OVMF/OVMF_CODE_4M.secboot.fd /usr/share/OVMF/OVMF_VARS_4M.ms.fd 2>&1; sha256sum /usr/share/OVMF/OVMF_VARS_4M.ms.fd 2>/dev/null"
startvm runSB
# NVRAM is seeded during Prepare, before qemu starts: catch its sha before the guest writes variables
for i in $(seq 1 90); do ls $SNAP/*.state/OVMF_VARS.fd >/dev/null 2>&1 && break; sleep 0.5; done
tsh sb_nvram_seed "sha256sum $SNAP/*.state/OVMF_VARS.fd 2>/dev/null"
if guestwait runSB 150; then m GUEST_UPSB; else m GUEST_UPSB_TIMEOUT; fi
tsh sb_args "tr '\\0' '\\n' < /proc/\$(cat $RUN/qemu.pid)/cmdline | grep -E 'smm=|cfi.pflash01|if=pflash' | head -6"
m RUNSB_STOPPING
pkill -TERM -f 'omloader kvm run kvmt'   # SIGTERM = what a console ^C/systemd stop sends: must become ACPI powerdown
if waitfor $E/runSB.rc . 90; then m "RUNSB_DONE rc=$(cat $E/runSB.rc)"; else m RUNSB_TIMEOUT; fi
tsh sb_post "pgrep -af 'qemu-system|(^|/)cage( |$)|omloader devd' | grep -v pgrep || echo NONE; dmsetup ls | grep oml- || echo NO_DM"
tsh sb_out "grep -v OMLKVM_HEARTBEAT $E/runSB.out | cut -c1-220 | tail -15"
sed -i '/^  secure_boot: true/d' $IMG/image.yaml
tsh sb_cfg_after "grep -n -A1 -E 'firmware|secure_boot' $IMG/image.yaml | head -4"

# ================= run HK: evdev hotkey force-stop (ctrl+alt+shift+f12 through the outer keyboard) =================
startvm runHK
if guestwait runHK 150; then m GUEST_UPHK; else m GUEST_UPHK_TIMEOUT; fi
sleep 2
m HOTKEY_READY   # harness: injects ctrl+alt+shift+f12 through the OUTER qmp (sendkey)
if waitfor $E/runHK.rc . 50; then m "RUNHK_DONE rc=$(cat $E/runHK.rc)"; else
  m RUNHK_TIMEOUT
  pkill -TERM -f 'omloader kvm run kvmt'
  if waitfor $E/runHK.rc . 60; then m "RUNHK_FORCED rc=$(cat $E/runHK.rc)"; else m RUNHK_STILL_ALIVE; fi
fi
tsh r_hk_devd_log "grep -iE 'hotkey|force_stop' $RUN/devd.log | head -4; echo ---; tail -4 $RUN/devd.log | cut -c1-160"
sleep 3
tsh r_hk_procs 'pgrep -af "qemu-system|(^|/)cage( |$)|omloader devd" | grep -v pgrep || echo NONE'
tsh r_hk_out "grep -v OMLKVM_HEARTBEAT $E/runHK.out | cut -c1-200 | tail -8"

# ================= run 3: exit action poweroff =================
sed -i 's/^  exit: {action: tui}/  exit: {action: poweroff}/' $IMG/image.yaml
tsh cfg_exit "grep -n exit $IMG/image.yaml"
startvm run3
if guestwait run3 150; then m GUEST_UP3; else m GUEST_UP3_TIMEOUT; fi
m RUN3_STOPPING
pkill -TERM -f 'omloader kvm run kvmt'
sleep 60
m RUN3_STILL_ALIVE_AFTER_60S
