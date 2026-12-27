package strbuiltin

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/aperturerobotics/isojs/value"
)

// UTF-16 and WTF-8 encoding constants.
const (
	surrogateMin     = 0xD800
	highSurrogateMax = 0xDBFF
	lowSurrogateMin  = 0xDC00
	surrogateMax     = 0xDFFF
	supplementaryMin = 0x10000
	maxCodePoint     = 0x10FFFF
	replacementChar  = 0xFFFD

	// A surrogate encoded in WTF-8 starts with this lead byte followed by a byte of at least wtf8SurrogateSecond.
	wtf8SurrogateLead   = 0xED
	wtf8SurrogateSecond = 0xA0
	// Lead bytes of four-byte sequences (code points that take two UTF-16 units) start here.
	utf8FourByteLead = 0xF0
	utf8ContMask     = 0xC0
	utf8ContBits     = 0x80
	asciiMax         = 0x7F
)

// isSurrogate reports whether cp is a UTF-16 surrogate code point.
func isSurrogate(cp rune) bool { return cp >= surrogateMin && cp <= surrogateMax }

func isHighSurrogate(u uint16) bool { return u >= surrogateMin && u <= highSurrogateMax }

func isLowSurrogate(u uint16) bool { return u >= lowSurrogateMin && u <= surrogateMax }

// combineSurrogates joins a surrogate pair into its code point.
func combineSurrogates(hi, lo uint16) rune {
	return supplementaryMin + (rune(hi)-surrogateMin)<<10 + (rune(lo) - lowSurrogateMin)
}

// decodeWTF8 decodes the first code point of s, including a lone surrogate, and returns it with its size in bytes.
func decodeWTF8(s string) (rune, int) {
	if len(s) >= 3 && s[0] == wtf8SurrogateLead && s[1] >= wtf8SurrogateSecond &&
		s[1]&utf8ContMask == utf8ContBits && s[2]&utf8ContMask == utf8ContBits {
		return surrogateMin | rune(s[1]&0x1F)<<6 | rune(s[2]&0x3F), 3
	}
	return utf8.DecodeRuneInString(s)
}

// appendWTF8 appends the WTF-8 encoding of cp, merging a low surrogate with a preceding high surrogate.
func appendWTF8(dst []byte, cp rune) []byte {
	if !isSurrogate(cp) {
		return utf8.AppendRune(dst, cp)
	}
	if cp >= lowSurrogateMin {
		if hi, ok := trailingHighSurrogate(dst); ok {
			return utf8.AppendRune(dst[:len(dst)-3], combineSurrogates(hi, uint16(cp)))
		}
	}
	return append(dst, wtf8SurrogateLead, byte(0x80|(cp>>6)&0x3F), byte(0x80|cp&0x3F))
}

// trailingHighSurrogate reports whether b ends with a WTF-8 high surrogate and returns it.
func trailingHighSurrogate(b []byte) (uint16, bool) {
	n := len(b)
	if n < 3 || b[n-3] != wtf8SurrogateLead || b[n-2] < wtf8SurrogateSecond || b[n-2] > 0xAF {
		return 0, false
	}
	return uint16(surrogateMin | rune(b[n-2]&0x1F)<<6 | rune(b[n-1]&0x3F)), true
}

// joinStrings concatenates WTF-8 strings, pairing a high surrogate at the end of one part with a low surrogate at
// the start of the next.
func joinStrings(parts ...string) string {
	// Size the builder from the total length, then append each part through it so
	// that surrogate pairs meeting at a seam are joined.
	total := 0
	for _, p := range parts {
		total += len(p)
	}
	var b wtf8Builder
	b.buf = make([]byte, 0, total)
	for _, p := range parts {
		b.WriteString(p)
	}
	return b.String()
}

// wtf8Builder accumulates WTF-8 text, keeping surrogate pairs that meet at a seam well formed.
type wtf8Builder struct {
	buf []byte
}

