package json

import (
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/aperturerobotics/isojs/hostfunc"
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// This file ports psychoscript's JSON parser (convert.rs, Parser). Text is in
// the VM's string encoding: a lone surrogate written raw in the input is
// already a VM mark and passes through unchanged, and a \u escape of one is
// built with jsvm.StringFromUnits.

// maxParseDepth bounds how deeply arrays and objects may nest, as
// psychoscript's parser does.
const maxParseDepth = 512

// parser reads one JSON value from text.
type parser struct {
	// v allocates the parsed values.
	v *jsvm.Vm
	// text is the whole input.
	text string
	// i is the read position in text.
	i int
	// depth counts the arrays and objects open at i.
	depth int
	// snapshots asks for reviver snapshots of each value.
	snapshots bool
	// snapshot is the snapshot of the value parsed last: [source, value] for
	// a primitive, or [container, children by key] for an array or object.
	snapshot jsvm.Value
	// stacks is borrowed from parseStacks for the parse.
	*stacks
	// keys remembers, for the first keyCacheLen member positions, the key
	// text last seen at that position and its atom. Records of one shape
	// repeat their keys position by position, so a hit compares a few bytes
	// instead of hashing the key into the atom table.
	keys [keyCacheLen]cachedKey
}

// stacks are the parser's scratch stacks. items and members stack the
// elements and members of the open arrays and objects. A container pushes
// above the mark it took when it opened and truncates back to it when it
// closes, so its children never touch its entries and each container
// allocates its own storage once, at its final size.
type stacks struct {
	items   []jsvm.Value
	members []member
}

// maxPooledStack is the most entries a stack keeps when it returns to
// parseStacks; a larger one is dropped so one huge parse pins no memory.
const maxPooledStack = 1 << 16

// parseStacks keeps the parser's stacks between parses, so a parse of a
// long array reuses the last parse's storage instead of regrowing its own.
// release empties them before they return, so parses of different Vms
// share no values.
var parseStacks = sync.Pool{New: func() any { return new(stacks) }}

// release clears the entries an aborted parse left, drops oversized
// storage, and returns st to parseStacks.
func (st *stacks) release() {
	// Clear and empty both stacks.
	clear(st.items)
	clear(st.members)
	st.items, st.members = st.items[:0], st.members[:0]

	// Keep only storage of a reusable size.
	if cap(st.items) > maxPooledStack {
		st.items = nil
	}
	if cap(st.members) > maxPooledStack {
		st.members = nil
	}
	parseStacks.Put(st)
}

// keyCacheLen is the number of member positions parser.keys covers.
const keyCacheLen = 16

// cachedKey is a key text and the atom it interned to. A zero entry, whose
// set is false, matches nothing, not even the empty key.
type cachedKey struct {
	text string
	atom jsvm.Atom
	set  bool
}

// member is a parsed object member waiting for its object to close.
type member struct {
	// key is the member's name.
	key jsvm.Atom
	// val is the member's value.
	val jsvm.Value
}

// parseText parses text as JSON. With snapshots it also returns the root's
// snapshot for a reviver.
func parseText(v *jsvm.Vm, text string, snapshots bool) (jsvm.Value, jsvm.Value, error) {
	// Borrow the scratch stacks for the parse.
	st := parseStacks.Get().(*stacks)
	defer st.release()

	// One value, with only whitespace around it.
	p := &parser{v: v, text: text, snapshots: snapshots, snapshot: jsvm.UndefValue(), stacks: st}
	p.ws()
	val, err := p.value()
	if err != nil {
		return jsvm.UndefValue(), jsvm.UndefValue(), err
	}
	p.ws()
	if p.i < len(p.text) {
		return jsvm.UndefValue(), jsvm.UndefValue(), p.error()
	}
	return val, p.snapshot, nil
}

// ws skips JSON whitespace.
func (p *parser) ws() {
	for p.i < len(p.text) {
		switch p.text[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

// error throws psychoscript's SyntaxError, which carries the message the
// reference's host runtime gives for the whole text.
func (p *parser) error() error {
	why := hostfunc.JSONParseError(p.text)
	return p.v.Throw(p.v.SyntaxError("JSON.parse received invalid JSON: " + why))
}

// value parses one value, recording a primitive's source text when
// snapshots are on.
func (p *parser) value() (jsvm.Value, error) {
	// A container records its own snapshot; a primitive's is its source text.
	start := p.i
	val, err := p.token()
	if err != nil || !p.snapshots || val.Kind == jsvm.KindObj {
		return val, err
	}
	src := p.v.StrVal(p.text[start:p.i])
	p.snapshot = p.v.NewArray([]jsvm.Value{src, val})
	return val, nil
}

// token parses the value starting at i.
func (p *parser) token() (jsvm.Value, error) {
	if p.i >= len(p.text) {
		return jsvm.UndefValue(), p.error()
	}
	switch c := p.text[p.i]; c {
	case '{':
		return p.object()
	case '[':
		return p.array()
	default:
		return p.scalar(c)
	}
}

// enter opens an array or object, failing past the nesting limit.
func (p *parser) enter() error {
	p.depth++
	if p.depth > maxParseDepth {
		return p.v.ThrowRangeError("Maximum call stack size exceeded")
	}
	p.i++
	return nil
}

// children returns a fresh holder of a container's child snapshots, when
// recording them.
func (p *parser) children() (jsvm.Id, bool) {
	if !p.snapshots {
		return jsvm.NoID, false
	}
	return p.v.Plain(jsvm.NoID), true
}

// finish closes a container, recording its snapshot.
func (p *parser) finish(val jsvm.Value, children jsvm.Id, has bool) jsvm.Value {
	p.i++
	p.depth--
	if has {
		p.snapshot = p.v.NewArray([]jsvm.Value{val, jsvm.ObjValue(children)})
	}
	return val
}

// object parses an object; a repeated key keeps its first position and its
// last value.
func (p *parser) object() (jsvm.Value, error) {
	// An empty object closes at once.
	if err := p.enter(); err != nil {
		return jsvm.UndefValue(), err
	}
	id := p.v.NewObject()
	children, has := p.children()
	p.ws()
	if p.i < len(p.text) && p.text[p.i] == '}' {
		return p.finish(jsvm.ObjValue(id), children, has), nil
	}

	// Each member is a string key, a colon and a value.
	mark := len(p.members)
	for {
		p.ws()
		key, err := p.member()
		if err != nil {
			return jsvm.UndefValue(), err
		}
		val, err := p.value()
		if err != nil {
			return jsvm.UndefValue(), err
		}
		a := p.intern(key, len(p.members)-mark)
		p.members = append(p.members, member{a, val})
		if has {
			p.v.Define(children, a, p.snapshot)
		}

		// A comma continues the object and a brace ends it.
		p.ws()
		if p.i < len(p.text) && p.text[p.i] == ',' {
			p.i++
			continue
		}
		if p.i < len(p.text) && p.text[p.i] == '}' {
			p.defineMembers(id, mark)
			return p.finish(jsvm.ObjValue(id), children, has), nil
		}
		return jsvm.UndefValue(), p.error()
	}
}

// defineMembers defines the members stacked above mark on object id in
// order, with its property list sized for them once, and pops them. A
// repeated key keeps its first position and takes its last value. The
// members follow the shared shape tree, as an object literal's do, so parsed
// records with the same keys share inline cache entries.
func (p *parser) defineMembers(id jsvm.Id, mark int) {
	// Define the members in order, then clear and pop them.
	ms := p.members[mark:]
	p.v.ReserveProps(id, len(ms))
	for _, m := range ms {
		p.v.DefineLiteral(id, m.key, m.val)
	}
	clear(ms)
	p.members = p.members[:mark]
}

// intern returns the atom for key, the member at position pos of its object,
// from p.keys when the same text was last seen at that position.
func (p *parser) intern(key string, pos int) jsvm.Atom {
	// Positions past the cache go to the table.
	if pos >= keyCacheLen {
		return p.atom(key)
	}
	e := &p.keys[pos]
	if e.set && e.text == key {
		return e.atom
	}
	a := p.atom(key)
	*e = cachedKey{text: key, atom: a, set: true}
	return a
}

// atom interns key. An unescaped key is a slice of the input text, and the
// atom table keeps what it interns for the VM's life, so a new key is copied
// first rather than pinning the whole input.
func (p *parser) atom(key string) jsvm.Atom {
	if a, ok := p.v.Atoms.Lookup(key); ok {
		return a
	}
	return p.v.Atoms.Intern(strings.Clone(key))
}

// member parses an object member's key and the colon after it.
func (p *parser) member() (string, error) {
	// The key is a string literal, then a colon follows.
	if p.i >= len(p.text) || p.text[p.i] != '"' {
		return "", p.error()
	}
	key, err := p.str()
	if err != nil {
		return "", err
	}
	p.ws()
	if p.i >= len(p.text) || p.text[p.i] != ':' {
		return "", p.error()
	}
	p.i++
	p.ws()
	return key, nil
}

// array parses an array, failing past the array length limit.
func (p *parser) array() (jsvm.Value, error) {
	// An empty array closes at once.
	if err := p.enter(); err != nil {
		return jsvm.UndefValue(), err
	}
	children, has := p.children()
	p.ws()
	if p.i < len(p.text) && p.text[p.i] == ']' {
		return p.finish(p.v.NewArray(nil), children, has), nil
	}

	// Each element is a value; a comma continues the array and a bracket ends it.
	mark := len(p.items)
	for {
		p.ws()
		val, err := p.value()
		if err != nil {
			return jsvm.UndefValue(), err
		}
		n := len(p.items) - mark
		if n >= p.v.MaxArrayLength() {
			return jsvm.UndefValue(), p.v.ThrowRangeError("Invalid array length")
		}
		p.items = append(p.items, val)
		if has {
			p.v.Define(children, p.v.Atoms.Intern(strconv.Itoa(n)), p.snapshot)
		}
		p.ws()
		if p.i < len(p.text) && p.text[p.i] == ',' {
			p.i++
			continue
		}
		if p.i < len(p.text) && p.text[p.i] == ']' {
			// Copy the elements out at their final size and pop them.
			arr := p.v.NewArrayCopy(p.items[mark:])
			clear(p.items[mark:])
			p.items = p.items[:mark]
			return p.finish(arr, children, has), nil
		}
		return jsvm.UndefValue(), p.error()
	}
}

// scalar parses a string, number, true, false or null starting with c.
func (p *parser) scalar(c byte) (jsvm.Value, error) {
	rest := p.text[p.i:]
	switch {
	case c == '"':
		s, err := p.str()
		if err != nil {
			return jsvm.UndefValue(), err
		}
		return p.v.StrVal(s), nil
	case strings.HasPrefix(rest, "true"):
		p.i += 4
		return jsvm.BoolValue(true), nil
	case strings.HasPrefix(rest, "false"):
		p.i += 5
		return jsvm.BoolValue(false), nil
	case strings.HasPrefix(rest, "null"):
		p.i += 4
		return jsvm.NullValue(), nil
	case c == '-' || (c >= '0' && c <= '9'):
		return p.number()
	}
	return jsvm.UndefValue(), p.error()
}

// digits skips a run of decimal digits and returns how many there were.
func (p *parser) digits() int {
	start := p.i
	for p.i < len(p.text) && p.text[p.i] >= '0' && p.text[p.i] <= '9' {
		p.i++
	}
	return p.i - start
}

// number parses a number in RFC 8259 grammar: no leading zero, and digits
// after a point and in an exponent.
func (p *parser) number() (jsvm.Value, error) {
	// The integer part.
	start := p.i
	if p.text[p.i] == '-' {
		p.i++
	}
	intStart := p.i
	if n := p.digits(); n == 0 || (p.text[intStart] == '0' && n > 1) {
		return jsvm.UndefValue(), p.error()
	}

	// An optional fraction and exponent, each needing a digit.
	fracStart := p.i
	if p.i < len(p.text) && p.text[p.i] == '.' {
		p.i++
		if p.digits() == 0 {
			return jsvm.UndefValue(), p.error()
		}
	}
	if p.i == len(p.text) || (p.text[p.i] != 'e' && p.text[p.i] != 'E') {
		if n, ok := shortDecimal(p.text[intStart:fracStart], p.text[fracStart:p.i]); ok {
			if intStart != start {
				n = -n
			}
			return jsvm.NumValue(n), nil
		}
	}
	if p.i < len(p.text) && (p.text[p.i] == 'e' || p.text[p.i] == 'E') {
		p.i++
		if p.i < len(p.text) && (p.text[p.i] == '+' || p.text[p.i] == '-') {
			p.i++
		}
		if p.digits() == 0 {
			return jsvm.UndefValue(), p.error()
		}
	}

	// Out of range values round to infinity or zero, as IEEE 754 parsing does.
	n, err := strconv.ParseFloat(p.text[start:p.i], 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); !ok || ne.Err != strconv.ErrRange {
			n = math.NaN()
		}
	}
	return jsvm.NumValue(n), nil
}

// exactPow10 holds the powers of ten a float64 represents exactly that
// shortDecimal divides by.
var exactPow10 = [...]float64{1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11, 1e12, 1e13, 1e14, 1e15}

// shortDecimal converts a number without an exponent and with at most 15
// digits: whole is the validated integer digits, frac empty or a point and
// its digits. Below 10^15 the digits form an exact float64, as does the
// power of ten, so their quotient rounds once, as ParseFloat rounds. It
// reports false for longer numbers.
func shortDecimal(whole, frac string) (float64, bool) {
	// k counts the fraction digits after the point.
	k := 0
	if frac != "" {
		k = len(frac) - 1
	}
	if len(whole)+k > 15 {
		return 0, false
	}

	// The digits on both sides of the point form one integer.
	var m uint64
	for i := 0; i < len(whole); i++ {
		m = m*10 + uint64(whole[i]-'0')
	}
	for i := 1; i < len(frac); i++ {
		m = m*10 + uint64(frac[i]-'0')
	}
	return float64(m) / exactPow10[k], true
}

// str parses a string literal at i, decoding its escapes.
func (p *parser) str() (string, error) {
	// The common case has no escape and is a slice of the input.
	p.i++
	start := p.i
	var out strings.Builder
	for {
		// Skip the run of bytes that need no attention, one table load each.
		i := p.i
		for i < len(p.text) && strPlain[p.text[i]] {
			i++
		}
		p.i = i
		if p.i >= len(p.text) {
			return "", p.error()
		}

		// The run ends at a quote, an escape or a control character.
		switch p.text[p.i] {
		case '"':
			run := p.text[start:p.i]
			p.i++
			if out.Len() == 0 {
				return run, nil
			}
			out.WriteString(run)
			return out.String(), nil
		case '\\':
			out.WriteString(p.text[start:p.i])
			if err := p.escape(&out); err != nil {
				return "", err
			}
			start = p.i
		default:
			return "", p.error()
		}
	}
}

// strPlain marks the bytes a string literal holds as they are: every byte
// but the quote, the backslash and the control characters below 0x20.
var strPlain = func() (t [256]bool) {
	for c := range t {
		t[c] = c >= 0x20 && c != '"' && c != '\\'
	}
	return t
}()

// escapes maps each single-character escape to the byte it stands for.
var escapes = map[byte]byte{'"': '"', '\\': '\\', '/': '/', 'b': '\b', 'f': '\f', 'n': '\n', 'r': '\r', 't': '\t'}

// escape decodes the escape at i, a backslash, into out. A \u escape of a
// high surrogate gathers the \u escapes after it so a pair joins.
func (p *parser) escape(out *strings.Builder) error {
	// A one-character escape.
	p.i++
	if p.i >= len(p.text) {
		return p.error()
	}
	e := p.text[p.i]
	p.i++
	if b, ok := escapes[e]; ok {
		out.WriteByte(b)
		return nil
	}
	if e != 'u' {
		p.i--
		return p.error()
	}

	// A \u escape, and the escapes after a high surrogate.
	u, err := p.hex4()
	if err != nil {
		return err
	}
	units := []uint16{u}
	for isHigh(units[len(units)-1]) && strings.HasPrefix(p.text[p.i:], `\u`) {
		p.i += 2
		next, err := p.hex4()
		if err != nil {
			return err
		}
		units = append(units, next)
	}
	out.WriteString(jsvm.StringFromUnits(units))
	return nil
}

// isHigh reports whether u is a high surrogate.
func isHigh(u uint16) bool { return u >= 0xD800 && u < 0xDC00 }

// hex4 parses the four hexadecimal digits of a \u escape.
func (p *parser) hex4() (uint16, error) {
	// Exactly four hex digits must follow.
	if p.i+4 > len(p.text) {
		return 0, p.error()
	}
	n, err := strconv.ParseUint(p.text[p.i:p.i+4], 16, 16)
	if err != nil {
		return 0, p.error()
	}
	p.i += 4
	return uint16(n), nil
}
