#!/bin/bash
# Run ON THE REMOTE. Snapshot model e2e (base + one live "current", labelled snapshots, revert, delete/merge, ephemeral boots, prune, flatten, instances). Guest boots go through the loader as usual; snapshot CLI operations
# (they need root: mounts, loop, dm) run inside the loader VM via the omloader.hook=1 stage-disk mechanism.
# Env: SKIP_BUILD=1 reuse artifacts (ISO, fixtures, disk)  SKIP_ISO=1 only skip the ISO rebuild  NO_VM=1 skip the VM-fixture part
ROOT="$(cd "$(dirname "$0")/.." && pwd)"; O=$ROOT/out; W=$ROOT/work; T=$ROOT/test
export EXPERIMENTAL_OCI=1   # the OCI fixture is an experimental feature (opt-in)
export TIMEOUT=${TIMEOUT:-300}
FAIL=0
pass() { echo "PASS: $*"; }; fail() { echo "FAIL: $*"; FAIL=1; }
eq() { [ "$1" = "$2" ] && pass "$3" || fail "$3 (got '$1', want '$2')"; }
trap 'pkill -P $$ qemu-system 2>/dev/null; pkill -u $USER -f "$W/run\." 2>/dev/null' EXIT
set -e
if [ -z "${SKIP_BUILD:-}" ]; then
  [ -n "${SKIP_ISO:-}" ] || $ROOT/build/build-iso.sh
  [ -n "${NO_VM:-}" ] || [ -f $O/fixture.raw ] || $T/make-fixture.sh
  $T/make-fixture-oci.sh
  # vm_root_size off: the VM root stays 1 GiB. flatten/export copy base-size bytes; with the default 20G growth the guest's new files
  # can land in the grown area (beyond the base size) and are lost in a flat image (the 20G growth itself is covered by e2e-vmroot)
  rm -rf $W/snapx; mkdir -p $W/snapx/omloader; printf 'guest_defaults:\n  vm_root_size: off\n' > $W/snapx/omloader/boot.yaml
  P1_MB=${P1_MB:-3400} DISK_GB=5 NAME=omlfixture NO_VM=${NO_VM:-} VTOY_EXTRA=$W/snapx $T/make-disk.sh
fi
set +e
cp --sparse=always $O/usb.raw $O/usb-run.raw; export DISK=$O/usb-run.raw

clean() { tr -d '\r' < $W/$1.log | sed 's/\x1b\[[0-9;]*[mK]//g' > $W/$1.clean; }
val() { grep -o "$2=[0-9a-z,.-]*" $W/$1.clean | tail -1 | cut -d= -f2; }
guest() { # log image snapshot [marker] [instance]
  NAME=$2 SNAP=$3 EXTRA="${4:+omloader.marker=$4}${5:+ omloader.instance=$5}" LOG=$W/$1.log $T/run-kvm.sh > /dev/null; clean $1
  echo "--- $1 (image=$2 snapshot=$3${5:+ instance=$5}) serial excerpt:"; grep -E 'OMLOADER_(COUNTER|MARKS|DATA_EXT4|GUEST_OK)|adapter applied|space guard|error:' $W/$1.clean | tail -8; }
sect() { sed -n "/TAG:$2:BEGIN/,/TAG:$2:END/p" $W/$1.clean; }
rc() { sect $1 $2 | grep -o 'RC=[0-9]*' | tail -1 | cut -d= -f2; }
hook() { # log  (hook body on stdin)
  rm -rf $W/hk; mkdir -p $W/hk
  printf 'snapshot:\n  retention:\n    keep_last: 1\n    keep_tagged: true\n' > $W/hk/omloader.yaml
  printf 'snapshot:\n  retention:\n    min_free_percent: 99\n' > $W/hk/guard.yaml
  printf 'guest_defaults:\n  vm_root_size: off\n' > $W/hk/vmoff.yaml   # flatten/export of the 1 GiB fixture must not use the default 20G grown origin (does not fit the test disk)
  { cat <<'HEAD'
S="--root /mnt/snap/snapshots --images-root /mnt/images/omloader/images"
I="--images-root /mnt/images/omloader/images --snap-root /mnt/snap/snapshots"   # the instance/images-rm commands spell the snap root --snap-root
t() { n=$1; shift; echo "TAG:$n:BEGIN"; "$@" 2>&1; echo "TAG:$n:RC=$?"; echo "TAG:$n:END"; }
omloader() { command omloader "$@"; }
HEAD
    cat; } > $W/hk/hook.sh
  rm -f $W/hk.img; truncate -s 32M $W/hk.img; mkfs.ext4 -q -L OMLSTAGE -d $W/hk $W/hk.img
  DISK2=$W/hk.img EXTRA=omloader.hook=1 NAME= SNAP= LOG=$W/$1.log $T/run-kvm.sh > /dev/null; clean $1
  echo "--- $1 (hook) excerpt:"; grep -E 'TAG:.*:RC=|HOOK_RC' $W/$1.clean | tr '\n' ' '; echo; }