// WriteString appends s.
func (b *wtf8Builder) WriteString(s string) {
	if len(s) >= 3 && s[0] == wtf8SurrogateLead && s[1] >= 0xB0 {
		if _, ok := trailingHighSurrogate(b.buf); ok {
			lo, size := decodeWTF8(s)
			b.buf = appendWTF8(b.buf, lo)
			s = s[size:]
		}
	}
	b.buf = append(b.buf, s...)
}

// WriteUnit appends one UTF-16 code unit.
func (b *wtf8Builder) WriteUnit(u uint16) { b.buf = appendWTF8(b.buf, rune(u)) }

// Len returns the number of bytes written so far.
func (b *wtf8Builder) Len() int { return len(b.buf) }

// String returns the accumulated text.
func (b *wtf8Builder) String() string { return string(b.buf) }

// isASCII reports whether s holds only ASCII.
func isASCII[T string | []byte](s T) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > asciiMax {
			return false
		}
	}
	return true
}

// len16 returns the length of s in UTF-16 code units.
func len16(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c&utf8ContMask != utf8ContBits {
			n++
			if c >= utf8FourByteLead {
				n++
			}
		}
	}
	return n
}

// units returns the UTF-16 code units of s.
func units(s string) []uint16 { return appendUnits(nil, s) }

// appendUnits appends the UTF-16 code units of s to out.
func appendUnits(out []uint16, s string) []uint16 {
	// Widen the leading ASCII run byte by byte, which is the whole of most
	// text, then decode the rest.
	at := len(out)
	out = slices.Grow(out, len(s))[:at+len(s)]
	i := 0
	for ; i < len(s) && s[i] < utf8.RuneSelf; i++ {
		out[at+i] = uint16(s[i])
	}
	out = out[:at+i]
	for i < len(s) {
		if c := s[i]; c < utf8.RuneSelf {
			out = append(out, uint16(c))
			i++
			continue
		}
		cp, size := decodeWTF8(s[i:])
		i += size
		if cp >= supplementaryMin {
			cp -= supplementaryMin
			out = append(out, uint16(surrogateMin+cp>>10), uint16(lowSurrogateMin+cp&0x3FF))
			continue
		}
		out = append(out, uint16(cp))
	}
	return out
}

// fromUnits encodes UTF-16 code units as WTF-8, pairing surrogates where possible.
func fromUnits(us []uint16) string {
	// Long ASCII text narrows into a string built once. The buffer below stays
	// on the stack for shorter text.
	if len(us) > 32 && !slices.ContainsFunc(us, func(u uint16) bool { return u >= utf8.RuneSelf }) {
		var b strings.Builder
		b.Grow(len(us))
		for _, u := range us {
			b.WriteByte(byte(u))
		}
		return b.String()
	}

	// Other text pairs its surrogates as they are appended.
	buf := make([]byte, 0, len(us))
	for _, u := range us {
		buf = appendWTF8(buf, rune(u))
	}
	return string(buf)
}

// unitString returns the one-unit string holding u.
func unitString(u uint16) string {
	if u <= asciiMax {
		return asciiStrings[u]
	}
	return string(appendWTF8(nil, rune(u)))
}

// asciiStrings caches the single-character ASCII strings.
var asciiStrings = func() (t [asciiMax + 1]string) {
	for i := range t {
		t[i] = string(rune(i))
	}
	return t
}()

// unitBoundary returns the byte offset of the code point holding UTF-16 index idx of s, and whether idx is the
// low half of a surrogate pair. An index at or past the end maps to len(s).
func unitBoundary(s string, idx int) (int, bool) {
	if idx <= 0 {
		return 0, false
	}
	u := 0
	for i := 0; i < len(s); {
		_, size := decodeWTF8(s[i:])
		width := 1
		if size == 4 {
			width = 2
		}
		if u+width > idx {
			return i, true // idx falls on the second unit of a pair
		}
		u += width
		i += size
		if u == idx {
			return i, false
		}
	}
	return len(s), false
}

