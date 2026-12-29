package strbuiltin

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/regex"
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// liveRegExp is the payload (Obj.Data) of a RegExp object on the live VM.
// The compiled pattern and flags are immutable. lastIndex is an internal
// slot, as psychoscript's RegExpData.last_index: scripts read it through the
// getter on RegExp.prototype and write it through JSSetSlot, so a RegExp has
// no own properties.
type liveRegExp struct {
	re *Regex
	// pattern is the WTF-8 pattern text; source, its escaped form as the
	// source getter gives it, is formatted from it on first use (src), since
	// most RegExps, such as a literal evaluated in a loop, never read it.
	pattern   string
	source    string
	flags     string
	lastIndex float64

	// names holds the atom of each of re's group names, in name order, in
	// namesVm, which interned them; no atom leaves a VM's table, so they stay
	// valid there, and another VM interns its own.
	names   []jsvm.Atom
	namesVm *jsvm.Vm
}

// nameAtoms returns the atom of each of r's group names in v, interning them
// on the first call in v.
func (r *liveRegExp) nameAtoms(v *jsvm.Vm, m *Match) []jsvm.Atom {
	// Reuse the atoms interned in this VM.
	if r.namesVm == v && len(r.names) == len(m.NamedOrder) {
		return r.names
	}

	// Intern each name once and keep the list for the next match.
	names := make([]jsvm.Atom, len(m.NamedOrder))
	for k, name := range m.NamedOrder {
		names[k] = v.Atoms.Intern(name)
	}
	r.names, r.namesVm = names, v
	return names
}

// src returns r's source, formatting it from the pattern on the first call.
// No pattern formats to the empty string, so empty means not yet formatted.
func (r *liveRegExp) src() string {
	if r.source == "" {
		r.source = regexpSource(r.pattern)
	}
	return r.source
}

// JSTag returns "RegExp" for Object.prototype.toString.
func (*liveRegExp) JSTag() string { return "RegExp" }

// RegExpParts is the source as VM text, as the source getter gives it, and the
// canonical flags, which a RegExp crossing to the host carries.
func (r *liveRegExp) RegExpParts() (source, flags string) { return vmText(r.src()), r.flags }

// JSInspect is the console form /source/flags, as psychoscript's
// regexp::inspect.
func (r *liveRegExp) JSInspect(*jsvm.Vm) string { return "/" + r.src() + "/" + r.flags }

// JSClone is structuredClone's copy: the same pattern and flags with
// lastIndex 0, as psychoscript's clone_regexp makes it.
func (r *liveRegExp) JSClone(v *jsvm.Vm) jsvm.Value {
	// Copy the payload into a fresh RegExp with none of the own properties.
	id := v.Alloc(jsvm.NewObj(v.Realm.RegExpProto, jsvm.ObjOrdinary))
	c := *r
	c.lastIndex = 0
	v.Obj(id).SetData(&c)
	return jsvm.ObjVal(id)
}

// JSSetSlot stores a write of lastIndex in the slot, converted without
// calling program code, as psychoscript's regexp::set_prop.
func (r *liveRegExp) JSSetSlot(v *jsvm.Vm, key jsvm.Atom, val jsvm.Value) (bool, error) {
	if v.Atoms.Text(key) != "lastIndex" {
		return false, nil
	}
	n, err := bytes.BuiltinNumber(v, val)
	if err == nil {
		r.lastIndex = n
	}
	return true, err
}

func (r *liveRegExp) has(flag byte) bool {
	for i := 0; i < len(r.flags); i++ {
		if r.flags[i] == flag {
			return true
		}
	}
	return false
}

func (r *liveRegExp) global() bool      { return r.has('g') }
func (r *liveRegExp) sticky() bool      { return r.has('y') }
func (r *liveRegExp) fullUnicode() bool { return r.has('u') || r.has('v') }

// reRef is a RegExp object and its payload.
type reRef struct {
	id jsvm.Id
	d  *liveRegExp
}

// asLiveRegExp returns the RegExp behind x, if x is one.
func asLiveRegExp(v *jsvm.Vm, x jsvm.Value) (reRef, bool) {
	// Reject non-objects, then test whether the object's payload is a liveRegExp.
	if x.Kind != jsvm.KindObj {
		return reRef{}, false
	}
	o := v.Obj(x.Obj())
	if o == nil {
		return reRef{}, false
	}
	d, ok := o.Data().(*liveRegExp)
	return reRef{id: x.Obj(), d: d}, ok
}

// newLiveRegExp is the VM's RegExpFactory: it compiles pattern with flags and
// allocates the RegExp object.
func newLiveRegExp(v *jsvm.Vm, pattern, flags string) (jsvm.Value, error) {
	return compileLiveRegExp(v, pattern, flags, "")
}

