package std

import (
	"encoding/binary"
	"fmt"
)

// Digest computes a deterministic 128-bit dual-lane FNV-1a digest over length-prefixed fields.
type Digest struct {
	first  uint64
	second uint64
}

// NewDigest initializes a dual-lane FNV-1a Digest.
func NewDigest() Digest {
	return Digest{first: firstDigestOffset, second: secondDigestOffset}
}

// Bytes mixes raw bytes into both hash lanes.
func (d *Digest) Bytes(data []byte) {
	for _, b := range data {
		d.first = (d.first ^ uint64(b)) * firstDigestPrime
		d.second = (d.second ^ uint64(b)) * secondDigestPrime
	}
}

// Count mixes a little-endian uint64 count into the digest.
func (d *Digest) Count(n int) {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], uint64(n))
	d.Bytes(buf[:])
}

// Text mixes a length-prefixed UTF-8 string into the digest.
func (d *Digest) Text(s string) {
	d.Count(len(s))
	d.Bytes([]byte(s))
}

// FinishWith formats the 128-bit digest with the given prefix.
func (d Digest) FinishWith(prefix string) string {
	return fmt.Sprintf("%s:%016x%016x", prefix, d.first, d.second)
}