// codeUnitAt returns the UTF-16 code unit of s at index i.
func codeUnitAt(s string, i int) (uint16, bool) {
	// Negative indexes have no unit, and an ASCII prefix answers directly.
	if i < 0 {
		return 0, false
	}
	if i < len(s) && isASCII(s[:i+1]) {
		return uint16(s[i]), true
	}

	// Locate the code point that holds the unit; past the end there is none.
	off, second := unitBoundary(s, i)
	if off >= len(s) {
		return 0, false
	}

	// A code point below the supplementary range is its own unit; otherwise the
	// first unit is its high surrogate and the second its low surrogate.
	cp, _ := decodeWTF8(s[off:])
	if cp < supplementaryMin {
		return uint16(cp), true
	}
	cp -= supplementaryMin
	if second {
		return uint16(lowSurrogateMin + cp&0x3FF), true
	}
	return uint16(surrogateMin + cp>>10), true
}

// slice16 returns the code units [start, end) of s, which must satisfy 0 <= start <= end <= len16(s).
func slice16(s string, start, end int) string {
	// An empty range is empty, and ASCII text slices by bytes.
	if start >= end {
		return ""
	}
	if isASCII(s) {
		return s[start:end]
	}

	// Locate the byte offsets of both bounds; when neither splits a surrogate
	// pair, the bytes are a plain slice.
	bs, splitStart := unitBoundary(s, start)
	be, splitEnd := unitBoundary(s, end)
	if !splitStart && !splitEnd {
		return s[bs:be]
	}

	// Otherwise rebuild the ends: a split start keeps the low surrogate of its
	// pair, and a split end keeps the high surrogate of its pair.
	var b wtf8Builder
	if splitStart {
		lo, _ := codeUnitAt(s[bs:], 1)
		b.WriteUnit(lo)
		bs += 4
	}
	if bs < be {
		b.WriteString(s[bs:be])
	}
	if splitEnd {
		hi, _ := codeUnitAt(s[be:], 0)
		b.WriteUnit(hi)
	}
	return b.String()
}

// containsSurrogate reports whether s holds a lone surrogate.
func containsSurrogate(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] == wtf8SurrogateLead && s[i+1] >= wtf8SurrogateSecond {
			return true
		}
	}
	return false
}

// toWellFormed replaces each lone surrogate of s with U+FFFD.
func toWellFormed(s string) string {
	if !containsSurrogate(s) {
		return s
	}
	buf := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		cp, size := decodeWTF8(s[i:])
		if isSurrogate(cp) {
			cp = replacementChar
		}
		buf = utf8.AppendRune(buf, cp)
		i += size
	}
	return string(buf)
}

// ---------- whitespace ----------

// isJSWhitespace reports whether cp is WhiteSpace or LineTerminator in ECMAScript.
func isJSWhitespace(cp rune) bool {
	return value.IsJSWhitespace(cp)
}

// trimJS strips ECMAScript whitespace from the selected ends of s.
func trimJS(s string, start, end bool) string {
	// ASCII above the space ends a side without decoding.
	if start {
		for len(s) > 0 {
			if s[0] > ' ' && s[0] < utf8.RuneSelf {
				break
			}
			cp, size := decodeWTF8(s)
			if !isJSWhitespace(cp) {
				break
			}
			s = s[size:]
		}
	}

	// The end is trimmed the same way.
	if end {
		for len(s) > 0 {
			if c := s[len(s)-1]; c > ' ' && c < utf8.RuneSelf {
				break
			}
			cp, size := utf8.DecodeLastRuneInString(s)
			if !isJSWhitespace(cp) {
				break
			}
			s = s[:len(s)-size]
		}
	}
	return s
}

// ---------- case mapping ----------

// Code points of the Greek sigma forms.
const (
	capitalSigma = 0x03A3
	finalSigma   = 0x03C2
	smallSigma   = 0x03C3
)