# ================= OCI / overlayfs =================
# boots of "current" continue the live layer (no new layer per boot)
guest g1 omloci "" s1
eq "$(val g1 OMLOADER_MARKS)" "s1," "g1: first guest sees only its own marker"
eq "$(val g1 OMLOADER_COUNTER)" "1" "g1: counter 1"
eq "$(val g1 OMLOADER_DATA_EXT4)" "1" "g1: ext4-file data volume created, counter 1"
eq "$(val g1 OMLOADER_DATA_FSTYPE)" "ext4" "g1: data volume is a mounted ext4 loop file"
eq "$(val g1 OMLOADER_DATA_DIR)" "1" "g1: dir data volume counter 1"
guest g1b omloci "" s1b
eq "$(val g1b OMLOADER_MARKS)" "s1,s1b," "g1b: second boot of current continues the same live state"
eq "$(val g1b OMLOADER_COUNTER)" "2" "g1b: counter 2 (same layer)"

hook h1 <<'BODY'
t layers sh -c 'ls /mnt/snap/snapshots/omloci | tr "\n" " "'
t create omloader snapshot create omloci S1 --note second --tag keep $S
t dup omloader snapshot create omloci S1 $S
t badname omloader snapshot create omloci base $S
t list omloader snapshot list omloci --tree --sizes $S
t verify omloader snapshot verify omloci $S
t df omloader snapshot df omloci $S
t nothing omloader snapshot create omloci S1b $S
BODY
sect h1 layers | grep -q ' n1 \| n1 *$' && ! sect h1 layers | grep -q n2 && pass "h1: two boots of current produced exactly one layer (n1)" || fail "h1: layers: $(sect h1 layers | tr '\n' ' ')"
eq "$(rc h1 create)" 0 "h1: snapshot create S1 (--note --tag)"
[ "$(rc h1 dup)" != 0 ] && [ "$(rc h1 badname)" != 0 ] && pass "h1: duplicate / reserved label refused" || fail "h1: dup/reserved"
sect h1 list | grep -q 'base (original image)' && pass "h1: list --tree shows base (original image) as root" || fail "h1: base root: $(sect h1 list)"
sect h1 list | grep -q 'S1.*tags=keep.*note="second"' && pass "h1: list shows label, tags and note" || fail "h1: list output"
sect h1 list | grep -q '● current (you are here)' && pass "h1: live marker (no changes yet: created at the next boot)" || fail "h1: current marker"
sect h1 list | grep -q 'allocated' && pass "h1: list --sizes shows apparent/allocated" || fail "h1: sizes"
eq "$(rc h1 verify)" 0 "h1: verify clean"
sect h1 df | grep -q 'snapshot partition' && pass "h1: snapshot df" || fail "h1: df"
[ "$(rc h1 nothing)" != 0 ] && sect h1 nothing | grep -q 'nothing to snapshot' && pass "h1: create without changes since S1 is refused" || fail "h1: nothing to snapshot"

guest g2 omloci "" s2
eq "$(val g2 OMLOADER_MARKS)" "s1,s1b,s2," "g2: new live layer on top of S1 sees S1's data plus its own"
eq "$(val g2 OMLOADER_COUNTER)" "3" "g2: counter 3"
hook h2 <<'BODY'
t create2 omloader snapshot create omloci S2 $S
BODY
eq "$(rc h2 create2)" 0 "h2: snapshot create S2"
guest g3 omloci "" s3
eq "$(val g3 OMLOADER_MARKS)" "s1,s1b,s2,s3," "g3: chain S1 -> S2 -> live"
eq "$(val g3 OMLOADER_COUNTER)" "4" "g3: counter 4"
eq "$(val g3 OMLOADER_DATA_EXT4)" "4" "g3: ext4 data volume counter 4 (not part of snapshots)"

