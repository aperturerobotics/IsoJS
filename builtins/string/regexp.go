package strbuiltin

import (
	"fmt"
	"math"
	"strings"
)

// regexpFlagOrder lists the RegExp flags in their canonical order.
const regexpFlagOrder = "dgimsuvy"

// Indices of flags in regexpFlagOrder.
const (
	flagIndexIgnoreCase = 2
	flagIndexMultiline  = 3
	flagIndexDotAll     = 4
	flagIndexUnicode    = 5
	flagIndexSets       = 6
	flagIndexSticky     = 7
)

// emptyRegExpSource is the source of a RegExp with an empty pattern.
const emptyRegExpSource = "(?:)"

// Has reports whether the flag is set.
func (r *RegExpData) Has(flag byte) bool { return strings.IndexByte(r.Flags, flag) >= 0 }

// Global reports whether the g flag is set.
func (r *RegExpData) Global() bool { return r.Has('g') }

// Sticky reports whether the y flag is set.
func (r *RegExpData) Sticky() bool { return r.Has('y') }

// FullUnicode reports whether the u or v flag is set.
func (r *RegExpData) FullUnicode() bool { return r.Has('u') || r.Has('v') }

// errInvalidFlags reports flags that are unknown, repeated, or combine u with v.
var errInvalidFlags = fmt.Errorf("Invalid flags supplied to RegExp constructor.")

// compileRegExp validates flags, returning them in canonical order, and compiles pattern.
func compileRegExp(pattern, flags string) (*Regex, string, error) {
	// Reject unknown and repeated flags, and the combination of u with v.
	var seen [len(regexpFlagOrder)]bool
	for i := 0; i < len(flags); i++ {
		idx := strings.IndexByte(regexpFlagOrder, flags[i])
		if idx < 0 || seen[idx] {
			return nil, "", errInvalidFlags
		}
		seen[idx] = true
	}
	if seen[flagIndexUnicode] && seen[flagIndexSets] {
		return nil, "", errInvalidFlags
	}

	// Spell the accepted flags in canonical order.
	var canonical strings.Builder
	for i := range seen {
		if seen[i] {
			canonical.WriteByte(regexpFlagOrder[i])
		}
	}

	// Compile the pattern with the parsed flags.
	re, err := compileEngine(pattern, seen[flagIndexIgnoreCase], seen[flagIndexMultiline], seen[flagIndexDotAll],
		seen[flagIndexUnicode] || seen[flagIndexSets], seen[flagIndexSticky])
	if err != nil {
		return nil, "", err
	}
	return re, canonical.String(), nil
}

// regexpSource formats pattern as RegExp.prototype.source does: escaped so it reads back as a literal.
func regexpSource(pattern string) string {
	// An empty pattern has the source (?:); otherwise escape slashes outside
	// character classes and line terminators, tracking whether the scan is inside
	// a class.
	if pattern == "" {
		return emptyRegExpSource
	}
	var out strings.Builder
	inClass := false
	for i := 0; i < len(pattern); {
		c, size := decodeWTF8(pattern[i:])
		i += size
		switch c {
		case '\\':
			out.WriteByte('\\')
			if i < len(pattern) {
				next, n := decodeWTF8(pattern[i:])
				i += n
				out.WriteString(escapeLineTerminator(next, true))
			}
			continue
		case '/':
			if !inClass {
				out.WriteString("\\/")
				continue
			}
		case '[':
			inClass = true
		case ']':
			inClass = false
		}
		out.WriteString(escapeLineTerminator(c, false))
	}
	return out.String()
}

// escapeLineTerminator spells a line terminator as an escape; escaped tells whether a backslash already precedes it.
func escapeLineTerminator(c rune, escaped bool) string {
	prefix := "\\"
	if escaped {
		prefix = ""
	}
	switch c {
	case '\n':
		return prefix + "n"
	case '\r':
		return prefix + "r"
	case 0x2028:
		return prefix + "u2028"
	case 0x2029:
		return prefix + "u2029"
	}
	return string(appendWTF8(nil, c))
}

