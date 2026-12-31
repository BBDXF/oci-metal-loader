package macos

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/big"
)

// Apple chunklist format (acidanthera fetch-macOS-v2.py, verify_chunklist):
//
//	header    <4sIBBBxQQQ (0x24 bytes): magic "CNKL", header_size, file_version 1, chunk_method 1,
//	          signature_method 1|2, pad, chunk_count, chunk_offset 0x24, signature_offset
//	chunks    chunk_count × <I32s: uint32 size + sha256
//	signature method 1: 256-byte RSA-2048 signature over the header+chunks (Apple EFI ROM key), stored as a
//	          little-endian integer; method 2: raw 32-byte sha256 digest (Apple ships it unsigned).
const (
	chunklistHeaderSize = 0x24
	chunkEntrySize      = 0x24
)

// appleEFIRomPubKey is the Apple EFI ROM public key modulus (big-endian) of signature method 1
// (fetch-macOS-v2.py: Apple_EFI_ROM_public_key_1).
var appleEFIRomPubKey, _ = hex.DecodeString("C3E748CAD9CD384329E10E25A91E43E1A762FF529ADE578C935BDDF9B13F2179D4855E6FC89E9E29CA12517D17DFA1EDCE0BEBF0EA7B461FFE61D94E2BDF72C196F89ACD3536B644064014DAE25A15DB6BB0852ECBD120916318D1CCDEA3C84C92ED743FC176D0BACA920D3FCF3158AFF731F88CE0623182A8ED67E650515F75745909F07D415F55FC15A35654D118C55A462D37A3ACDA08612F3F3F6571761EFCCBCC299AEE99B3A4FD6212CCFFF5EF37A2C334E871191F7E1C31960E010A54E86FA3F62E6D6905E1CD57732410A3EB0C6B4DEFDABE9F59BF1618758C751CD56CEF851D1C0EAA1C558E37AC108DA9089863D20E2E7E4BF475EC66FE6B3EFDCF")

// Chunk is one chunklist entry.
type Chunk struct {
	Size   uint32
	SHA256 [32]byte
}

// Chunklist is a parsed Apple chunklist.
type Chunklist struct {
	HeaderSize      uint32
	FileVersion     uint8
	ChunkMethod     uint8
	SignatureMethod uint8
	ChunkCount      uint64
	ChunkOffset     uint64
	SignatureOffset uint64
	Chunks          []Chunk
	Signature       []byte // method 1: 256 bytes little-endian; method 2: 32 bytes
}

// ParseChunklist parses and sanity-checks a chunklist (structure only; VerifySignature/VerifyImage do the
// crypto). A chunklist is a few MB at most, so it is parsed from memory.
func ParseChunklist(data []byte) (*Chunklist, error) {
	if len(data) < chunklistHeaderSize {
		return nil, fmt.Errorf("chunklist too short (%d bytes)", len(data))
	}
	h := data[:chunklistHeaderSize]
	if string(h[0:4]) != "CNKL" {
		return nil, fmt.Errorf("chunklist magic %q, want CNKL", h[0:4])
	}
	// <4sIBBBxQQQ: magic@0, header_size@4, file_version@8, chunk_method@9, signature_method@10,
	// chunk_count@12, chunk_offset@20, signature_offset@28.
	cl := &Chunklist{
		HeaderSize:      binary.LittleEndian.Uint32(h[4:8]),
		FileVersion:     h[8],
		ChunkMethod:     h[9],
		SignatureMethod: h[10],
		ChunkCount:      binary.LittleEndian.Uint64(h[12:20]),
		ChunkOffset:     binary.LittleEndian.Uint64(h[20:28]),
		SignatureOffset: binary.LittleEndian.Uint64(h[28:36]),
	}
	switch {
	case cl.HeaderSize != chunklistHeaderSize:
		return nil, fmt.Errorf("chunklist header size %d, want %d", cl.HeaderSize, chunklistHeaderSize)
	case cl.FileVersion != 1:
		return nil, fmt.Errorf("chunklist file version %d, want 1", cl.FileVersion)
	case cl.ChunkMethod != 1:
		return nil, fmt.Errorf("chunklist chunk method %d, want 1", cl.ChunkMethod)
	case cl.SignatureMethod != 1 && cl.SignatureMethod != 2:
		return nil, fmt.Errorf("chunklist signature method %d, want 1 or 2", cl.SignatureMethod)
	case cl.ChunkCount == 0:
		return nil, fmt.Errorf("chunklist chunk count is 0")
	case cl.ChunkOffset != chunklistHeaderSize:
		return nil, fmt.Errorf("chunklist chunk offset %d, want %d", cl.ChunkOffset, chunklistHeaderSize)
	}
	if cl.SignatureOffset != cl.ChunkOffset+chunkEntrySize*cl.ChunkCount {
		return nil, fmt.Errorf("chunklist signature offset %d, want %d", cl.SignatureOffset, cl.ChunkOffset+chunkEntrySize*cl.ChunkCount)
	}
	if cl.ChunkCount > uint64((len(data)-int(cl.SignatureOffset))/chunkEntrySize) {
		return nil, fmt.Errorf("chunklist truncated: %d chunks declared, %d fit", cl.ChunkCount, uint64((len(data)-int(cl.SignatureOffset))/chunkEntrySize))
	}
	cl.Chunks = make([]Chunk, cl.ChunkCount)
	for i := range cl.Chunks {
		off := int(cl.ChunkOffset) + i*chunkEntrySize
		cl.Chunks[i].Size = binary.LittleEndian.Uint32(data[off : off+4])
		copy(cl.Chunks[i].SHA256[:], data[off+4:off+36])
	}
	sigLen := 32
	if cl.SignatureMethod == 1 {
		sigLen = 256
	}
	if int(cl.SignatureOffset)+sigLen > len(data) {
		return nil, fmt.Errorf("chunklist truncated: %d-byte signature missing at offset %d", sigLen, cl.SignatureOffset)
	}
	cl.Signature = data[cl.SignatureOffset : cl.SignatureOffset+uint64(sigLen)]
	if n := len(data) - int(cl.SignatureOffset) - sigLen; n > 0 {
		return nil, fmt.Errorf("chunklist has %d trailing bytes after the signature", n)
	}
	return cl, nil
}

