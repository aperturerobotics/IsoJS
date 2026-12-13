package builtins

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// UTF-16 surrogate and code point constants.
const (
	HighSurrogateMin = 0xD800
	HighSurrogateMax = 0xDBFF
	LowSurrogateMin  = 0xDC00
	LowSurrogateMax  = 0xDFFF
	SurrogateOffset  = 0x10000
	SurrogateShift   = 10
	CodeUnitMask     = 0xFFFF
	MaxCodePoint     = 0x10FFFF
	ASCIIBound       = 0x80
	ReplacementChar  = '\uFFFD'
)

// Hangul syllable algorithmic composition/decomposition constants (Unicode Standard 3.12).
const (
	hangulSBase  = 0xAC00
	hangulLBase  = 0x1100
	hangulVBase  = 0x1161
	hangulTBase  = 0x11A7
	hangulLCount = 19
	hangulVCount = 21
	hangulTCount = 28
	hangulNCount = hangulVCount * hangulTCount // 588
	hangulSCount = hangulLCount * hangulNCount // 11172
)

// StrID identifies an interned or allocated string in a StringTable.
type StrID uint32

// StrRef provides read-only access to a string's UTF-8 text and UTF-16 code units.
type StrRef struct {
	Text  string
	ASCII bool
	units []uint16 // non-nil when the string contains lone surrogates
	wtf   bool     // true when units contains at least one lone surrogate
}

