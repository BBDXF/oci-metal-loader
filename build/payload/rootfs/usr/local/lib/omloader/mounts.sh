#!/bin/bash
# omloader-mounts.service: find and mount the snapshot store (OMLOADER) and VTOYDATA, write /run/omloader/env.
#   data partition  (images, boot.yaml, store file; everything under <data>/omloader/): 1. kernel flag omloader.data=LABEL=x|UUID=x|/dev/x,
#                    2. the partition labelled VTOYDATA, 3. the partition that holds the ISO file stage 1 found (/run/omloader/medium.env),
#                    whatever its label.
#   start (default)  store precedence: 1. a real ext4/xfs/btrfs partition labelled OMLOADER, 2. an ext4 store FILE
#                    (label OMLOADER, `omloader store find`) on the data partition (exfat/ntfs/vfat/ext4...),
#                    3. nothing (SNAPOK=0: /mnt/snap stays on the loader's tmpfs, i.e. ephemeral).
#   stop             clean shutdown order: store ext4 (umount) -> loop device -> host fs (umount, else remount ro).
export PATH=/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
if [ "$1" = stop ]; then
  . /run/omloader/env 2>/dev/null; . /run/omloader/medium.env 2>/dev/null
  systemctl stop omloader-store-create.service 2>/dev/null   # a running background creation must not hold the host fs
  sync
  mountpoint -q /mnt/snap && umount /mnt/snap
  if [ -n "$STOREFILE" ]; then
    for l in $(losetup -j "$STOREFILE" --noheadings -O NAME 2>/dev/null); do losetup -d "$l" 2>/dev/null; done
  fi
  sync
  if mountpoint -q /mnt/images; then umount /mnt/images 2>/dev/null || mount -i -o remount,ro /mnt/images 2>/dev/null; fi
  sync
  # The ISO's host partition was mounted by stage 1 (/run/medium-host) and /mnt/images was only a bind of it: umount above left it rw.
  # Kernels >= 6.14 clear the exFAT dirty flag (and the in-kernel ntfs driver of 7.x its dirty flag) only on remount-ro/umount, no longer on sync.
  # (ntfs-3g/FUSE is handled below by the daemon exit.) `mount -i`: no mount.<fstype> helper: Debian's mount.ntfs is ntfs-3g, which refuses remounts.
  if [ "$MEDIUM_HOST_RW" = 1 ] && [ -n "$MEDIUM_HOST_MNT" ] && mountpoint -q "$MEDIUM_HOST_MNT" && ! { [ "$MEDIUM_HOST_FS" = ntfs ] && [ "$MEDIUM_HOST_DRV" != ntfs3 ]; }; then
    E=$(mount -i -o remount,ro "$MEDIUM_HOST_MNT" 2>&1) || { echo "omloader: remount ro of $MEDIUM_HOST_MNT refused: $E" > /dev/console 2>/dev/null; dmesg | tail -4 > /dev/console 2>/dev/null; }
    sync
  fi
  # NTFS host mounted by stage 1 with the ntfs-3g FALLBACK (rw): let the FUSE daemon exit cleanly (clears the NTFS dirty flag). The kernel
  # mount stays (the live root runs from the ISO on it), so do this last.
  if [ "$MEDIUM_HOST_FS" = ntfs ] && [ "$MEDIUM_HOST_RW" = 1 ] && [ "$MEDIUM_HOST_DRV" != ntfs3 ]; then
    for d in /proc/[0-9]*; do case "$(cat $d/comm 2>/dev/null)" in ntfs-3g|@ntfs-3g) kill -TERM "${d#/proc/}" 2>/dev/null;; esac; done
  fi
  exit 0