// JSRegExpSnapshot returns the pattern, canonical flags, and lastIndex for VM
// snapshot serialization.
func (r *liveRegExp) JSRegExpSnapshot() (source, flags string, lastIndex float64) {
	return vmText(r.pattern), r.flags, r.lastIndex
}

// restoreLiveRegExp recompiles a snapshotted RegExp payload without allocating
// a temporary VM heap slot.
func restoreLiveRegExp(pattern, flags string, lastIndex float64) (any, error) {
	wp := wtfText(pattern)
	re, canonical, err := regex.Compile(wp, flags)
	if err != nil {
		return nil, err
	}
	return &liveRegExp{
		re:        re,
		pattern:   wp,
		flags:     canonical,
		lastIndex: lastIndex,
	}, nil
}

// regexpEscapeHint ends psychoscript's invalid pattern messages.
const regexpEscapeHint = "To match special characters like ( ) [ ] { } + * ? . literally, " +
	"escape them with a backslash (e.g. \"\\\\(\") or test for them with String.includes instead."

// compileLiveRegExp compiles pattern with flags for the constructor (method
// "") or for the String method named method, worded as psychoscript words
// each one's SyntaxError.
func compileLiveRegExp(v *jsvm.Vm, pattern, flags, method string) (jsvm.Value, error) {
	// Compile the pattern, turning invalid flags or syntax into a SyntaxError,
	// then allocate the object with lastIndex zero.
	wp := wtfText(pattern)
	re, canonical, err := regex.Compile(wp, flags)
	if err != nil {
		var msg string
		switch {
		case method != "":
			reason := err.Error()
			if err == regex.ErrInvalidFlags {
				reason = "Invalid flags"
			}
			msg = fmt.Sprintf("String.%s received the string %s, which is not a valid regular expression pattern (%s). %s",
				method, quoteString(pattern), reason, regexpEscapeHint)
		case err == regex.ErrInvalidFlags:
			msg = fmt.Sprintf("new RegExp(...) received invalid flags %s (Invalid flags supplied to RegExp constructor.). "+
				"Valid flags are d, g, i, m, s, u, v, and y.", quoteString(flags))
		default:
			msg = fmt.Sprintf("new RegExp(...) received %s, which is not a valid regular expression pattern (%s). %s",
				quoteString(pattern), err.Error(), regexpEscapeHint)
		}
		return jsvm.UndefVal(), v.Throw(v.SyntaxError(msg))
	}
	id := v.Alloc(jsvm.NewObj(v.Realm.RegExpProto, jsvm.ObjOrdinary))
	v.Obj(id).SetData(&liveRegExp{re: re, pattern: wp, flags: canonical})
	return jsvm.ObjVal(id), nil
}

// installLiveRegExp installs RegExp, RegExp.prototype, and the factory the VM
// uses for literals.
func installLiveRegExp(v *jsvm.Vm) {
	// Register the factory and constructor, then the accessors and methods in
	// psychoscript's regexp::setup order, which fixes the prototype's key order.
	v.RegExpFactory = newLiveRegExp
	v.RegExpRestore = restoreLiveRegExp
	rp := v.Realm.RegExpProto
	ctor := v.Ctor("RegExp", 2, lRegExpCtor, rp, jsvm.UndefVal())
	v.Methods(ctor.Obj(), []jsvm.MethodSpec{{Name: "escape", Length: 1, Fn: lRegExpEscape, BorrowsArgs: true}})

	// Each accessor is a getter only. Read from RegExp.prototype itself, it
	// gives the empty pattern's value, protoVal, when it has one; any other
	// receiver that is not a RegExp throws.
	getter := func(name string, protoVal func(v *jsvm.Vm) jsvm.Value, get func(v *jsvm.Vm, r *liveRegExp) jsvm.Value) {
		fn := v.NativeFunction("get "+name, 0, func(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, callee jsvm.Id) (jsvm.Value, error) {
			r, ok := asLiveRegExp(v, this)
			if !ok {
				if protoVal != nil && this.Kind == jsvm.KindObj && this.Obj() == rp {
					return protoVal(v), nil
				}
				return jsvm.UndefVal(), v.AccessorIncompatible(callee, rp, name, this)
			}
			return get(v, r.d), nil
		}, jsvm.UndefVal())
		v.DefineGetter(rp, v.Atoms.Intern(name), fn)
	}
	undef := func(*jsvm.Vm) jsvm.Value { return jsvm.UndefVal() }
	getter("source", func(v *jsvm.Vm) jsvm.Value { return v.StrVal(emptyRegExpSource) },
		func(v *jsvm.Vm, r *liveRegExp) jsvm.Value { return lstr(v, r.src()) })
	getter("flags", func(v *jsvm.Vm) jsvm.Value { return v.StrVal("") },
		func(v *jsvm.Vm, r *liveRegExp) jsvm.Value { return v.StrVal(r.flags) })
	getter("lastIndex", nil, func(_ *jsvm.Vm, r *liveRegExp) jsvm.Value { return jsvm.NumVal(r.lastIndex) })
	for _, f := range []struct {
		name string
		flag byte
	}{
		{"hasIndices", 'd'}, {"global", 'g'}, {"ignoreCase", 'i'}, {"multiline", 'm'},
		{"sticky", 'y'}, {"unicode", 'u'}, {"unicodeSets", 'v'}, {"dotAll", 's'},
	} {
		flag := f.flag
		getter(f.name, undef, func(_ *jsvm.Vm, r *liveRegExp) jsvm.Value { return jsvm.BoolVal(r.has(flag)) })
	}
	v.Methods(rp, []jsvm.MethodSpec{
		{Name: "exec", Length: 1, Fn: lReExec, BorrowsArgs: true},
		{Name: "test", Length: 1, Fn: lReTest, BorrowsArgs: true},
		{Name: "toString", Length: 0, Fn: lReToString, BorrowsArgs: true},
	})
}

