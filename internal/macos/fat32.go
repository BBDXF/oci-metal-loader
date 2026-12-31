package macos

// Minimal FAT32 disk-image builder (pure Go, no hdiutil/mkdosfs/mtools): MBR + one FAT32 partition
// holding a fixed small tree. Used for the macOS recovery media:
//
//	com.apple.recovery.boot/
//	    BaseSystem.dmg
//	    BaseSystem.chunklist
//
// which is the layout OpenCorePkg's build-image.sh produces (hdiutil MBR + fat32 + cp) and what
// OpenCore scans for on the attached recovery disk.
//
// On-disk details follow edk2's FatPkg (the FAT32 reader inside OVMF, used by OpenCore on EFI):
//
//   - FAT32 is detected by SectorsPerFat(u16 @0x16) == 0 together with LargeSectorsPerFat(u32 @0x24) != 0;
//     FatPkg additionally requires FsVersion(u16 @0x2A) == 0, ExtendedFlags bit 0x80 clear and at least
//     65525 data clusters (MaxCluster >= FAT_MAX_FAT16_CLUSTER) -> 4 KiB clusters and >= 256 MiB of data.
//   - LFN entries (FatPkg FatFileSystem.h): ordinal @0x00 (|0x40 on the last chunk), 5 UCS-2 chars @0x01,
//     attributes 0x0F @0x0B, type 0 @0x0C, SFN checksum (rotr8-add over the 11 SFN bytes) @0x0D,
//     6 UCS-2 chars @0x0E, must-be-zero u16 @0x1A, 2 UCS-2 chars @0x1C. Chunks are stored so that the
//     chunk adjacent to the SFN entry is ordinal 1 (start of the name) and the chunk farthest from it is
//     the highest ordinal with the 0x40 flag (end of the name) - FatPkg's FatLoadLongNameEntry reads
//     backwards from the SFN and validates exactly that.
//   - FatPkg skips entries whose attribute has the volume-id bit (0x08) while enumerating, so the volume
//     label and the LFN entries never show up as files; "."/".." (attribute 0x10) are resolved by name in
//     FatLocateOFile, but are written anyway (mtools/syslinux/Windows convention).
//   - The dirty flag lives in FAT entry #1 (FatPkg FatAccessVolumeDirty reads FatPos+FatEntrySize); only
//     the write path touches it, so the mkfs.fat value 0x0FFFFFFF is mirrored.
//
// File data is streamed (the BaseSystem.dmg is ~1 GB), only the FAT table and directory clusters are
// built in memory.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	fatSectorSize  = 512
	fatSecPerClus  = 8 // 4 KiB clusters
	fatClusterSize = fatSectorSize * fatSecPerClus
	fatReservedSec = 32 // boot sector + fsinfo + slack
	fatPartLba     = 2048
	fatNumFats     = 2
	fatMedia       = 0xF8
	fatRootCluster = 2
	fatEOF         = 0x0FFFFFF8

	fatAttrVolumeID = 0x08
	fatAttrDir      = 0x10
	fatAttrArchive  = 0x20
	fatAttrLFN      = 0x0F
)

// Fat32File is one file or directory of a Fat32 image. Path is "/"-separated relative to the image
// root; parent components are created as directories. Data nil and Src nil marks a directory; a file
// carries either inline Data or a streamed Src (with SrcSize).
type Fat32File struct {
	Path    string
	Data    []byte
	Src     io.Reader
	SrcSize int64
}

func (f Fat32File) size() (int64, error) {
	if f.Src != nil {
		if f.Data != nil {
			return 0, fmt.Errorf("macos fat32: %s: Data and Src are mutually exclusive", f.Path)
		}
		if f.SrcSize <= 0 {
			return 0, fmt.Errorf("macos fat32: %s: SrcSize must be > 0 for streamed files", f.Path)
		}
		return f.SrcSize, nil
	}
	return int64(len(f.Data)), nil
}

func (f Fat32File) isDir() bool { return f.Src == nil && f.Data == nil }

// fatDir is one directory of the tree being built.
type fatDir struct {
	name    string
	parent  *fatDir
	entries []*fatNode
	cluster uint32
	nClus   uint32 // clusters the directory spans (1 = the common case)
}

// fatNode is one entry (file or directory) of a fatDir.
type fatNode struct {
	name    string
	sfn     [11]byte
	dir     *fatDir // non-nil for directories
	file    *Fat32File
	cluster uint32
	size    int64
	nClus   uint32
	lfnCnt  int
}