fi
CMD=$(cat /proc/cmdline)
arg() { local a; for a in $CMD; do case "$a" in "$1="*) echo "${a#*=}"; return;; esac; done; }
echo "OMLOADER_LOADER: starting (kernel $(uname -r))"
mkdir -p /mnt/snap /mnt/images /run/omloader
# Only wait (<= 15 s) when the command line asks for an automatic action; otherwise a plain shell must not be delayed.
MAXTRY=1
for k in omloader.image omloader.hook omloader.selftest; do [ -n "$(arg $k)" ] && MAXTRY=30; done
. /run/omloader/medium.env 2>/dev/null   # MEDIUM_HOST_DEV/MNT/FS: written by stage 1 when the ISO is a file (Ventoy, iso-scan)
# Injected live boot (Debian live-boot, F6 menu): no stage 1, so no medium.env. live-boot's findiso= mounts the partition holding the
# ISO file (ro) on /run/live/findiso: derive the same variables from it (MEDIUM_LIVE=1: hmount remounts it rw and bind-mounts it).
if [ -z "$MEDIUM_VIA" ] && mountpoint -q /run/live/findiso 2>/dev/null; then
  _d=$(findmnt -n -o SOURCE /run/live/findiso 2>/dev/null); _f=$(findmnt -n -o FSTYPE /run/live/findiso 2>/dev/null)
  if [ -b "$_d" ]; then
    MEDIUM_VIA=iso-scan; MEDIUM_LIVE=1; MEDIUM_HOST_DEV=$_d; MEDIUM_HOST_FS=$_f; MEDIUM_HOST_MNT=/run/live/findiso; MEDIUM_HOST_RW=0
    MEDIUM_HOST_DRV=$_f; MEDIUM_ISO=$(arg findiso)
    printf 'MEDIUM_VIA=iso-scan\nMEDIUM_LIVE=1\nMEDIUM_HOST_DEV=%s\nMEDIUM_HOST_FS=%s\nMEDIUM_HOST_MNT=%s\nMEDIUM_HOST_RW=0\nMEDIUM_HOST_DRV=%s\nMEDIUM_ISO=%s\n' \
      "$_d" "$_f" "$MEDIUM_HOST_MNT" "$_f" "$MEDIUM_ISO" > /run/omloader/medium.env
  fi
fi
HOSTDEV=; [ "$MEDIUM_VIA" = iso-scan ] && [ -b "$MEDIUM_HOST_DEV" ] && HOSTDEV=$MEDIUM_HOST_DEV
resolve_dev() { case "$1" in LABEL=*) blkid -L "${1#LABEL=}";; UUID=*) blkid -U "${1#UUID=}";; *) echo "$1";; esac 2>/dev/null; }
DATAARG=$(arg omloader.data)
SNAPDEV=; IMGDEV=; i=0; j=
while :; do
  if [ -z "$SNAPDEV" ]; then
    d=$(blkid -L OMLOADER 2>/dev/null)
    # only a real Linux filesystem counts (an exfat/ntfs volume that happens to carry the label is not a store)
    case "$(blkid -o value -s TYPE "$d" 2>/dev/null)" in ext4|xfs|btrfs) SNAPDEV=$d;; esac
  fi
  if [ -z "$IMGDEV" ]; then
    if [ -n "$DATAARG" ]; then IMGDEV=$(resolve_dev "$DATAARG"); [ -b "$IMGDEV" ] || IMGDEV=
    else
      IMGDEV=$(blkid -L VTOYDATA 2>/dev/null)
      # no VTOYDATA partition (yet): the partition holding the ISO is the data partition (give a slow VTOYDATA USB ~2 s)
      [ -z "$IMGDEV" ] && [ -n "$HOSTDEV" ] && [ $i -ge $((MAXTRY-1 < 4 ? MAXTRY-1 : 4)) ] && IMGDEV=$HOSTDEV
    fi
  fi
  [ -n "$SNAPDEV" ] && [ -n "$IMGDEV" ] && break
  i=$((i+1)); [ $i -ge $MAXTRY ] && break
  # store-file mode has no OMLOADER partition: once the host partition is there, give a (slow) partition only ~3 s more
  [ -n "$IMGDEV" ] && [ -z "$j" ] && j=$i
  [ -n "$j" ] && [ $((i-j)) -ge 6 ] && break
  sleep 0.5