hook h3 <<'BODY'
t guard_create omloader snapshot create omloci zz -c /mnt/stage/guard.yaml $S
t guard_boot omloader boot --image omloci --snapshot S2 -c /mnt/stage/guard.yaml --images-root /mnt/images/omloader/images --snap-root /mnt/snap/snapshots
t after_guard omloader snapshot list omloci $S
t del_base omloader snapshot delete omloci base $S
t del_missing omloader snapshot delete omloci nope $S
t del_s1 omloader snapshot delete omloci S1 $S
t list_merged omloader snapshot list omloci --tree $S
t merged_ondisk sh -c 'ls /mnt/snap/snapshots/omloci/n2/upper/var/lib/omloader-test/ | tr "\n" " "; echo; ls /mnt/snap/snapshots/omloci | tr "\n" " "'
t verify_merged omloader snapshot verify omloci $S
t revert omloader snapshot revert omloci S2 $S
t after_revert sh -c 'ls /mnt/snap/snapshots/omloci | tr "\n" " "'
t revert_base_keep_nolive omloader snapshot revert omloci nope $S
BODY
[ "$(rc h3 guard_create)" != 0 ] && sect h3 guard_create | grep -q 'space guard' && pass "h3: space guard refuses snapshot create (min_free_percent=99)" || fail "h3: guard create"
[ "$(rc h3 guard_boot)" != 0 ] && sect h3 guard_boot | grep -q 'space guard' && pass "h3: space guard refuses boot (snapshot boot)" || fail "h3: guard boot"
sect h3 after_guard | grep -q 'zz' && fail "h3: guard left a node behind" || pass "h3: refused create/boot left no snapshot behind"
[ "$(rc h3 del_base)" != 0 ] && [ "$(rc h3 del_missing)" != 0 ] && pass "h3: deleting base / an unknown label is refused" || fail "h3: del base/missing"
eq "$(rc h3 del_s1)" 0 "h3: delete S1 (middle snapshot, overlay) merges it into S2"
sect h3 del_s1 | grep -q 'merge S1 into S2' && pass "h3: merge message" || fail "h3: merge message: $(sect h3 del_s1)"
! sect h3 list_merged | grep -q ' S1' && sect h3 list_merged | grep -q 'S2' && pass "h3: S1 is gone from the tree, S2 remains" || fail "h3: tree after merge"
sect h3 merged_ondisk | sed -n 2p | grep -q 'mark-s1 ' && sect h3 merged_ondisk | sed -n 2p | grep -q 'mark-s1b' && sect h3 merged_ondisk | sed -n 2p | grep -q 'mark-s2' && pass "h3: S1's files were merged into S2's upper" || fail "h3: merged ondisk: $(sect h3 merged_ondisk)"
sect h3 merged_ondisk | sed -n 3p | grep -qw 'n1' && fail "h3: S1's layer dir still exists" || pass "h3: S1's layer dir removed"
eq "$(rc h3 verify_merged)" 0 "h3: verify clean after the merge"
eq "$(rc h3 revert)" 0 "h3: revert to S2 (discards the live layer)"
sect h3 after_revert | grep -q 'n3' && fail "h3: live layer n3 not deleted by revert" || pass "h3: revert deleted the discarded live layer"
[ "$(rc h3 revert_base_keep_nolive)" != 0 ] && pass "h3: revert to an unknown label refused" || fail "h3: revert unknown"

guest g4 omloci "" s2b
eq "$(val g4 OMLOADER_MARKS)" "s1,s1b,s2,s2b," "g4: after revert S2 the discarded live data (s3) is gone, S1+S2 data (merged) remain"
eq "$(val g4 OMLOADER_COUNTER)" "4" "g4: counter continues from S2's state (3 -> 4)"
eq "$(val g4 OMLOADER_DATA_EXT4)" "5" "g4: snapshot:false data volume survived revert (4 -> 5)"
eq "$(val g4 OMLOADER_DATA_DIR)" "5" "g4: dir data volume survived revert"
guest g5 omloci base eph
eq "$(val g5 OMLOADER_MARKS)" "eph," "g5: --snapshot base is an ephemeral boot of the original image"
eq "$(val g5 OMLOADER_COUNTER)" "1" "g5: base counter 1"

hook h4 <<'BODY'
t list_eph omloader snapshot list omloci --tree $S
t verify_eph omloader snapshot verify omloci $S
t gc_dry omloader snapshot gc omloci --ephemeral --dry-run $S
t gc omloader snapshot gc omloci --ephemeral $S
t dirs sh -c 'ls /mnt/snap/snapshots/omloci | tr "\n" " "'
BODY
sect h4 list_eph | grep -q '(ephemeral boot)' && pass "h4: ephemeral node of the base boot is listed" || fail "h4: no ephemeral node"
eq "$(rc h4 verify_eph)" 0 "h4: ephemeral leftover is only a note for verify"
sect h4 gc_dry | grep -q 'would delete 1 snapshot(s)' && pass "h4: gc --dry-run plans the ephemeral node" || fail "h4: gc dry"
sect h4 gc | grep -q 'deleted 1 snapshot(s)' && pass "h4: gc removed the ephemeral node and its layer" || fail "h4: gc"

