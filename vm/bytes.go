package vm

import (
	"encoding/base64"
	"encoding/hex"
	"math"
	"unicode"
	"unicode/utf8"
)

// BytesData holds the backing byte buffer and view slice for a Uint8Array or Node Buffer.
type BytesData struct {
	// Buf is the backing buffer.
	Buf []byte
	// Offset is the start of the view within Buf.
	Offset int
	// Length is the byte length of the view.
	Length int
	// IsBuffer reports whether the view is a Node Buffer rather than a Uint8Array.
	IsBuffer bool
	// Store is the storage object Buf belongs to, for creating further views.
	Store Id
}

// Slice returns the active byte window of this view.
func (b *BytesData) Slice() []byte {
	// Guard against out-of-bounds view windows.
	if b.Offset < 0 || b.Length <= 0 || b.Offset > len(b.Buf) {
		return nil
	}
	end := b.Offset + b.Length
	if end > len(b.Buf) {
		end = len(b.Buf)
	}
	return b.Buf[b.Offset:end]
}

// ToU8 converts a float64 to an octet using ECMAScript ToUint8 semantics.
func ToU8(n float64) byte {
	// An integer in int32 range, the common case, wraps by its low byte.
	if i := int32(n); float64(i) == n {
		return byte(i)
	}

	// Non-finite numbers and zero map to 0; finite numbers truncate mod 256.
	if math.IsNaN(n) || math.IsInf(n, 0) || n == 0 {
		return 0
	}
	t := math.Trunc(n)
	rem := math.Mod(t, 256.0)
	if rem < 0 {
		rem += 256.0
	}
	return byte(rem)
}

// HexEncode encodes data as lowercase hexadecimal text.
func HexEncode(data []byte) string {
	return hex.EncodeToString(data)
}

// Base64Encode encodes data in standard or URL-safe base64, with optional padding.
func Base64Encode(data []byte, urlSafe, pad bool) string {
	// Choose standard or URL-safe alphabet and padding mode.
	enc := base64.StdEncoding
	if urlSafe {
		enc = base64.URLEncoding
	}
	if !pad {
		enc = enc.WithPadding(base64.NoPadding)
	}
	return enc.EncodeToString(data)
}

// Base64Decode decodes strict standard or URL-safe base64.
func Base64Decode(s string, urlSafe bool) ([]byte, error) {
	enc := base64.StdEncoding
	if urlSafe {
		enc = base64.URLEncoding
	}
	return enc.DecodeString(s)
}

// Base64DecodeNode decodes base64/base64url leniently, as psychoscript's
// base64_decode_node does: either alphabet, skipping Unicode whitespace and
// stopping at padding or at the first other character that is not base64.
func Base64DecodeNode(s string) []byte {
	// Every four symbols give three bytes.
	out := make([]byte, 0, (len(s)*3)/4)

	// Decode whole quartets of symbols until one holds anything else, which
	// is the whole of most text.
	for len(s) >= 4 {
		a, b, c, d := base64Vals[s[0]], base64Vals[s[1]], base64Vals[s[2]], base64Vals[s[3]]
		if a|b|c|d < 0 {
			break
		}
		out = append(out, byte(a<<2|b>>4), byte(b<<4|c>>2), byte(c<<6|d))
		s = s[4:]
	}

	// Collect the other symbols up to the first '=' or invalid character.
	var buf [4]byte
	n := 0
	for _, r := range s {
		if r == '=' {
			break
		}
		val := int8(-1)
		if r < utf8.RuneSelf {
			val = base64Vals[r]
		}
		if val < 0 {
			if unicode.IsSpace(r) {
				continue
			}
			break
		}
		buf[n] = byte(val)
		n++
		if n == 4 {
			out = append(out,
				(buf[0]<<2)|(buf[1]>>4),
				(buf[1]<<4)|(buf[2]>>2),
				(buf[2]<<6)|buf[3],
			)
			n = 0
		}
	}

	// Emit any trailing partial quantum (2 or 3 symbols yield 1 or 2 bytes).
	if n == 2 {
		out = append(out, (buf[0]<<2)|(buf[1]>>4))
	} else if n == 3 {
		out = append(out,
			(buf[0]<<2)|(buf[1]>>4),
			(buf[1]<<4)|(buf[2]>>2),
		)
	}
	return out
}

// base64Vals maps each base64 or base64url character to its 6-bit value, and
// every other byte to -1.
var base64Vals = func() (vals [256]int8) {
	// Mark every byte as not a symbol, then set the symbols of both alphabets.
	for i := range vals {
		vals[i] = -1
	}
	const symbols = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	for i := range symbols {
		vals[symbols[i]] = int8(i)
	}
	vals['-'], vals['_'] = 62, 63
	return vals
}()