func (d *fatDir) child(name string) *fatNode {
	for _, e := range d.entries {
		if e.name == name {
			return e
		}
	}
	return nil
}

// BuildFat32Image builds the image and writes it to dst (created/truncated). Returns the image size.
func BuildFat32Image(dst string, label string, files []Fat32File) (int64, error) {
	if label == "" {
		label = "RECOVERY"
	}
	label = strings.ToUpper(strings.TrimSpace(label))
	if label == "" || len(label) > 11 {
		return 0, fmt.Errorf("macos fat32: invalid volume label %q (1-11 characters)", label)
	}

	// ---- tree ----
	root := &fatDir{name: ""}
	allDirs := []*fatDir{root} // directories in creation order (root first)
	var allFiles []*fatNode
	for _, fi := range files {
		size, err := fi.size()
		if err != nil {
			return 0, err
		}
		parts := strings.Split(strings.Trim(fi.Path, "/"), "/")
		cur := root
		for _, p := range parts[:len(parts)-1] {
			if e := cur.child(p); e != nil && e.dir == nil {
				return 0, fmt.Errorf("macos fat32: %q is both a file and a directory", fi.Path)
			} else if e == nil {
				d := &fatDir{name: p, parent: cur}
				cur.entries = append(cur.entries, &fatNode{name: p, dir: d, lfnCnt: (len(p) + 12) / 13})
				cur = d
				allDirs = append(allDirs, d)
			} else {
				cur = e.dir
			}
		}
		last := parts[len(parts)-1]
		if cur.child(last) != nil {
			return 0, fmt.Errorf("macos fat32: duplicate entry %q", fi.Path)
		}
		node := &fatNode{name: last, size: size}
		if fi.isDir() {
			node.dir = &fatDir{name: last, parent: cur}
			node.lfnCnt = (len(last) + 12) / 13
			allDirs = append(allDirs, node.dir)
		} else {
			node.file = &fi
			node.lfnCnt = (len(last) + 12) / 13
			allFiles = append(allFiles, node)
		}
		cur.entries = append(cur.entries, node)
	}
	if len(allFiles) == 0 {
		return 0, fmt.Errorf("macos fat32: no files")
	}

	// ---- clusters ----
	// A directory spans ceil(entries/128) clusters (128 x 32-byte entries per 4 KiB cluster); the
	// root and every directory except the last cluster of a chain ends with FAT EOF.
	dirEnts := func(d *fatDir) int {
		n := 2 // "." and ".."
		if d == root {
			n++ // volume label
		}
		for _, e := range d.entries {
			n += e.lfnCnt + 1
		}
		return n
	}
	next := uint32(fatRootCluster + 1)
	root.cluster = fatRootCluster
	root.nClus = 1
	for _, d := range allDirs {
		if d == root {
			continue
		}
		d.cluster = next
		d.nClus = uint32((dirEnts(d) + 127) / 128)
		if d.nClus == 0 {
			d.nClus = 1
		}
		next += d.nClus
	}
	for _, f := range allFiles {
		if f.size == 0 {
			f.nClus = 0
			continue
		}
		f.nClus = uint32((f.size + fatClusterSize - 1) / fatClusterSize)
		f.cluster = next
		next += f.nClus
	}
	dataClusters := next - fatRootCluster // clusters 2..next-1
	fatEntries := int(dataClusters) + 2
	fatSectors := (fatEntries*4 + fatSectorSize - 1) / fatSectorSize
	totalSectors := int64(fatReservedSec) + int64(fatNumFats*fatSectors) + int64(dataClusters)*fatSecPerClus

	// ---- SFN names (per directory, collision-checked) ----
	for _, d := range allDirs {
		taken := map[string]bool{}
		for _, e := range d.entries {
			e.sfn = fatMakeSfn(e.name, taken)
			taken[string(e.sfn[:])] = true
		}
	}

	// ---- FAT ----
	fat := make([]uint32, fatEntries)
	fat[0] = fatEOF | fatMedia
	fat[1] = 0x0FFFFFFF
	fat[fatRootCluster] = fatEOF
	for _, d := range allDirs {
		if d == root {
			continue
		}
		for i := uint32(0); i < d.nClus; i++ {
			c := d.cluster + i
			if i == d.nClus-1 {
				fat[c] = fatEOF
			} else {
				fat[c] = c + 1
			}
		}
	}
	for _, f := range allFiles {
		for i := uint32(0); i < f.nClus; i++ {
			c := f.cluster + i
			if i == f.nClus-1 {
				fat[c] = fatEOF
			} else {
				fat[c] = c + 1
			}
		}
	}
	fatBuf := make([]byte, fatSectors*fatSectorSize)
	for i, v := range fat {
		binary.LittleEndian.PutUint32(fatBuf[i*4:], v)
	}

	// ---- write the image ----
	out, err := os.Create(dst)
	if err != nil {
		return 0, err
	}
	defer out.Close()
	diskSectors := int64(fatPartLba) + totalSectors
	if err := out.Truncate(diskSectors * fatSectorSize); err != nil {
		return 0, err
	}
	partBase := int64(fatPartLba) * fatSectorSize
	fatBase := partBase + int64(fatReservedSec)*fatSectorSize
	dataBase := fatBase + int64(fatNumFats)*int64(fatSectors)*fatSectorSize
	clusOff := func(c uint32) int64 { return dataBase + int64(c-fatRootCluster)*fatClusterSize }

	if err := writeAt(out, 0, fatMBR(totalSectors)); err != nil {
		return 0, err
	}
	if err := writeAt(out, partBase, fatBootSector(label, totalSectors, fatSectors)); err != nil {
		return 0, err
	}
	used := uint32(1) // the root cluster itself
	for _, d := range allDirs {
		if d != root {
			used += d.nClus
		}
	}
	for _, f := range allFiles {
		used += f.nClus
	}
	if err := writeAt(out, partBase+fatSectorSize, fatFSInfo(dataClusters-used, next-1)); err != nil {
		return 0, err
	}
	if err := writeAt(out, fatBase, fatBuf); err != nil {
		return 0, err
	}
	if err := writeAt(out, fatBase+int64(fatSectors)*fatSectorSize, fatBuf); err != nil {
		return 0, err
	}

	// directories
	for _, d := range allDirs {
		entries, err := fatDirEntries(d, root, label)
		if err != nil {
			return 0, err
		}
		for i := uint32(0); i < d.nClus; i++ {
			off := int(i) * fatClusterSize
			if err := writeAt(out, clusOff(d.cluster+i), entries[off:off+fatClusterSize]); err != nil {
				return 0, err
			}
		}
	}
	// file data (streamed)
	buf := make([]byte, fatClusterSize)
	for _, f := range allFiles {
		if f.nClus == 0 {
			continue
		}
		var src io.Reader
		if f.file.Src != nil {
			src = f.file.Src
		} else {
			src = bytes.NewReader(f.file.Data)
		}
		off := clusOff(f.cluster)
		var written int64
		for written < f.size {
			want := int64(len(buf))
			if left := f.size - written; left < want {
				want = left
			}
			n, rerr := io.ReadFull(src, buf[:want])
			if n > 0 {
				if err := writeAt(out, off+written, buf[:n]); err != nil {
					return 0, err
				}
				written += int64(n)
			}
			if rerr == io.EOF || rerr == io.ErrUnexpectedEOF {
				break
			}
			if rerr != nil {
				return 0, fmt.Errorf("macos fat32: reading %s: %w", f.name, rerr)
			}
		}
	}
	if err := out.Close(); err != nil {
		return 0, err
	}
	return diskSectors * fatSectorSize, nil
}