done
SNAPOK=0; STOREFILE=; STOREERR=; IMGRW=0
# 1. real partition
if [ -n "$SNAPDEV" ]; then
  ST=$(blkid -o value -s TYPE "$SNAPDEV"); mount -t "$ST" -o rw "$SNAPDEV" /mnt/snap && SNAPOK=1
fi
# host partition (images; also the store file's host). NTFS: the in-kernel driver if the kernel has it (ntfs3 up to 7.0, "ntfs" from 7.1), else ntfs-3g
# (FUSE). A dirty/hibernated (Windows fast startup) volume refuses rw: it is then mounted
# read-only (images stay usable, a store file on it is not).
IMAGES_ROOT=/mnt/snap/omloader/images
if [ -n "$IMGDEV" ]; then
  T=$(blkid -o value -s TYPE "$IMGDEV"); MT=$T
  if [ "$T" = ntfs ]; then
    if grep -qw ntfs3 /proc/filesystems || modprobe ntfs3 2>/dev/null; then MT=ntfs3; elif grep -qw ntfs /proc/filesystems || modprobe ntfs 2>/dev/null; then MT=ntfs; else MT=ntfs-3g; modprobe fuse 2>/dev/null; fi
  fi
  : > /run/omloader/hostmount.err
  # ntfs-3g is a FUSE daemon that must outlive `systemctl switch-root` (container handoff) and the guest's shutdown
  # killall: systemd spares processes whose argv[0] starts with '@' ("root storage daemon" convention).
  # The ISO's host partition was already mounted by stage 1 (an NTFS one by ntfs-3g, which cannot be mounted twice): reuse it.
  hmount() { if [ "$MEDIUM_LIVE" = 1 ] && [ "$IMGDEV" = "$HOSTDEV" ] && mountpoint -q "$MEDIUM_HOST_MNT"; then
      # live-boot's findiso mount is read-only: remount rw for a rw request (best effort), then expose it on /mnt/images
      if [ "$1" != "ro,noatime" ]; then mount -i -o remount,rw "$MEDIUM_HOST_MNT" || return 1; MEDIUM_HOST_RW=1; sed -i 's/^MEDIUM_HOST_RW=.*/MEDIUM_HOST_RW=1/' /run/omloader/medium.env; fi
      mount --bind "$MEDIUM_HOST_MNT" /mnt/images
    elif [ "$IMGDEV" = "$HOSTDEV" ] && [ "$T" = ntfs ] && mountpoint -q "$MEDIUM_HOST_MNT"; then
      grep -q " $MEDIUM_HOST_MNT .* ro[ ,]" /proc/mounts && [ "$1" != "ro,noatime" ] && { echo "host mounted read-only by stage 1" >&2; return 1; }
      mount --bind "$MEDIUM_HOST_MNT" /mnt/images
    elif [ "$MT" = ntfs-3g ]; then bash -c 'exec -a @ntfs-3g /usr/bin/ntfs-3g "$@"' ntfs-3g "$IMGDEV" /mnt/images -o "$1"; else mount $([ "$MT" = ntfs ] && echo -i) -t "$MT" -o "$1" "$IMGDEV" /mnt/images; fi; }
  if hmount rw,noatime 2>>/run/omloader/hostmount.err; then
    IMAGES_ROOT=/mnt/images/omloader/images; IMGRW=1
  elif [ "$T" = ntfs ] && hmount ro,noatime 2>>/run/omloader/hostmount.err; then
    IMAGES_ROOT=/mnt/images/omloader/images; STOREERR=host-readonly
    echo "OMLOADER_LOADER: WARNING: $IMGDEV (ntfs, $MT) could not be mounted read-write (dirty / hibernated by Windows? fast startup?): mounted READ-ONLY. $(tail -1 /run/omloader/hostmount.err)"
  else
    echo "OMLOADER_LOADER: WARNING: mounting $IMGDEV ($T) failed: $(tail -1 /run/omloader/hostmount.err)"
  fi