func lRegExpCtor(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, callee jsvm.Id) (jsvm.Value, error) {
	// RegExp(r) without new returns r itself when no flags are given and
	// its constructor is RegExp.
	patArg, flagArg := jsvm.Arg(args, 0), jsvm.Arg(args, 1)
	if _, ok := asLiveRegExp(v, patArg); ok && this.Kind != jsvm.KindUninit && isUndef(flagArg) {
		ctor, err := v.Get(patArg.Obj(), v.Names.Constructor)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		if ctor.Kind == jsvm.KindObj && ctor.Obj() == callee {
			return patArg, nil
		}
	}

	// Take the pattern and flags from an existing RegExp, or convert the
	// pattern without consulting its own methods, as builtin_string, then
	// compile.
	pattern, flags := "", ""
	if r, ok := asLiveRegExp(v, patArg); ok {
		pattern, flags = vmText(r.d.src()), r.d.flags
		if pattern == emptyRegExpSource {
			pattern = ""
		}
	} else if !isUndef(patArg) {
		s, err := bytes.BuiltinString(v, patArg)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		pattern = wtfText(s)
	}
	switch {
	case flagArg.Kind == jsvm.KindStr:
		s, err := v.ToString(flagArg)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		flags = s
	case !isUndef(flagArg):
		// psychoscript takes flags only as a string.
		t := "null"
		if flagArg.Kind != jsvm.KindNull {
			t = v.TypeOf(flagArg)
		}
		return jsvm.UndefVal(), v.Throw(v.SyntaxError("RegExp flags must be a string of flag characters (e.g. \"g\", \"gi\"), not " + t + "."))
	}
	return newLiveRegExp(v, pattern, flags)
}

// lRegExpEscape implements RegExp.escape as psychoscript's regexp_escape:
// a leading ASCII letter or digit, the punctuation that could start a
// token in another context, and whitespace become \x or \u escapes, syntax
// characters get a backslash, and a lone surrogate becomes its \u escape.
func lRegExpEscape(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Accept only a string, then escape it one code point at a time.
	arg := jsvm.Arg(args, 0)
	if arg.Kind != jsvm.KindStr {
		return jsvm.UndefVal(), v.ThrowTypeError("RegExp.escape expects a string.")
	}
	text, err := v.ToString(arg)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	units := jsvm.UnitsOf(text)
	var out strings.Builder
	for i, n := 0, 0; i < len(units); n++ {
		// Decode one code point, escaping a lone surrogate as it stands.
		c := rune(units[i])
		i++
		switch {
		case utf16.IsSurrogate(c) && c < 0xdc00 && i < len(units) && units[i] >= 0xdc00 && units[i] <= 0xdfff:
			c = utf16.DecodeRune(c, rune(units[i]))
			i++
		case utf16.IsSurrogate(c):
			fmt.Fprintf(&out, "\\u%04x", c)
			continue
		}
		if n == 0 && c < 0x80 && (c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			fmt.Fprintf(&out, "\\x%x", c)
			continue
		}
		switch c {
		case '^', '$', '\\', '.', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|', '/':
			out.WriteByte('\\')
			out.WriteRune(c)
		case '\t':
			out.WriteString("\\t")
		case '\n':
			out.WriteString("\\n")
		case '\v':
			out.WriteString("\\v")
		case '\f':
			out.WriteString("\\f")
		case '\r':
			out.WriteString("\\r")
		case ',', '-', '=', '<', '>', '#', '&', '!', '%', ':', ';', '@', '~', '\'', '`', '"':
			fmt.Fprintf(&out, "\\x%x", c)
		default:
			switch {
			case !jsvm.IsJSWhitespace(c):
				out.WriteRune(c)
			case c <= 0xff:
				fmt.Fprintf(&out, "\\x%x", c)
			default:
				for _, u := range utf16.Encode([]rune{c}) {
					fmt.Fprintf(&out, "\\u%04x", u)
				}
			}
		}
	}
	return v.StrVal(out.String()), nil
}