// Len16 returns the length of the string in UTF-16 code units.
func (s StrRef) Len16() int {
	// Use O(1) length for ASCII and cached UTF-16 slices, else count code units.
	if s.ASCII {
		return len(s.Text)
	}
	if s.units != nil {
		return len(s.units)
	}
	n := 0
	for _, r := range s.Text {
		if r > CodeUnitMask {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// UTF16 returns the string's UTF-16 code units.
func (s StrRef) UTF16() []uint16 {
	if s.units != nil {
		out := make([]uint16, len(s.units))
		copy(out, s.units)
		return out
	}
	if s.ASCII {
		out := make([]uint16, len(s.Text))
		for i := 0; i < len(s.Text); i++ {
			out[i] = uint16(s.Text[i])
		}
		return out
	}
	return utf16.Encode([]rune(s.Text))
}

// CodeUnit returns the UTF-16 code unit at index idx, if in range.
func (s StrRef) CodeUnit(idx int) (uint16, bool) {
	// Index directly into ASCII or cached UTF-16 units; otherwise walk runes.
	if idx < 0 {
		return 0, false
	}
	if s.ASCII {
		if idx >= len(s.Text) {
			return 0, false
		}
		return uint16(s.Text[idx]), true
	}
	if s.units != nil {
		if idx >= len(s.units) {
			return 0, false
		}
		return s.units[idx], true
	}
	pos := 0
	for _, r := range s.Text {
		if r > CodeUnitMask {
			if idx == pos {
				hi, _ := utf16.EncodeRune(r)
				return uint16(hi), true
			}
			if idx == pos+1 {
				_, lo := utf16.EncodeRune(r)
				return uint16(lo), true
			}
			pos += 2
		} else {
			if idx == pos {
				return uint16(r), true
			}
			pos++
		}
	}
	return 0, false
}

// Slice16 returns the UTF-16 code units in [start, end), clamped to bounds.
func (s StrRef) Slice16(start, end int) []uint16 {
	// Clamp bounds to the UTF-16 slice length.
	units := s.UTF16()
	if start < 0 {
		start = 0
	}
	if end > len(units) {
		end = len(units)
	}
	if start >= end {
		return nil
	}
	return units[start:end]
}

// WellFormed reports whether the string contains no unpaired UTF-16 surrogates.
func (s StrRef) WellFormed() bool {
	return !s.wtf
}

// Cmp16 compares two strings lexicographically by UTF-16 code units.
func (s StrRef) Cmp16(other StrRef) int {
	if s.ASCII && other.ASCII {
		return strings.Compare(s.Text, other.Text)
	}
	return slices.Compare(s.UTF16(), other.UTF16())
}

// StringTable stores and interns strings for a VM instance.
type StringTable struct {
	entries []StrRef
	intern  map[string]StrID
}

// NewStringTable creates an initialized StringTable with the empty string at index 0.
func NewStringTable() *StringTable {
	t := &StringTable{
		intern: make(map[string]StrID),
	}
	t.InternStatic("")
	return t
}

// InternStatic interns a valid UTF-8 string and returns its StrID.
func (t *StringTable) InternStatic(s string) StrID {
	if id, ok := t.intern[s]; ok {
		return id
	}
	ascii := isASCII(s)
	id := StrID(len(t.entries))
	t.entries = append(t.entries, StrRef{
		Text:  s,
		ASCII: ascii,
	})
	t.intern[s] = id
	return id
}

// Alloc allocates a valid UTF-8 string and returns its StrID.
func (t *StringTable) Alloc(s string) StrID {
	return t.InternStatic(s)
}

// AllocUnits allocates a string from UTF-16 code units, preserving lone surrogates.
func (t *StringTable) AllocUnits(units []uint16) StrID {
	if len(units) == 0 {
		return t.InternStatic("")
	}
	ascii := true
	hasLone := false
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= ASCIIBound {
			ascii = false
		}
		if isHighSurrogate(u) {
			if i+1 < len(units) && isLowSurrogate(units[i+1]) {
				i++
			} else {
				hasLone = true
			}
		} else if isLowSurrogate(u) {
			hasLone = true
		}
	}
	if ascii {
		buf := make([]byte, len(units))
		for i, u := range units {
			buf[i] = byte(u)
		}
		return t.InternStatic(string(buf))
	}
	if !hasLone {
		return t.InternStatic(string(utf16.Decode(units)))
	}
	copied := make([]uint16, len(units))
	copy(copied, units)
	lossy := string(utf16.Decode(copied))
	id := StrID(len(t.entries))
	t.entries = append(t.entries, StrRef{
		Text:  lossy,
		ASCII: false,
		units: copied,
		wtf:   true,
	})
	return id
}

// SRef returns the StrRef for id.
func (t *StringTable) SRef(id StrID) StrRef {
	if int(id) >= len(t.entries) {
		return StrRef{ASCII: true}
	}
	return t.entries[id]
}

// Text returns the UTF-8 text for id.
func (t *StringTable) Text(id StrID) string {
	return t.SRef(id).Text
}

// IsWTF reports whether id contains unpaired UTF-16 surrogates.
func (t *StringTable) IsWTF(id StrID) bool {
	return t.SRef(id).wtf
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= ASCIIBound {
			return false
		}
	}
	return true
}

func isHighSurrogate(u uint16) bool {
	return u >= HighSurrogateMin && u <= HighSurrogateMax
}

func isLowSurrogate(u uint16) bool {
	return u >= LowSurrogateMin && u <= LowSurrogateMax
}

// UnitsOf encodes a UTF-8 string into UTF-16 code units.
func UnitsOf(s string) []uint16 {
	if isASCII(s) {
		out := make([]uint16, len(s))
		for i := 0; i < len(s); i++ {
			out[i] = uint16(s[i])
		}
		return out
	}
	return utf16.Encode([]rune(s))
}

// FromUnitsLossy decodes UTF-16 code units into a valid UTF-8 string,
// replacing unpaired surrogates with U+FFFD.
func FromUnitsLossy(units []uint16) string {
	return string(utf16.Decode(units))
}

// IsJSWhitespace reports whether r is an ECMA-262 WhiteSpace or LineTerminator.
func IsJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ',
		0x00A0, // NO-BREAK SPACE
		0x1680, // OGHAM SPACE MARK
		0x2028, // LINE SEPARATOR
		0x2029, // PARAGRAPH SEPARATOR
		0x202F, // NARROW NO-BREAK SPACE
		0x205F, // MEDIUM MATHEMATICAL SPACE
		0x3000, // IDEOGRAPHIC SPACE
		0xFEFF: // ZERO WIDTH NO-BREAK SPACE (BOM)
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

// QuoteString formats s as a double-quoted JS string literal for error messages.
func QuoteString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString("\\\"")
		case '\\':
			b.WriteString("\\\\")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// IsValidLanguageTag validates a BCP-47 language tag (rejecting underscores and malformed subtags).
func IsValidLanguageTag(tag string) bool {
	if tag == "" || strings.Contains(tag, "_") {
		return false
	}
	parts := strings.Split(tag, "-")
	// Primary language subtag: 2-3 or 5-8 ASCII letters.
	primary := parts[0]
	if !isASCIIAlpha(primary) || len(primary) < 2 || len(primary) == 4 || len(primary) > 8 {
		return false
	}
	seenSingleton := false
	seenExt := make(map[byte]bool)
	for i := 1; i < len(parts); i++ {
		p := parts[i]
		if len(p) == 0 || len(p) > 8 || !isASCIIAlnum(p) {
			return false
		}
		if len(p) == 1 {
			low := p[0] | 0x20
			if low == 'x' {
				if i+1 >= len(parts) {
					return false
				}
				for j := i + 1; j < len(parts); j++ {
					if len(parts[j]) == 0 || len(parts[j]) > 8 || !isASCIIAlnum(parts[j]) {
						return false
					}
				}
				return true
			}
			if seenExt[low] || i+1 >= len(parts) || len(parts[i+1]) < 2 {
				return false
			}
			seenExt[low] = true
			seenSingleton = true
			continue
		}
		if !seenSingleton {
			valid := (len(p) == 4 && isASCIIAlpha(p)) ||
				(len(p) == 2 && isASCIIAlpha(p)) ||
				(len(p) == 3 && isASCIIDigit(p)) ||
				(len(p) >= 5 && len(p) <= 8) ||
				(len(p) == 4 && p[0] >= '0' && p[0] <= '9')
			if !valid {
				return false
			}
		}
	}
	return true
}

func isASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i] | 0x20
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return len(s) > 0
}

