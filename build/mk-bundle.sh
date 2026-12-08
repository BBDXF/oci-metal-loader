#!/bin/bash
# Builds out/omloader-<version>.zip: ONE bundle whose zip root = ROOT of the Ventoy data partition. Extract it there.
#   ventoy/ventoy_grub.cfg, ventoy/ventoy.json.example, omloader/omloader-mini.iso, omloader/inject/omloader-payload.cpio.gz,
#   omloader/{boot.yaml,sources.yaml}, omloader/{images,lives,firmware}/README.txt, schema/, examples/, README-FIRST.txt
# Needs out/omloader.iso (make iso) and out/omloader-payload.cpio.gz (make payload); override with ISO=, PAYLOAD=.
# ISO and payload are stored without recompression. Needs `zip`. Env: OML_VERSION, SOURCE_DATE_EPOCH (default: last commit time) -> deterministic zip.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
VER=$("$ROOT/build/version.sh")
SDE=${SOURCE_DATE_EPOCH:-$(git -C "$ROOT" log -1 --format=%ct 2>/dev/null || date +%s)}
ISO=${ISO:-$ROOT/out/omloader.iso}; PAYLOAD=${PAYLOAD:-$ROOT/out/omloader-payload.cpio.gz}
[ -s "$ISO" ] || { echo "$ISO not found (make iso)" >&2; exit 1; }
[ -s "$PAYLOAD" ] || { echo "$PAYLOAD not found (make payload)" >&2; exit 1; }
command -v zip >/dev/null || { echo "zip not found" >&2; exit 1; }
OUT=$ROOT/out/omloader-$VER.zip
S=$(mktemp -d); trap 'rm -rf "$S"' EXIT
cp -r "$ROOT/build/config-pkg/." "$S/"
cp "$ROOT/configs/sources.yaml" "$S/omloader/sources.yaml"
cp -r "$ROOT/schema" "$ROOT/examples" "$S/"
mkdir -p "$S/omloader/lives" "$S/omloader/inject"
printf 'Put external Debian live ISOs here (omloader/lives/*.iso, Debian only, no spaces in the name).\nDebian-Live-ISO 放这里（仅 Debian，文件名不含空格）。\n' > "$S/omloader/lives/README.txt"
mkdir -p "$S/omloader/addons"
printf 'Optional KVM add-on (kvm-vm images): download omloader-kvm-<version>.sqfs from the same release, save it here as kvm.sqfs. It is NOT in the zip (about 200 MB).\nKVM 扩展包（kvm-vm 镜像需要）：从同一 release 下载 omloader-kvm-<版本>.sqfs，保存为本目录下的 kvm.sqfs（不在 zip 内，约 200 MB）。\n' > "$S/omloader/addons/README.txt"
cp "$ISO" "$S/omloader/omloader-mini.iso"
cp "$PAYLOAD" "$S/omloader/inject/omloader-payload.cpio.gz"
mkdir -p "$ROOT/out"; rm -f "$OUT"
find "$S" -exec touch -h -d "@$SDE" {} +
(cd "$S"
 find . -type f ! -name '*.iso' ! -name '*.cpio.gz' | LC_ALL=C sort | sed 's#^\./##' | zip -X -q -9 "$OUT" -@
 find . -type f \( -name '*.iso' -o -name '*.cpio.gz' \) | LC_ALL=C sort | sed 's#^\./##' | zip -X -q -0 "$OUT" -@)
echo "built $OUT"; ls -l "$OUT"