// NewRegExp creates a RegExp object, or returns a SyntaxError for invalid flags or an invalid pattern.
func (vm *VM) NewRegExp(pattern, flags string) (Value, error) {
	// Compile, reporting invalid flags and invalid patterns as distinct
	// SyntaxErrors, then allocate the RegExp object.
	re, canonical, err := compileRegExp(pattern, flags)
	if err == errInvalidFlags {
		return Undefined(), vm.SyntaxError(fmt.Sprintf(
			"new RegExp(...) received invalid flags %s (%s). Valid flags are d, g, i, m, s, u, v, and y.",
			quoteString(flags), err.Error()))
	}
	if err != nil {
		return Undefined(), vm.SyntaxError(fmt.Sprintf(
			"new RegExp(...) received %s, which is not a valid regular expression pattern (%s).",
			quoteString(pattern), err.Error()))
	}
	data := &RegExpData{Source: regexpSource(pattern), Flags: canonical, Regex: re}
	return ObjectValue(vm.Alloc(&Object{Kind: ObjRegExp, Proto: vm.Realm.RegExpProto, RegExp: data})), nil
}

// asRegExp returns the RegExp data of v, or nil when v is not a RegExp object.
func (vm *VM) asRegExp(v Value) *RegExpData {
	o := vm.objectOf(v)
	if o == nil || o.Kind != ObjRegExp {
		return nil
	}
	return o.RegExp
}

// cloneRegExp returns a fresh RegExp sharing the compiled pattern of r, with r's lastIndex.
func (vm *VM) cloneRegExp(r *RegExpData) *RegExpData {
	c := *r
	vm.Alloc(&Object{Kind: ObjRegExp, Proto: vm.Realm.RegExpProto, RegExp: &c})
	return &c
}

// ---------- subjects ----------

// subject is a string prepared for matching by UTF-16 code units.
type subject struct {
	text  string
	units []uint16
}

func newSubject(s string) *subject { return &subject{text: s, units: units(s)} }

// len returns the length of the subject in code units.
func (s *subject) len() int { return len(s.units) }

// slice returns the code units [a, b) of the subject, clamped to its length.
func (s *subject) slice(a, b int) string {
	a, b = min(a, s.len()), min(b, s.len())
	if a >= b {
		return ""
	}
	if a == 0 && b == s.len() {
		return s.text
	}
	return fromUnits(s.units[a:b])
}

// advance implements AdvanceStringIndex: past a surrogate pair in Unicode mode, else one code unit.
func (s *subject) advance(i int, fullUnicode bool) int {
	if fullUnicode && i+1 < len(s.units) && isHighSurrogate(s.units[i]) && isLowSurrogate(s.units[i+1]) {
		return i + 2
	}
	return i + 1
}

// find returns the leftmost match of re at or after the code unit start.
func (s *subject) find(re *Regex, start int) *Match {
	if start < 0 || start > s.len() {
		return nil
	}
	return re.FindFrom(s.units, start)
}

// exec runs RegExpBuiltinExec over sub, honoring and updating lastIndex for global and sticky patterns.
func (r *RegExpData) exec(sub *subject) *Match {
	// Start at lastIndex for a global or sticky pattern, failing and resetting it
	// when it is past the end; then find a match, which a sticky pattern requires
	// to begin at the start, and store the new lastIndex.
	tracked := r.Global() || r.Sticky()
	start := 0
	if tracked {
		li := max(toInteger(r.LastIndex), 0)
		if li > float64(sub.len()) {
			r.LastIndex = 0
			return nil
		}
		start = int(li)
	}
	m := sub.find(r.Regex, start)
	if m == nil || (r.Sticky() && m.Start() != start) {
		if tracked {
			r.LastIndex = 0
		}
		return nil
	}
	if tracked {
		r.LastIndex = float64(m.End())
	}
	return m
}

// groupValue returns the text of a capture group, or undefined when it did not participate.
func groupValue(sub *subject, g Range) Value {
	if !g.Valid {
		return Undefined()
	}
	return StringValue(sub.slice(g.Start, g.End))
}