// toUpperFull maps s to uppercase with the full Unicode mappings (for example, ß becomes SS).
func toUpperFull(s string) string {
	// Map ASCII directly; otherwise map each code point through the special
	// multi-character sequences, then the simple mapping, leaving lone surrogates
	// as they are.
	if isASCII(s) {
		return strings.ToUpper(s)
	}
	tables := loadUnicodeTables()
	buf := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		// ASCII bytes have no special mapping and convert in place.
		if c := s[i]; c < utf8.RuneSelf {
			if 'a' <= c && c <= 'z' {
				c -= 'a' - 'A'
			}
			buf = append(buf, c)
			i++
			continue
		}

		// Map other code points through the special sequences, then the
		// simple mapping.
		cp, size := decodeWTF8(s[i:])
		i += size
		if seq, ok := tables.specialUpper.get(cp); ok {
			for _, r := range seq {
				buf = utf8.AppendRune(buf, r)
			}
			continue
		}
		if !isSurrogate(cp) {
			cp = unicode.ToUpper(cp)
		}
		buf = appendWTF8(buf, cp)
	}
	return string(buf)
}

// toLowerFull maps s to lowercase with the full Unicode mappings, including the final sigma rule.
func toLowerFull(s string) string {
	// Map ASCII directly; otherwise map each code point through the final sigma
	// rule, the special multi-character sequences, and the simple mapping, leaving
	// lone surrogates as they are.
	if isASCII(s) {
		return strings.ToLower(s)
	}
	tables := loadUnicodeTables()
	buf := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		// ASCII bytes have no special mapping and convert in place.
		if c := s[i]; c < utf8.RuneSelf {
			if 'A' <= c && c <= 'Z' {
				c += 'a' - 'A'
			}
			buf = append(buf, c)
			i++
			continue
		}

		// Map other code points through the final sigma rule, the special
		// sequences, then the simple mapping.
		cp, size := decodeWTF8(s[i:])
		if cp == capitalSigma {
			if isFinalSigma(s, i, i+size) {
				buf = utf8.AppendRune(buf, finalSigma)
			} else {
				buf = utf8.AppendRune(buf, smallSigma)
			}
			i += size
			continue
		}
		i += size
		if seq, ok := tables.specialLower.get(cp); ok {
			for _, r := range seq {
				buf = utf8.AppendRune(buf, r)
			}
			continue
		}
		if !isSurrogate(cp) {
			cp = unicode.ToLower(cp)
		}
		buf = appendWTF8(buf, cp)
	}
	return string(buf)
}

// isFinalSigma reports whether the sigma at s[at:next] ends a word: a cased letter precedes it and none follows,
// skipping case-ignorable characters on both sides.
func isFinalSigma(s string, at, next int) bool {
	// Look back past case-ignorable characters for a cased letter, then look ahead
	// past them for one that would make the sigma not final.
	before := false
	for j := at; j > 0; {
		cp, size := utf8.DecodeLastRuneInString(s[:j])
		j -= size
		if isCaseIgnorable(cp) {
			continue
		}
		before = isCased(cp)
		break
	}
	if !before {
		return false
	}
	for j := next; j < len(s); {
		cp, size := decodeWTF8(s[j:])
		j += size
		if isCaseIgnorable(cp) {
			continue
		}
		return !isCased(cp)
	}
	return true
}

// isCased reports whether cp has the Unicode Cased property.
func isCased(cp rune) bool {
	return unicode.IsUpper(cp) || unicode.IsLower(cp) || unicode.IsTitle(cp) ||
		unicode.Is(unicode.Other_Lowercase, cp) || unicode.Is(unicode.Other_Uppercase, cp)
}

// isCaseIgnorable reports whether cp has the Unicode Case_Ignorable property.
func isCaseIgnorable(cp rune) bool {
	switch cp {
	case '\'', '.', ':', '^', '`', 0x00A8, 0x00AD, 0x00AF, 0x00B4, 0x00B7, 0x00B8, 0x0387, 0x055F, 0x05F4,
		0x2018, 0x2019, 0x2024, 0x2027, 0xFE13, 0xFE52, 0xFE55, 0xFF07, 0xFF0E, 0xFF1A:
		return true
	}
	return unicode.In(cp, unicode.Mn, unicode.Me, unicode.Cf, unicode.Lm, unicode.Sk)
}

// ---------- normalization ----------

// NormalForm selects a Unicode normalization form.
type NormalForm uint8

// Unicode normalization forms.
const (
	// NFC is canonical composition.
	NFC NormalForm = iota
	// NFD is canonical decomposition.
	NFD
	// NFKC is compatibility composition.
	NFKC
	// NFKD is compatibility decomposition.
	NFKD
)