// thisRegExp returns the receiver of a RegExp.prototype method.
func thisRegExp(v *jsvm.Vm, this jsvm.Value, name string) (reRef, error) {
	r, ok := asLiveRegExp(v, this)
	if !ok {
		return reRef{}, v.ThrowIncompatible("RegExp.prototype."+name, this)
	}
	return r, nil
}

func lReExec(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Run exec on the string argument and return the match array, or null.
	r, err := thisRegExp(v, this, "exec")
	if err != nil {
		return jsvm.UndefVal(), err
	}

	// Take the argument once: converting an object runs its toString,
	// after which the borrowed argument slots are gone.
	arg := jsvm.Arg(args, 0)
	s, err := ltext(v, arg)
	if err != nil {
		return jsvm.UndefVal(), err
	}

	// Match into ranges on the stack and build the array from them.
	sub := liveSubject(v, arg, s)
	var groups [4]Range
	m, ok := r.exec(sub, groups[:0])
	if !ok {
		return jsvm.NullVal(), nil
	}
	return liveMatchArray(v, r.d, sub, &m), nil
}

func lReTest(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Report whether the string argument has a match.
	r, err := thisRegExp(v, this, "test")
	if err != nil {
		return jsvm.UndefVal(), err
	}

	// Take the argument once: converting an object runs its toString,
	// after which the borrowed argument slots are gone.
	arg := jsvm.Arg(args, 0)
	s, err := ltext(v, arg)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	var groups [4]Range
	_, ok := r.exec(liveSubject(v, arg, s), groups[:0])
	return jsvm.BoolVal(ok), nil
}

func lReToString(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// RegExp.prototype itself shows as the empty pattern.
	if this.Kind == jsvm.KindObj && this.Obj() == v.Realm.RegExpProto {
		return v.StrVal("/" + emptyRegExpSource + "/"), nil
	}
	r, err := thisRegExp(v, this, "toString")
	if err != nil {
		return jsvm.UndefVal(), err
	}
	return lstr(v, "/"+r.d.src()+"/"+r.d.flags), nil
}

// ---------- matching ----------

// lastIndex is the slot as an integer, where a match starts.
func (r reRef) lastIndex() float64 { return jsvm.ToInteger(r.d.lastIndex) }

// setLastIndex stores where the next match starts.
func (r reRef) setLastIndex(n int) { r.d.lastIndex = float64(n) }

// exec runs RegExpBuiltinExec over sub, honoring and updating lastIndex for
// global and sticky patterns, as psychoscript's exec_raw. The match's
// ranges go into groups when they fit, as Regex.FindIn does.
func (r reRef) exec(sub *subject, groups []Range) (Match, bool) {
	// Start at lastIndex for global and sticky patterns, find the match, and
	// update lastIndex.
	tracked := r.d.global() || r.d.sticky()
	start := 0
	if tracked {
		li := max(r.lastIndex(), 0)
		if li > float64(sub.len()) {
			r.setLastIndex(0)
			return Match{}, false
		}
		start = int(li)
	}
	m, ok := sub.find(r.d.re, start, groups)
	if !ok || (r.d.sticky() && m.Start() != start) {
		if tracked {
			r.setLastIndex(0)
		}
		return Match{}, false
	}
	if tracked {
		r.setLastIndex(m.End())
	}
	return m, true
}

// liveGroup returns the text of a capture group, or undefined when it did not participate.
func liveGroup(v *jsvm.Vm, sub *subject, g Range) jsvm.Value {
	if !g.Valid {
		return jsvm.UndefVal()
	}
	return sub.textVal(v, g.Start, g.End)
}

// liveNamedGroups returns the groups object of a match, or undefined when the
// pattern has no named groups. The object has no prototype, as the
// specification's groups object has none. Each name takes the value of its
// first group that took part, from vals, the match's group values in order,
// so its text is not copied again.
func liveNamedGroups(v *jsvm.Vm, r *liveRegExp, m *Match, vals []jsvm.Value) jsvm.Value {
	// A pattern without names has no groups object.
	if len(m.NamedOrder) == 0 {
		return jsvm.UndefVal()
	}

	// The names are distinct and the object new, so each is defined fresh.
	names := r.nameAtoms(v, m)
	id := v.Plain(jsvm.NoID)
	v.ReserveProps(id, len(names))
	for k, name := range names {
		val := jsvm.UndefVal()
		if idx := m.NamedAt(k); idx >= 0 {
			val = vals[idx]
		}
		v.DefineNew(id, name, val)
	}
	return jsvm.ObjVal(id)
}