// BuildRecoveryImage builds the macOS recovery media disk image: MBR + FAT32 partition with
// com.apple.recovery.boot/{BaseSystem.dmg,BaseSystem.chunklist}. dmgPath/chunkPath are the verified
// macrecovery downloads.
func BuildRecoveryImage(dst, dmgPath, chunkPath string) error {
	dmg, err := os.Open(dmgPath)
	if err != nil {
		return err
	}
	defer dmg.Close()
	chunk, err := os.Open(chunkPath)
	if err != nil {
		return err
	}
	defer chunk.Close()
	dstSt, err := dmg.Stat()
	if err != nil {
		return err
	}
	chunkSt, err := chunk.Stat()
	if err != nil {
		return err
	}
	_, err = BuildFat32Image(dst, "RECOVERY", []Fat32File{
		{Path: "com.apple.recovery.boot"},
		{Path: "com.apple.recovery.boot/BaseSystem.dmg", Src: dmg, SrcSize: dstSt.Size()},
		{Path: "com.apple.recovery.boot/BaseSystem.chunklist", Src: chunk, SrcSize: chunkSt.Size()},
	})
	return err
}

func writeAt(f *os.File, off int64, b []byte) error {
	n, err := f.WriteAt(b, off)
	if err != nil {
		return err
	}
	if n != len(b) {
		return io.ErrShortWrite
	}
	return nil
}