// namedGroups returns the groups object of a match, or undefined when the pattern has no named groups.
func (vm *VM) namedGroups(sub *subject, m *Match) Value {
	if len(m.NamedOrder) == 0 {
		return Undefined()
	}
	id := vm.NewObjectWithProto(0)
	for _, name := range m.NamedOrder {
		vm.Define(id, Key(name), groupValue(sub, m.NamedGroup(name)))
	}
	return ObjectValue(id)
}

// matchArray builds the result array of a successful exec: the match and its captures, with index, input, groups,
// and (for the d flag) indices.
func (vm *VM) matchArray(sub *subject, m *Match, indices bool) Value {
	// Build the array of the match and its captures.
	items := make([]Value, len(m.Groups))
	for i, g := range m.Groups {
		items[i] = groupValue(sub, g)
	}

	// Attach the index, the input, and the named groups to the array.
	arr := vm.NewArray(items)
	vm.Define(arr.Obj, Key("index"), NumberValue(float64(m.Start())))
	vm.Define(arr.Obj, Key("input"), StringValue(sub.text))
	vm.Define(arr.Obj, Key("groups"), vm.namedGroups(sub, m))

	// Without the d flag the array is complete; otherwise define a helper that
	// turns a group into a start and end pair.
	if !indices {
		return arr
	}
	span := func(g Range) Value {
		if !g.Valid {
			return Undefined()
		}
		return vm.NewArray([]Value{NumberValue(float64(g.Start)), NumberValue(float64(g.End))})
	}

	// Build the pairs of every group.
	spans := make([]Value, len(m.Groups))
	for i, g := range m.Groups {
		spans[i] = span(g)
	}

	// Build the indices array, with a groups object of pairs when the pattern has
	// named groups.
	ind := vm.NewArray(spans)
	groups := Undefined()
	if len(m.NamedOrder) > 0 {
		id := vm.NewObjectWithProto(0)
		for _, name := range m.NamedOrder {
			vm.Define(id, Key(name), span(m.NamedGroup(name)))
		}
		groups = ObjectValue(id)
	}

	// Attach the groups and the indices to their arrays and return the match
	// array.
	vm.Define(ind.Obj, Key("groups"), groups)
	vm.Define(arr.Obj, Key("indices"), ind)
	return arr
}

// ---------- String methods taking a pattern ----------

// patternRegExp returns the RegExp a match, matchAll, or search pattern names: a RegExp as is, anything else
// compiled from its text with flags.
func (vm *VM) patternRegExp(name string, pat Value, flags string) (*RegExpData, error) {
	// Use a RegExp as is, refuse opaque operands, and otherwise compile the
	// pattern text, where undefined is the empty pattern.
	if r := vm.asRegExp(pat); r != nil {
		return r, nil
	}
	if vm.IsOpaqueOperand(pat) {
		return nil, vm.InvalidData(fmt.Sprintf("String.%s expects argument 1 to be a data value.", name))
	}
	source := ""
	if !pat.IsUndefined() {
		s, err := vm.ToString(pat)
		if err != nil {
			return nil, err
		}
		source = s
	}
	re, err := vm.NewRegExp(source, flags)
	if err != nil {
		return nil, err
	}
	return vm.asRegExp(re), nil
}

// regexpMatch implements String.prototype.match.
func (vm *VM) regexpMatch(s string, pat Value) (Value, error) {
	// Look up the pattern's RegExp and prepare the subject.
	r, err := vm.patternRegExp("match", pat, "")
	if err != nil {
		return Undefined(), err
	}
	sub := newSubject(s)

	// Without the g flag, return the first match as an exec result.
	if !r.Global() {
		m := r.exec(sub)
		if m == nil {
			return Null(), nil
		}
		return vm.matchArray(sub, m, r.Has('d')), nil
	}

	// With the g flag, collect the text of every match from the start, stepping
	// past empty matches.
	r.LastIndex = 0
	var out []Value
	for {
		m := r.exec(sub)
		if m == nil {
			break
		}
		if len(out) >= vm.MaxArrayLength {
			return Undefined(), vm.RangeError("Invalid array length")
		}
		out = append(out, StringValue(sub.slice(m.Start(), m.End())))
		if m.Start() == m.End() {
			r.LastIndex = float64(sub.advance(m.End(), r.FullUnicode()))
		}
	}

	// Return null when nothing matched, otherwise the array of matches.
	if len(out) == 0 {
		return Null(), nil
	}
	return vm.NewArray(out), nil
}