func isASCIIDigit(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return len(s) > 0
}

func isASCIIAlnum(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		low := c | 0x20
		isAlpha := low >= 'a' && low <= 'z'
		if !isDigit && !isAlpha {
			return false
		}
	}
	return len(s) > 0
}

// Common canonical decompositions for Latin and accented characters used in NFD/NFC/NFKD/NFKC.
var canonicalDecomp = map[rune][]rune{
	0x00C0: {'A', 0x0300}, 0x00C1: {'A', 0x0301}, 0x00C2: {'A', 0x0302}, 0x00C3: {'A', 0x0303},
	0x00C4: {'A', 0x0308}, 0x00C5: {'A', 0x030A}, 0x00C7: {'C', 0x0327}, 0x00C8: {'E', 0x0300},
	0x00C9: {'E', 0x0301}, 0x00CA: {'E', 0x0302}, 0x00CB: {'E', 0x0308}, 0x00CC: {'I', 0x0300},
	0x00CD: {'I', 0x0301}, 0x00CE: {'I', 0x0302}, 0x00CF: {'I', 0x0308}, 0x00D1: {'N', 0x0303},
	0x00D2: {'O', 0x0300}, 0x00D3: {'O', 0x0301}, 0x00D4: {'O', 0x0302}, 0x00D5: {'O', 0x0303},
	0x00D6: {'O', 0x0308}, 0x00D9: {'U', 0x0300}, 0x00DA: {'U', 0x0301}, 0x00DB: {'U', 0x0302},
	0x00DC: {'U', 0x0308}, 0x00DD: {'Y', 0x0301},
	0x00E0: {'a', 0x0300}, 0x00E1: {'a', 0x0301}, 0x00E2: {'a', 0x0302}, 0x00E3: {'a', 0x0303},
	0x00E4: {'a', 0x0308}, 0x00E5: {'a', 0x030A}, 0x00E7: {'c', 0x0327}, 0x00E8: {'e', 0x0300},
	0x00E9: {'e', 0x0301}, 0x00EA: {'e', 0x0302}, 0x00EB: {'e', 0x0308}, 0x00EC: {'i', 0x0300},
	0x00ED: {'i', 0x0301}, 0x00EE: {'i', 0x0302}, 0x00EF: {'i', 0x0308}, 0x00F1: {'n', 0x0303},
	0x00F2: {'o', 0x0300}, 0x00F3: {'o', 0x0301}, 0x00F4: {'o', 0x0302}, 0x00F5: {'o', 0x0303},
	0x00F6: {'o', 0x0308}, 0x00F9: {'u', 0x0300}, 0x00FA: {'u', 0x0301}, 0x00FB: {'u', 0x0302},
	0x00FC: {'u', 0x0308}, 0x00FD: {'y', 0x0301}, 0x00FF: {'y', 0x0308},
	0x212B: {'A', 0x030A}, // ANGSTROM SIGN -> A + RING ABOVE
}

// Compatibility decompositions used in NFKD/NFKC.
var compatDecomp = map[rune][]rune{
	0x00B2: {'2'},
	0x00B3: {'3'},
	0x00B9: {'1'},
	0x00BC: {'1', 0x2044, '4'},
	0x00BD: {'1', 0x2044, '2'},
	0x00BE: {'3', 0x2044, '4'},
	0xFB00: {'f', 'f'},
	0xFB01: {'f', 'i'},
	0xFB02: {'f', 'l'},
	0xFB03: {'f', 'f', 'i'},
	0xFB04: {'f', 'f', 'l'},
}

