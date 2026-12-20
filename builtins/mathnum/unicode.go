package builtins

// UTF-16 surrogate and code point constants.
const (
	// HighSurrogateMin is the first high (leading) surrogate code unit.
	HighSurrogateMin = 0xD800
	// HighSurrogateMax is the last high surrogate code unit.
	HighSurrogateMax = 0xDBFF
	// LowSurrogateMin is the first low (trailing) surrogate code unit.
	LowSurrogateMin = 0xDC00
	// LowSurrogateMax is the last low surrogate code unit.
	LowSurrogateMax = 0xDFFF
	// SurrogateOffset is the offset added when a surrogate pair is combined into a
	// code point.
	SurrogateOffset = 0x10000
	// SurrogateShift is the number of bits a high surrogate contributes to a code
	// point.
	SurrogateShift = 10
	// CodeUnitMask masks a UTF-16 code unit.
	CodeUnitMask = 0xFFFF
	// MaxCodePoint is the largest Unicode code point.
	MaxCodePoint = 0x10FFFF
	// ASCIIBound is the first code unit that is not ASCII.
	ASCIIBound = 0x80
	// ReplacementChar is the Unicode replacement character.
	ReplacementChar = '\uFFFD'
)

// StrID identifies an interned or allocated string in a StringTable.
type StrID uint32

// StrRef provides read-only access to a string's UTF-8 text and UTF-16 code units.
type StrRef struct {
	// Text is the UTF-8 text of the string.
	Text string
	// ASCII reports whether the string is entirely ASCII.
	ASCII bool
	units []uint16 // non-nil when the string contains lone surrogates
	wtf   bool     // true when units contains at least one lone surrogate
}