// regexpMatchAll implements String.prototype.matchAll: an iterator over every match of a global pattern.
func (vm *VM) regexpMatchAll(s string, pat Value) (Value, error) {
	// Look up the pattern's RegExp and require the g flag.
	r, err := vm.patternRegExp("matchAll", pat, "g")
	if err != nil {
		return Undefined(), err
	}
	if !r.Global() {
		return Undefined(), vm.TypeError(fmt.Sprintf(
			"String.prototype.matchAll called with a non-global RegExp argument /%s/%s", r.Source, r.Flags))
	}

	// Run a clone, so the caller's lastIndex is untouched, collecting a match
	// array for every match.
	c := vm.cloneRegExp(r)
	sub := newSubject(s)
	var out []Value
	for {
		m := c.exec(sub)
		if m == nil {
			break
		}
		if len(out) >= vm.MaxArrayLength {
			return Undefined(), vm.RangeError("Invalid array length")
		}
		out = append(out, vm.matchArray(sub, m, c.Has('d')))
		if m.Start() == m.End() {
			c.LastIndex = float64(sub.advance(m.End(), c.FullUnicode()))
		}
	}
	return vm.NewArrayIterator(vm.NewArray(out).Obj), nil
}

// regexpSearch implements String.prototype.search: the index of the first match, or -1. lastIndex is left alone.
func (vm *VM) regexpSearch(s string, pat Value) (Value, error) {
	// Find the first match from the start and report its index; a sticky pattern
	// must match at index 0.
	r, err := vm.patternRegExp("search", pat, "")
	if err != nil {
		return Undefined(), err
	}
	sub := newSubject(s)
	m := sub.find(r.Regex, 0)
	if m != nil && (!r.Sticky() || m.Start() == 0) {
		return NumberValue(float64(m.Start())), nil
	}
	return NumberValue(-1), nil
}

// regexpReplace implements replace and replaceAll with a RegExp pattern; rep is a supported callback or a template.
func (vm *VM) regexpReplace(s string, r *RegExpData, rep Value, all bool) (Value, error) {
	// Reject replaceAll with a non-global pattern, read a template unless the
	// replacement is a callback, and reset lastIndex for a global pattern.
	if all && !r.Global() {
		return Undefined(), vm.TypeError("String.prototype.replaceAll called with a non-global RegExp argument")
	}
	callable := vm.SupportedCallback(rep)
	template := ""
	if !callable {
		t, err := vm.ToString(rep)
		if err != nil {
			return Undefined(), err
		}
		template = t
	}
	sub := newSubject(s)
	if r.Global() {
		r.LastIndex = 0
	}

	// Every match is found before the first callback runs.
	var matches []*Match
	for {
		m := r.exec(sub)
		if m == nil {
			break
		}
		matches = append(matches, m)
		if !r.Global() {
			break
		}
		if m.Start() == m.End() {
			r.LastIndex = float64(sub.advance(m.End(), r.FullUnicode()))
		}
	}
	var out wtf8Builder
	pos := 0
	for _, m := range matches {
		if m.Start() < pos {
			continue
		}
		out.WriteString(sub.slice(pos, m.Start()))
		if callable {
			args := make([]Value, 0, len(m.Groups)+3)
			for _, g := range m.Groups {
				args = append(args, groupValue(sub, g))
			}
			args = append(args, NumberValue(float64(m.Start())), StringValue(s))
			if groups := vm.namedGroups(sub, m); !groups.IsUndefined() {
				args = append(args, groups)
			}
			v, err := vm.Call(rep, Undefined(), args...)
			if err != nil {
				return Undefined(), err
			}
			text, err := vm.ToString(v)
			if err != nil {
				return Undefined(), err
			}
			out.WriteString(text)
		} else {
			out.WriteString(substitute(template, sub, m))
		}
		if out.Len() > vm.MaxStringLength && len16(out.String()) > vm.MaxStringLength {
			return Undefined(), vm.RangeError("Invalid string length")
		}
		pos = m.End()
	}
	out.WriteString(sub.slice(pos, sub.len()))
	return vm.newString(out.String())
}