// parseNormalForm maps a form name accepted by String.prototype.normalize to its NormalForm.
func parseNormalForm(name string) (NormalForm, bool) {
	switch name {
	case "NFC":
		return NFC, true
	case "NFD":
		return NFD, true
	case "NFKC":
		return NFKC, true
	case "NFKD":
		return NFKD, true
	}
	return NFC, false
}

// Hangul syllable composition constants.
const (
	hangulSBase  = 0xAC00
	hangulLBase  = 0x1100
	hangulVBase  = 0x1161
	hangulTBase  = 0x11A7
	hangulLCount = 19
	hangulVCount = 21
	hangulTCount = 28
	hangulNCount = hangulVCount * hangulTCount
	hangulSCount = hangulLCount * hangulNCount
)

// normalize returns s in the normalization form f. Lone surrogates pass through as starters.
func normalize(s string, f NormalForm) string {
	// ASCII text is already normalized in every form.
	if isASCII(s) {
		return s
	}

	// Decompose every code point, with the compatibility mappings for the K forms.
	tables := loadUnicodeTables()
	compat := f == NFKC || f == NFKD
	cps := make([]rune, 0, len(s))
	for i := 0; i < len(s); {
		if c := s[i]; c < utf8.RuneSelf {
			cps = append(cps, rune(c))
			i++
			continue
		}
		cp, size := decodeWTF8(s[i:])
		i += size
		cps = tables.decompose(cps, cp, compat)
	}

	// Order the combining marks canonically and, for the composing forms, compose
	// them again.
	tables.canonicalOrder(cps)
	if f == NFC || f == NFKC {
		cps = tables.compose(cps)
	}

	// Encode the code points back to WTF-8.
	buf := make([]byte, 0, len(s))
	for _, cp := range cps {
		buf = appendWTF8(buf, cp)
	}
	return string(buf)
}

// decompose appends the full decomposition of cp to dst.
func (t *unicodeTables) decompose(dst []rune, cp rune, compat bool) []rune {
	if cp >= hangulSBase && cp < hangulSBase+hangulSCount {
		si := cp - hangulSBase
		dst = append(dst, hangulLBase+si/hangulNCount, hangulVBase+(si%hangulNCount)/hangulTCount)
		if ti := si % hangulTCount; ti != 0 {
			dst = append(dst, hangulTBase+ti)
		}
		return dst
	}
	if compat {
		if seq, ok := t.compatibility.get(cp); ok {
			return append(dst, seq...)
		}
	}
	if seq, ok := t.canonical.get(cp); ok {
		return append(dst, seq...)
	}
	return append(dst, cp)
}

// canonicalOrder stably sorts each run of non-starters by combining class.
func (t *unicodeTables) canonicalOrder(cps []rune) {
	for i := 1; i < len(cps); i++ {
		cc := t.combiningClass(cps[i])
		if cc == 0 {
			continue
		}
		for j := i; j > 0; j-- {
			prev := t.combiningClass(cps[j-1])
			if prev <= cc {
				break
			}
			cps[j-1], cps[j] = cps[j], cps[j-1]
		}
	}
}

// compose applies canonical composition in place and returns the shortened slice.
func (t *unicodeTables) compose(cps []rune) []rune {
	// Walk the code points, merging each with the last starter when they compose
	// and appending it otherwise.
	out := cps[:0]
	starter := -1
	var lastClass uint8
	for _, cp := range cps {
		cc := t.combiningClass(cp)
		if starter >= 0 && (lastClass < cc || (lastClass == 0 && len(out)-1 == starter)) {
			if c, ok := t.primaryComposite(out[starter], cp); ok {
				out[starter] = c
				continue
			}
		}
		if cc == 0 {
			starter = len(out)
		}
		lastClass = cc
		out = append(out, cp)
	}
	return out
}

