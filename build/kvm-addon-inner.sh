#!/bin/bash
# Runs INSIDE the `kvm` image (build/Containerfile, mounted /out). Writes:
#   /out/kvm-addon.tar    files of the packages added on top of the live base (usr/ and etc/ only; usrmerge paths normalised)
#                         + usr/lib/omloader/kvm-addon.release (KEY=VALUE build info, read by `omloader kvm addon`)
#   /out/kvm-addon.packages  name<TAB>version<TAB>installed-size-KiB of the added packages (sorted by size)
#   /out/kvm-addon.skipped   files of added packages outside /usr and /etc (not shipped)
set -euo pipefail
# Slimming (MVP: x86_64 guests, no macOS, no TPM-bound extras): packages whose files are NOT shipped (pulled in only by qemu's optional
# smartcard/usbredir/brlapi modules, or by virtiofsd's uidmap) and individual files that the x86_64 launcher never uses.
EXCL_PKGS="passwd uidmap login.defs libcacard0 libnss3 libnspr4 libpcsclite1 libusbredirparser1t64 libbrlapi0.8"
EXCL_RE='^/usr/bin/(qemu-system-i386|qemu-system-x86_64-microvm|qemu-pr-helper|qemu-vmsr-helper)$|^/usr/lib/udev/hwdb\.bin$|^/usr/lib/x86_64-linux-gnu/qemu/(hw-usb-smartcard|hw-usb-redirect|chardev-baum|hw-s390x-virtio-gpu-ccw|ui-gtk|ui-spice-app)\.so$|^/usr/lib/x86_64-linux-gnu/(libspice-client|libspice-server-glib)|^/usr/share/ovmf/|^/usr/share/OVMF/.*(strictnx|snakeoil)|^/usr/share/qemu/(skiboot\.lid|openbios-|u-boot|slof\.bin|hppa-firmware|palcode-|s390-|petalogix|npcm|opensbi|vof|qemu_vga\.ndrv|trace-events-all|QEMU,|bamboo|canyonlands|pnv)|^/usr/share/seabios/bios-microvm\.bin$'
S=/var/lib/omloader-kvm; O=${OUT_DIR:-/out}; L=$(mktemp -d)
dpkg-query -W -f='${Package}\t${Version}\t${Installed-Size}\n' | sort > "$L/after.txt"
# new packages (or packages whose version changed) relative to the live base
awk -F'\t' 'NR==FNR{b[$1]=$2;next} !($1 in b)||b[$1]!=$2' "$S/before.txt" "$L/after.txt" | sort -t"$(printf '\t')" -k3,3nr > "$O/kvm-addon.packages"
: > "$L/list"; : > "$O/kvm-addon.skipped"
while IFS=$'\t' read -r p v sz; do
  case " $EXCL_PKGS " in *" $p "*) continue;; esac
  dpkg -L "$p" 2>/dev/null || true
