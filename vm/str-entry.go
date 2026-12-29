package vm

const (
	// strFlagRope marks a StrEntry holding a rope of Left and Right rather than flat text.
	strFlagRope uint32 = 1 << 29
	// strFlagASCII marks a measured StrEntry whose UTF-16 code units equal its UTF-8 bytes.
	strFlagASCII uint32 = 1 << 30
	// strFlagCode marks a StrEntry from program source excluded from heap metering.
	strFlagCode uint32 = 1 << 31
	// strUnitsMask extracts the stored UTF-16 length plus one (zero when unmeasured).
	strUnitsMask uint32 = (1 << 29) - 1
)

// StrEntry stores a string's text or a lazy cons-string rope of two StrIDs.
// Packing ByteLen as uint32 and the rope/ASCII/code flags into the top three
// bits of meta keeps StrEntry at 32 bytes (power of two).
type StrEntry struct {
	// Text is the string's text, unused for a rope.
	Text string
	// Left is the left half of a rope.
	Left StrID
	// Right is the right half of a rope.
	Right StrID
	// ByteLen is the length of the text in bytes.
	ByteLen uint32
	// meta packs the UTF-16 length plus one in bits 0..28 and rope, ASCII, and
	// code flags in bits 29..31.
	meta uint32
}

// isRope reports whether e holds a cons-string rope rather than flat text.
func (e *StrEntry) isRope() bool { return e.meta&strFlagRope != 0 }

// isASCII reports whether e was measured as pure ASCII.
func (e *StrEntry) isASCII() bool { return e.meta&strFlagASCII != 0 }

// isCode reports whether e holds program source text excluded from heap metering.
func (e *StrEntry) isCode() bool { return e.meta&strFlagCode != 0 }

// units returns e's stored UTF-16 length plus one, or zero when unmeasured.
func (e *StrEntry) units() uint32 { return e.meta & strUnitsMask }

// setUnits records e's UTF-16 length plus one and ASCII bit, preserving other flags.
func (e *StrEntry) setUnits(u uint32, ascii bool) {
	m := (e.meta &^ (strUnitsMask | strFlagASCII)) | (u & strUnitsMask)
	if ascii {
		m |= strFlagASCII
	}
	e.meta = m
}

// setCode marks e as program source text.
func (e *StrEntry) setCode() { e.meta |= strFlagCode }

// clearRope clears e's rope flag after flattening.
func (e *StrEntry) clearRope() { e.meta &^= strFlagRope }

// packStrMeta packs rope, ascii, and measured units+1 into one StrEntry.meta word.
func packStrMeta(rope, ascii bool, units uint32) uint32 {
	m := units & strUnitsMask
	if rope {
		m |= strFlagRope
	}
	if ascii {
		m |= strFlagASCII
	}
	return m
}
