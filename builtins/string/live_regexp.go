package strbuiltin

import (
	"fmt"

	"github.com/aperturerobotics/isojs/regex"
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// liveRegExp is the payload (Obj.Data) of a RegExp object on the live VM.
// The compiled pattern and flags are immutable; lastIndex is an ordinary own
// data property, so scripts and setters see it as the spec requires.
type liveRegExp struct {
	re     *Regex
	source string
	flags  string
}

// JSTag returns "RegExp" for Object.prototype.toString.
func (*liveRegExp) JSTag() string { return "RegExp" }

// JSInspect is the console form /source/flags, as psychoscript's
// regexp::inspect.
func (r *liveRegExp) JSInspect(*jsvm.Vm) string { return "/" + r.source + "/" + r.flags }

// JSClone is structuredClone's copy: the same pattern and flags with
// lastIndex 0, as psychoscript's clone_regexp makes it.
func (r *liveRegExp) JSClone(v *jsvm.Vm) jsvm.Value {
	// Copy the payload into a fresh RegExp with none of the own properties.
	id := v.Alloc(jsvm.NewObj(v.Realm.RegExpProto, jsvm.ObjOrdinary))
	c := *r
	v.Obj(id).Data = &c
	v.DefineHidden(id, v.Atoms.Intern("lastIndex"), jsvm.NumVal(0))
	return jsvm.ObjVal(id)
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
	o := v.Obj(x.Obj)
	if o == nil {
		return reRef{}, false
	}
	d, ok := o.Data.(*liveRegExp)
	return reRef{id: x.Obj, d: d}, ok
}

// newLiveRegExp is the VM's RegExpFactory: it compiles pattern with flags and
// allocates the RegExp object.
func newLiveRegExp(v *jsvm.Vm, pattern, flags string) (jsvm.Value, error) {
	return compileLiveRegExp(v, pattern, flags, "")
}

// regexpEscapeHint ends psychoscript's invalid pattern messages.
const regexpEscapeHint = "To match special characters like ( ) [ ] { } + * ? . literally, " +
	"escape them with a backslash (e.g. \"\\\\(\") or test for them with String.includes instead."

// compileLiveRegExp compiles pattern with flags for the constructor (method
// "") or for the String method named method, worded as psychoscript words
// each one's SyntaxError.
func compileLiveRegExp(v *jsvm.Vm, pattern, flags, method string) (jsvm.Value, error) {
	// Compile the pattern, turning invalid flags or syntax into a SyntaxError,
	// then allocate the object with a hidden lastIndex of zero.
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
	v.Obj(id).Data = &liveRegExp{re: re, source: regexpSource(wp), flags: canonical}
	v.DefineHidden(id, v.Atoms.Intern("lastIndex"), jsvm.NumVal(0))
	return jsvm.ObjVal(id), nil
}

// installLiveRegExp installs RegExp, RegExp.prototype, and the factory the VM
// uses for literals.
func installLiveRegExp(v *jsvm.Vm) {
	// Register the factory, constructor and prototype methods.
	v.RegExpFactory = newLiveRegExp
	rp := v.Realm.RegExpProto
	v.Ctor("RegExp", 2, lRegExpCtor, rp, jsvm.UndefVal())
	v.Methods(rp, []jsvm.MethodSpec{
		{Name: "exec", Length: 1, Fn: lReExec},
		{Name: "test", Length: 1, Fn: lReTest},
		{Name: "toString", Length: 0, Fn: lReToString},
	})

	// Define the source, flags and per-flag getters. Read from RegExp.prototype itself, a getter gives the empty pattern's
	// value, protoVal; any other receiver that is not a RegExp throws.
	getter := func(name string, protoVal func(v *jsvm.Vm) jsvm.Value, get func(v *jsvm.Vm, r *liveRegExp) jsvm.Value) {
		fn := v.NativeFunction("get "+name, 0, func(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
			r, ok := asLiveRegExp(v, this)
			if !ok {
				if this.Kind == jsvm.KindObj && this.Obj == rp {
					return protoVal(v), nil
				}
				return jsvm.UndefVal(), v.ThrowIncompatible("RegExp.prototype."+name, this)
			}
			return get(v, r.d), nil
		}, jsvm.UndefVal())
		v.DefineGetter(rp, v.Atoms.Intern(name), fn)
	}
	undef := func(*jsvm.Vm) jsvm.Value { return jsvm.UndefVal() }
	getter("source", func(v *jsvm.Vm) jsvm.Value { return v.StrVal(emptyRegExpSource) },
		func(v *jsvm.Vm, r *liveRegExp) jsvm.Value { return lstr(v, r.source) })
	getter("flags", func(v *jsvm.Vm) jsvm.Value { return v.StrVal("") },
		func(v *jsvm.Vm, r *liveRegExp) jsvm.Value { return v.StrVal(r.flags) })
	for name, flag := range map[string]byte{
		"hasIndices": 'd', "global": 'g', "ignoreCase": 'i', "multiline": 'm',
		"dotAll": 's', "unicode": 'u', "unicodeSets": 'v', "sticky": 'y',
	} {
		getter(name, undef, func(_ *jsvm.Vm, r *liveRegExp) jsvm.Value { return jsvm.BoolVal(r.has(flag)) })
	}
}

func lRegExpCtor(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Take the pattern and flags from an existing RegExp, or convert the arguments
	// to strings, then compile.
	patArg, flagArg := jsvm.Arg(args, 0), jsvm.Arg(args, 1)
	pattern, flags := "", ""
	if r, ok := asLiveRegExp(v, patArg); ok {
		pattern, flags = vmText(r.d.source), r.d.flags
		if pattern == emptyRegExpSource {
			pattern = ""
		}
	} else if !isUndef(patArg) {
		s, err := v.ToString(patArg)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		pattern = s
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
	s, err := ltext(v, jsvm.Arg(args, 0))
	if err != nil {
		return jsvm.UndefVal(), err
	}
	sub := newSubject(s)
	m, err := r.exec(v, sub)
	if err != nil || m == nil {
		return jsvm.NullVal(), err
	}
	return liveMatchArray(v, sub, m, r.d.has('d')), nil
}

func lReTest(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Report whether the string argument has a match.
	r, err := thisRegExp(v, this, "test")
	if err != nil {
		return jsvm.UndefVal(), err
	}
	s, err := ltext(v, jsvm.Arg(args, 0))
	if err != nil {
		return jsvm.UndefVal(), err
	}
	m, err := r.exec(v, newSubject(s))
	return jsvm.BoolVal(m != nil), err
}

func lReToString(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// RegExp.prototype itself shows as the empty pattern.
	if this.Kind == jsvm.KindObj && this.Obj == v.Realm.RegExpProto {
		return v.StrVal("/" + emptyRegExpSource + "/"), nil
	}
	r, err := thisRegExp(v, this, "toString")
	if err != nil {
		return jsvm.UndefVal(), err
	}
	return lstr(v, "/"+r.d.source+"/"+r.d.flags), nil
}

// ---------- matching ----------

func (r reRef) lastIndex(v *jsvm.Vm) (float64, error) {
	li, err := v.Get(r.id, v.Atoms.Intern("lastIndex"))
	if err != nil {
		return 0, err
	}
	n, err := v.ToNumber(li)
	return jsvm.ToInteger(n), err
}

func (r reRef) setLastIndex(v *jsvm.Vm, n int) error {
	return v.SetProp(r.id, v.Atoms.Intern("lastIndex"), jsvm.NumVal(float64(n)))
}

// exec runs RegExpBuiltinExec over sub, honoring and updating lastIndex for
// global and sticky patterns.
func (r reRef) exec(v *jsvm.Vm, sub *subject) (*Match, error) {
	// Read lastIndex for global and sticky patterns, find the match, and update
	// lastIndex.
	tracked := r.d.global() || r.d.sticky()
	start := 0
	if tracked {
		li, err := r.lastIndex(v)
		if err != nil {
			return nil, err
		}
		li = max(li, 0)
		if li > float64(sub.len()) {
			return nil, r.setLastIndex(v, 0)
		}
		start = int(li)
	}
	m := sub.find(r.d.re, start)
	if m == nil || (r.d.sticky() && m.Start() != start) {
		if tracked {
			return nil, r.setLastIndex(v, 0)
		}
		return nil, nil
	}
	if tracked {
		if err := r.setLastIndex(v, m.End()); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// liveGroup returns the text of a capture group, or undefined when it did not participate.
func liveGroup(v *jsvm.Vm, sub *subject, g Range) jsvm.Value {
	if !g.Valid {
		return jsvm.UndefVal()
	}
	return lstr(v, sub.slice(g.Start, g.End))
}

// liveNamedGroups returns the groups object of a match, or undefined when the
// pattern has no named groups.
func liveNamedGroups(v *jsvm.Vm, sub *subject, m *Match) jsvm.Value {
	if len(m.NamedOrder) == 0 {
		return jsvm.UndefVal()
	}
	id := v.NewObject()
	for _, name := range m.NamedOrder {
		v.Define(id, v.Atoms.Intern(name), liveGroup(v, sub, m.NamedGroup(name)))
	}
	return jsvm.ObjVal(id)
}

// liveMatchArray builds the result array of a successful exec: the match and
// its captures, with index, input, groups, and (for the d flag) indices.
func liveMatchArray(v *jsvm.Vm, sub *subject, m *Match, indices bool) jsvm.Value {
	// Build the array of the match and its capture groups.
	items := make([]jsvm.Value, len(m.Groups))
	for i, g := range m.Groups {
		items[i] = liveGroup(v, sub, g)
	}
	arr := v.NewArray(items)

	// Define the index, input and groups properties, returning early unless the d
	// flag asks for indices.
	v.Define(arr.Obj, v.Atoms.Intern("index"), jsvm.NumVal(float64(m.Start())))
	v.Define(arr.Obj, v.Atoms.Intern("input"), lstr(v, sub.text))
	v.Define(arr.Obj, v.Atoms.Intern("groups"), liveNamedGroups(v, sub, m))
	if !indices {
		return arr
	}

	// Build the start and end span of every capture group.
	span := func(g Range) jsvm.Value {
		if !g.Valid {
			return jsvm.UndefVal()
		}
		return v.NewArray([]jsvm.Value{jsvm.NumVal(float64(g.Start)), jsvm.NumVal(float64(g.End))})
	}
	spans := make([]jsvm.Value, len(m.Groups))
	for i, g := range m.Groups {
		spans[i] = span(g)
	}

	// Build the indices array with its groups object and attach it.
	ind := v.NewArray(spans)
	groups := jsvm.UndefVal()
	if len(m.NamedOrder) > 0 {
		id := v.NewObject()
		for _, name := range m.NamedOrder {
			v.Define(id, v.Atoms.Intern(name), span(m.NamedGroup(name)))
		}
		groups = jsvm.ObjVal(id)
	}
	v.Define(ind.Obj, v.Atoms.Intern("groups"), groups)
	v.Define(arr.Obj, v.Atoms.Intern("indices"), ind)
	return arr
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
func lMatch(v *jsvm.Vm, s string, args []jsvm.Value) (jsvm.Value, error) {
	// Compile the pattern and, without the g flag, return the first match array or
	// null.
	r, err := patternRegExp(v, jsvm.Arg(args, 0), "match", "")
	if err != nil {
		return jsvm.UndefVal(), err
	}
	sub := newSubject(s)
	if !r.d.global() {
		m, err := r.exec(v, sub)
		if err != nil || m == nil {
			return jsvm.NullVal(), err
		}
		return liveMatchArray(v, sub, m, r.d.has('d')), nil
	}

	// With the g flag, reset lastIndex and collect the text of every match,
	// stepping past empty matches.
	if err := r.setLastIndex(v, 0); err != nil {
		return jsvm.UndefVal(), err
	}
	var out []jsvm.Value
	for {
		m, err := r.exec(v, sub)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		if m == nil {
			break
		}
		if len(out) >= jsvm.MaxArrayItems {
			return jsvm.UndefVal(), v.ThrowRangeError("Invalid array length")
		}
		out = append(out, lstr(v, sub.slice(m.Start(), m.End())))
		if m.Start() == m.End() {
			if err := r.setLastIndex(v, sub.advance(m.End(), r.d.fullUnicode())); err != nil {
				return jsvm.UndefVal(), err
			}
		}
	}
	if len(out) == 0 {
		return jsvm.NullVal(), nil
	}
	return v.NewArray(out), nil
}

// lMatchAll implements String.prototype.matchAll: an iterator over every
// match of a global pattern. It runs on a copy, leaving the pattern's
// lastIndex alone.
func lMatchAll(v *jsvm.Vm, s string, args []jsvm.Value) (jsvm.Value, error) {
	// Require a global pattern and read its starting lastIndex.
	r, err := patternRegExp(v, jsvm.Arg(args, 0), "matchAll", "g")
	if err != nil {
		return jsvm.UndefVal(), err
	}
	if !r.d.global() {
		return jsvm.UndefVal(), v.ThrowTypeError(fmt.Sprintf(
			"String.matchAll requires a regular expression with the global (g) flag: write /%s/%sg, or use String.match for a single match.",
			r.d.source, r.d.flags))
	}
	start, err := r.lastIndex(v)
	if err != nil {
		return jsvm.UndefVal(), err
	}

	// Collect every match from that position, leaving lastIndex alone, and return
	// the values iterator.
	sub := newSubject(s)
	var out []jsvm.Value
	for pos := int(max(start, 0)); pos <= sub.len(); {
		m := sub.find(r.d.re, pos)
		if m == nil || (r.d.sticky() && m.Start() != pos) {
			break
		}
		if len(out) >= jsvm.MaxArrayItems {
			return jsvm.UndefVal(), v.ThrowRangeError("Invalid array length")
		}
		out = append(out, liveMatchArray(v, sub, m, r.d.has('d')))
		pos = m.End()
		if m.Start() == m.End() {
			pos = sub.advance(pos, r.d.fullUnicode())
		}
	}
	return v.CallMethod(v.NewArray(out), "values")
}

// lSearch implements String.prototype.search: the index of the first match,
// or -1. lastIndex is left alone.
func lSearch(v *jsvm.Vm, s string, args []jsvm.Value) (jsvm.Value, error) {
	// Compile the pattern and return the index of the first match, or -1.
	r, err := patternRegExp(v, jsvm.Arg(args, 0), "search", "")
	if err != nil {
		return jsvm.UndefVal(), err
	}
	m := newSubject(s).find(r.d.re, 0)
	if m != nil && (!r.d.sticky() || m.Start() == 0) {
		return jsvm.NumVal(float64(m.Start())), nil
	}
	return jsvm.NumVal(-1), nil
}

// liveRegExpReplace implements replace and replaceAll with a RegExp pattern.
// Every match is found before the first callback runs.
func liveRegExpReplace(v *jsvm.Vm, s string, r reRef, rep jsvm.Value, callable, all bool) (jsvm.Value, error) {
	// Reject replaceAll with a non-global pattern, and read the template text for
	// a string replacement.
	if all && !r.d.global() {
		return jsvm.UndefVal(), v.ThrowTypeError(fmt.Sprintf(
			"String.replaceAll requires a regular expression with the global (g) flag: write /%s/%sg, or use String.replace to replace only the first match.",
			r.d.source, r.d.flags))
	}
	template := ""
	if !callable {
		t, err := ltext(v, rep)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		template = t
	}

	// Reset lastIndex for a global pattern and find every match before running any
	// callback.
	sub := newSubject(s)
	if r.d.global() {
		if err := r.setLastIndex(v, 0); err != nil {
			return jsvm.UndefVal(), err
		}
	}
	var matches []*Match
	for {
		m, err := r.exec(v, sub)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		if m == nil {
			break
		}
		matches = append(matches, m)
		if !r.d.global() {
			break
		}
		if m.Start() == m.End() {
			if err := r.setLastIndex(v, sub.advance(m.End(), r.d.fullUnicode())); err != nil {
				return jsvm.UndefVal(), err
			}
		}
	}

	// Build the result from the unmatched gaps and the replacements, enforcing the
	// maximum string length.
	var out wtf8Builder
	pos := 0
	for _, m := range matches {
		if m.Start() < pos {
			continue
		}
		out.WriteString(sub.slice(pos, m.Start()))
		if callable {
			cargs := make([]jsvm.Value, 0, len(m.Groups)+3)
			for _, g := range m.Groups {
				cargs = append(cargs, liveGroup(v, sub, g))
			}
			cargs = append(cargs, jsvm.NumVal(float64(m.Start())), lstr(v, s))
			if groups := liveNamedGroups(v, sub, m); !isUndef(groups) {
				cargs = append(cargs, groups)
			}
			res, err := v.Invoke(rep, jsvm.UndefVal(), cargs)
			if err != nil {
				return jsvm.UndefVal(), err
			}
			text, err := ltext(v, res)
			if err != nil {
				return jsvm.UndefVal(), err
			}
			out.WriteString(text)
		} else {
			out.WriteString(substitute(template, sub, m))
		}
		if out.Len() > DefaultMaxStringLength && len16(out.String()) > DefaultMaxStringLength {
			return jsvm.UndefVal(), v.ThrowRangeError("Invalid string length")
		}
		pos = m.End()
	}
	out.WriteString(sub.slice(pos, sub.len()))
	return lnewStr(v, out.String())
}

// liveRegExpSplit implements String.prototype.split with a RegExp separator.
func liveRegExpSplit(v *jsvm.Vm, s string, r reRef, lim uint32) (jsvm.Value, error) {
	// Return an empty array for a zero limit.
	if lim == 0 {
		return v.NewArray(nil), nil
	}

	// The separator matches anywhere, as if without the sticky flag, and
	// leaves the pattern's lastIndex alone.
	re := r.d.re.Unanchored()
	sub := newSubject(s)

	// Split an empty subject into nothing when the separator matches it, otherwise
	// into itself.
	if sub.len() == 0 {
		if sub.find(re, 0) != nil {
			return v.NewArray(nil), nil
		}
		return v.NewArray([]jsvm.Value{lstr(v, s)}), nil
	}

	// Collect the pieces and capture groups between matches, stopping at the
	// limit.
	var out []jsvm.Value
	push := func(x jsvm.Value) (bool, error) {
		if len(out) >= jsvm.MaxArrayItems {
			return true, v.ThrowRangeError("Invalid array length")
		}
		out = append(out, x)
		return uint32(len(out)) >= lim, nil
	}
	p, q := 0, 0
	for q < sub.len() {
		m := sub.find(re, q)
		if m == nil || m.Start() >= sub.len() {
			break
		}
		if m.End() == p {
			// An empty match where the last piece ended separates nothing.
			q = sub.advance(q, r.d.fullUnicode())
			continue
		}
		if done, err := push(lstr(v, sub.slice(p, m.Start()))); done || err != nil {
			return v.NewArray(out), err
		}
		p = m.End()
		for _, g := range m.Groups[1:] {
			if done, err := push(liveGroup(v, sub, g)); done || err != nil {
				return v.NewArray(out), err
			}
		}
		q = p
	}
	if _, err := push(lstr(v, sub.slice(p, sub.len()))); err != nil {
		return jsvm.UndefVal(), err
	}
	return v.NewArray(out), nil
}