// liveMatchArray builds the result array of a successful exec: the match and
// its captures, with index, input, groups, and (for the d flag) indices.
func liveMatchArray(v *jsvm.Vm, r *liveRegExp, sub *subject, m *Match) jsvm.Value {
	// Build the array of the match and its capture groups, in a stack buffer
	// for up to four that NewArrayCopy copies into a shared element block.
	var buf [4]jsvm.Value
	items := buf[:0]
	for _, g := range m.Groups {
		items = append(items, liveGroup(v, sub, g))
	}
	arr := v.NewArrayCopy(items)
	indices := r.has('d')

	// Define the index, input and groups properties at once, returning early
	// unless the d flag asks for indices; the array is new, so none of the keys
	// is there yet. The d flag's indices take a fourth slot, reserved first.
	if indices {
		v.ReserveProps(arr, 4)
	}
	named := jsvm.UndefVal()
	if len(m.NamedOrder) > 0 {
		named = liveNamedGroups(v, r, m, items)
	}
	keys := [...]jsvm.Atom{v.Names.Index, v.Names.Input, v.Names.Groups}
	vals := [...]jsvm.Value{jsvm.NumVal(float64(m.Start())), sub.inputVal(v), named}
	v.DefineNewProps(arr, keys[:], vals[:])
	if !indices {
		return jsvm.ObjVal(arr)
	}

	// Build the start and end span of every capture group.
	span := func(g Range) jsvm.Value {
		if !g.Valid {
			return jsvm.UndefVal()
		}
		return jsvm.ObjValue(v.NewPair(jsvm.NumVal(float64(g.Start)), jsvm.NumVal(float64(g.End))))
	}
	spans := v.NewItems(len(m.Groups))
	for i, g := range m.Groups {
		spans[i] = span(g)
	}

	// Build the indices array with its groups object and attach it.
	ind := v.NewArray(spans)
	groups := jsvm.UndefVal()
	if len(m.NamedOrder) > 0 {
		groups = liveNamedGroups(v, r, m, spans)
	}
	v.Define(ind.Obj(), v.Names.Groups, groups)
	v.Define(arr, v.Names.Indices, ind)
	return jsvm.ObjVal(arr)
}

// patternRegExp returns the RegExp a match, matchAll, or search pattern names:
// a RegExp as is, anything else compiled from its text with flags.
func patternRegExp(v *jsvm.Vm, pat jsvm.Value, method, flags string) (reRef, error) {
	// Return a RegExp argument as is, otherwise compile its text, defaulting to
	// the empty pattern.
	if r, ok := asLiveRegExp(v, pat); ok {
		return r, nil
	}
	source := ""
	if !isUndef(pat) {
		s, err := v.ToString(pat)
		if err != nil {
			return reRef{}, err
		}
		source = s
	}
	re, err := compileLiveRegExp(v, source, flags, method)
	if err != nil {
		return reRef{}, err
	}
	r, _ := asLiveRegExp(v, re)
	return r, nil
}

// lMatch implements String.prototype.match.
func lMatch(v *jsvm.Vm, _ jsvm.Conversions, recv jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
	// Compile the pattern and, without the g flag, return the first match array or
	// null.
	r, err := patternRegExp(v, jsvm.Arg(args, 0), "match", "")
	if err != nil {
		return jsvm.UndefVal(), err
	}
	sub := liveSubject(v, recv, s)
	var groups [4]Range
	if !r.d.global() {
		m, ok := r.exec(sub, groups[:0])
		if !ok {
			return jsvm.NullVal(), nil
		}
		return liveMatchArray(v, r.d, sub, &m), nil
	}

	// With the g flag, reset lastIndex and collect the text of every match,
	// stepping past empty matches.
	r.setLastIndex(0)
	out := jsvm.TakeValues()
	for iter := 0; ; iter++ {
		m, ok := r.exec(sub, groups[:0])
		if !ok {
			break
		}
		if err := v.BudgetPointRooted(iter, 255, sub.rootWith(*out)); err != nil {
			return jsvm.UndefVal(), err
		}
		if len(*out) >= v.MaxArrayLength() {
			return jsvm.UndefVal(), v.ThrowRangeError("Invalid array length")
		}
		*out = append(*out, sub.textVal(v, m.Start(), m.End()))
		if m.Start() == m.End() {
			r.setLastIndex(sub.advance(m.End(), r.d.fullUnicode()))
		}
	}
	if len(*out) == 0 {
		jsvm.PutValues(out)
		return jsvm.NullVal(), nil
	}
	return rootedResult(v, v.ArrayOfValues(out))
}