type runePair struct {
	a, b rune
}

var canonicalComp = buildCanonicalComp()

func buildCanonicalComp() map[runePair]rune {
	m := make(map[runePair]rune, len(canonicalDecomp))
	for k, v := range canonicalDecomp {
		if k == 0x212B {
			continue
		}
		if len(v) == 2 {
			m[runePair{v[0], v[1]}] = k
		}
	}
	return m
}

func combiningClass(r rune) uint8 {
	if !unicode.Is(unicode.Mn, r) {
		return 0
	}
	switch {
	case r == 0x0327 || r == 0x0328:
		return 202
	case r >= 0x0316 && r <= 0x0333:
		return 220
	case r >= 0x0300 && r <= 0x0315:
		return 230
	default:
		return 230
	}
}

// NormalizeUnicode normalizes s according to form ("NFC", "NFD", "NFKC", or "NFKD").
// Returns ("", false) if form is not one of the four valid normalization forms.
func NormalizeUnicode(s, form string) (string, bool) {
	switch form {
	case "NFC", "NFD", "NFKC", "NFKD":
	default:
		return "", false
	}
	if isASCII(s) {
		return s, true
	}
	compat := form == "NFKC" || form == "NFKD"
	compose := form == "NFC" || form == "NFKC"
	runes := decomposeRunes(s, compat)
	canonicalOrder(runes)
	if compose {
		runes = composeRunes(runes)
	}
	return string(runes), true
}

func decomposeRunes(s string, compat bool) []rune {
	out := make([]rune, 0, utf8.RuneCountInString(s))
	for _, r := range s {
		if r >= hangulSBase && r < hangulSBase+hangulSCount {
			sIdx := r - hangulSBase
			l := hangulLBase + sIdx/hangulNCount
			v := hangulVBase + (sIdx%hangulNCount)/hangulTCount
			t := hangulTBase + sIdx%hangulTCount
			out = append(out, l, v)
			if t != hangulTBase {
				out = append(out, t)
			}
			continue
		}
		if compat {
			if rep, ok := compatDecomp[r]; ok {
				out = append(out, rep...)
				continue
			}
			if r >= 0xFF01 && r <= 0xFF5E {
				out = append(out, r-0xFF01+0x21)
				continue
			}
		}
		if rep, ok := canonicalDecomp[r]; ok {
			out = append(out, rep...)
			continue
		}
		out = append(out, r)
	}
	return out
}

func canonicalOrder(runes []rune) {
	for i := 1; i < len(runes); i++ {
		cc := combiningClass(runes[i])
		if cc == 0 {
			continue
		}
		j := i
		for j > 0 {
			prevCC := combiningClass(runes[j-1])
			if prevCC == 0 || prevCC <= cc {
				break
			}
			runes[j], runes[j-1] = runes[j-1], runes[j]
			j--
		}
	}
}

func composeRunes(runes []rune) []rune {
	if len(runes) == 0 {
		return runes
	}
	out := make([]rune, 0, len(runes))
	starterIdx := -1
	lastCC := uint8(0)
	for _, r := range runes {
		cc := combiningClass(r)
		if starterIdx >= 0 && (lastCC < cc || lastCC == 0) {
			if combined, ok := composePair(out[starterIdx], r); ok {
				out[starterIdx] = combined
				continue
			}
		}
		if cc == 0 {
			starterIdx = len(out)
		}
		lastCC = cc
		out = append(out, r)
	}
	return out
}

func composePair(a, b rune) (rune, bool) {
	if a >= hangulLBase && a < hangulLBase+hangulLCount &&
		b >= hangulVBase && b < hangulVBase+hangulVCount {
		lIdx := a - hangulLBase
		vIdx := b - hangulVBase
		return hangulSBase + (lIdx*hangulVCount+vIdx)*hangulTCount, true
	}
	if a >= hangulSBase && a < hangulSBase+hangulSCount && (a-hangulSBase)%hangulTCount == 0 &&
		b > hangulTBase && b < hangulTBase+hangulTCount {
		return a + (b - hangulTBase), true
	}
	c, ok := canonicalComp[runePair{a, b}]
	return c, ok
}