// substitute implements GetSubstitution for a RegExp match: $$, $&, $`, $', $n, $nn, and $<name>.
func substitute(template string, sub *subject, m *Match) string {
	// Copy the template, replacing each dollar sequence with the match, its
	// context, a capture, or a named group, and keeping a dollar that names
	// nothing.
	captures := m.Groups[1:]
	var out wtf8Builder
	t := []byte(template)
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
			out.WriteString(sub.slice(m.Start(), m.End()))
			i += 2
		case n == '`':
			out.WriteString(sub.slice(0, m.Start()))
			i += 2
		case n == '\'':
			out.WriteString(sub.slice(m.End(), sub.len()))
			i += 2
		case n >= '0' && n <= '9':
			idx, width := captureIndex(t[i+1:], len(captures))
			if idx == 0 {
				out.WriteString("$")
				i++
				continue
			}
			if g := captures[idx-1]; g.Valid {
				out.WriteString(sub.slice(g.Start, g.End))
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
				out.WriteString(sub.slice(g.Start, g.End))
			}
			i += end + 3
		default:
			out.WriteString("$")
			i++
		}
	}
	return out.String()
}

// captureIndex reads the one- or two-digit capture reference at the start of digits, preferring two digits when
// they name a capture. It returns the 1-based capture and the digits consumed, or 0 when neither names a capture.
func captureIndex(digits []byte, count int) (int, int) {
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

// regexpSplit implements String.prototype.split with a RegExp separator; limit is undefined or a primitive.
func (vm *VM) regexpSplit(s string, r *RegExpData, limit Value) (Value, error) {
	// Read the limit, where undefined means no limit, and return an empty array
	// for a limit of zero.
	lim := uint32(math.MaxUint32)
	if !limit.IsUndefined() {
		n, err := vm.ToNumber(limit)
		if err != nil {
			return Undefined(), err
		}
		lim = toUint32(n)
	}
	if lim == 0 {
		return vm.NewArray(nil), nil
	}

	// The separator matches anywhere, as if without the sticky flag, and leaves the pattern's lastIndex alone.
	unanchored := *r.Regex
	unanchored.sticky = false
	re := &unanchored
	sub := newSubject(s)

	// An empty string splits into nothing when the separator matches it and into
	// itself otherwise.
	if sub.len() == 0 {
		if sub.find(re, 0) != nil {
			return vm.NewArray(nil), nil
		}
		return vm.NewArray([]Value{StringValue(s)}), nil
	}

	// Collect pieces through push, which reports when the limit is reached or the
	// array is too long.
	var out []Value
	push := func(v Value) (bool, error) {
		if len(out) >= vm.MaxArrayLength {
			return true, vm.RangeError("Invalid array length")
		}
		out = append(out, v)
		return uint32(len(out)) >= lim, nil
	}

	// Walk the string finding separators; an empty match where the last piece
	// ended separates nothing, and every other match pushes the piece before it
	// and then its captures.
	p, q := 0, 0
	for q < sub.len() {
		m := sub.find(re, q)
		if m == nil || m.Start() >= sub.len() {
			break
		}
		if m.End() == p {
			// An empty match where the last piece ended separates nothing.
			q = sub.advance(q, r.FullUnicode())
			continue
		}
		if done, err := push(StringValue(sub.slice(p, m.Start()))); done || err != nil {
			return vm.NewArray(out), err
		}
		p = m.End()
		for _, g := range m.Groups[1:] {
			if done, err := push(groupValue(sub, g)); done || err != nil {
				return vm.NewArray(out), err
			}
		}
		q = p
	}

	// The text after the last separator is the final piece.
	if _, err := push(StringValue(sub.slice(p, sub.len()))); err != nil {
		return Undefined(), err
	}
	return vm.NewArray(out), nil
}
