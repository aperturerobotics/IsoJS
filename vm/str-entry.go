package vm

// StrEntry stores a string's text or a lazy cons-string rope of two StrIDs.
type StrEntry struct {
	// Text is the string's text, unused for a rope.
	Text string
	// Left is the left half of a rope.
	Left StrID
	// Right is the right half of a rope.
	Right StrID
	// ByteLen is the length of the text in bytes.
	ByteLen int
	// IsRope reports whether the entry is a rope of Left and Right rather than
	// text.
	IsRope bool
	// ascii and units cache the text's form once Strings.unitInfo has
	// measured it: units is the UTF-16 length plus one, zero before then.
	// They sit in the entry's padding, and stay valid because an entry's
	// text never changes, only its rope or flat representation.
	ascii bool
	// code marks text from a program's source, its names and literals,
	// which counts nothing in the heap measure: the source bounds it, and
	// psychoscript counts its compiled names and constants nothing too.
	// It sits in the padding with ascii.
	code  bool
	units uint32
}