fi
# 2. store file on the host partition
# omloader.store=off (kernel cmdline): do not attach a store file (maintenance: check/grow it offline)
if [ $SNAPOK = 0 ] && [ -n "$IMGDEV" ] && [ "$(arg omloader.store)" != off ] && mountpoint -q /mnt/images; then
  CFG=; [ -r /mnt/images/omloader/boot.yaml ] && CFG="-c /mnt/images/omloader/boot.yaml"
  : > /run/omloader/store.log
  SF=$(omloader store find --host-root /mnt/images --host-dev "$IMGDEV" $CFG 2>/run/omloader/store-find.err)
  # no store file: create omloader/store.img (config auto_create/size; never fatal)
  if [ -z "$SF" ] && ! grep -q 'does not match' /run/omloader/store-find.err 2>/dev/null; then
    if [ $IMGRW != 1 ]; then
      echo "OMLOADER_LOADER: store auto-create skipped: host partition is read-only (Windows fast startup/hibernation -> shut down fully, then reboot)" | tee -a /run/omloader/store.log
    else
      # background creation (never blocks the TUI): omloader-store-create.service; the loader runs RAM-only until it is done and
      # uses the store from the next boot (a guest start cancels a running creation, see docs/store-file.md)
      echo "OMLOADER_LOADER: no store file: creating omloader/store.img in the background (RAM-only snapshots until the next boot)" | tee -a /run/omloader/store.log
      echo "creating 0 0" > /run/omloader/store-create.status
      echo "HOSTROOT=/mnt/images" > /run/omloader/store-create.env; echo "CFG=\"$CFG\"" >> /run/omloader/store-create.env
      systemctl start --no-block omloader-store-create.service 2>/dev/null || true
    fi
  fi
  { sed 's/^/OMLOADER_LOADER: /' /run/omloader/store-find.err; } | tee -a /run/omloader/store.log
  if [ -n "$SF" ]; then
    if [ $IMGRW != 1 ]; then
      STOREERR=host-readonly
      echo "OMLOADER_LOADER: WARNING: store file $SF is on a read-only host partition: not usable (snapshots stay in RAM, ephemeral). Fix the host fs (chkdsk / disable Windows fast startup), then reboot."
    elif L=$(losetup -f --show "$SF") && mount -t ext4 -o rw "$L" /mnt/snap; then
      SNAPOK=1; SNAPDEV=$L; STOREFILE=$SF
      echo "OMLOADER_LOADER: store file $SF attached as $L and mounted on /mnt/snap"
    else
      [ -n "$L" ] && losetup -d "$L" 2>/dev/null
      STOREERR=mount-failed
      echo "OMLOADER_LOADER: WARNING: store file $SF could not be mounted (try: omloader store check --path $SF)"
    fi
  elif grep -q 'does not match' /run/omloader/store-find.err 2>/dev/null; then
    echo "OMLOADER_LOADER: store file search skipped: $(cat /run/omloader/store-find.err)"
  fi
fi
[ $SNAPOK = 1 ] && mkdir -p /mnt/snap/snapshots 2>/dev/null
# no store: ephemeral snapshots on a tmpfs (the live root is an overlay, which is not usable as overlay upperdir)
[ $SNAPOK = 0 ] && ! mountpoint -q /mnt/snap && mount -t tmpfs -o mode=755 tmpfs /mnt/snap 2>/dev/null
echo "OMLOADER_LOADER: snap=${SNAPDEV:-none}(mounted=$SNAPOK${STOREFILE:+ store-file=$STOREFILE}${STOREERR:+ store-error=$STOREERR}) images=${IMGDEV:-none} images_root=$IMAGES_ROOT"
[ -d "$IMAGES_ROOT" ] && echo "OMLOADER_LOADER: images: $(ls $IMAGES_ROOT | tr '\n' ' ')"
/usr/local/lib/omloader/firmware.sh /mnt/images/omloader/firmware || true
cat > /run/omloader/env <<ENV
IMAGES_ROOT=$IMAGES_ROOT
SNAPDEV=$SNAPDEV
IMGDEV=$IMGDEV
SNAPOK=$SNAPOK
STOREFILE=$STOREFILE
STOREERR=$STOREERR
IMGRW=$IMGRW
ENV
exit 0