// lMatchAll implements String.prototype.matchAll: an iterator over every
// match of a global pattern. It runs on a copy, leaving the pattern's
// lastIndex alone.
func lMatchAll(v *jsvm.Vm, _ jsvm.Conversions, recv jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
	// Require a global pattern and read its starting lastIndex.
	r, err := patternRegExp(v, jsvm.Arg(args, 0), "matchAll", "g")
	if err != nil {
		return jsvm.UndefVal(), err
	}
	if !r.d.global() {
		return jsvm.UndefVal(), v.ThrowTypeError(fmt.Sprintf(
			"String.matchAll requires a regular expression with the global (g) flag: write /%s/%sg, or use String.match for a single match.",
			r.d.src(), r.d.flags))
	}
	start := r.lastIndex()

	// Collect every match from that position, leaving lastIndex alone.
	sub := liveSubject(v, recv, s)
	sc := sub.scan(r.d.re)
	defer sc.Close()
	var groups [4]Range
	out := jsvm.TakeValues()
	for pos, iter := int(max(start, 0)), 0; pos <= sub.len(); iter++ {
		m, ok := sc.Find(pos, groups[:0])
		if !ok || (r.d.sticky() && m.Start() != pos) {
			break
		}
		if err := v.BudgetPointRooted(iter, 255, sub.rootWith(*out)); err != nil {
			return jsvm.UndefVal(), err
		}
		if len(*out) >= v.MaxArrayLength() {
			return jsvm.UndefVal(), v.ThrowRangeError("Invalid array length")
		}
		*out = append(*out, liveMatchArray(v, r.d, sub, &m))
		pos = m.End()
		if m.Start() == m.End() {
			pos = sub.advance(pos, r.d.fullUnicode())
		}
	}

	// Return the values iterator, rooted while the heap is checked.
	it, err := v.CallMethod(v.ArrayOfValues(out), "values")
	if err != nil {
		return it, err
	}
	return rootedResult(v, it)
}

// lSearch implements String.prototype.search: the index of the first match,
// or -1. lastIndex is left alone.
func lSearch(v *jsvm.Vm, _ jsvm.Conversions, recv jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
	// Compile the pattern and return the index of the first match, or -1.
	r, err := patternRegExp(v, jsvm.Arg(args, 0), "search", "")
	if err != nil {
		return jsvm.UndefVal(), err
	}
	var groups [4]Range
	m, ok := liveSubject(v, recv, s).find(r.d.re, 0, groups[:0])
	if ok && (!r.d.sticky() || m.Start() == 0) {
		return jsvm.NumVal(float64(m.Start())), nil
	}
	return jsvm.NumVal(-1), nil
}