// Digest returns the sha256 over the header and all chunk entries (what the signature covers:
// fetch-macOS-v2.py hashes the raw 0x24 header bytes first, then every chunk entry).
func (cl *Chunklist) Digest() [32]byte {
	h := sha256.New()
	var header [chunklistHeaderSize]byte
	copy(header[0:4], "CNKL")
	binary.LittleEndian.PutUint32(header[4:8], cl.HeaderSize)
	header[8] = cl.FileVersion
	header[9] = cl.ChunkMethod
	header[10] = cl.SignatureMethod
	binary.LittleEndian.PutUint64(header[12:20], cl.ChunkCount)
	binary.LittleEndian.PutUint64(header[20:28], cl.ChunkOffset)
	binary.LittleEndian.PutUint64(header[28:36], cl.SignatureOffset)
	h.Write(header[:])
	buf := make([]byte, chunkEntrySize)
	for _, c := range cl.Chunks {
		binary.LittleEndian.PutUint32(buf[0:4], c.Size)
		copy(buf[4:36], c.SHA256[:])
		h.Write(buf)
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// VerifySignature checks the chunklist signature: method 1 = RSA-2048 PKCS#1 v1.5 (SHA-256 DigestInfo, the
// Apple EFI ROM key) over a little-endian signature integer; method 2 = raw sha256 digest (Apple ships method-2
// chunklists unsigned: the digest itself is the check).
func (cl *Chunklist) VerifySignature() error {
	digest := cl.Digest()
	if cl.SignatureMethod == 2 {
		if len(cl.Signature) != 32 {
			return fmt.Errorf("chunklist digest is %d bytes, want 32", len(cl.Signature))
		}
		for i, b := range digest {
			if cl.Signature[i] != b {
				return fmt.Errorf("chunklist digest mismatch: the chunklist does not match its content (method 2)")
			}
		}
		return nil
	}
	if len(cl.Signature) != 256 {
		return fmt.Errorf("chunklist RSA signature is %d bytes, want 256", len(cl.Signature))
	}
	be := make([]byte, 256) // the signature integer is stored little-endian
	for i, b := range cl.Signature {
		be[255-i] = b
	}
	pub := &rsa.PublicKey{N: new(big.Int).SetBytes(appleEFIRomPubKey), E: 65537}
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], be); err != nil {
		return fmt.Errorf("chunklist RSA signature mismatch: not signed by the Apple EFI ROM key (%w)", err)
	}
	return nil
}

// VerifyImage checks an image against a parsed chunklist: every chunk's sha256 must match and the image must
// not be larger than the chunklist covers (fetch-macOS-v2.py: verify_image).
func VerifyImage(cl *Chunklist, r readStoper) error {
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for i, c := range cl.Chunks {
		n, err := readFull(r, buf[:c.Size])
		if err != nil || uint32(n) != c.Size {
			return fmt.Errorf("chunk %d: image truncated (read %d of %d bytes)", i+1, n, c.Size)
		}
		h.Reset()
		h.Write(buf[:c.Size])
		var sum [32]byte
		copy(sum[:], h.Sum(nil))
		if sum != c.SHA256 {
			return fmt.Errorf("chunk %d: sha256 mismatch", i+1)
		}
	}
	var b [1]byte
	if n, _ := r.Read(b[:]); n > 0 {
		return fmt.Errorf("image is larger than the chunklist covers")
	}
	return nil
}

// readStoper is what VerifyImage reads the image through (*os.File, bytes.Reader, ...).
type readStoper interface{ Read([]byte) (int, error) }

func readFull(r readStoper, buf []byte) (int, error) {
	got := 0
	for got < len(buf) {
		n, err := r.Read(buf[got:])
		got += n
		if err != nil {
			return got, err
		}
	}
	return got, nil
}