guest g5b omloci "" s2c
eq "$(val g5b OMLOADER_MARKS)" "s1,s1b,s2,s2b,s2c," "g5b: current after an ephemeral boot continues the live state (nothing of g5 persisted)"
eq "$(val g5b OMLOADER_COUNTER)" "5" "g5b: counter 5"
hook h5 <<'BODY'
t create_p1 omloader snapshot create omloci P1 $S
BODY
eq "$(rc h5 create_p1)" 0 "h5: snapshot create P1"
guest g6 omloci "" p2
eq "$(val g6 OMLOADER_COUNTER)" "6" "g6: counter 6 (live layer on top of P1)"
# a stale ephemeral node (boot of a frozen snapshot, read-only) must be cleaned by the next operation
guest g6b omloci P1 eph2
eq "$(val g6b OMLOADER_MARKS)" "eph2,s1,s1b,s2,s2b,s2c," "g6b: booting snapshot P1 is ephemeral: sees P1's state only plus its own marker"
hook h6 <<'BODY'
t keep omloader snapshot revert omloci S2 --keep P2 $S
t list_keep omloader snapshot list omloci --tree $S
BODY
eq "$(rc h6 keep)" 0 "h6: revert S2 --keep P2 (old live state kept as P2; the stale ephemeral node was gc'ed first)"
sect h6 list_keep | grep -q 'P2' && ! sect h6 list_keep | grep -q 'ephemeral boot' && pass "h6: P2 listed, no ephemeral leftovers" || fail "h6: list_keep: $(sect h6 list_keep)"
guest g7 omloci "" p3
eq "$(val g7 OMLOADER_MARKS)" "p3,s1,s1b,s2," "g7: after revert S2 --keep the live state starts from S2 again"
eq "$(val g7 OMLOADER_COUNTER)" "4" "g7: counter 4 (S2 state 3 + 1)"

hook h7 <<'BODY'
t create_p3 omloader snapshot create omloci P3 $S
t prune_dry omloader snapshot prune omloci --dry-run -c /mnt/stage/omloader.yaml $S
t still_there sh -c 'ls /mnt/snap/snapshots/omloci | tr "\n" " "'
t prune omloader snapshot prune omloci -c /mnt/stage/omloader.yaml $S
t after_prune omloader snapshot list omloci $S
t flatten omloader snapshot flatten omloci S2 --name omloci-flat $S
t flat_dir sh -c 'ls /mnt/images/omloader/images/omloci-flat'
t export omloader snapshot export omloci S2 --squashfs /mnt/snap/s2.sqfs $S
t export_ls sh -c 'ls -l /mnt/snap/s2.sqfs; rm -f /mnt/snap/s2.sqfs'
t verify omloader snapshot verify omloci $S
mkdir /mnt/snap/snapshots/omloci/orphan
t verify_bad omloader snapshot verify omloci $S
rmdir /mnt/snap/snapshots/omloci/orphan
t merge_cmd omloader snapshot merge omloci S2 $S
BODY
sect h7 prune_dry | grep -q 'would delete 2 snapshot(s): P2 P1' && pass "h7: prune --dry-run (keep_last=1): deletes the older branch P2 and its ancestor P1; S2 (tagged) and P3 kept" || fail "h7: prune dry: $(sect h7 prune_dry | tr '\n' ' ')"
sect h7 still_there | grep -qw n4 && pass "h7: dry-run changed nothing" || fail "h7: dry-run deleted: $(sect h7 still_there)"
sect h7 prune | grep -q 'deleted 2 snapshot(s): P2 P1' && ! sect h7 after_prune | grep -qE '[[:space:]](P1|P2)[[:space:]]' && sect h7 after_prune | grep -qE '[[:space:]]S2[[:space:]]' && sect h7 after_prune | grep -qE '[[:space:]]P3[[:space:]]' && pass "h7: prune removed P2+P1 only" || fail "h7: prune: $(sect h7 after_prune)"
eq "$(rc h7 flatten)" 0 "h7: overlay flatten of S2 -> omloci-flat"
sect h7 flat_dir | grep -q base.squashfs && sect h7 flat_dir | grep -q image.yaml && pass "h7: flattened image has base.squashfs + image.yaml" || fail "h7: flat dir"
eq "$(rc h7 export)" 0 "h7: overlay export --squashfs"
sect h7 export_ls | grep -q '^-.*/mnt/snap/s2.sqfs' && pass "h7: exported squashfs exists" || fail "h7: export file"
eq "$(rc h7 verify)" 0 "h7: verify OK after prune"
[ "$(rc h7 verify_bad)" = 1 ] && sect h7 verify_bad | grep -q orphan && pass "h7: verify reports an orphan layer (exit 1)" || fail "h7: verify_bad"
[ "$(rc h7 merge_cmd)" != 0 ] && pass "h7: the old merge command is gone" || fail "h7: merge cmd still exists"

guest g8 omloci-flat "" f1
eq "$(val g8 OMLOADER_MARKS)" "f1,s1,s1b,s2," "g8: flattened image = merged state of S1+S2 (no p3/s3/eph), plus f1"
eq "$(val g8 OMLOADER_COUNTER)" "4" "g8: counter inherited from S2's state (3 -> 4)"

