#!/bin/bash
# Builds out/omloader-kvm-<version>.sqfs (+ .manifest, + out/kvm.sqfs copy): ONE squashfs (zstd) = core + gui KVM add-on,
# the files of the packages added on top of the live base (build/Containerfile target `kvm`). Place it at <data>/omloader/addons/kvm.sqfs;
# `omloader kvm addon attach` loop-mounts it and overlays its usr/ onto /usr. Same engine/mirror/env as build/build-iso.sh.
# Needs: podman|docker, mksquashfs (squashfs-tools >= 4.4 with zstd), network. Built against Debian trixie userland (same as the ISO base).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
command -v mksquashfs >/dev/null || { echo "mksquashfs not found (apt install squashfs-tools)"; exit 1; }
ENGINE=${CONTAINER_ENGINE:-$(command -v podman >/dev/null && echo podman || echo docker)}
command -v "$ENGINE" >/dev/null || { echo "container engine '$ENGINE' not found"; exit 1; }
MIRROR=${DEBIAN_MIRROR:-http://deb.debian.org/debian}
REL=${DEBIAN_RELEASE:-trixie}
VER=$("$ROOT/build/version.sh")
SDE=${SOURCE_DATE_EPOCH:-$(git -C "$ROOT" log -1 --format=%ct 2>/dev/null || date +%s)}
mkdir -p "$ROOT/out" "$ROOT/work/kvm"
T0=$(date +%s)
[ "$ENGINE" = podman ] && PFX=localhost/ || PFX=
echo "mk-kvm-addon: engine=$ENGINE mirror=$MIRROR version=$VER"
$ENGINE build -q --target kvm --build-arg DEBIAN_MIRROR="$MIRROR" --build-arg DEBIAN_RELEASE="$REL" --build-arg KERNEL_SUITE="${KERNEL_SUITE:-backports}" -t omloader-kvm -f "$ROOT/build/Containerfile" "$ROOT/build" >/dev/null
W=$ROOT/work/kvm; rm -f "$W"/kvm-addon.*
OWNER=; [ "$ENGINE" = docker ] && OWNER="$(id -u):$(id -g)"
$ENGINE run --rm -e SOURCE_DATE_EPOCH="$SDE" -e OML_VERSION="$VER" -e HOST_OWNER="$OWNER" -v "$W":/out:Z -v "$ROOT/build/kvm-addon-inner.sh":/kvm-addon-inner.sh:ro,Z "${PFX}omloader-kvm" \
  bash -c 'bash /kvm-addon-inner.sh; rc=$?; [ -z "$HOST_OWNER" ] || chown -R "$HOST_OWNER" /out; exit $rc'
OUT=$ROOT/out/omloader-kvm-$VER.sqfs
rm -f "$OUT.tmp"
mksquashfs - "$OUT.tmp" -tar -noappend -comp zstd -Xcompression-level 19 -b 256K -quiet -no-progress < "$W/kvm-addon.tar"
mv "$OUT.tmp" "$OUT"
{ cat "$W/kvm-addon.release"; echo "SQUASHFS_BYTES=$(stat -c %s "$OUT")"; echo "SQUASHFS_SHA256=$(sha256sum "$OUT" | cut -d' ' -f1)"; echo "--- excluded packages/files (not shipped; see EXCL_PKGS/EXCL_RE in build/kvm-addon-inner.sh)"; awk '{print "dropped: "$0}' "$W/kvm-addon.dropped"; echo "--- extracted from debs, not installed (file, source)"; cat "$W/kvm-addon.extracted"; echo "--- packages (name version installed-KiB, by size)"; cat "$W/kvm-addon.packages"; } > "$OUT.manifest"
cp "$OUT" "$ROOT/out/kvm.sqfs"; cp "$OUT.manifest" "$ROOT/out/kvm.sqfs.manifest"
(cd "$ROOT/out" && sha256sum "omloader-kvm-$VER.sqfs" > "omloader-kvm-$VER.sqfs.sha256")
ls -l "$OUT" "$OUT.manifest"
echo "OMLOADER_KVM_ADDON_SECONDS=$(( $(date +%s) - T0 )) BYTES=$(stat -c %s "$OUT") PACKAGES=$(wc -l < "$W/kvm-addon.packages") VERSION=$VER"
echo "top 10 packages by installed size:"; awk -F'\t' 'NR<=10{printf "  %8d KiB  %s %s\n",$3,$1,$2}' "$W/kvm-addon.packages"
echo "top 15 files:"; tar -tvf "$W/kvm-addon.tar" | sort -k3,3nr | awk 'NR<=15{printf "  %9d  %s\n",$3,$6}'
