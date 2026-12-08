#!/bin/bash
# Runs INSIDE the `kvm` image (build/Containerfile, mounted /out). Writes:
#   /out/kvm-addon.tar    files of the packages added on top of the live base (usr/ and etc/ only; usrmerge paths normalised)
#                         + usr/lib/omloader/kvm-addon.release (KEY=VALUE build info, read by `omloader kvm addon`)
#   /out/kvm-addon.packages  name<TAB>version<TAB>installed-size-KiB of the added packages (sorted by size)
#   /out/kvm-addon.skipped   files of added packages outside /usr and /etc (not shipped)
set -euo pipefail
S=/var/lib/omloader-kvm; O=${OUT_DIR:-/out}; L=$(mktemp -d)
dpkg-query -W -f='${Package}\t${Version}\t${Installed-Size}\n' | sort > "$L/after.txt"
# new packages (or packages whose version changed) relative to the live base
awk -F'\t' 'NR==FNR{b[$1]=$2;next} !($1 in b)||b[$1]!=$2' "$S/before.txt" "$L/after.txt" | sort -t"$(printf '\t')" -k3,3nr > "$O/kvm-addon.packages"
: > "$L/list"; : > "$O/kvm-addon.skipped"
while IFS=$'\t' read -r p v sz; do
  dpkg -L "$p" 2>/dev/null || true
done < "$O/kvm-addon.packages" | sed -E 's#^/(lib|lib64|bin|sbin)(/|$)#/usr/\1\2#' | sort -u > "$L/pkgfiles"
# plus files created by maintainer scripts/triggers under /usr (caches), new /etc/alternatives links
find /usr -xdev -newer "$S/marker" \( -type f -o -type l \) > "$L/newer" 2>/dev/null || true
ls -A1 /etc/alternatives | sort | comm -13 "$S/alternatives.before" - | sed 's#^#/etc/alternatives/#' >> "$L/newer"
cat "$L/pkgfiles" "$L/newer" | sort -u | while IFS= read -r f; do
  case "$f" in
    /usr/share/doc/*/copyright|/usr/share/doc/*/*copyright*) ;;
    /usr/share/doc/*|/usr/share/man/*|/usr/share/info/*|/usr/share/locale/*|/usr/share/lintian/*|/var/lib/dpkg/*|/usr/lib/x86_64-linux-gnu/*/*.pyc) continue ;;
  esac
  case "$f" in
    /usr/*|/etc/*) [ -f "$f" ] || [ -L "$f" ] || continue; case "$f" in /etc/ld.so.cache|/etc/passwd*|/etc/group*|/etc/shadow*|/etc/gshadow*) continue;; esac; echo "${f#/}" ;;
    *) [ -f "$f" ] || [ -L "$f" ] && echo "$f" >> "$O/kvm-addon.skipped" ;;
  esac
done > "$L/files"
# release/build info (libc6 version at build time + the minimum glibc symbol version the shipped ELFs need)
mkdir -p /usr/lib/omloader
need=$(cd / && while IFS= read -r f; do [ -f "$f" ] && [ ! -L "$f" ] && head -c4 "$f" 2>/dev/null | grep -q ELF && echo "$f"; done < "$L/files" \
  | xargs -r objdump -T 2>/dev/null | grep -o 'GLIBC_[0-9.]*' | sed 's/GLIBC_//' | sort -uV | tail -1 || true)
{
  echo "KVM_ADDON_VERSION=${OML_VERSION:-dev}"
  echo "DEBIAN_VERSION=$(cat /etc/debian_version)"
  echo "LIBC6_VERSION=$(dpkg-query -W -f='${Version}' libc6)"
  echo "REQUIRES_GLIBC=${need:-2.36}"
  echo "BUILD_DATE=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "PACKAGES=$(wc -l < "$O/kvm-addon.packages")"
} > /usr/lib/omloader/kvm-addon.release
echo usr/lib/omloader/kvm-addon.release >> "$L/files"
tar -C / -cf "$O/kvm-addon.tar" --no-recursion --sort=name --mtime="@${SOURCE_DATE_EPOCH:-0}" -T <(sort -u "$L/files")
cp /usr/lib/omloader/kvm-addon.release "$O/kvm-addon.release"
echo "kvm-addon-inner: $(wc -l < "$L/files") files, $(wc -l < "$O/kvm-addon.packages") packages, skipped(non /usr,/etc): $(wc -l < "$O/kvm-addon.skipped")"