done < "$O/kvm-addon.packages" | sed -E 's#^/(lib|lib64|bin|sbin)(/|$)#/usr/\1\2#' | sort -u > "$L/pkgfiles"
# plus files created by maintainer scripts/triggers under /usr (caches), new /etc/alternatives links
find /usr -xdev -newer "$S/marker" \( -type f -o -type l \) > "$L/newer" 2>/dev/null || true
ls -A1 /etc/alternatives | sort | comm -13 "$S/alternatives.before" - | sed 's#^#/etc/alternatives/#' >> "$L/newer"
cat "$L/pkgfiles" "$L/newer" | sort -u | grep -v -E "$EXCL_RE" | grep -v '^$' > "$L/cand" || true
cat "$L/pkgfiles" "$L/newer" | sort -u | grep -E "$EXCL_RE" > "$L/dropped" || true
for p in $EXCL_PKGS; do dpkg -L "$p" 2>/dev/null | sed -E 's#^/(lib|lib64|bin|sbin)(/|$)#/usr/\1\2#' >> "$L/dropped" || true; done
sort -u -o "$L/dropped" "$L/dropped"
cat "$L/cand" | while IFS= read -r f; do
  case "$f" in
    /usr/share/doc/*/copyright|/usr/share/doc/*/*copyright*) ;;
    /usr/share/doc/*|/usr/share/man/*|/usr/share/info/*|/usr/share/locale/*|/usr/share/lintian/*|/usr/share/bug/*|/usr/lib/x86_64-linux-gnu/gbm/*|/var/lib/dpkg/*|/usr/lib/x86_64-linux-gnu/*/*.pyc) continue ;;
  esac
  case "$f" in
    /usr/*|/etc/*) [ -f "$f" ] || [ -L "$f" ] || continue; case "$f" in /etc/ld.so.cache|/etc/passwd*|/etc/group*|/etc/shadow*|/etc/gshadow*) continue;; esac; echo "${f#/}" ;;
    *) [ -f "$f" ] || [ -L "$f" ] && echo "$f" >> "$O/kvm-addon.skipped" ;;
  esac
done > "$L/files"
# guard: NO Mesa/LLVM/z3/GTK anywhere in the add-on (file names and the DT_NEEDED closure of every shipped ELF)
bad=$(grep -E -i '(^|/)(libLLVM|libgallium|libGLX_mesa|libEGL_mesa|libz3|libgtk-3|libgdk-3|libvirglrenderer|libvte|dri/|ui-gtk|ui-spice-app|spice-client|spice-server-glib|opengl\.so)' "$L/files" | grep -v 'ui-opengl\.so' || true)
[ -z "$bad" ] || { echo "kvm-addon-inner: forbidden files in the add-on:" >&2; echo "$bad" >&2; exit 1; }
badneed=$(cd / && while IFS= read -r f; do [ -f "$f" ] && [ ! -L "$f" ] && head -c4 "$f" 2>/dev/null | grep -q ELF && echo "$f"; done < "$L/files" \
  | xargs -r objdump -p 2>/dev/null | grep NEEDED | grep -E -i 'libLLVM|libgallium|GLX_mesa|libz3|libgtk|libgdk|libvirglrenderer|libvte' || true)
[ -z "$badneed" ] || { echo "kvm-addon-inner: forbidden DT_NEEDED in the add-on: $badneed" >&2; exit 1; }
ldd_missing=$(cd / && for f in usr/bin/qemu-system-x86_64 usr/bin/cage usr/lib/x86_64-linux-gnu/qemu/ui-sdl.so usr/lib/x86_64-linux-gnu/qemu/ui-opengl.so usr/lib/x86_64-linux-gnu/qemu/ui-spice-core.so usr/lib/x86_64-linux-gnu/qemu/chardev-spice.so usr/lib/x86_64-linux-gnu/qemu/hw-display-qxl.so usr/lib/x86_64-linux-gnu/libwlroots-0.18.so usr/lib/x86_64-linux-gnu/libSDL2-2.0.so.0; do ldd "$f" | grep 'not found'; done || true)
[ -z "$ldd_missing" ] || { echo "kvm-addon-inner: unresolved libraries: $ldd_missing" >&2; exit 1; }
# closure check: no shared library resolved by ldd may be a file we dropped from the add-on (the base does not have it either)
miss=$(cd / && while IFS= read -r f; do [ -f "$f" ] && [ ! -L "$f" ] && head -c4 "$f" 2>/dev/null | grep -q ELF && ldd "$f" 2>/dev/null | sed -n 's#.*=> \(/[^ ]*\) (.*#\1#p'; done < "$L/files" \
  | sed -E 's#^/(lib|lib64|bin|sbin)(/|$)#/usr/\1\2#' | sort -u | grep -F -x -f "$L/dropped" || true)
[ -z "$miss" ] || { echo "kvm-addon-inner: shipped ELFs need dropped libraries:" >&2; echo "$miss" >&2; exit 1; }
cp "$L/dropped" "$O/kvm-addon.dropped"
# files copied out of .debs without installing them (not in dpkg): listed in the manifest
{ echo "ui-sdl.so\tqemu-system-gui deb (extracted; the package itself is NOT installed: GTK3/vte/virgl/pipewire/jack deps)\t0";
  echo "ui-opengl.so\tqemu-system-modules-opengl deb (extracted; ui-sdl's module dependency, needs libepoxy0 only)\t0";
  echo "ui-spice-core.so, chardev-spice.so, hw-display-qxl.so, audio-spice.so\tqemu-system-modules-spice deb (extracted; ui-spice-app.so dropped: no GTK viewer in the add-on)\t0"; } > "$O/kvm-addon.extracted"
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
  echo "NO_MESA_LLVM_GTK=checked"
  echo "DISPLAY_PATH=cage(WLR_RENDERER=pixman)+qemu -display sdl,gl=off | opt-in -display none -spice (ui-spice-core)"
} > /usr/lib/omloader/kvm-addon.release
echo usr/lib/omloader/kvm-addon.release >> "$L/files"
tar -C / -cf "$O/kvm-addon.tar" --no-recursion --sort=name --mtime="@${SOURCE_DATE_EPOCH:-0}" -T <(sort -u "$L/files")
cp /usr/lib/omloader/kvm-addon.release "$O/kvm-addon.release"
echo "kvm-addon-inner: $(wc -l < "$L/files") files, $(wc -l < "$O/kvm-addon.packages") packages, skipped(non /usr,/etc): $(wc -l < "$O/kvm-addon.skipped")"