# ================= VM / dm-snapshot =================
if [ -z "${NO_VM:-}" ]; then
guest v1 omlfixture "" 
eq "$(val v1 OMLOADER_COUNTER)" "1" "v1: VM first boot counter 1"
guest v1b omlfixture ""
eq "$(val v1b OMLOADER_COUNTER)" "2" "v1b: VM booting current again continues the same COW (counter 2)"
hook hv1 <<'BODY'
t create omloader snapshot create omlfixture V1 --note vm-first $S
t list omloader snapshot list omlfixture --tree --sizes $S
t verify omloader snapshot verify omlfixture $S
t df omloader snapshot df omlfixture $S
t cows sh -c 'ls -ls /mnt/snap/snapshots/omlfixture/'
BODY
eq "$(rc hv1 create)" 0 "hv1: VM snapshot create V1 (no new COW file yet: created at the next boot)"
sect hv1 list | grep -q 'base (original image)' && sect hv1 list | grep -q 'V1' && sect hv1 list | grep -q 'allocated' && pass "hv1: VM list --tree --sizes" || fail "hv1: list"
eq "$(rc hv1 verify)" 0 "hv1: VM verify (COW headers valid / fresh)"
guest v2 omlfixture ""
eq "$(val v2 OMLOADER_COUNTER)" "3" "v2: VM live layer on top of V1: counter 3"
hook hv2 <<'BODY'
t del_v1 omloader snapshot delete omlfixture V1 $S
t del_base omloader snapshot delete omlfixture base $S
t revert omloader snapshot revert omlfixture V1 $S
t verify omloader snapshot verify omlfixture $S
t qcow omloader snapshot export omlfixture V1 --qcow2 /mnt/snap/x.qcow2 $S
t qcow_info sh -c 'qemu-img info /mnt/snap/x.qcow2 | head -3; rm -f /mnt/snap/x.qcow2'
t flatten omloader snapshot flatten omlfixture V1 --name omlfixture-flat -c /mnt/stage/vmoff.yaml $S
t flat_ls sh -c 'ls -ls /mnt/images/omloader/images/omlfixture-flat'
t flatten_c omloader snapshot flatten omlfixture V1 --name omlfixture-cflat --compress -c /mnt/stage/vmoff.yaml $S
t cflat_ls sh -c 'ls -l /mnt/images/omloader/images/omlfixture-cflat; grep -E "^(format|raw_size|base):" /mnt/images/omloader/images/omlfixture-cflat/image.yaml'
t compress_conv omloader images compress omlfixture-flat --images-root /mnt/images/omloader/images --snapshots-root /mnt/snap/snapshots
t conv_ls sh -c 'ls -l /mnt/images/omloader/images/omlfixture-flat; grep -E "^(format|raw_size|base):" /mnt/images/omloader/images/omlfixture-flat/image.yaml'
t perf sh -c 'I=/mnt/images/omloader/images; B=$I/omlfixture/base.raw; Q=$I/omlfixture-cflat/base.raw.sqfs
  echo RATIO raw=$(stat -c %s $B) sqfs=$(stat -c %s $Q)
  sync; echo 3 > /proc/sys/vm/drop_caches; echo RAWDD; dd if=$B of=/dev/null bs=1M 2>&1 | tail -1
  mkdir -p /mnt/sq; mount -t squashfs -o ro,loop $Q /mnt/sq; sync; echo 3 > /proc/sys/vm/drop_caches; echo SQDD; dd if=/mnt/sq/base.raw of=/dev/null bs=1M 2>&1 | tail -1
  L=$(losetup -r -f --show /mnt/sq/base.raw); echo 3 > /proc/sys/vm/drop_caches; echo SQLOOPDD; dd if=$L of=/dev/null bs=1M 2>&1 | tail -1; losetup -d $L; umount /mnt/sq'