// ---- boot sector / fsinfo / MBR ----

func fatBootSector(label string, totalSectors int64, fatSectors int) []byte {
	bs := make([]byte, fatSectorSize)
	bs[0], bs[1], bs[2] = 0xEB, 0x3C, 0x90
	copy(bs[3:11], "OMLRECOV")
	binary.LittleEndian.PutUint16(bs[11:], fatSectorSize)
	bs[13] = fatSecPerClus
	binary.LittleEndian.PutUint16(bs[14:], fatReservedSec)
	bs[16] = fatNumFats
	// 0x11 root entries: 0 (FAT32)
	bs[21] = fatMedia
	// 0x16 sectors-per-FAT (u16): 0 -> FAT32 marker
	binary.LittleEndian.PutUint16(bs[24:], 63)  // sectors per track
	binary.LittleEndian.PutUint16(bs[26:], 255) // heads
	// 0x1C hidden: 0
	binary.LittleEndian.PutUint32(bs[32:], uint32(totalSectors))
	binary.LittleEndian.PutUint32(bs[36:], uint32(fatSectors))
	// 0x28 extended flags: 0; 0x2A fs version: 0 (FatPkg requires 0)
	binary.LittleEndian.PutUint32(bs[44:], fatRootCluster)
	binary.LittleEndian.PutUint16(bs[48:], 1) // fsinfo sector
	// 0x32 backup boot sector: 0
	bs[64] = 0x80 // drive number
	bs[66] = 0x29 // extended boot signature
	binary.LittleEndian.PutUint32(bs[67:], 0x1A2B3C4D)
	lab := make([]byte, 11)
	for i := range lab {
		lab[i] = ' '
	}
	copy(lab, label)
	copy(bs[71:], lab)
	copy(bs[82:], "FAT32   ")
	bs[510], bs[511] = 0x55, 0xAA
	return bs
}

func fatFSInfo(freeClusters, nextCluster uint32) []byte {
	s := make([]byte, fatSectorSize)
	copy(s[0:4], "RRaA")
	binary.LittleEndian.PutUint32(s[0x1E4:], 0x61417272)
	binary.LittleEndian.PutUint32(s[0x1E8:], freeClusters)
	binary.LittleEndian.PutUint32(s[0x1EC:], nextCluster)
	binary.LittleEndian.PutUint32(s[0x1FC:], 0xAA550000) // overlaps the 0x55AA boot signature
	return s
}

func fatMBR(totalSectors int64) []byte {
	mbr := make([]byte, fatSectorSize)
	pe := mbr[446:462]
	pe[0] = 0x00 // not bootable: OVMF must not try to boot the recovery disk
	pe[1] = 0x00
	pe[2] = 0x02
	pe[3] = 0x00
	pe[4] = 0x0B // FAT32 LBA
	pe[5] = 0xFF
	pe[6] = 0xFF
	pe[7] = 0xFF
	binary.LittleEndian.PutUint32(pe[8:], fatPartLba)
	binary.LittleEndian.PutUint32(pe[12:], uint32(totalSectors))
	mbr[510], mbr[511] = 0x55, 0xAA
	return mbr
}

// ---- directory entries ----

// fatDirEntries renders one directory (32-byte entries across d.nClus clusters, zero padded).
func fatDirEntries(d, root *fatDir, label string) ([]byte, error) {
	buf := make([]byte, d.nClus*fatClusterSize)
	pos := 0
	put := func(e []byte) {
		copy(buf[pos:], e)
		pos += 32
	}
	if d == root {
		lab := make([]byte, 11)
		for i := range lab {
			lab[i] = ' '
		}
		copy(lab, label)
		put(fatSfnEntry(lab, fatAttrVolumeID, 0, 0))
	}
	put(fatDotEntry(".", d.cluster))
	parentCluster := uint32(0)
	if d.parent != nil {
		parentCluster = d.parent.cluster
	} else {
		parentCluster = root.cluster
	}
	put(fatDotEntry("..", parentCluster))
	for _, e := range d.entries {
		for j := 0; j < e.lfnCnt; j++ {
			put(fatLFNEntry(e, j))
		}
		attr := byte(fatAttrArchive)
		size := e.size
		cluster := e.cluster
		if e.dir != nil {
			attr = fatAttrDir
			size = 0
			cluster = e.dir.cluster // directories carry their cluster on the fatDir
		}
		put(fatSfnEntry(e.sfn[:], attr, cluster, size))
	}
	return buf, nil
}

