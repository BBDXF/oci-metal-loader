#!/bin/bash
# Extracts kexec, qemu-img, kpartx, sgdisk + their shared libraries from the built mini ISO (out/omloader.iso -> live/live.squashfs) into out/payload-extra/
# (paths preserved), rootless. `make payload` adds the tree to the payload (omloader payload --add): Debian live has no kexec.
# glibc itself (libc, libm, ld-linux, ...) is NOT copied: the Debian live already has it and a mismatching copy would break it.
# Usage: build/payload-extra.sh      Env: ISO (default out/omloader.iso), LIVE_SQUASHFS (use this squashfs, skip the ISO), OUT (default out/payload-extra)
# Needs: xorriso or bsdtar (to read the ISO), unsquashfs, readelf (binutils).
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ISO=${ISO:-$ROOT/out/omloader.iso}; OUT=${OUT:-$ROOT/out/payload-extra}
die() { echo "payload-extra: ERROR: $*" >&2; exit 1; }
for t in unsquashfs readelf; do command -v $t >/dev/null || die "$t not found (apt install squashfs-tools binutils)"; done
T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
SQ=${LIVE_SQUASHFS:-}
if [ -z "$SQ" ]; then
  [ -s "$ISO" ] || die "$ISO not found: build the mini ISO first (make iso), or set ISO=/path/omloader.iso"
  SQ=$T/live.squashfs
  if command -v xorriso >/dev/null; then xorriso -osirrox on -indev "$ISO" -extract /live/live.squashfs "$SQ" >/dev/null 2>&1 || die "cannot extract /live/live.squashfs from $ISO"
  elif command -v bsdtar >/dev/null; then bsdtar -xf "$ISO" -C "$T" live/live.squashfs && mv "$T/live/live.squashfs" "$SQ" || die "cannot extract live/live.squashfs from $ISO"
  else die "need xorriso or bsdtar to read the ISO"; fi
fi
[ -s "$SQ" ] || die "$SQ not found"
unsquashfs -l "$SQ" | sed -n 's#^squashfs-root/##p' > "$T/list"
rm -rf "$OUT"; mkdir -p "$OUT"
ex() { unsquashfs -no-xattrs -f -d "$OUT" "$SQ" "$1" >/dev/null 2>&1 || die "unsquashfs failed for $1"; }
# extract a path from the squashfs; a symlink also pulls in its target (relative to its directory)
fetch() { # $1 = path relative to root
  local p=$1 n=0 l d
  while [ $n -lt 8 ]; do
    ex "$p"; [ -L "$OUT/$p" ] || return 0
    l=$(readlink "$OUT/$p"); d=$(dirname "$p")
    case "$l" in /*) p=${l#/};; *) p=$(realpath -m --relative-to=/ "/$d/$l");; esac
    n=$((n+1))
  done
}
find_lib() { # $1 = soname -> path in the squashfs (usr/lib/x86_64-linux-gnu first)
  local c; for c in usr/lib/x86_64-linux-gnu usr/lib lib/x86_64-linux-gnu usr/lib64 lib64 lib; do grep -qxF "$c/$1" "$T/list" && { echo "$c/$1"; return 0; }; done; return 1; }
SKIP='^(libc|libm|libdl|libpthread|librt|libresolv|libutil|libnsl|libanl|libBrokenLocale)\.so|^ld-linux'
# tools the Debian live lacks but omloader calls (checked against Debian 13.8 live): kexec, qemu-img (pull/import), kpartx, sgdisk
for t in usr/sbin/kexec usr/bin/qemu-img usr/sbin/kpartx usr/sbin/sgdisk; do
  grep -qxF $t "$T/list" || die "$t not in $SQ (kexec-tools / qemu-utils / kpartx / gdisk missing in the live image?)"
  fetch $t
done
# kexec may be a symlink (usr/sbin/kexec -> ...): scan every ELF we extracted, recursively
SEEN=" "; QUEUE=$(cd "$OUT" && find . -type f | sed 's#^\./##')
while [ -n "$QUEUE" ]; do
  NEXT=
  for f in $QUEUE; do
    for so in $(readelf -d "$OUT/$f" 2>/dev/null | sed -n 's/.*(NEEDED).*\[\(.*\)\]/\1/p'); do
      [[ $so =~ $SKIP ]] && continue
      case "$SEEN" in *" $so "*) continue;; esac; SEEN="$SEEN$so "
      p=$(find_lib "$so") || die "library $so (needed by $f) not found in $SQ"
      fetch "$p"; NEXT="$NEXT $p"
    done
  done
  QUEUE=$NEXT
done
echo "payload-extra: $(find "$OUT" -type f | wc -l) files, $(du -sh "$OUT" | cut -f1) in $OUT (kexec + libs:$SEEN)"