BODY
[ "$(rc hv2 del_v1)" != 0 ] && sect hv2 del_v1 | grep -q 'not supported' && sect hv2 del_v1 | grep -q flatten && pass "hv2: VM delete of a snapshot with a child (would merge) is refused with the flatten hint" || fail "hv2: del_v1: $(sect hv2 del_v1)"
[ "$(rc hv2 del_base)" != 0 ] && pass "hv2: base cannot be deleted" || fail "hv2: del base"
eq "$(rc hv2 revert)" 0 "hv2: VM revert to V1 (live COW discarded)"
eq "$(rc hv2 verify)" 0 "hv2: VM verify clean"
[ "$(rc hv2 qcow)" = 0 ] && sect hv2 qcow_info | grep -q 'file format: qcow2' && pass "hv2: dm export --qcow2 (qemu-img in the Debian loader) produced a valid qcow2" || fail "hv2: qcow: $(sect hv2 qcow | tr '\n' ' ')"
eq "$(rc hv2 flatten)" 0 "hv2: VM flatten V1 -> omlfixture-flat (dmsetup stack + dd)"
sect hv2 flat_ls | grep -q base.raw && pass "hv2: flattened base.raw exists" || fail "hv2: flat_ls"
eq "$(rc hv2 flatten_c)" 0 "hv2: VM flatten --compress V1 -> omlfixture-cflat (raw-squashfs)"
sect hv2 cflat_ls | grep -q 'base.raw.sqfs' && sect hv2 cflat_ls | grep -q 'format: raw-squashfs' && sect hv2 cflat_ls | grep -q 'raw_size:' && ! sect hv2 cflat_ls | grep -q ' base.raw$' && pass "hv2: compressed flat image = base.raw.sqfs + raw-squashfs yaml, no base.raw" || fail "hv2: cflat_ls: $(sect hv2 cflat_ls | tr '\n' ' ')"
eq "$(rc hv2 compress_conv)" 0 "hv2: images compress omlfixture-flat (in-place converter)"
sect hv2 conv_ls | grep -q 'base.raw.sqfs' && ! sect hv2 conv_ls | grep -q ' base.raw$' && pass "hv2: converted image has only base.raw.sqfs" || fail "hv2: conv_ls: $(sect hv2 conv_ls | tr '\n' ' ')"
echo "--- compression + read throughput (cold cache, 1M blocks, in the loader VM):"; sect hv2 perf | grep -E 'RATIO|DD|copied|MB/s|GB/s'
eq "$(rc hv2 perf)" 0 "hv2: perf measurement ran"
guest v3 omlfixture ""
eq "$(val v3 OMLOADER_COUNTER)" "3" "v3: after revert V1 the counter is back to V1's state + 1 (2 -> 3)"
guest v4 omlfixture base
eq "$(val v4 OMLOADER_COUNTER)" "1" "v4: --snapshot base is an ephemeral boot of the original image (counter 1, nothing persisted)"
hook hv3 <<'BODY'
t revert_base omloader snapshot revert omlfixture base $S
t list omloader snapshot list omlfixture --tree $S
BODY
eq "$(rc hv3 revert_base)" 0 "hv3: VM revert base"
guest v5 omlfixture ""
eq "$(val v5 OMLOADER_COUNTER)" "1" "v5: after revert base the VM starts from the original image (counter 1)"
guest v6 omlfixture-flat ""
eq "$(val v6 OMLOADER_COUNTER)" "3" "v6: flattened VM (converted in place to raw-squashfs) boots with V1's merged state (2 -> 3)"
guest v7 omlfixture-cflat ""
eq "$(val v7 OMLOADER_COUNTER)" "3" "v7: flatten --compress image (raw-squashfs base) boots: V1 state + 1"
hook hv4 <<'BODY'
t create omloader snapshot create omlfixture-cflat C1 $S
BODY
eq "$(rc hv4 create)" 0 "hv4: snapshot C1 on the compressed base"
guest v8 omlfixture-cflat ""
eq "$(val v8 OMLOADER_COUNTER)" "4" "v8: compressed base, live layer on top of C1: counter 4"
hook hv5 <<'BODY'
t revert omloader snapshot revert omlfixture-cflat C1 $S
t verify omloader snapshot verify omlfixture-cflat --deep $S
BODY
eq "$(rc hv5 revert)" 0 "hv5: revert C1 on the compressed base"
eq "$(rc hv5 verify)" 0 "hv5: verify --deep (sha256 of the .sqfs)"
guest v9 omlfixture-cflat ""
eq "$(val v9 OMLOADER_COUNTER)" "4" "v9: after revert C1 the compressed-base VM is back at C1's state + 1 (3 -> 4)"
fi