// liveRegExpReplace implements replace and replaceAll with a RegExp pattern.
// Every match is found before the first callback runs.
func liveRegExpReplace(v *jsvm.Vm, c jsvm.Conversions, recv jsvm.Value, s string, r reRef, rep jsvm.Value, callable, all bool) (jsvm.Value, error) {
	// Reject replaceAll with a non-global pattern, and read the template text for
	// a string replacement.
	if all && !r.d.global() {
		return jsvm.UndefVal(), v.ThrowTypeError(fmt.Sprintf(
			"String.replaceAll requires a regular expression with the global (g) flag: write /%s/%sg, or use String.replace to replace only the first match.",
			r.d.src(), r.d.flags))
	}
	template := ""
	if !callable {
		t, err := ltext(v, rep)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		template = t
	}

	// A template with a global pattern runs no code between matches, so each
	// is substituted as the scan finds it.
	sub := liveSubject(v, recv, s)
	if !callable && r.d.global() {
		return substituteAll(v, recv, sub, r, template)
	}

	// Find every match before running any callback. A global pattern starts
	// at 0 and ends with lastIndex 0, as the exec that finds no more matches
	// leaves it; nothing can read lastIndex in between.
	var groups [4]Range
	var matches matchList
	if r.d.global() {
		var err error
		matches, err = scanMatches(v, sub, r.d.re, r.d.sticky(), r.d.fullUnicode())
		r.setLastIndex(0)
		if err != nil {
			return jsvm.UndefVal(), err
		}
	} else if m, ok := r.exec(sub, groups[:0]); ok {
		matches = matchList{groups: m.Groups, n: len(m.Groups), proto: m}
	}

	// A callback hands the matches to the reference's prelude replaceWith,
	// which returns the string unchanged when none match.
	if callable {
		c.Handoff(v)
		if matches.len() == 0 {
			v.BytecodeBuiltin()
		}
	}
	if matches.len() == 0 {
		return same(v, recv, s, s), nil
	}

	// Borrow a builder and ready the callback, whose arguments each call
	// copies out of argBuf.
	out := builders.Get().(*wtf8Builder)
	defer out.release()
	run := v.PrepareCallback(rep)
	defer run.Release()
	var argBuf [8]jsvm.Value

	// Build the result from the unmatched gaps and the replacements, enforcing the
	// maximum string length.
	pos := 0
	for i := range matches.len() {
		m := matches.at(i)
		if m.Start() < pos {
			continue
		}
		sub.writeSpan(out, pos, m.Start())
		if callable {
			cargs := argBuf[:0]
			for _, g := range m.Groups {
				cargs = append(cargs, liveGroup(v, sub, g))
			}
			cargs = append(cargs, jsvm.NumVal(float64(m.Start())), sub.inputVal(v))
			if groups := liveNamedGroups(v, r.d, &m, cargs[:len(m.Groups)]); !isUndef(groups) {
				cargs = append(cargs, groups)
			}
			res, err := run.Invoke(jsvm.UndefVal(), cargs)
			if err != nil {
				return jsvm.UndefVal(), err
			}
			text, err := ltext(v, res)
			if err != nil {
				return jsvm.UndefVal(), err
			}
			v.Fuel(jsvm.NativeFuel)
			v.FuelStep()
			out.WriteString(text)
		} else {
			substitute(out, template, sub, &m)
		}
		if out.Len() > DefaultMaxStringLength && len16(out.String()) > DefaultMaxStringLength {
			return jsvm.UndefVal(), v.ThrowRangeError("Invalid string length")
		}
		pos = m.End()
	}
	sub.writeSpan(out, pos, sub.len())
	if callable && matches.len() > 0 {
		v.BytecodeBuiltin()
	}
	return out.value(v)
}

// substituteAll is liveRegExpReplace for a template and a global pattern:
// the gaps and expanded templates go to the output as the scan finds each
// match, and lastIndex ends at 0, as the exec that finds no more matches
// leaves it. The output gets room for the subject at the first match. With
// no match the result is the subject itself, recv when that is its own
// string, so the scan allocates nothing.
func substituteAll(v *jsvm.Vm, recv jsvm.Value, sub *subject, r reRef, template string) (jsvm.Value, error) {
	// Write each gap and replacement, stopping at a budget error or once the
	// result is too long.
	w := sub.walk(r.d.re, r.d.sticky(), r.d.fullUnicode())
	defer w.sc.Close()
	var groups [4]Range
	out := builders.Get().(*wtf8Builder)
	defer out.release()
	var err error
	pos, tooLong, matched := 0, false, false
	for i := 0; !tooLong; i++ {
		m, ok := w.next(sub, groups[:0])
		if !ok {
			break
		}
		if err = v.BudgetPoint(i, 255); err != nil {
			break
		}
		if !matched {
			out.buf = slices.Grow(out.buf, len(sub.text))
		}
		sub.writeSpan(out, pos, m.Start())
		substitute(out, template, sub, &m)
		tooLong = out.Len() > DefaultMaxStringLength && len16(out.String()) > DefaultMaxStringLength
		pos, matched = m.End(), true
	}

	// Reset lastIndex, then refuse an overlong result or add the tail.
	r.setLastIndex(0)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	if tooLong {
		return jsvm.UndefVal(), v.ThrowRangeError("Invalid string length")
	}
	if !matched {
		return same(v, recv, sub.text, sub.text), nil
	}
	sub.writeSpan(out, pos, sub.len())
	return out.value(v)
}

// matchList holds the matches of one search, n group ranges apiece, packed
// in one slice. proto carries the pattern's group names for at.
type matchList struct {
	groups []Range
	n      int
	proto  Match
}

// len returns the number of matches.
func (l *matchList) len() int {
	if l.n == 0 {
		return 0
	}
	return len(l.groups) / l.n
}

// at returns match i, a view of its ranges in the list.
func (l *matchList) at(i int) Match {
	m := l.proto
	m.Groups = l.groups[i*l.n : (i+1)*l.n : (i+1)*l.n]
	return m
}