// primaryComposite returns the composition of the pair (a, b), if any.
func (t *unicodeTables) primaryComposite(a, b rune) (rune, bool) {
	if a >= hangulLBase && a < hangulLBase+hangulLCount && b >= hangulVBase && b < hangulVBase+hangulVCount {
		return hangulSBase + ((a-hangulLBase)*hangulVCount+(b-hangulVBase))*hangulTCount, true
	}
	if a >= hangulSBase && a < hangulSBase+hangulSCount && (a-hangulSBase)%hangulTCount == 0 &&
		b > hangulTBase && b < hangulTBase+hangulTCount {
		return a + (b - hangulTBase), true
	}
	c, ok := t.composition[pairKey(a, b)]
	return c, ok
}

// combiningClass returns the canonical combining class of cp.
func (t *unicodeTables) combiningClass(cp rune) uint8 {
	// Code points below U+0300 have class 0; otherwise search the runs for the one
	// that holds the code point.
	if cp < 0x300 {
		return 0
	}
	runs := t.classes
	i := sort.Search(len(runs), func(i int) bool { return runs[i].last >= cp })
	if i < len(runs) && runs[i].first <= cp {
		return runs[i].class
	}
	return 0
}

// ---------- table loading ----------

// classRun is a run of code points sharing a non-zero canonical combining class.
type classRun struct {
	first, last rune
	class       uint8
}

// unicodeTables holds the decoded normalization and case-mapping data.
type unicodeTables struct {
	canonical     runeMapping
	compatibility runeMapping
	composition   map[uint64]rune
	classes       []classRun
	specialUpper  runeMapping
	specialLower  runeMapping
}

// runeMapping maps code points to code point sequences. low is its
// smallest key, so the ASCII and Latin 1 text that most strings hold
// misses without a map lookup.
type runeMapping struct {
	low rune
	m   map[rune][]rune
}

// get returns the sequence cp maps to and whether it has one.
func (r runeMapping) get(cp rune) ([]rune, bool) {
	if cp < r.low {
		return nil, false
	}
	seq, ok := r.m[cp]
	return seq, ok
}

// loadUnicodeTables returns the Unicode data, decoding it on first use.
var loadUnicodeTables = sync.OnceValue(buildUnicodeTables)

// buildUnicodeTables decodes the generated mapping, composition, and combining class data into lookup tables.
func buildUnicodeTables() *unicodeTables {
	t := &unicodeTables{
		canonical:     parseMapping(canonicalDecompositionData),
		compatibility: parseMapping(compatibilityDecompositionData),
		specialUpper:  parseMapping(specialUpperData),
		specialLower:  parseMapping(specialLowerData),
		composition:   make(map[uint64]rune),
	}
	for _, entry := range splitEntries(compositionData) {
		pair, to, _ := strings.Cut(entry, "=")
		a, b, _ := strings.Cut(pair, ".")
		t.composition[pairKey(hexRune(a), hexRune(b))] = hexRune(to)
	}
	for _, entry := range splitEntries(combiningClassData) {
		span, class, _ := strings.Cut(entry, ":")
		first, last, _ := strings.Cut(span, "-")
		cc, _ := strconv.ParseUint(class, 10, 8)
		t.classes = append(t.classes, classRun{first: hexRune(first), last: hexRune(last), class: uint8(cc)})
	}
	return t
}

// pairKey packs two code points into one map key.
func pairKey(a, b rune) uint64 { return uint64(a)<<32 | uint64(uint32(b)) }

// parseMapping decodes entries of the form "FROM=TO.TO.TO;", noting the
// smallest key.
func parseMapping(data string) runeMapping {
	entries := splitEntries(data)
	r := runeMapping{low: unicode.MaxRune + 1, m: make(map[rune][]rune, len(entries))}
	for _, entry := range entries {
		from, to, _ := strings.Cut(entry, "=")
		parts := strings.Split(to, ".")
		seq := make([]rune, len(parts))
		for i, p := range parts {
			seq[i] = hexRune(p)
		}
		cp := hexRune(from)
		r.m[cp] = seq
		r.low = min(r.low, cp)
	}
	return r
}

func splitEntries(data string) []string {
	return strings.Split(strings.TrimSuffix(data, ";"), ";")
}

func hexRune(s string) rune {
	n, _ := strconv.ParseInt(s, 16, 32)
	return rune(n)
}