# ================= Instances =================
# One base image, many instances: each has its own snapshot tree, data volumes and hostname; the
# default instance is the image itself (#0 in the TUI). NOT parallel: kexec replaces the OS, so
# instances are separate systems booted one at a time. omloci carries the whole flow and is removed
# at the very end (images rm --with-data); the VM part adds one omlfixture instance.
hook hi1 <<'BODY'
t create1 omloader instance create omloci $I
t create_auto omloader instance create omloci $I
t create_dev omloader instance create omloci dev $I
t dirs sh -c 'ls /mnt/snap/snapshots | tr "\n" " "'
t list omloader instance list $I
t list_img omloader instance list --image omloci $I
t badsuffix omloader instance create omloci 'a-b' $I
t dupname omloader instance create omloci 1 $I
t rm_default omloader instance rm omloci '' $I
t rm_missing omloader instance rm omloci 9 $I
t snap_fresh omloader snapshot create omloci I1 --instance 1 $S
BODY
sect hi1 create1 | grep -q 'created instance omloci-1' && pass "hi1: instance create: the next free number" || fail "hi1: create1: $(sect hi1 create1 | tr '\n' ' ')"
sect hi1 create_auto | grep -q 'created instance omloci-2' && pass "hi1: instance create again: 2 (numbers skip the taken ones)" || fail "hi1: create_auto: $(sect hi1 create_auto | tr '\n' ' ')"
sect hi1 create_dev | grep -q 'created instance omloci-dev' && pass "hi1: instance create dev (custom name)" || fail "hi1: create_dev: $(sect hi1 create_dev | tr '\n' ' ')"
sect hi1 dirs | grep -qw omloci-1 && sect hi1 dirs | grep -qw omloci-2 && sect hi1 dirs | grep -qw omloci-dev && pass "hi1: the three tree dirs exist" || fail "hi1: dirs: $(sect hi1 dirs)"
[ "$(sect hi1 list_img | grep -c stopped)" = 4 ] && sect hi1 list_img | grep -qE '^omloci ' && pass "hi1: instance list --image: the default instance + the 3, all stopped" || fail "hi1: list_img: $(sect hi1 list_img | tr '\n' ' ')"
# 7 = omloci (default) + its 3 new instances + omlfixture (default) + omlfixture-flat + omlfixture-cflat
# (the flattened images are base images of their own, so SplitKey resolves their trees to themselves)
[ "$(sect hi1 list | grep -c stopped)" = 7 ] && sect hi1 list | grep -qE '^omloci ' && sect hi1 list | grep -qE '^omlfixture ' && pass "hi1: instance list (no filter): every instance of every image, the default rows included" || fail "hi1: list: $(sect hi1 list | tr '\n' ' ')"
[ "$(rc hi1 badsuffix)" != 0 ] && sect hi1 badsuffix | grep -q 'invalid instance name' && pass "hi1: a suffix with '-' is refused (letters and digits only)" || fail "hi1: badsuffix: $(sect hi1 badsuffix | tr '\n' ' ')"
[ "$(rc hi1 dupname)" != 0 ] && sect hi1 dupname | grep -q 'already exists' && pass "hi1: an existing instance is refused" || fail "hi1: dupname: $(sect hi1 dupname | tr '\n' ' ')"
[ "$(rc hi1 rm_default)" != 0 ] && sect hi1 rm_default | grep -q 'instance name required' && pass "hi1: instance rm of the default instance points at images rm" || fail "hi1: rm_default: $(sect hi1 rm_default | tr '\n' ' ')"
[ "$(rc hi1 rm_missing)" != 0 ] && sect hi1 rm_missing | grep -q 'no snapshot tree' && pass "hi1: instance rm of a missing instance refused" || fail "hi1: rm_missing: $(sect hi1 rm_missing | tr '\n' ' ')"
[ "$(rc hi1 snap_fresh)" != 0 ] && sect hi1 snap_fresh | grep -q 'nothing to snapshot' && pass "hi1: snapshot create on a fresh instance tree refused (no live state yet)" || fail "hi1: snap_fresh: $(sect hi1 snap_fresh | tr '\n' ' ')"

# the instances boot through the loader like any image (omloader.instance= kernel arg)
guest gi1 omloci "" mi1 1
eq "$(val gi1 OMLOADER_MARKS)" "mi1," "gi1: instance 1 has its own data volume (fresh: only its marker)"
eq "$(val gi1 OMLOADER_COUNTER)" "1" "gi1: instance 1 counter 1"
eq "$(val gi1 OMLOADER_DATA_EXT4)" "1" "gi1: instance 1 ext4 data volume is its own (fresh, counter 1)"
guest gi2 omloci "" mi2 1
eq "$(val gi2 OMLOADER_MARKS)" "mi1,mi2," "gi2: the second boot of instance 1 continues its own live state"
eq "$(val gi2 OMLOADER_COUNTER)" "2" "gi2: counter 2 (same layer)"
guest gi3 omloci "" mi3
eq "$(val gi3 OMLOADER_COUNTER)" "5" "gi3: the default instance was untouched by the instance boots (g7 counter 4 -> 5)"
grep -q mi3 $W/gi3.clean && pass "gi3: the default image's own data volume and markers" || fail "gi3: no mi3 in $(val gi3 OMLOADER_MARKS)"

