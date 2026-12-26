package json

import (
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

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
	members []jsvm.Field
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

// ws skips JSON whitespace. It inlines its test of the next byte, so
// compact text, which has no whitespace, pays no call per token.
func (p *parser) ws() {
	if p.i < len(p.text) && p.text[p.i] > ' ' {
		return
	}
	p.skipWS()
}

// skipWS skips a run of JSON whitespace, reading the text and position from
// locals rather than through p on every byte.
func (p *parser) skipWS() {
	text, i := p.text, p.i
	for i < len(text) {
		switch text[i] {
		case ' ', '\t', '\n', '\r':
			i++
		default:
			p.i = i
			return
		}
	}
	p.i = i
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
	// A container records its own snapshot.
	if p.i >= len(p.text) {
		return jsvm.UndefValue(), p.error()
	}
	if p.opens() {
		id, err := p.container()
		return jsvm.ObjValue(id), err
	}

	// A primitive's snapshot is its source text.
	start := p.i
	var val jsvm.Value
	err := p.scalarInto(&val)
	if err != nil || !p.snapshots {
		return val, err
	}
	src := p.v.StrVal(p.text[start:p.i])
	p.snapshot = p.v.NewArray([]jsvm.Value{src, val})
	return val, nil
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

// opens reports whether an array or object starts at the cursor.
func (p *parser) opens() bool {
	return p.i < len(p.text) && (p.text[p.i] == '{' || p.text[p.i] == '[')
}

// container parses the array or object at the cursor and returns its Id.
// Containers pass Ids, which travel in registers, so the parent stores the
// Value once into its slot rather than copying a returned Value through
// memory at each level.
func (p *parser) container() (jsvm.Id, error) {
	if p.text[p.i] == '{' {
		return p.object()
	}
	return p.array()
}

// finish closes the container id, recording its snapshot.
func (p *parser) finish(id, children jsvm.Id, has bool) jsvm.Id {
	p.i++
	p.depth--
	if has {
		p.snapshot = p.v.NewArray([]jsvm.Value{jsvm.ObjValue(id), jsvm.ObjValue(children)})
	}
	return id
}

// object parses an object; a repeated key keeps its first position and its
// last value.
func (p *parser) object() (jsvm.Id, error) {
	// An empty object closes at once.
	if err := p.enter(); err != nil {
		return jsvm.NoID, err
	}
	children, has := p.children()
	p.ws()
	if p.i < len(p.text) && p.text[p.i] == '}' {
		return p.finish(p.v.NewObject(), children, has), nil
	}

	// Each member is a string key, a colon and a value.
	mark := len(p.members)
	for {
		p.ws()
		key, err := p.member()
		if err != nil {
			return jsvm.NoID, err
		}

		// The member's slot is pushed before its value is parsed, so a
		// scalar is built in place (see scalarInto). release clears a slot an
		// error leaves.
		a := p.intern(key, len(p.members)-mark)
		i := len(p.members)
		if i == cap(p.members) {
			p.members = append(p.members, jsvm.Field{})
		}
		p.members = p.members[:i+1]
		p.members[i].Key = a
		switch {
		case p.inPlace():
			if err := p.scalarInto(&p.members[i].Val); err != nil {
				return jsvm.NoID, err
			}
		case p.opens():
			id, err := p.container()
			if err != nil {
				return jsvm.NoID, err
			}
			p.members[i].Val = jsvm.ObjValue(id)
		default:
			val, err := p.value()
			if err != nil {
				return jsvm.NoID, err
			}
			p.members[i].Val = val
		}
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
			id := p.record(mark)
			return p.finish(id, children, has), nil
		}
		return jsvm.NoID, p.error()
	}
}

// record builds the object of the members stacked above mark and pops
// them. A repeated key keeps its first position and takes its last value.
// The members follow the shared shape tree, as an object literal's do, so
// parsed records with the same keys share inline cache entries.
func (p *parser) record(mark int) jsvm.Id {
	// Define the members in order, then clear and pop them.
	ms := p.members[mark:]
	id := p.v.NewRecord(ms)
	clear(ms)
	p.members = p.members[:mark]
	return id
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
	key, _, err := p.str()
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
func (p *parser) array() (jsvm.Id, error) {
	// An empty array closes at once.
	if err := p.enter(); err != nil {
		return jsvm.NoID, err
	}
	children, has := p.children()
	p.ws()
	if p.i < len(p.text) && p.text[p.i] == ']' {
		return p.finish(p.v.NewArrayCopy(nil), children, has), nil
	}

	// Each element is a value; a comma continues the array and a bracket ends it.
	mark := len(p.items)
	for {
		p.ws()
		i := len(p.items)
		if i == cap(p.items) {
			p.items = append(p.items, jsvm.Value{})
		}
		p.items = p.items[:i+1]
		switch {
		case p.inPlace():
			if err := p.scalarInto(&p.items[i]); err != nil {
				return jsvm.NoID, err
			}
		case p.opens():
			id, err := p.container()
			if err != nil {
				return jsvm.NoID, err
			}
			p.items[i] = jsvm.ObjValue(id)
		default:
			val, err := p.value()
			if err != nil {
				return jsvm.NoID, err
			}
			p.items[i] = val
		}
		n := i - mark
		if n >= p.v.MaxArrayLength() {
			return jsvm.NoID, p.v.ThrowRangeError("Invalid array length")
		}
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
		return jsvm.NoID, p.error()
	}
}

// inPlace reports whether the next value is a scalar scalarInto may parse
// straight into its stack slot: not an array or object, whose parse moves
// the stacks, and not a snapshot, which value records.
func (p *parser) inPlace() bool {
	return p.i < len(p.text) && !p.snapshots && p.text[p.i] != '{' && p.text[p.i] != '['
}

// scalarInto parses a string, number, true, false or null into *dst. Each
// kind is built in *dst from a register result: a Value returned through
// memory is written in narrow stores that a whole Value load right after
// cannot forward from, which stalled every parsed member.
func (p *parser) scalarInto(dst *jsvm.Value) error {
	c := p.text[p.i]
	rest := p.text[p.i:]
	switch {
	case c == '"':
		s, ascii, err := p.str()
		if err != nil {
			return err
		}
		if ascii {
			*dst = jsvm.StrValue(p.v.ASCIIStr(s))
			return nil
		}
		*dst = p.v.StrVal(s)
	case strings.HasPrefix(rest, "true"):
		p.i += 4
		*dst = jsvm.BoolValue(true)
	case strings.HasPrefix(rest, "false"):
		p.i += 5
		*dst = jsvm.BoolValue(false)
	case strings.HasPrefix(rest, "null"):
		p.i += 4
		*dst = jsvm.NullValue()
	case c == '-' || (c >= '0' && c <= '9'):
		n, err := p.number()
		if err != nil {
			return err
		}
		*dst = jsvm.NumValue(n)
	default:
		return p.error()
	}
	return nil
}

// digits skips a run of decimal digits, returning how many there were and m
// with their value appended, m*10^n plus the run. The value wraps past 19
// digits; number reads it only for 15 or fewer.
func (p *parser) digits(m uint64) (int, uint64) {
	// One unsigned compare tests a digit, and the text and position stay
	// in registers.
	text, i := p.text, p.i
	for i < len(text) && text[i]-'0' <= 9 {
		m = m*10 + uint64(text[i]-'0')
		i++
	}
	n := i - p.i
	p.i = i
	return n, m
}

// number parses a number in RFC 8259 grammar: no leading zero, and digits
// after a point and in an exponent.
func (p *parser) number() (float64, error) {
	// The integer part.
	start := p.i
	if p.text[p.i] == '-' {
		p.i++
	}
	intStart := p.i
	whole, m := p.digits(0)
	if whole == 0 || (p.text[intStart] == '0' && whole > 1) {
		return 0, p.error()
	}

	// An optional fraction, needing a digit, whose digits continue m.
	frac := 0
	if p.i < len(p.text) && p.text[p.i] == '.' {
		p.i++
		if frac, m = p.digits(m); frac == 0 {
			return 0, p.error()
		}
	}

	// Without an exponent, a number of at most 15 digits is m over a power
	// of ten.
	if p.i == len(p.text) || (p.text[p.i] != 'e' && p.text[p.i] != 'E') {
		if n, ok := shortDecimal(m, whole, frac); ok {
			if intStart != start {
				n = -n
			}
			return n, nil
		}
	}

	// An optional exponent, needing a digit.
	if p.i < len(p.text) && (p.text[p.i] == 'e' || p.text[p.i] == 'E') {
		p.i++
		if p.i < len(p.text) && (p.text[p.i] == '+' || p.text[p.i] == '-') {
			p.i++
		}
		if n, _ := p.digits(0); n == 0 {
			return 0, p.error()
		}
	}

	// Out of range values round to infinity or zero, as IEEE 754 parsing does.
	n, err := strconv.ParseFloat(p.text[start:p.i], 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); !ok || ne.Err != strconv.ErrRange {
			n = math.NaN()
		}
	}
	return n, nil
}

// exactPow10 holds the powers of ten a float64 represents exactly that
// shortDecimal divides by.
var exactPow10 = [...]float64{1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11, 1e12, 1e13, 1e14, 1e15}

// shortDecimal converts a number without an exponent and with at most 15
// digits: m is the value of its whole digits and frac fraction digits read
// as one integer. Below 10^15 that integer is an exact float64, as is the
// power of ten, so their quotient rounds once, as ParseFloat rounds. It
// reports false for longer numbers.
func shortDecimal(m uint64, whole, frac int) (float64, bool) {
	if whole+frac > 15 {
		return 0, false
	}
	return float64(m) / exactPow10[frac], true
}

// str parses a string literal at i, decoding its escapes. It reports
// whether the text is known to be all ASCII, which it learns for an
// unescaped literal from the scan that finds its end.
func (p *parser) str() (string, bool, error) {
	// The common case has no escape and is a slice of the input; high ORs
	// together every byte the scan passes.
	p.i++
	start := p.i
	var out strings.Builder
	var high byte
	for {
		// Skip the run of bytes that need no attention, one table load each.
		text, i := p.text, p.i
		for i < len(text) && strPlain[text[i]] {
			high |= text[i]
			i++
		}
		p.i = i
		if p.i >= len(p.text) {
			return "", false, p.error()
		}

		// The run ends at a quote, an escape or a control character.
		switch p.text[p.i] {
		case '"':
			run := p.text[start:p.i]
			p.i++
			if out.Len() == 0 {
				return run, high < utf8.RuneSelf, nil
			}
			out.WriteString(run)
			return out.String(), false, nil
		case '\\':
			if out.Len() == 0 {
				out.Grow(min(len(p.text)-start, max(p.i-start+32, 64)))
			}
			out.WriteString(p.text[start:p.i])
			if err := p.escape(&out); err != nil {
				return "", false, err
			}
			start = p.i
		default:
			return "", false, p.error()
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
	switch e {
	case '"', '\\', '/':
		out.WriteByte(e)
		return nil
	case 'b':
		out.WriteByte('\b')
		return nil
	case 'f':
		out.WriteByte('\f')
		return nil
	case 'n':
		out.WriteByte('\n')
		return nil
	case 'r':
		out.WriteByte('\r')
		return nil
	case 't':
		out.WriteByte('\t')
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

var jsonHexVal = func() [256]byte {
	var tbl [256]byte
	for i := range tbl {
		tbl[i] = 0xFF
	}
	for c := byte('0'); c <= '9'; c++ {
		tbl[c] = c - '0'
	}
	for c := byte('a'); c <= 'f'; c++ {
		tbl[c] = c - 'a' + 10
	}
	for c := byte('A'); c <= 'F'; c++ {
		tbl[c] = c - 'A' + 10
	}
	return tbl
}()

// hex4 parses the four hexadecimal digits of a \u escape.
func (p *parser) hex4() (uint16, error) {
	// Exactly four hex digits must follow.
	if p.i+4 > len(p.text) {
		return 0, p.error()
	}
	h0 := jsonHexVal[p.text[p.i]]
	h1 := jsonHexVal[p.text[p.i+1]]
	h2 := jsonHexVal[p.text[p.i+2]]
	h3 := jsonHexVal[p.text[p.i+3]]
	if (h0 | h1 | h2 | h3) >= 16 {
		return 0, p.error()
	}
	p.i += 4
	return uint16(h0)<<12 | uint16(h1)<<8 | uint16(h2)<<4 | uint16(h3), nil
}