func fatDotEntry(name string, cluster uint32) []byte {
	n := make([]byte, 11)
	for i := range n {
		n[i] = ' '
	}
	copy(n, name)
	return fatSfnEntry(n[:], fatAttrDir, cluster, 0)
}

func fatSfnEntry(name []byte, attr byte, cluster uint32, size int64) []byte {
	e := make([]byte, 32)
	copy(e[0:11], name)
	e[11] = attr
	// 0x0C case flag: 0; 0x0D creation millis: 0
	binary.LittleEndian.PutUint16(e[14:], 0)      // create time 00:00:00
	binary.LittleEndian.PutUint16(e[16:], 0x0021) // create date 1980-01-01
	binary.LittleEndian.PutUint16(e[18:], 0x0021) // last access 1980-01-01
	binary.LittleEndian.PutUint16(e[20:], uint16(cluster>>16))
	binary.LittleEndian.PutUint16(e[22:], 0)      // modification time
	binary.LittleEndian.PutUint16(e[24:], 0x0021) // modification date 1980-01-01
	binary.LittleEndian.PutUint16(e[26:], uint16(cluster))
	binary.LittleEndian.PutUint32(e[28:], uint32(size))
	return e
}

// fatLFNEntry renders LFN slot j of node e (slots are written in ascending order, the SFN entry
// follows the last slot). FatPkg's FatLoadLongNameEntry reads backwards from the SFN: the slot
// adjacent to the SFN (j = lfnCnt-1) must carry ordinal 1 with the START of the name, the farthest
// slot (j = 0) the highest ordinal with the 0x40 flag and the END of the name.
func fatLFNEntry(e *fatNode, j int) []byte {
	ord := e.lfnCnt - j
	if j == 0 {
		ord |= 0x40
	}
	// ordinal k covers name runes [13(k-1), 13k); slot j carries ordinal lfnCnt-j.
	base := 13 * (e.lfnCnt - 1 - j)
	e2 := make([]byte, 32)
	e2[0] = byte(ord)
	e2[11] = fatAttrLFN
	e2[13] = fatChecksum(e.sfn[:])
	putRune := func(slot, runeIdx int) {
		var v uint16
		switch {
		case runeIdx < len(e.name):
			v = uint16(e.name[runeIdx])
		case runeIdx == len(e.name):
			v = 0x0000
		default:
			v = 0xFFFF
		}
		binary.LittleEndian.PutUint16(e2[slot:], v)
	}
	for i := 0; i < 5; i++ {
		putRune(1+2*i, base+i)
	}
	for i := 0; i < 6; i++ {
		putRune(14+2*i, base+5+i)
	}
	// 0x1A must-be-zero: already 0
	for i := 0; i < 2; i++ {
		putRune(28+2*i, base+11+i)
	}
	return e2
}

// fatChecksum is the VFAT short-name checksum (FatPkg FatCheckSum): rotate-right-then-add over the
// 11 SFN bytes.
func fatChecksum(sfn []byte) byte {
	sum := byte(0)
	for _, c := range sfn {
		sum = (sum >> 1) | ((sum & 1) << 7)
		sum += c
	}
	return sum
}

// fatMakeSfn generates the 8.3 alias of name, resolving collisions through the taken set.
func fatMakeSfn(name string, taken map[string]bool) [11]byte {
	sfn := [11]byte{}
	for i := range sfn {
		sfn[i] = ' '
	}
	base, ext, hasExt := strings.Cut(name, ".")
	base = fatSanitize(base)
	ext = fatSanitize(ext)
	if hasExt && len(ext) <= 3 && len(base) <= 8 {
		copy(sfn[:8], base)
		copy(sfn[8:], ext)
		return sfn
	}
	if len(ext) > 3 {
		ext = ""
	}
	tag := base
	if len(tag) > 6 {
		tag = tag[:6]
	}
	if tag == "" {
		tag = "FILE"
	}
	for n := 1; ; n++ {
		cand := fmt.Sprintf("%s~%d", tag, n)
		if len(cand) > 8 {
			tag = tag[:len(tag)-1]
			continue
		}
		s := [11]byte{}
		for i := range s {
			s[i] = ' '
		}
		copy(s[:], cand)
		copy(s[8:], ext)
		if !taken[string(s[:])] {
			return s
		}
	}
}

func fatSanitize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		switch {
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}