// ---------- language tags and quoting ----------

// Subtag length limits of BCP 47 language tags.
const (
	maxSubtagLen       = 8
	minExtensionLen    = 2
	reservedPrimaryLen = 4
	minVariantLen      = 5
	minCollationLen    = 3
)

// isValidLanguageTag reports whether tag is a well-formed BCP 47 language tag; underscores are rejected.
func isValidLanguageTag(tag string) bool {
	// Reject empty tags and underscores and check the primary language subtag,
	// then walk the other subtags: before the first singleton each must be a
	// script, region, or variant, singletons start extensions, and a private-use
	// sequence ends the tag.
	if tag == "" || strings.Contains(tag, "_") {
		return false
	}
	parts := strings.Split(tag, "-")
	primary := parts[0]
	if !isASCIIAlpha(primary) || len(primary) < 2 || len(primary) == reservedPrimaryLen || len(primary) > maxSubtagLen {
		return false
	}
	seenSingleton := false
	var seenExt [256]bool
	for i := 1; i < len(parts); i++ {
		p := parts[i]
		if len(p) > maxSubtagLen || !isASCIIAlnum(p) {
			return false
		}
		if len(p) == 1 {
			low := p[0] | 0x20
			if low == 'x' {
				// A private-use sequence ends the tag and needs at least one subtag.
				if i+1 >= len(parts) {
					return false
				}
				for _, q := range parts[i+1:] {
					if len(q) > maxSubtagLen || !isASCIIAlnum(q) {
						return false
					}
				}
				return true
			}
			if seenExt[low] || i+1 >= len(parts) || len(parts[i+1]) < minExtensionLen {
				return false
			}
			seenExt[low] = true
			seenSingleton = true
			continue
		}
		if !seenSingleton {
			valid := (len(p) == 4 && isASCIIAlpha(p)) || // script
				(len(p) == 2 && isASCIIAlpha(p)) || // region
				(len(p) == 3 && isASCIIDigits(p)) || // numeric region
				len(p) >= minVariantLen || // variant
				(len(p) == 4 && p[0] >= '0' && p[0] <= '9') // digit-led variant
			if !valid {
				return false
			}
		}
	}
	return true
}

// isWellFormedCollation reports whether s is a well-formed collation type: one or more "-"-separated alphanumeric
// subtags of 3 to 8 characters.
func isWellFormedCollation(s string) bool {
	if s == "" {
		return false
	}
	for _, p := range strings.Split(s, "-") {
		if len(p) < minCollationLen || len(p) > maxSubtagLen || !isASCIIAlnum(p) {
			return false
		}
	}
	return true
}

func isASCIIAlpha(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i] | 0x20; c < 'a' || c > 'z' {
			return false
		}
	}
	return s != ""
}

func isASCIIDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}

func isASCIIAlnum(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		low := c | 0x20
		if !(c >= '0' && c <= '9') && !(low >= 'a' && low <= 'z') {
			return false
		}
	}
	return s != ""
}

// quoteString formats s as a double-quoted string literal for error messages,
// as psychoscript's convert::quote does: quotes, backslashes, \n, \r, \t, \b
// and \f escaped, other control characters and lone surrogates as lowercase
// \u escapes, and every other code point as it is.
func quoteString(s string) string {
	// Write each code point, escaped where the reference escapes it.
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); {
		cp, size := decodeWTF8(s[i:])
		i += size
		switch {
		case cp == '"':
			b.WriteString(`\"`)
		case cp == '\\':
			b.WriteString(`\\`)
		case cp == '\n':
			b.WriteString(`\n`)
		case cp == '\r':
			b.WriteString(`\r`)
		case cp == '\t':
			b.WriteString(`\t`)
		case cp == '\b':
			b.WriteString(`\b`)
		case cp == '\f':
			b.WriteString(`\f`)
		case cp < 0x20 || isSurrogate(cp):
			fmt.Fprintf(&b, `\u%04x`, cp)
		default:
			b.WriteRune(cp)
		}
	}
	b.WriteByte('"')
	return b.String()
}