hook hi2 <<'BODY'
t snap_create omloader snapshot create omloci I1 --instance 1 $S
t snap_list omloader snapshot list omloci --instance 1 --tree $S
t snap_default omloader snapshot list omloci --tree $S
t tree_json grep '"image"' /mnt/snap/snapshots/omloci-1/tree.json
t flat omloader snapshot flatten omloci I1 --instance 1 $S
t flat_dir sh -c 'ls /mnt/images/omloader/images/omloci-1-flat-I1'
t inst_rm omloader instance rm omloci 1 $I
t inst_dirs sh -c 'ls -d /mnt/snap/snapshots/omloci* | tr "\n" " "; echo'
BODY
eq "$(rc hi2 snap_create)" 0 "hi2: snapshot create I1 --instance 1 (freezes the instance boots)"
sect hi2 snap_list | grep -q 'I1' && sect hi2 snap_list | grep -q 'base (original image)' && pass "hi2: the instance tree: base + I1 + current" || fail "hi2: snap_list: $(sect hi2 snap_list | tr '\n' ' ')"
! sect hi2 snap_default | grep -qw I1 && pass "hi2: the default tree does not know I1" || fail "hi2: snap_default: $(sect hi2 snap_default | tr '\n' ' ')"
sect hi2 tree_json | grep -q omloci-1 && pass "hi2: tree.json image field = the instance key" || fail "hi2: tree_json: $(sect hi2 tree_json)"
eq "$(rc hi2 flat)" 0 "hi2: flatten of the instance snapshot (default name <key>-flat-<label>)"
sect hi2 flat_dir | grep -q base.squashfs && sect hi2 flat_dir | grep -q image.yaml && pass "hi2: omloci-1-flat-I1 has base.squashfs + image.yaml" || fail "hi2: flat_dir: $(sect hi2 flat_dir | tr '\n' ' ')"
sect hi2 inst_rm | grep -q 'removed instance omloci-1' && pass "hi2: instance rm (the in-use marker is per kernel boot: this hook boots fresh)" || fail "hi2: inst_rm: $(sect hi2 inst_rm | tr '\n' ' ')"
sect hi2 inst_dirs | grep -qw omloci-2 && sect hi2 inst_dirs | grep -qw omloci-dev && ! sect hi2 inst_dirs | grep -qw omloci-1 && pass "hi2: only omloci-1's tree was removed" || fail "hi2: inst_dirs: $(sect hi2 inst_dirs)"

if [ -z "${NO_VM:-}" ]; then
hook hi3 <<'BODY'
t create omloader instance create omlfixture 1 $I
BODY
eq "$(rc hi3 create)" 0 "hi3: instance create omlfixture 1"
guest vi1 omlfixture "" vmi1 1
eq "$(val vi1 OMLOADER_COUNTER)" "1" "vi1: VM instance 1: fresh tree + COW, counter 1"
hook hi4 <<'BODY'
t snap_create omloader snapshot create omlfixture S1 --instance 1 $S
t snap_list omloader snapshot list omlfixture --instance 1 --tree $S
t snap_default omloader snapshot list omlfixture --tree $S
t cows sh -c 'ls /mnt/snap/snapshots/omlfixture-1/ | tr "\n" " "'
BODY
eq "$(rc hi4 snap_create)" 0 "hi4: VM snapshot create S1 --instance 1"
sect hi4 snap_list | grep -q 'S1' && sect hi4 snap_list | grep -q 'base (original image)' && pass "hi4: the VM instance tree: base + S1" || fail "hi4: snap_list: $(sect hi4 snap_list | tr '\n' ' ')"
! sect hi4 snap_default | grep -qw S1 && pass "hi4: the default VM tree does not know S1" || fail "hi4: snap_default: $(sect hi4 snap_default | tr '\n' ' ')"
sect hi4 cows | grep -q '\.cow' && pass "hi4: the VM instance tree holds its own COW files (dm names oml-<key>-<node>)" || fail "hi4: cows: $(sect hi4 cows)"
fi

# images rm: the default instance IS the image; --with-data takes the trees and the data volumes
hook hi5 <<'BODY'
t refuse omloader images rm omloci $I
t withdata omloader images rm omloci --with-data $I
t gone sh -c 'for d in /mnt/snap/snapshots/omloci /mnt/snap/snapshots/omloci-1 /mnt/snap/snapshots/omloci-2 /mnt/snap/snapshots/omloci-dev /mnt/images/omloader/images/omloci; do [ -e "$d" ] && echo "LEFT: $d"; done; [ -e /mnt/images/omloader/images/omloci-1-flat-I1/base.squashfs ] && echo FLAT-KEPT; echo GONE-DONE'
BODY
[ "$(rc hi5 refuse)" != 0 ] && sect hi5 refuse | grep -q 'still has snapshot trees / instances' && pass "hi5: images rm refuses while trees/instances exist" || fail "hi5: refuse: $(sect hi5 refuse | tr '\n' ' ')"
eq "$(rc hi5 withdata)" 0 "hi5: images rm --with-data"
sect hi5 withdata | grep -q 'removed image omloci' && pass "hi5: removed image omloci" || fail "hi5: withdata: $(sect hi5 withdata | tr '\n' ' ')"
sect hi5 gone | grep -q GONE-DONE && ! sect hi5 gone | grep -q 'LEFT:' && sect hi5 gone | grep -q FLAT-KEPT && pass "hi5: every omloci tree and the image dir are gone; the flattened instance image stays" || fail "hi5: gone: $(sect hi5 gone | tr '\n' ' ')"

[ $FAIL = 0 ] && echo "E2E-SNAP: ALL PASS" || echo "E2E-SNAP: FAILED"
exit $FAIL
