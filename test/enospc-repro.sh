#!/usr/bin/env bash
# enospc-repro.sh — minimal repro for the flatten/exFAT ENOSPC bug (omloader 0.5.0 field report).
#
# FlattenDM builds <images-root>/<NewName>/base.raw from base + chain. When the origin was grown at boot
# (vm_root_size, recorded as origin_bytes on the snapshot node), the copy is the FULL origin, and on exFAT
# (no sparse files) FullCopy writes every byte — but the raw flatten path had no free-space check at all
# (only the --compress branch had one), so a 20G origin on a nearly-full exFAT images partition filled it
# and died with ENOSPC.
#
# This script builds that situation on any Linux host (root):
#   - a 24 GiB exFAT disk image (sparse file) loop-mounted at ./mnt   (the "images partition")
#   - an images store  mnt/vm/{image.yaml,base.raw}                    (base = 4 GiB by default)
#   - a snapshot store snaps/vm/{tree.json,n1.cow} with node v1 recording origin_bytes = 20 GiB
#   - `omloader snapshot flatten vm v1` then needs 20 GiB of free space on the exFAT image.
#
# Usage (on the host, as root; cwd is derived from the script location):
#   bash enospc-repro.sh setup         # create the exFAT image, mount it, lay down the fixtures
#   bash enospc-repro.sh flatten       # run `omloader snapshot flatten vm v1` with $OML_BIN (default ./omloader)
#   bash enospc-repro.sh shrink-base   # base.raw 4G -> 1G (free space grows past 20G: a successful run)
#   bash enospc-repro.sh restore-base  # base.raw back to 4G (free < 20G again)
#   bash enospc-repro.sh status        # df + our loop + leftover flatten dirs
#   bash enospc-repro.sh cleanup       # umount, detach OUR loop only, rm -rf everything
#
# Local driver (from the worktree; password via OML_REMOTE_PASS only):
#   scp bin/omloader test/enospc-repro.sh "$OML_REMOTE":~/omloader-enospc/
#   ssh "$OML_REMOTE" 'cd ~/omloader-enospc && echo "$OML_REMOTE_PASS" | sudo -S -p "" bash enospc-repro.sh setup'
#   ssh "$OML_REMOTE" 'cd ~/omloader-enospc && echo "$OML_REMOTE_PASS" | sudo -S -p "" OML_BIN=./omloader bash enospc-repro.sh flatten'
#
# Note: shrink-base/restore-base rewrite base.raw without refreshing the sha256 in image.yaml; neither
# FlattenDM nor the snapshot CLI verifies it, so the fixture stays valid.
set -euo pipefail
D=$(cd "$(dirname "$0")" && pwd)
cd "$D"
IMG=$D/exfat.img
MNT=$D/mnt
SNAPS=$D/snaps
BIN=${OML_BIN:-$D/omloader}
SIZE_GB=${SIZE_GB:-24}
ORIGIN=$((20 << 30)) # 20 GiB recorded origin (the guest's root was grown to vm_root_size at boot)

set_base() { # $1: base size in GiB
	rm -f "$MNT/vm/base.raw"
	truncate -s "${1}G" "$MNT/vm/base.raw"
	dd if=/dev/urandom of="$MNT/vm/base.raw" bs=1M count=256 conv=notrunc status=none
	sync
}

setup() {
	modprobe dm_snapshot 2>/dev/null || true
	modprobe exfat 2>/dev/null || true
	[ -f "$IMG" ] || truncate -s "${SIZE_GB}G" "$IMG"
	mkfs.exfat "$IMG" >/dev/null
	mkdir -p "$MNT" "$SNAPS/vm"
	local loop
	loop=$(losetup -f --show "$IMG")
	echo "$loop" >"$D/loop.dev"
	mount -t exfat "$loop" "$MNT"
	mkdir -p "$MNT/vm"
	set_base "${BASE_GB:-4}"
	cat >"$MNT/vm/image.yaml" <<YAML
name: vm
type: lxd-vm
format: raw
base: base.raw
sha256: $(sha256sum "$MNT/vm/base.raw" | cut -d' ' -f1)
kernel:
  path: /boot/vmlinuz
snapshots:
  mode: dm-snapshot
YAML
	truncate -s "${BASE_GB:-4}G" "$SNAPS/vm/n1.cow" # zero-filled, sized like CreateLayer (dm-snapshot P reads its metadata from the cow)
	cat >"$SNAPS/vm/tree.json" <<JSON
{"version":2,"image":"vm","base_sha256":"","current":"","live_parent":"n1","next_id":2,"nodes":{"n1":{"parent":"","label":"v1","file":"n1.cow","created":"2026-01-01T00:00:00Z","origin_bytes":$ORIGIN}}}
JSON
	echo "setup: ok (loop $loop, exFAT ${SIZE_GB}G, base ${BASE_GB:-4}G, origin $((ORIGIN >> 30))G, free $(df -m "$MNT" | awk 'NR==2{print $4}') MB)"
}

flatten() {
	rm -rf "$MNT/vm-flat-v1" "$MNT/vm-flat-n1"
	echo "=== free before: $(df -m "$MNT" | awk 'NR==2{print $4}') MB"
	local rc=0
	"$BIN" snapshot flatten vm v1 --root "$SNAPS" --images-root "$MNT" >"$D/flatten.log" 2>&1 || rc=$?
	tail -8 "$D/flatten.log"
	echo "=== rc=$rc  free after: $(df -m "$MNT" | awk 'NR==2{print $4}') MB"
	ls -la "$MNT/" | grep flat || true
}

status() {
	df -m "$MNT" | awk 'NR==2{print "exFAT free: "$4" MB"}'
	[ -f "$D/loop.dev" ] && echo "loop: $(cat "$D/loop.dev") ($(losetup -j "$IMG" | cut -d: -f1))"
	ls -la "$MNT/"
}

cleanup() {
	umount "$MNT" 2>/dev/null || true
	if [ -f "$D/loop.dev" ]; then
		losetup -d "$(cat "$D/loop.dev")" 2>/dev/null || true # our loop only, never losetup -D
		rm -f "$D/loop.dev"
	fi
	rm -rf "$D/mnt" "$D/snaps" "$D/exfat.img" "$D/flatten.log"
	echo "cleanup: ok"
}

case "${1:-}" in
setup) setup ;;
flatten) flatten ;;
shrink-base) set_base 1; echo "base: 1G, free $(df -m "$MNT" | awk 'NR==2{print $4}') MB" ;;
restore-base) set_base 4; echo "base: 4G, free $(df -m "$MNT" | awk 'NR==2{print $4}') MB" ;;
status) status ;;
cleanup) cleanup ;;
*) echo "usage: enospc-repro.sh {setup|flatten|shrink-base|restore-base|status|cleanup}" ;;
esac