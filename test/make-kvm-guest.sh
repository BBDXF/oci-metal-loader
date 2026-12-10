#!/bin/bash
# Run ON THE REMOTE. Builds the kvm-vm e2e guest for direct-kernel boot (image.yaml kvm.debug.*, test-only):
# out/kvm-guest/{vmlinuz,initrd.img,base.raw} = fixture kernel + (fixture initramfs [has the modules] + a tiny cpio with a static busybox and
# test/kvm/guest-init as /init) + a 64 MiB empty raw disk. Needs out/fixture-{vmlinuz,initrd.img} (test/make-fixture.sh) and a static busybox.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"; O=$ROOT/out; G=$O/kvm-guest
BB=${BUSYBOX:-$(command -v busybox || true)}
[ -x "$BB" ] && ! ldd "$BB" >/dev/null 2>&1 || { echo "need a static busybox (apt install busybox-static)"; exit 1; }
[ -f $O/fixture-vmlinuz ] && [ -f $O/fixture-initrd.img ] || { echo "run test/make-fixture.sh first"; exit 1; }
rm -rf $G; mkdir -p $G $ROOT/work/kvm-guest-root/bin
R=$ROOT/work/kvm-guest-root; rm -rf $R; mkdir -p $R/bin $R/proc $R/sys $R/dev $R/tmp
cp $BB $R/bin/busybox; for a in sh sleep cat dd tr grep sort cmp cp ls head uname poweroff mount umount mkdir sync echo; do ln -s busybox $R/bin/$a; done
install -m755 $ROOT/test/kvm/guest-init $R/init
(cd $R && find . | cpio -o -H newc --quiet | gzip -1) > $G/extra.cpio.gz
cat $O/fixture-initrd.img $G/extra.cpio.gz > $G/initrd.img
cp $O/fixture-vmlinuz $G/vmlinuz; truncate -s 64M $G/base.raw
rm -rf $R; ls -l $G