// scanMatches finds every match of a global pattern over sub from 0, as
// repeated exec calls would: each search starts where the last match ended,
// one unit (or code point under fullUnicode) further after an empty match,
// and a sticky pattern stops at the first match that does not start there.
// One scanner serves the whole search, so it takes the matcher once and
// allocates nothing per match but the ranges' room. Each match passes
// v's budget point, as psychoscript's collect_matches does, which may end
// the search with the run's fatal error.
func scanMatches(v *jsvm.Vm, sub *subject, re *Regex, sticky, fullUnicode bool) (matchList, error) {
	// Scan from 0, keeping each match's ranges. The list's prototype holds
	// only the pattern's names, as at fills in the ranges.
	w := sub.walk(re, sticky, fullUnicode)
	defer w.sc.Close()
	var groups [4]Range
	var l matchList
	for i := 0; ; i++ {
		m, ok := w.next(sub, groups[:0])
		if !ok {
			return l, nil
		}
		if err := v.BudgetPoint(i, 255); err != nil {
			return l, err
		}
		if l.n == 0 {
			l.n, l.proto = len(m.Groups), re.Names()
			l.groups = make([]Range, 0, 8*l.n)
		}
		l.groups = append(l.groups, m.Groups...)
	}
}

// matchWalk runs the search scanMatches describes one match at a time. It
// holds no ranges and not the subject, since closing its scanner leaks
// everything it points to, so a caller that keeps it, the subject and the
// ranges on its stack walks without allocating.
type matchWalk struct {
	sc          regex.Scanner
	sticky      bool
	fullUnicode bool
	start       int
}

// walk starts a matchWalk over sub from 0. Close its scanner when done.
func (sub *subject) walk(re *Regex, sticky, fullUnicode bool) matchWalk {
	return matchWalk{sc: sub.scan(re), sticky: sticky, fullUnicode: fullUnicode}
}

// next returns the next match in sub, the subject w started over, with its
// ranges in groups when they fit, and false once there is none.
func (w *matchWalk) next(sub *subject, groups []Range) (Match, bool) {
	// Find a match where the last one ended, then step past it, one unit or
	// code point further when it was empty.
	m, ok := w.sc.Find(w.start, groups)
	if !ok || w.sticky && m.Start() != w.start {
		return Match{}, false
	}
	w.start = m.End()
	if m.Start() == m.End() {
		w.start = sub.advance(w.start, w.fullUnicode)
	}
	return m, true
}

// liveRegExpSplit implements String.prototype.split with a RegExp separator.
func liveRegExpSplit(v *jsvm.Vm, recv jsvm.Value, s string, r reRef, lim uint32) (jsvm.Value, error) {
	// Return an empty array for a zero limit.
	if lim == 0 {
		return v.NewArray(nil), nil
	}

	// The separator matches anywhere, as if without the sticky flag, and
	// leaves the pattern's lastIndex alone.
	re := r.d.re.Unanchored()
	sub := liveSubject(v, recv, s)

	// Split an empty subject into nothing when the separator matches it, otherwise
	// into itself.
	if sub.len() == 0 {
		var groups [4]Range
		if _, ok := sub.find(re, 0, groups[:0]); ok {
			return v.NewArray(nil), nil
		}
		return v.NewArray([]jsvm.Value{lstr(v, s)}), nil
	}

	// push collects a value, stopping at the limit. A split into at most 8
	// values collects them on the stack, and every return copies them into
	// the array.
	var small [8]jsvm.Value
	out := small[:0]
	push := func(x jsvm.Value) (bool, error) {
		if len(out) >= v.MaxArrayLength() {
			return true, v.ThrowRangeError("Invalid array length")
		}
		out = append(out, x)
		return uint32(len(out)) >= lim, nil
	}

	// Collect the pieces and capture groups between matches.
	sc := sub.scan(re)
	defer sc.Close()
	var groups [4]Range
	p, q := 0, 0
	for iter := 0; q < sub.len(); iter++ {
		if err := v.BudgetPoint(iter, 255); err != nil {
			return jsvm.UndefVal(), err
		}
		m, ok := sc.Find(q, groups[:0])
		if !ok || m.Start() >= sub.len() {
			break
		}
		if m.End() == p {
			// An empty match where the last piece ended separates nothing.
			q = sub.advance(q, r.d.fullUnicode())
			continue
		}
		if done, err := push(sub.textVal(v, p, m.Start())); done || err != nil {
			return jsvm.ObjVal(v.NewArrayCopy(out)), err
		}
		p = m.End()
		for _, g := range m.Groups[1:] {
			if done, err := push(liveGroup(v, sub, g)); done || err != nil {
				return jsvm.ObjVal(v.NewArrayCopy(out)), err
			}
		}
		q = p
	}
	if _, err := push(sub.textVal(v, p, sub.len())); err != nil {
		return jsvm.UndefVal(), err
	}
	return jsvm.ObjVal(v.NewArrayCopy(out)), nil
}

// TraceRefs is empty: a live RegExp holds Go strings and its compiled
// pattern only.
func (*liveRegExp) TraceRefs(func(jsvm.Value)) {}
