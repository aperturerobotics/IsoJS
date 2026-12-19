package strbuiltin

import (
	"strings"
	"sync"
	"unicode/utf8"
	"unsafe"

	"github.com/aperturerobotics/isojs/regex"
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// Regex is a compiled pattern of the regex package.
type Regex = regex.Regex

// Match is one match's capture ranges.
type Match = regex.Match

// Range is a capture's span in UTF-16 code units.
type Range = regex.Range

// emptyRegExpSource is the source of a RegExp with an empty pattern.
const emptyRegExpSource = "(?:)"

// regexpSource formats pattern as RegExp.prototype.source does: escaped so
// it reads back as a literal. A slash outside a character class gains a
// backslash and a line terminator becomes its escape, one already escaped
// losing the backslash it would add. Every byte it edits is ASCII or starts
// U+2028 or U+2029, and a WTF-8 continuation byte is never ASCII, so the
// scan reads bytes, decoding only past ASCII, and returns pattern itself
// when it edits nothing.
func regexpSource(pattern string) string {
	// An empty pattern has the source (?:); otherwise copy pattern into out
	// at the first edit, tracking whether the scan is inside a class.
	if pattern == "" {
		return emptyRegExpSource
	}
	var out []byte
	last := 0
	edit := func(i, n int, rep string) {
		if out == nil {
			out = make([]byte, 0, len(pattern)+8)
		}
		out = append(append(out, pattern[last:i]...), rep...)
		last = i + n
	}
	inClass := false
	for i := 0; i < len(pattern); {
		switch c := pattern[i]; {
		case c == '\\':
			// The escaped character stays, unless a line terminator.
			if name, n := lineTerminatorAt(pattern, i+1); n > 0 {
				edit(i+1, n, name)
				i += 1 + n
				continue
			}
			if i+1 < len(pattern) && pattern[i+1] < utf8.RuneSelf {
				i += 2
				continue
			}
		case c == '/' && !inClass:
			edit(i, 1, "\\/")
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c >= utf8.RuneSelf:
			// A line terminator gains its escape and an invalid byte becomes
			// U+FFFD, as the rune scan this replaced decoded and wrote it.
			if name, n := lineTerminatorAt(pattern, i); n > 0 {
				edit(i, n, "\\"+name)
				i += n
				continue
			}
			r, n := decodeWTF8(pattern[i:])
			if r == utf8.RuneError && n == 1 {
				edit(i, 1, string(utf8.RuneError))
			}
			i += n
			continue
		case c == '\n' || c == '\r':
			name, _ := lineTerminatorAt(pattern, i)
			edit(i, 1, "\\"+name)
		}
		i++
	}
	if out == nil {
		return pattern
	}
	return string(append(out, pattern[last:]...))
}

// lineTerminatorAt returns the escape letters of the line terminator at
// byte i of s and its length in bytes, or 0 when none starts there.
func lineTerminatorAt(s string, i int) (string, int) {
	switch {
	case i >= len(s):
		return "", 0
	case s[i] == '\n':
		return "n", 1
	case s[i] == '\r':
		return "r", 1
	case s[i] == 0xE2 && i+2 < len(s) && s[i+1] == 0x80 && s[i+2] == 0xA8:
		return "u2028", 3
	case s[i] == 0xE2 && i+2 < len(s) && s[i+1] == 0x80 && s[i+2] == 0xA9:
		return "u2029", 3
	}
	return "", 0
}

// ---------- subjects ----------

// subject is a string prepared for matching by UTF-16 code units.
type subject struct {
	text string
	// units are the text's code units, nil for ASCII text, whose bytes are
	// its units, until a search of a long ASCII string decodes them through
	// atoms; n is their count either way.
	units []uint16
	n     int
	// atoms is the string table holding input, set for a long ASCII string
	// value whose units find decodes on first use.
	atoms *jsvm.Strings
	// ascii is set when text is all ASCII, so a code unit offset is also a
	// byte offset into it.
	ascii bool
	// input is text as a live string value: the subject's own value when
	// that is a string, else built on first use and shared by every match
	// of this subject, since building it scans and copies the whole text
	// and doing it per match made a scan quadratic. Any other kind means
	// not built yet.
	input jsvm.Value
}

// rootWith returns a push for a rooted budget point in a loop over the
// subject: the subject's string value, where it has one, and out, the
// values the loop has built so far.
func (s *subject) rootWith(out []jsvm.Value) func(*jsvm.Vm) {
	return func(v *jsvm.Vm) {
		if s.input.Kind == jsvm.KindStr {
			v.PushRoot(s.input)
		}
		for _, x := range out {
			v.PushRoot(x)
		}
	}
}

// rootedResult measures the heap when due with res, the result a built-in
// is returning, among the roots, so a result past the heap limit ends the
// run before the program holds it, as psychoscript's natives do.
func rootedResult(v *jsvm.Vm, res jsvm.Value) (jsvm.Value, error) {
	if err := v.HeapPointRooted(func(v *jsvm.Vm) { v.PushRoot(res) }); err != nil {
		return jsvm.UndefVal(), err
	}
	return res, nil
}

// inputVal returns the subject's text as a live string value.
func (s *subject) inputVal(v *jsvm.Vm) jsvm.Value {
	if s.input.Kind != jsvm.KindStr {
		s.input = lstr(v, s.text)
	}
	return s.input
}

// textVal returns the subject's text in code units [a, b) as a string
// value. A slice of ASCII text is ASCII, so it needs no WTF-8 or mark scan,
// and a part of it is copied straight from the subject's bytes into the
// string table's text block, so it allocates no Go string of its own and
// does not keep the subject alive.
func (s *subject) textVal(v *jsvm.Vm, a, b int) jsvm.Value {
	// Copy a part of ASCII text from the subject's bytes, which
	// ASCIIBytesVal only reads.
	if s.ascii {
		a, b = min(a, s.n), min(b, s.n)
		if a < b && b-a < s.n {
			t := s.text[a:b]
			return v.ASCIIBytesVal(unsafe.Slice(unsafe.StringData(t), len(t)))
		}
	}

	// Anything else takes the slice: the whole text, empty, or wide units.
	t := s.slice(a, b)
	if s.ascii {
		return v.ASCIIStringVal(t)
	}
	return lstr(v, t)
}

// valueLists holds the growing lists match and matchAll collect results in,
// so a scan of many matches allocates its array once at the final length
// instead of at each growth step of an append. A Value holds no Go pointer,
// so a pooled list pins nothing; one grown past valueListMax is dropped.
var valueLists = sync.Pool{New: func() any { return new([]jsvm.Value) }}

const valueListMax = 1 << 14

// takeValueList returns an empty pooled list.
func takeValueList() *[]jsvm.Value {
	l := valueLists.Get().(*[]jsvm.Value)
	*l = (*l)[:0]
	return l
}

// putValueList returns l to the pool unless it grew too large.
func putValueList(l *[]jsvm.Value) {
	if cap(*l) <= valueListMax {
		valueLists.Put(l)
	}
}

// arrayOfValueList copies l into a new array and returns l to the pool.
func arrayOfValueList(v *jsvm.Vm, l *[]jsvm.Value) jsvm.Value {
	arr := v.NewArrayCopy(*l)
	putValueList(l)
	return jsvm.ObjVal(arr)
}

// liveSubject prepares text s of the value x for matching. A short ASCII
// text keeps no units: the matcher widens its bytes into an array of its
// own, so a test or exec on a new short string allocates nothing. A long
// ASCII string value keeps none either until a search needs them: a scan
// widens the bytes into its pooled matcher, and find decodes them from the
// table's one entry subject cache. Otherwise, when x is a string, its units
// come from that cache, which a loop of exec or test over one long string
// fills once instead of widening the whole text on every call; other
// values widen s.
// The cached units are never written, as no subject writes its units. It
// inlines, so a subject that stays in its caller's frame stays off the
// heap.
func liveSubject(v *jsvm.Vm, x jsvm.Value, s string) *subject {
	sub := subjectOf(v, x, s)
	return &sub
}

// subjectOf builds the subject liveSubject returns. A string value is its
// own input, as psychoscript's match arrays hold the subject's StrId;
// inputVal builds one for any other value. Whether s is all ASCII comes
// from the string table for a string value, or from equal byte and unit
// counts once s is widened.
func subjectOf(v *jsvm.Vm, x jsvm.Value, s string) subject {
	// A short ASCII text is matched from its bytes; a string value knows
	// whether it is ASCII once measured.
	if len(s) <= shortSubject && (x.Kind == jsvm.KindStr && v.Atoms.ASCII(x.Str()) || x.Kind != jsvm.KindStr && isASCII(s)) {
		return subject{text: s, n: len(s), ascii: true, input: x}
	}

	// A long ASCII string value defers its units to the first search.
	if x.Kind == jsvm.KindStr && v.Atoms.ASCII(x.Str()) {
		return subject{text: s, n: len(s), ascii: true, input: x, atoms: &v.Atoms}
	}

	// Anything else is decoded, a string value through the subject cache.
	var us []uint16
	if x.Kind == jsvm.KindStr {
		us = v.Atoms.MatchUnits(x.Str())
	} else {
		us = units(s)
	}
	return subject{text: s, units: us, n: len(us), ascii: len(us) == len(s), input: x}
}

// shortSubject is the longest ASCII subject matched from its bytes. A
// search widens it whole, so a loop of exec over one long text decodes it
// once into the subject cache instead.
const shortSubject = 256

// len returns the length of the subject in code units.
func (s *subject) len() int { return s.n }

// slice returns the code units [a, b) of the subject, clamped to its length.
func (s *subject) slice(a, b int) string {
	// Clamp the bounds; an empty or whole span needs no copy.
	a, b = min(a, s.len()), min(b, s.len())
	if a >= b {
		return ""
	}
	if a == 0 && b == s.len() {
		return s.text
	}

	// ASCII text slices by the same offsets. A single unit takes the shared
	// one-character string; a longer span is copied, so a short match does
	// not hold the whole subject's text alive.
	switch {
	case s.ascii && b-a == 1:
		return unitString(uint16(s.text[a]))
	case s.ascii:
		return strings.Clone(s.text[a:b])
	}
	return fromUnits(s.units[a:b])
}

// writeSpan writes the code units [a, b) of the subject to out, clamped as
// slice clamps them. ASCII text is written straight from the subject's own
// bytes, with no copy of the span.
func (s *subject) writeSpan(out *wtf8Builder, a, b int) {
	if s.ascii {
		a, b = min(a, s.len()), min(b, s.len())
		if a < b {
			out.WriteString(s.text[a:b])
		}
		return
	}
	out.WriteString(s.slice(a, b))
}

// advance implements AdvanceStringIndex: past a surrogate pair in Unicode mode, else one code unit.
func (s *subject) advance(i int, fullUnicode bool) int {
	if fullUnicode && i+1 < len(s.units) && isHighSurrogate(s.units[i]) && isLowSurrogate(s.units[i+1]) {
		return i + 2
	}
	return i + 1
}

// find returns the leftmost match of re at or after the code unit start,
// with its ranges in groups when they fit, as Regex.FindIn does.
// A long ASCII string decodes its units through the subject cache on its
// first find, since FindInASCII would widen the whole text on every call.
func (s *subject) find(re *Regex, start int, groups []Range) (Match, bool) {
	s.decodeLong(shortSubject)
	if s.units == nil {
		return re.FindInASCII(s.text, start, groups)
	}
	return re.FindIn(s.units, start, groups)
}

// scan starts a scan of re over the subject, as Regex.Scan does. ASCII text
// that fits the pooled matcher's kept buffer widens there, which allocates
// nothing once the pool holds a buffer; longer text decodes through the
// subject cache, so repeated scans of one string decode it once.
func (s *subject) scan(re *Regex) regex.Scanner {
	s.decodeLong(regex.SpareWideCap)
	if s.units == nil {
		return re.ScanASCII(s.text)
	}
	return re.Scan(s.units)
}

// decodeLong fills the units of an ASCII string value longer than limit
// from the subject cache. Other subjects already hold their units or match
// from their bytes.
func (s *subject) decodeLong(limit int) {
	if s.units == nil && s.atoms != nil && s.n > limit {
		s.units = s.atoms.MatchUnits(s.input.Str())
	}
}

// ---------- String methods taking a pattern ----------

// substitute implements GetSubstitution for a RegExp match: $$, $&, $`, $', $n, $nn, and $<name>,
// writing the replacement to out.
func substitute(out *wtf8Builder, template string, sub *subject, m *Match) {
	// Copy the template, replacing each dollar sequence with the match, its
	// context, a capture, or a named group, and keeping a dollar that names
	// nothing.
	captures := m.Groups[1:]
	t := template
	for i := 0; i < len(t); {
		if t[i] != '$' || i+1 >= len(t) {
			j := i + 1
			for j < len(t) && t[j] != '$' {
				j++
			}
			out.WriteString(template[i:j])
			i = j
			continue
		}
		switch n := t[i+1]; {
		case n == '$':
			out.WriteString("$")
			i += 2
		case n == '&':
			sub.writeSpan(out, m.Start(), m.End())
			i += 2
		case n == '`':
			sub.writeSpan(out, 0, m.Start())
			i += 2
		case n == '\'':
			sub.writeSpan(out, m.End(), sub.len())
			i += 2
		case n >= '0' && n <= '9':
			idx, width := captureIndex(t[i+1:], len(captures))
			if idx == 0 {
				out.WriteString("$")
				i++
				continue
			}
			if g := captures[idx-1]; g.Valid {
				sub.writeSpan(out, g.Start, g.End)
			}
			i += 1 + width
		case n == '<' && len(m.NamedOrder) > 0:
			end := strings.IndexByte(template[i+2:], '>')
			if end < 0 {
				out.WriteString("$<")
				i += 2
				continue
			}
			name := template[i+2 : i+2+end]
			if g := m.NamedGroup(name); g.Valid {
				sub.writeSpan(out, g.Start, g.End)
			}
			i += end + 3
		default:
			out.WriteString("$")
			i++
		}
	}
}

// captureIndex reads the one- or two-digit capture reference at the start of digits, preferring two digits when
// they name a capture. It returns the 1-based capture and the digits consumed, or 0 when neither names a capture.
func captureIndex(digits string, count int) (int, int) {
	// Prefer a two-digit reference when it names a capture, then a one-digit
	// reference.
	isDigit := func(c byte) bool { return c >= '0' && c <= '9' }
	one := int(digits[0] - '0')
	if len(digits) > 1 && isDigit(digits[1]) {
		if two := one*decimalRadix + int(digits[1]-'0'); two >= 1 && two <= count {
			return two, 2
		}
	}
	if one >= 1 && one <= count {
		return one, 1
	}
	return 0, 0
}
