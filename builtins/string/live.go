package strbuiltin

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/value"
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// The files live.go and live-regexp.go install String and RegExp on the live
// VM (package vm). The rest of this package still targets its own object
// model in runtime.go; its text helpers are shared. Those helpers work on
// WTF-8, while the live VM marks lone surrogates with U+10FFFF, so every text
// crossing the boundary goes through wtfText or vmText.

// strBody is the work of a String.prototype method once the receiver is text.
// c is the call's conversions after both lists ran, passed by value: a body
// only reads it (Call, Handoff), and a pointer through this indirect call
// would move the caller's Conversions to the heap on every call. recv is the
// converted receiver; when it is a string its text is s, so a body whose
// result is s returns recv through same instead of storing s again.
type strBody func(v *jsvm.Vm, c jsvm.Conversions, recv jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error)

// Install installs the String constructor, String.prototype, and RegExp on v.
func Install(v *jsvm.Vm) {
	installLiveString(v)
	installLiveRegExp(v)
}

// wtfText converts live VM text to WTF-8.
func wtfText(s string) string {
	if !jsvm.HasMark(s) {
		return s
	}
	return fromUnits(jsvm.UnitsOf(s))
}

// vmText converts WTF-8 to live VM text. Text with neither a surrogate's
// lead byte 0xED nor the mark's lead byte 0xF4 is live text already, which
// two vectorized byte searches find; text from the first such byte on
// takes the exact checks.
func vmText(s string) string {
	// Find the first lead byte of either kind; -1 compares above any index.
	i := strings.IndexByte(s, wtf8SurrogateLead)
	if j := strings.IndexByte(s, 0xF4); uint(j) < uint(i) {
		i = j
	}
	if i < 0 {
		return s
	}

	// A lead byte that starts neither a surrogate nor the mark leaves s as is.
	if !containsSurrogate(s[i:]) && !strings.ContainsRune(s[i:], jsvm.LoneSurrogateMark) {
		return s
	}
	return jsvm.StringFromUnits(units(s))
}

// lstr returns the WTF-8 text s as a live string value.
func lstr(v *jsvm.Vm, s string) jsvm.Value { return v.StrVal(vmText(s)) }

// same returns the result text out of a body whose receiver recv has text
// s: recv itself when out is s's own bytes, as psychoscript returns its
// receiver's StrId where a method leaves the text whole (string.rs 608,
// 714, 745, 825, 903, 960, 1108, 1361, 1444, 1621, 1639; regexp.rs 1304
// for a RegExp replace with no match), and a new
// string otherwise. Identity, not equal text, decides, so a mapping that
// rebuilt equal text (a non-ASCII case map) still allocates as the
// reference does.
func same(v *jsvm.Vm, recv jsvm.Value, s, out string) jsvm.Value {
	if owns(recv, s, out) {
		return recv
	}
	return lstr(v, out)
}

// owns reports that out is the very text s of the string receiver recv,
// the test same makes, small enough to inline in a loop over pieces.
func owns(recv jsvm.Value, s, out string) bool {
	return recv.Kind == jsvm.KindStr && len(out) == len(s) && unsafe.StringData(out) == unsafe.StringData(s)
}

// lnewStr returns s as a value, failing when it is longer than the string cap.
func lnewStr(v *jsvm.Vm, s string) (jsvm.Value, error) {
	if len(s) > DefaultMaxStringLength && len16(s) > DefaultMaxStringLength {
		return jsvm.UndefVal(), v.ThrowRangeError("Invalid string length")
	}
	return lstr(v, s), nil
}

// builders keeps the builders of replacement results between calls, so a
// result's text is allocated once, at its exact size.
var builders = sync.Pool{New: func() any { return new(wtf8Builder) }}

// builderMax is the most room, in bytes, a pooled builder keeps.
const builderMax = 1 << 16

// release empties b and returns it to builders.
func (b *wtf8Builder) release() {
	b.buf = b.buf[:0]
	if cap(b.buf) > builderMax {
		b.buf = nil
	}
	builders.Put(b)
}

// value returns a copy of b's text as a string value, failing as lnewStr
// does.
func (b *wtf8Builder) value(v *jsvm.Vm) (jsvm.Value, error) {
	// ASCII is the VM's text as it is; anything else converts.
	if len(b.buf) <= DefaultMaxStringLength && isASCII(b.buf) {
		return v.BytesVal(b.buf), nil
	}
	return lnewStr(v, b.String())
}

// ltext converts x with ToString and returns it as WTF-8. An ASCII string
// value is its own WTF-8 text, and the table measures that once per string,
// so a loop over one long subject skips the mark scan after the first call.
func ltext(v *jsvm.Vm, x jsvm.Value) (string, error) {
	if x.Kind == jsvm.KindStr {
		if s, ok := v.Atoms.ASCIIText(x.Str()); ok {
			return s, nil
		}
	}
	s, err := v.ToString(x)
	return wtfText(s), err
}

// lnum converts argument i with ToNumber.
func lnum(v *jsvm.Vm, args []jsvm.Value, i int) (float64, error) {
	// A number converts to itself without the call.
	if a := jsvm.Arg(args, i); a.Kind == jsvm.KindNum {
		return a.Num, nil
	}
	return v.ToNumber(jsvm.Arg(args, i))
}

// lpos converts argument i with ToIntegerOrInfinity.
func lpos(v *jsvm.Vm, args []jsvm.Value, i int) (float64, error) {
	n, err := lnum(v, args, i)
	return jsvm.ToInteger(n), err
}

// isUndef reports whether x is undefined.
func isUndef(x jsvm.Value) bool { return x.Kind == jsvm.KindUndef }

// lrelIndex resolves a slice bound: undefined is def, a negative position
// counts from the end, and the result is clamped into [0, length].
func lrelIndex(v *jsvm.Vm, x jsvm.Value, length, def int) (int, error) {
	// Resolve an undefined bound to the default, convert any other, and count a
	// negative bound from the end.
	if isUndef(x) {
		return def, nil
	}
	if x.Kind == jsvm.KindNum {
		if i, ok := jsvm.FastIndex(x.Num); ok {
			return min(i, length), nil
		}
	}
	n, err := v.ToNumber(x)
	if err != nil {
		return 0, err
	}
	i := jsvm.ToInteger(n)
	if i < 0 {
		i += float64(length)
	}
	return clampIndex(i, length), nil
}

// strMethod wraps body as a String.prototype method, as psychoscript's
// simple: the receiver must not be null or undefined, then the receiver
// and the leading arguments the method reads are one list of conversions,
// the arguments its body reads a second, and body runs on the primitives.
// Every conversion runs before an opaque argument is refused.
//
// The method borrows its arguments (NativeData.BorrowsArgs): with no object
// among the receiver and the arguments nothing can run program code, and
// otherwise convert copies them all before the first conversion, so body
// only ever sees a borrowed view that no call has reused.
//
//go:noinline
func strMethod(name string, body strBody) jsvm.HostFn {
	conv := methodConv[name]
	return func(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		// Refuse a nullish receiver before converting anything.
		if this.Kind == jsvm.KindUndef || this.Kind == jsvm.KindNull {
			return jsvm.UndefVal(), v.ThrowTypeError(fmt.Sprintf("String.prototype.%s called on null or undefined.", name))
		}

		// Convert both lists, read the receiver's text and run the body,
		// ending the call's fuel.
		var c jsvm.Conversions
		recv, s, args, err := conv.convert(v, &c, name, this, args)
		r := jsvm.UndefVal()
		if err == nil {
			r, err = body(v, c, recv, s, args)
		}
		c.Finish(v, err)
		return r, err
	}
}

// dataRead is an argument a String method reads as data, converted with hint.
type dataRead struct {
	at   int
	hint jsvm.Hint
}

// strConv is how a String method lists its conversions. first is the
// hints simple lists with the receiver, one per leading argument passed.
// body is the list the method's body converts, an entry for each, or only
// for each argument passed when passed is set; an argument the body does
// not read as data (a RegExp pattern, a replace callback) is listed as
// undefined. all lists every argument as text, as concat does. A pattern
// body takes whatever its list leaves and refuses nothing as data.
type strConv struct {
	first   []jsvm.Hint
	body    []dataRead
	passed  bool
	all     bool
	pattern bool
}

var (
	// numConv reads a position.
	numConv = strConv{first: []jsvm.Hint{jsvm.HintNumber}}
	// textConv reads text.
	textConv = strConv{first: []jsvm.Hint{jsvm.HintString}}
	// indexConv reads search text and a position.
	indexConv = strConv{first: []jsvm.Hint{jsvm.HintString, jsvm.HintNumber}}
	// rangeConv reads two positions.
	rangeConv = strConv{first: []jsvm.Hint{jsvm.HintNumber, jsvm.HintNumber}}
	// padConv reads a length and fill text.
	padConv = strConv{first: []jsvm.Hint{jsvm.HintNumber, jsvm.HintString}}
	// testConv reads search text and a position in its body, once it has
	// refused a RegExp.
	testConv = strConv{body: []dataRead{{0, jsvm.HintString}, {1, jsvm.HintNumber}}, passed: true}
	// patternConv reads a pattern that is not a RegExp in its body.
	patternConv = strConv{body: []dataRead{{0, jsvm.HintString}}, pattern: true}
)

// methodConv lists, per String method, its conversions in psychoscript's
// order; split converts its limit before its separator.
var methodConv = map[string]strConv{
	"at": numConv, "charAt": numConv, "charCodeAt": numConv, "codePointAt": numConv,
	"repeat": numConv, "localeCompare": textConv, "normalize": textConv,
	"indexOf": indexConv, "lastIndexOf": indexConv,
	"includes": testConv, "startsWith": testConv, "endsWith": testConv,
	"slice": rangeConv, "substr": rangeConv, "substring": rangeConv,
	"padEnd": padConv, "padStart": padConv,
	"match": patternConv, "matchAll": patternConv, "search": patternConv,
	"replace":    {body: []dataRead{{0, jsvm.HintString}, {1, jsvm.HintString}}},
	"replaceAll": {body: []dataRead{{0, jsvm.HintString}, {1, jsvm.HintString}}},
	"split":      {body: []dataRead{{1, jsvm.HintNumber}, {0, jsvm.HintString}}},
	"concat":     {all: true},
}

// convert runs a String method's two lists of conversions on this and
// args, returning the receiver as a primitive, its text, and the arguments
// with each read value a primitive, then refuses the first opaque argument
// read as data.
func (k strConv) convert(v *jsvm.Vm, c *jsvm.Conversions, name string, this jsvm.Value, args []jsvm.Value) (jsvm.Value, string, []jsvm.Value, error) {
	// includes, startsWith and endsWith refuse a RegExp before converting
	// any argument, as psychoscript's reject_regexp.
	if k.passed {
		if _, re := asLiveRegExp(v, jsvm.Arg(args, 0)); re {
			return this, "", nil, v.ThrowTypeError(fmt.Sprintf(
				"String.%s cannot take a regular expression; use regex.test(string) or String.search instead.", name))
		}
	}

	// Primitives convert to nothing, and neither does a RegExp pattern or a
	// replace callback, so a call of only those skips both lists.
	if this.Kind != jsvm.KindObj && !k.converts(v, name, args) {
		s, err := ltext(v, this)
		return this, s, args, err
	}

	// Copy the receiver and every argument into one list before a
	// conversion runs program code, whose frames reuse a borrowed argument
	// view's stack.
	list := make([]jsvm.Value, len(args)+1)
	list[0] = this
	copy(list[1:], args)

	// The receiver and the leading arguments are simple's list.
	n := min(len(k.first), len(args))
	hints := append([]jsvm.Hint{jsvm.HintString}, k.first[:n]...)
	if err := c.Convert(v, hints, list[:n+1], false); err != nil {
		return this, "", nil, err
	}
	s, err := ltext(v, list[0])
	if err != nil {
		return this, "", nil, err
	}
	out := list[1:]

	// The body's list; refusals follow every conversion.
	read := k.bodyReads(len(out))
	if err := k.convertBody(v, c, name, read, out); err != nil {
		return this, "", nil, err
	}
	if k.pattern {
		return list[0], s, out, nil
	}
	for _, d := range append(read, firstReads(n)...) {
		if a := jsvm.Arg(out, d.at); v.OpaqueOperand(a) && refusesData(v, name, d.at, a) {
			return this, "", nil, v.Throw(v.InvalidData(fmt.Sprintf("String.%s expects argument %d to be a data value.", name, d.at+1)))
		}
	}
	return list[0], s, out, nil
}

// converts reports whether a list converts or refuses any of args: an object
// is left alone only where the body does not read it as data.
func (k strConv) converts(v *jsvm.Vm, name string, args []jsvm.Value) bool {
	for i, a := range args {
		if a.Kind == jsvm.KindObj && (k.all || i < len(k.first) || k.passed || takesData(v, name, i, a)) {
			return true
		}
	}
	return false
}

// bodyReads lists the body's reads for n arguments passed.
func (k strConv) bodyReads(n int) []dataRead {
	// concat reads every argument; testConv only those passed.
	switch {
	case k.all:
		read := make([]dataRead, n)
		for i := range read {
			read[i] = dataRead{i, jsvm.HintString}
		}
		return read
	case k.passed:
		return k.body[:min(len(k.body), n)]
	}
	return k.body
}

// firstReads lists simple's n leading arguments as reads.
func firstReads(n int) []dataRead {
	read := make([]dataRead, n)
	for i := range read {
		read[i].at = i
	}
	return read
}

// convertBody converts the body's list read of args in place, an argument
// the body does not read as data listed as undefined and left as it is.
func (k strConv) convertBody(v *jsvm.Vm, c *jsvm.Conversions, name string, read []dataRead, args []jsvm.Value) error {
	// Gather the listed values and their hints.
	if len(read) == 0 {
		return nil
	}
	list := make([]jsvm.Value, len(read))
	hints := make([]jsvm.Hint, len(read))
	for i, d := range read {
		hints[i] = d.hint
		if a := jsvm.Arg(args, d.at); takesData(v, name, d.at, a) {
			list[i] = a
		}
	}
	if err := c.Convert(v, hints, list, false); err != nil {
		return err
	}

	// Write the converted values back to the arguments passed. Whether
	// split has a limit is the argument's question: a limit that converts
	// to undefined is NaN, so zero.
	for i, d := range read {
		a := jsvm.Arg(args, d.at)
		if d.at >= len(args) || a.Kind != jsvm.KindObj || !takesData(v, name, d.at, a) {
			continue
		}
		p := list[i]
		if name == "split" && d.at == 1 && p.Kind == jsvm.KindUndef {
			p = jsvm.NumVal(math.NaN())
		}
		args[d.at] = p
	}
	return nil
}

// refusesData reports whether an opaque argument at of the String method
// name is refused as data: a function replacer is refused by replace
// itself, with its own message.
func refusesData(v *jsvm.Vm, name string, at int, a jsvm.Value) bool {
	if at == 1 && (name == "replace" || name == "replaceAll") && v.TypeOf(a) == "function" {
		return false
	}
	return takesData(v, name, at, a)
}

// takesData reports whether argument at of the String method name is read
// as data: a RegExp pattern or separator, and a supported replace
// callback, are not.
func takesData(v *jsvm.Vm, name string, at int, a jsvm.Value) bool {
	switch {
	case at == 0 && (name == "split" || name == "replace" || name == "replaceAll" ||
		name == "match" || name == "matchAll" || name == "search"):
		_, re := asLiveRegExp(v, a)
		return !re
	case at == 1 && (name == "replace" || name == "replaceAll"):
		return !v.SupportedCallback(a)
	}
	return true
}

// installLiveString installs the String constructor and String.prototype.
func installLiveString(v *jsvm.Vm) {
	// Create the String constructor with its static methods, then list the
	// prototype methods and install them with the receiver check.
	sp := v.Realm.StringProto
	ctor := v.BorrowArgs(v.Ctor("String", 1, lStringCtor, sp, jsvm.UndefVal()))
	v.SetFast(ctor, lStringFast)

	// fromCharCode and fromCodePoint convert without program code and keep
	// no argument, so they read their arguments on the operand stack.
	v.Methods(ctor.Obj(), []jsvm.MethodSpec{
		{Name: "fromCharCode", Length: 1, Fn: lFromCharCode, BorrowsArgs: true, Fast: lFromCharCodeFast},
		{Name: "fromCodePoint", Length: 1, Fn: lFromCodePoint, BorrowsArgs: true},
		{Name: "raw", Length: 1, Fn: lRaw},
	})
	methods := []struct {
		name   string
		length int
		body   strBody
	}{
		{"toString", 0, lIdentity},
		{"valueOf", 0, lIdentity},
		{"toLowerCase", 0, caseBody(toLowerFull, 'A', 'Z')},
		{"toUpperCase", 0, caseBody(toUpperFull, 'a', 'z')},
		{"toLocaleLowerCase", 0, caseBody(toLowerFull, 'A', 'Z')},
		{"toLocaleUpperCase", 0, caseBody(toUpperFull, 'a', 'z')},
		{"trim", 0, mapBody(func(s string) string { return trimJS(s, true, true) })},
		{"trimStart", 0, mapBody(func(s string) string { return trimJS(s, true, false) })},
		{"trimLeft", 0, mapBody(func(s string) string { return trimJS(s, true, false) })},
		{"trimEnd", 0, mapBody(func(s string) string { return trimJS(s, false, true) })},
		{"trimRight", 0, mapBody(func(s string) string { return trimJS(s, false, true) })},
		{"localeCompare", 1, lLocaleCompare},
		{"normalize", 0, lNormalize},
		{"split", 2, lSplit},
		{"slice", 2, nil},
		{"includes", 1, nil},
		{"startsWith", 1, nil},
		{"endsWith", 1, nil},
		{"indexOf", 1, nil},
		{"lastIndexOf", 1, nil},
		{"replace", 2, lReplace(false)},
		{"replaceAll", 2, lReplace(true)},
		{"match", 1, lMatch},
		{"matchAll", 1, lMatchAll},
		{"search", 1, lSearch},
		{"repeat", 1, lRepeat},
		{"padStart", 2, lPad(true)},
		{"padEnd", 2, lPad(false)},
		{"charAt", 1, nil},
		{"at", 1, nil},
		{"substring", 2, nil},
		{"substr", 2, nil},
		{"isWellFormed", 0, func(_ *jsvm.Vm, _ jsvm.Conversions, _ jsvm.Value, s string, _ []jsvm.Value) (jsvm.Value, error) {
			return jsvm.BoolVal(!containsSurrogate(s)), nil
		}},
		{"toWellFormed", 0, mapBody(toWellFormed)},
		{"charCodeAt", 1, nil},
		{"codePointAt", 1, nil},
		{"concat", 1, lConcat},
	}
	specs := make([]jsvm.MethodSpec, len(methods))
	for i, m := range methods {
		specs[i] = jsvm.MethodSpec{Name: m.name, Length: m.length, Fn: strMethod(m.name, m.body), BorrowsArgs: true}
		switch {
		case textOnly[m.name]:
			specs[i].Fast = textFast(m.body)
		case m.name == "toString" || m.name == "valueOf":
			specs[i].Fn = thisString(m.name, specs[i].Fn)
			specs[i].Fast = lIdentityFast
		}
		if m.body == nil {
			specs[i].Fn = unitMethod(m.name, unitBodies[m.name])
			specs[i].Fast = unitFast[m.name]
			if specs[i].Fast == nil {
				specs[i].Fast = unitBodyFast(unitBodies[m.name])
			}
		}
	}
	v.Methods(sp, specs)

	// String.prototype[Symbol.iterator] steps the receiver's code points.
	// An object receiver converts without consulting its own methods, as
	// psychoscript's s_iterator; standard JavaScript consults them.
	text := strMethod("[Symbol.iterator]", func(v *jsvm.Vm, _ jsvm.Conversions, _ jsvm.Value, s string, _ []jsvm.Value) (jsvm.Value, error) {
		return v.StringIter(lstr(v, s)), nil
	})
	iter := func(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, callee jsvm.Id) (jsvm.Value, error) {
		if this.Kind != jsvm.KindObj || v.Standard() {
			return text(v, this, args, callee)
		}
		s, err := bytes.BuiltinString(v, this)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		return v.StringIter(lstr(v, wtfText(s))), nil
	}
	v.DefineHidden(sp, jsvm.SymIterator, v.NativeFunction("[Symbol.iterator]", 0, iter, jsvm.UndefVal()))
}

// thisString is toString or valueOf, named name: a string or String wrapper
// receiver's string. Standard JavaScript refuses any other receiver, and
// psychoscript converts it, as convert does.
//
//go:noinline
func thisString(name string, convert jsvm.HostFn) jsvm.HostFn {
	return func(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, callee jsvm.Id) (jsvm.Value, error) {
		if s := v.Unwrap(this); s.Kind == jsvm.KindStr {
			return s, nil
		}
		if v.Standard() {
			return jsvm.UndefVal(), v.ThrowTypeError("String.prototype." + name + " requires that 'this' be a String.")
		}
		return convert(v, this, args, callee)
	}
}

// mapBody returns a method body that maps the receiver's text and reads no arguments.
//
//go:noinline
func mapBody(f func(string) string) strBody {
	return func(v *jsvm.Vm, _ jsvm.Conversions, recv jsvm.Value, s string, _ []jsvm.Value) (jsvm.Value, error) {
		return same(v, recv, s, f(s)), nil
	}
}

// caseBody returns a case map body: ASCII text of at most 64 bytes flips
// the letters in lo..hi on the stack and copies the result into the
// string table's text block, text with no letter in that range is the
// receiver, and any other text goes through full.
//
//go:noinline
func caseBody(full func(string) string, lo, hi byte) strBody {
	return func(v *jsvm.Vm, _ jsvm.Conversions, recv jsvm.Value, s string, _ []jsvm.Value) (jsvm.Value, error) {
		// Long or non-ASCII text takes the full Unicode mapping.
		if len(s) > 64 || !isASCII(s) {
			return same(v, recv, s, full(s)), nil
		}

		// Flip each letter in range on a stack copy, counting the changes.
		var buf [64]byte
		out := buf[:len(s)]
		changed := false
		for i := 0; i < len(s); i++ {
			c := s[i]
			if lo <= c && c <= hi {
				c ^= 0x20
				changed = true
			}
			out[i] = c
		}

		// Unchanged text is the receiver; changed text, ASCII as s is, is
		// copied out without another scan.
		if !changed {
			return same(v, recv, s, s), nil
		}
		return v.ASCIIBytesVal(out), nil
	}
}

// lIdentity is toString and valueOf: the receiver's text, the receiver
// itself when it is a string.
// textOnly names the String methods whose bodies read only the
// receiver's text, ignore every argument, and never throw.
var textOnly = map[string]bool{
	"toLowerCase": true, "toUpperCase": true,
	"toLocaleLowerCase": true, "toLocaleUpperCase": true,
	"trim": true, "trimStart": true, "trimLeft": true, "trimEnd": true, "trimRight": true,
	"isWellFormed": true, "toWellFormed": true,
}

// textFast returns a textOnly body as a FastFn for a string receiver,
// whose text reads without calling JavaScript or throwing and spends no
// fuel, as strMethod reads it; any other receiver declines to the host
// function. toString and valueOf return a string receiver itself, so
// lIdentityFast answers them without reading its text.
//
//go:noinline
func textFast(body strBody) jsvm.FastFn {
	return func(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
		// Read a string receiver's text and run the body over it.
		if this.Kind != jsvm.KindStr {
			return false
		}
		s, err := ltext(v, this)
		if err != nil {
			return false
		}
		r, err := body(v, jsvm.Conversions{}, this, s, args)
		if err != nil {
			return false
		}
		*out = r
		return true
	}
}

// lIdentityFast answers toString and valueOf on a string receiver, which
// is its own result; any other receiver declines to lIdentity's method.
func lIdentityFast(_ *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, out *jsvm.Value) bool {
	if this.Kind != jsvm.KindStr {
		return false
	}
	*out = this
	return true
}

func lIdentity(v *jsvm.Vm, _ jsvm.Conversions, recv jsvm.Value, s string, _ []jsvm.Value) (jsvm.Value, error) {
	return same(v, recv, s, s), nil
}

// ---------- constructor and static methods ----------

// lStringFast answers String called on a string or number, writing the
// result to out as lStringCtor would; every other call declines and runs
// lStringCtor. Fast runs only from a call instruction, so new String never
// reaches it.
func lStringFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	// Convert only the kinds that need no call and cannot throw.
	switch a := jsvm.Arg(args, 0); a.Kind {
	case jsvm.KindStr:
		*out = a
	case jsvm.KindNum:
		*out = v.NumberStringVal(a.Num)
	default:
		return false
	}
	return true
}

// lStringCtor is String: a call converts its argument to a string, and
// new String makes a wrapper object of that in standard JavaScript and throws
// otherwise, as in psychoscript.
func lStringCtor(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// A construct call leaves this uninitialized.
	if this.Kind != jsvm.KindUninit {
		return stringOf(v, args)
	}
	if !v.Standard() {
		return jsvm.UndefVal(), v.ThrowTypeError("new String(...) is not supported; call String(...) without new instead.")
	}
	if jsvm.Arg(args, 0).Kind == jsvm.KindSym {
		return jsvm.UndefVal(), v.ThrowTypeError("Cannot convert a symbol to a string")
	}
	s, err := stringOf(v, args)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	return v.Wrap(s), nil
}

// stringOf converts String's argument to a string.
func stringOf(v *jsvm.Vm, args []jsvm.Value) (jsvm.Value, error) {
	if len(args) == 0 {
		return v.StrVal(""), nil
	}

	// A string is its own result, without a new table slot. Any other
	// primitive converts directly: WithPrimitives would leave it unchanged
	// and spend nothing, so skip its list and closure.
	switch a := args[0]; a.Kind {
	case jsvm.KindStr:
		return a, nil
	case jsvm.KindObj:
	case jsvm.KindNum:
		// A number formats straight into the string table's text block.
		return v.NumberStringVal(a.Num), nil
	case jsvm.KindUndef, jsvm.KindNull, jsvm.KindBool, jsvm.KindBig:
		// These convert to ASCII text, so the result records its length
		// now and a later length read does not scan it.
		s, err := v.ToString(a)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		return v.ASCIIStringVal(s), nil
	default:
		s, err := v.ToString(a)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		return v.StrVal(s), nil
	}

	// Convert an object as psychoscript's string_ctor does: one conversion
	// list. WithPrimitives copies it before converting, so the constructor
	// can borrow args.
	return v.WithPrimitives([]jsvm.Hint{jsvm.HintString}, args[:1], false, func(p []jsvm.Value) (jsvm.Value, error) {
		s, err := v.ToString(p[0])
		return v.StrVal(s), err
	})
}

func lFromCharCode(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// One unit reuses the VM's shared one-character strings without
	// allocating. An ASCII unit copies its prebuilt Value from the table
	// here, one 16 byte store the caller's load of the result forwards from.
	if len(args) == 1 && args[0].Kind == jsvm.KindNum {
		c := uint16(value.ToUint32(args[0].Num) & codeUnitMask)
		if t := v.CharVals; int(c) < len(t) {
			return t[c], nil
		}
		return v.CharStr(c), nil
	}

	// Several units are encoded together so adjacent surrogates pair. Each
	// converts without consulting its own methods, as psychoscript's
	// coerceToNumber.
	us := make([]uint16, len(args))
	for i, a := range args {
		n, err := bytes.BuiltinNumber(v, a)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		us[i] = uint16(value.ToUint32(n) & codeUnitMask)
	}
	return v.StrVal(jsvm.StringFromUnits(us)), nil
}

// unitFast are the Fast hooks of the unit methods a loop calls once per
// character. Each answers a string receiver read at an integer index inside
// it, as its body would, and declines every other call to that body.
var unitFast = map[string]jsvm.FastFn{
	"charCodeAt":  lCharCodeAtFast,
	"codePointAt": lCodePointAtFast,
	"charAt":      lCharAtFast,
	"at":          lCharAtFast,
}

// unitBodyFast returns body as a FastFn for a string receiver whose
// arguments are each undefined, null, a boolean, a number or a string.
// Those convert to text and numbers without calling JavaScript or
// throwing, so body does neither and spends no fuel, as on unitMethod's
// live path; a symbol, BigInt or object argument declines to the host
// function, whose conversion may call or throw. The bodies' only errors
// are those conversions, so err is never set here; were it set, the call
// declines and the host function reports it.
//
//go:noinline
func unitBodyFast(body unitBody) jsvm.FastFn {
	return func(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
		// Decline any receiver or argument that would convert.
		if this.Kind != jsvm.KindStr {
			return false
		}
		for _, a := range args {
			switch a.Kind {
			case jsvm.KindUndef, jsvm.KindNull, jsvm.KindBool, jsvm.KindNum, jsvm.KindStr:
			default:
				return false
			}
		}

		// Run the body over the receiver read live.
		r, err := body(v, recvView(v, this), args)
		if err != nil {
			return false
		}
		*out = r
		return true
	}
}

// fastUnit returns the code unit of string receiver this at the first
// argument, when that is a number naming an integer index inside the
// string; ok is false for anything else, which the method's body decides.
func fastUnit(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value) (u uint16, ok bool) {
	if this.Kind != jsvm.KindStr || len(args) == 0 || args[0].Kind != jsvm.KindNum {
		return 0, false
	}
	i, ok := jsvm.FastIndex(args[0].Num)
	if !ok {
		return 0, false
	}
	return v.Atoms.UnitAt(this.Str(), i)
}

// lCharCodeAtFast answers charCodeAt with the unit fastUnit reads.
func lCharCodeAtFast(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	u, ok := fastUnit(v, this, args)
	if ok {
		*out = jsvm.NumVal(float64(u))
	}
	return ok
}

// lCodePointAtFast answers codePointAt with the unit fastUnit reads when it
// is not a surrogate, which may pair with the next unit.
func lCodePointAtFast(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	u, ok := fastUnit(v, this, args)
	if !ok || (u >= 0xD800 && u <= 0xDFFF) {
		return false
	}
	*out = jsvm.NumVal(float64(u))
	return true
}

// lCharAtFast answers charAt and at, which agree on an index inside the
// string, with the VM's shared one unit string of an ASCII unit; any other
// unit makes a new string, which the body does.
func lCharAtFast(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	u, ok := fastUnit(v, this, args)
	if !ok || int(u) >= len(v.CharVals) {
		return false
	}
	*out = v.CharVals[u]
	return true
}

// lFromCharCodeFast answers String.fromCharCode of one number naming a unit
// the VM's prebuilt one-character strings hold, writing that string to out;
// any other call declines and runs lFromCharCode.
func lFromCharCodeFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	// Decline anything but one number argument.
	if len(args) != 1 || args[0].Kind != jsvm.KindNum {
		return false
	}

	// Copy the unit's prebuilt string, when the table has one.
	c := value.ToUint32(args[0].Num) & codeUnitMask
	t := v.CharVals
	if int(c) >= len(t) {
		return false
	}
	*out = t[c]
	return true
}

func lFromCodePoint(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Each argument converts without consulting its own methods, and a
	// surrogate is no code point, as psychoscript's char::from_u32; standard
	// JavaScript takes one.
	standard := v.GlobalObj != jsvm.NoID
	buf := make([]byte, 0, len(args))
	for _, a := range args {
		n, err := bytes.BuiltinNumber(v, a)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		if n != math.Trunc(n) || n < 0 || n > maxCodePoint || (!standard && n >= 0xd800 && n < 0xe000) {
			return jsvm.UndefVal(), v.ThrowRangeError("Arguments contain a value that is out of range of code points")
		}
		buf = appendWTF8(buf, rune(n))
	}
	return lnewStr(v, string(buf))
}

// lRaw implements String.raw: the template's raw literals, each but the last
// followed by its substitution.
func lRaw(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Read the template's raw property; a namespace has none, and a string
	// raw reads its code units, as other array-likes.
	template := jsvm.Arg(args, 0)
	if template.Kind != jsvm.KindObj || v.IsNamespace(template) {
		return jsvm.UndefVal(), v.ThrowTypeError("String.raw expects a template object with a raw array.")
	}
	raw, err := v.Get(template.Obj(), v.Atoms.Intern("raw"))
	if err != nil {
		return jsvm.UndefVal(), err
	}
	if raw.Kind == jsvm.KindStr {
		text, _ := ltext(v, raw)
		us := units(text)
		items := v.NewItems(len(us))
		for i, u := range us {
			items[i] = lstr(v, unitString(u))
		}
		raw = v.NewArray(items)
	}
	if raw.Kind != jsvm.KindObj {
		return jsvm.UndefVal(), v.ThrowTypeError("String.raw expects a template object with a raw array.")
	}

	// Read the length of the raw array, capped at the maximum array length.
	lenVal, err := v.Get(raw.Obj(), v.Names.Length)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	n, err := v.ToNumber(lenVal)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	count := math.Max(jsvm.ToInteger(n), 0)
	if count > float64(v.MaxArrayLength()) {
		return jsvm.UndefVal(), v.ThrowRangeError("Invalid array length")
	}

	// Read every raw string, each but the last followed by its substitution,
	// before converting any part: psychoscript reads the template's getters
	// ahead (raw_parts under reading), so they run before any toString.
	parts := make([]jsvm.Value, 0, 2*int(count))
	for i := 0; i < int(count); i++ {
		p, err := v.Get(raw.Obj(), v.Atoms.Intern(strconv.Itoa(i)))
		if err != nil {
			return jsvm.UndefVal(), err
		}
		parts = append(parts, p)
		if i+1 < int(count) && i+1 < len(args) {
			parts = append(parts, args[i+1])
		}
	}

	// Convert the parts as one list, then join their text. A part past the
	// maximum string length is still converted, so a later part that cannot
	// become a string fails first, as psychoscript checks the length once
	// the whole text is built; the builder stops growing at the limit.
	return v.WithPrimitives([]jsvm.Hint{jsvm.HintString}, parts, true, func(prims []jsvm.Value) (jsvm.Value, error) {
		// Append each part's text until the limit is passed.
		var b wtf8Builder
		over := false
		for _, p := range prims {
			t, err := ltext(v, p)
			if err != nil {
				return jsvm.UndefVal(), err
			}
			if !over {
				b.WriteString(t)
				over = b.Len() > DefaultMaxStringLength
			}
		}

		// Fail a text past the limit only after every part converted.
		if over {
			return jsvm.UndefVal(), v.ThrowRangeError("Invalid string length")
		}
		return lnewStr(v, b.String())
	})
}

// ---------- character access ----------

func lCharAt(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	i, err := lpos(v, args, 0)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	if u, ok := u.at(i); ok {
		return lstr(v, unitString(u)), nil
	}
	return v.StrVal(""), nil
}

func lCharCodeAt(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	i, err := lpos(v, args, 0)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	if u, ok := u.at(i); ok {
		return jsvm.NumVal(float64(u)), nil
	}
	return jsvm.NumVal(math.NaN()), nil
}

func lCodePointAt(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	// Read the unit at the index, combining a high surrogate with a following low
	// surrogate.
	i, err := lpos(v, args, 0)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	hi, ok := u.at(i)
	if !ok {
		return jsvm.UndefVal(), nil
	}
	if isHighSurrogate(hi) {
		if lo, ok := u.at(i + 1); ok && isLowSurrogate(lo) {
			return jsvm.NumVal(float64(combineSurrogates(hi, lo))), nil
		}
	}
	return jsvm.NumVal(float64(hi)), nil
}

func lAt(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	// Count a negative index from the end and return the one-unit string there, or
	// undefined.
	i, err := lpos(v, args, 0)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	if i < 0 {
		i += float64(u.len())
	}
	if u, ok := u.at(i); ok {
		return lstr(v, unitString(u)), nil
	}
	return jsvm.UndefVal(), nil
}

// ---------- searching ----------

func lIndexOf(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	// Convert the search text and position, then search from the clamped position.
	needle, err := ltext(v, jsvm.Arg(args, 0))
	if err != nil {
		return jsvm.UndefVal(), err
	}
	pos, err := lpos(v, args, 1)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	return jsvm.NumVal(float64(u.find(needle, clampIndex(pos, u.len())))), nil
}

func lLastIndexOf(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	// Convert the search text and position, default the start to the end when the
	// position is NaN, and search backwards.
	needle, err := ltext(v, jsvm.Arg(args, 0))
	if err != nil {
		return jsvm.UndefVal(), err
	}
	pos, err := lnum(v, args, 1)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	from := math.MaxInt
	if !math.IsNaN(pos) {
		from = clampIndex(jsvm.ToInteger(pos), math.MaxInt32)
	}
	return jsvm.NumVal(float64(u.rfind(needle, from))), nil
}

func lIncludes(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	// Convert the search text and position and report whether the text occurs.
	needle, err := ltext(v, jsvm.Arg(args, 0))
	if err != nil {
		return jsvm.UndefVal(), err
	}
	pos, err := lpos(v, args, 1)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	return jsvm.BoolVal(u.find(needle, clampIndex(pos, u.len())) >= 0), nil
}

func lStartsWith(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	// Convert the search text and position, then compare the prefix at the
	// position by bytes for ASCII or by UTF-16 units.
	needle, err := ltext(v, jsvm.Arg(args, 0))
	if err != nil {
		return jsvm.UndefVal(), err
	}
	pos, err := lpos(v, args, 1)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	from := clampIndex(pos, u.len())
	if u.ascii() && isASCII(needle) {
		return jsvm.BoolVal(strings.HasPrefix(u.text()[from:], needle)), nil
	}
	h, n := u.units(), units(needle)
	return jsvm.BoolVal(len(h) >= from+len(n) && slices.Equal(h[from:from+len(n)], n)), nil
}

func lEndsWith(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	// Convert the search text and the optional end position, then compare the
	// suffix ending there by bytes for ASCII or by UTF-16 units.
	needle, err := ltext(v, jsvm.Arg(args, 0))
	if err != nil {
		return jsvm.UndefVal(), err
	}
	end := u.len()
	if x := jsvm.Arg(args, 1); !isUndef(x) {
		n, err := v.ToNumber(x)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		end = clampIndex(jsvm.ToInteger(n), end)
	}
	if u.ascii() && isASCII(needle) {
		return jsvm.BoolVal(strings.HasSuffix(u.text()[:end], needle)), nil
	}
	h, n := u.units(), units(needle)
	return jsvm.BoolVal(end >= len(n) && slices.Equal(h[end-len(n):end], n)), nil
}

// ---------- extraction ----------

func lSlice(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	// Resolve the start and end bounds and slice between them.
	n := u.len()
	start, err := lrelIndex(v, jsvm.Arg(args, 0), n, 0)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	end, err := lrelIndex(v, jsvm.Arg(args, 1), n, n)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	if u.whole(start, end, n) {
		return jsvm.StrValue(u.id), nil
	}
	return u.sliceVal(v, start, end), nil
}

func lSubstring(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	// Clamp the start and the optional end, then slice between the lower and the
	// higher of them.
	n := u.len()
	a, err := lpos(v, args, 0)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	start, end := clampIndex(a, n), n
	if x := jsvm.Arg(args, 1); !isUndef(x) {
		b, err := v.ToNumber(x)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		end = clampIndex(jsvm.ToInteger(b), n)
	}
	if u.whole(min(start, end), max(start, end), n) {
		return jsvm.StrValue(u.id), nil
	}
	return u.sliceVal(v, min(start, end), max(start, end)), nil
}

func lSubstr(v *jsvm.Vm, u unitView, args []jsvm.Value) (jsvm.Value, error) {
	// Resolve the start, clamp the optional count, and slice that many units.
	n := u.len()
	start, err := lrelIndex(v, jsvm.Arg(args, 0), n, 0)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	count := n
	if x := jsvm.Arg(args, 1); !isUndef(x) {
		c, err := v.ToNumber(x)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		count = clampIndex(jsvm.ToInteger(c), n)
	}
	if u.whole(start, min(start+count, n), n) {
		return jsvm.StrValue(u.id), nil
	}
	return u.sliceVal(v, start, min(start+count, n)), nil
}

// lConcat joins s and its arguments' texts with no length cap, as
// psychoscript's s_concat (string.rs 1431) does: only +, += and templates
// throw past MAX_STRING_LEN.
func lConcat(v *jsvm.Vm, _ jsvm.Conversions, _ jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, s)
	for _, a := range args {
		t, err := ltext(v, a)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		parts = append(parts, t)
	}
	return lstr(v, joinStrings(parts...)), nil
}

// ---------- padding and repetition ----------

// lPad returns the body of padStart or padEnd.
//
//go:noinline
func lPad(atStart bool) strBody {
	return func(v *jsvm.Vm, _ jsvm.Conversions, recv jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
		// Read the target length and the fill text, defaulting to a space.
		target, err := lpos(v, args, 0)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		fill := " "
		if x := jsvm.Arg(args, 1); !isUndef(x) {
			if fill, err = ltext(v, x); err != nil {
				return jsvm.UndefVal(), err
			}
		}

		// Return the string unchanged when no padding is needed, and refuse a
		// target past the maximum string length.
		n := len16(s)
		if target <= float64(n) || fill == "" {
			return same(v, recv, s, s), nil
		}
		if target > float64(DefaultMaxStringLength) {
			return jsvm.UndefVal(), v.ThrowRangeError("Invalid string length")
		}

		// An ASCII fill is its own units and pairs with nothing at the seam,
		// so the result is one buffer of s and the fill bytes repeated,
		// doubling the copied run until it covers the padding.
		need := int(target) - n
		if isASCII(fill) {
			b := make([]byte, need+len(s))
			pad, rest := b[:need], b[need:]
			if !atStart {
				rest, pad = b[:len(s)], b[len(s):]
			}
			copy(rest, s)
			for done := copy(pad, fill); done < need; {
				done += copy(pad[done:], pad[:done])
			}
			out := unsafe.String(&b[0], len(b))
			if isASCII(s) {
				return v.ASCIIStringVal(out), nil
			}
			return lstr(v, out), nil
		}

		// Otherwise build the padding by repeating the fill units and place
		// it before or after the string.
		fillUnits := units(fill)
		var padding wtf8Builder
		for i := 0; i < need; i++ {
			padding.WriteUnit(fillUnits[i%len(fillUnits)])
		}
		if atStart {
			return lstr(v, joinStrings(padding.String(), s)), nil
		}
		return lstr(v, joinStrings(s, padding.String())), nil
	}
}

func lRepeat(v *jsvm.Vm, _ jsvm.Conversions, _ jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
	// Read the repeat count.
	n, err := lnum(v, args, 0)
	if err != nil {
		return jsvm.UndefVal(), err
	}

	// psychoscript refuses NaN (so an omitted count) as well as negative and
	// infinite counts.
	if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
		return jsvm.UndefVal(), v.ThrowRangeError("String.repeat expects a finite non-negative count.")
	}
	n = math.Trunc(n)
	if s == "" || n == 0 {
		return v.StrVal(""), nil
	}
	if float64(len(s))*n > float64(DefaultMaxStringLength) {
		return jsvm.UndefVal(), v.ThrowRangeError("Invalid string length")
	}
	if !containsSurrogate(s) {
		return lstr(v, strings.Repeat(s, int(n))), nil
	}

	// A lone low surrogate at the start may pair with a lone high surrogate at
	// the end of the copy before it.
	var b wtf8Builder
	for i := 0; i < int(n); i++ {
		b.WriteString(s)
	}
	return lstr(v, b.String()), nil
}

// ---------- split ----------

func lSplit(v *jsvm.Vm, _ jsvm.Conversions, recv jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
	// Read the separator and limit, hand a RegExp separator to liveRegExpSplit,
	// and answer an undefined separator directly.
	sepArg, limArg := jsvm.Arg(args, 0), jsvm.Arg(args, 1)
	lim := uint32(math.MaxUint32)
	if !isUndef(limArg) {
		n, err := v.ToNumber(limArg)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		lim = value.ToUint32(n)
	}
	if re, ok := asLiveRegExp(v, sepArg); ok {
		return liveRegExpSplit(v, recv, s, re, lim)
	}
	if isUndef(sepArg) {
		if lim == 0 {
			return v.NewArray(nil), nil
		}
		return v.NewArray([]jsvm.Value{same(v, recv, s, s)}), nil
	}

	// Convert the separator and split it out, by code unit for an empty separator
	// or lone surrogates and by byte search otherwise, up to the limit. Collecting
	// one piece past the array cap is enough to know the result is too long, as
	// the reference's split fails on the piece that would pass it.
	sep, err := ltext(v, sepArg)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	maxLen := v.MaxArrayLength()
	limit := int(min(uint64(lim), uint64(maxLen)+1))

	// A few pieces collect in a buffer on the stack, so a short split
	// allocates only the array's items.
	var small [8]string
	pieces := small[:0]
	switch {
	case lim == 0:
	case sep == "":
		us := units(s)
		pieces = make([]string, 0, min(limit, len(us)))
		for _, u := range us[:min(limit, len(us))] {
			pieces = append(pieces, unitString(u))
		}
	case containsSurrogate(s) || containsSurrogate(sep):
		// A separator can cut a pair, so text with lone surrogates splits by code units.
		pieces = splitUnits(units(s), units(sep), limit)
	default:
		for from := 0; len(pieces) < limit; {
			at := strings.Index(s[from:], sep)
			if at < 0 {
				pieces = append(pieces, s[from:])
				break
			}
			pieces = append(pieces, s[from:from+at])
			from += at + len(sep)
		}
	}

	// Refuse more pieces than an array holds, then wrap them in an array of strings.
	if len(pieces) > maxLen {
		return jsvm.UndefVal(), v.ThrowRangeError("Invalid array length")
	}
	return v.NewArray(splitItems(v, recv, s, pieces)), nil
}

// splitItems returns the string values of split's pieces of s, the receiver
// recv's text. Every piece of ASCII text is ASCII, so one scan of s stores
// each piece as measured ASCII, sparing it the two mark scans and a later
// length read's count; other text takes lstr per piece. A piece that is
// all of s is recv itself, as psychoscript returns its receiver's StrId.
func splitItems(v *jsvm.Vm, recv jsvm.Value, s string, pieces []string) []jsvm.Value {
	items := v.NewItems(len(pieces))
	asc := len(pieces) > 1 && isASCII(s)
	for i, p := range pieces {
		switch {
		case owns(recv, s, p):
			items[i] = recv
		case asc:
			items[i] = jsvm.StrValue(v.ASCIIStr(p))
		default:
			items[i] = lstr(v, p)
		}
	}
	return items
}

// ---------- replace ----------

// lReplace returns the body of replace or replaceAll. Its lists converted
// the pattern unless a RegExp, and the replacement unless a callback.
//
//go:noinline
func lReplace(all bool) strBody {
	name := "replace"
	if all {
		name = "replaceAll"
	}
	return func(v *jsvm.Vm, c jsvm.Conversions, recv jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
		// Refuse a function callback sites don't admit, then hand a RegExp
		// pattern to liveRegExpReplace, otherwise read the pattern's text.
		patArg, rep := jsvm.Arg(args, 0), jsvm.Arg(args, 1)
		callable := v.SupportedCallback(rep)
		if !callable && v.TypeOf(rep) == "function" {
			return jsvm.UndefVal(), v.ThrowTypeError(fmt.Sprintf(
				"String.%s cannot use this callable as a replacer; wrap it in an arrow function, e.g. (match) => fn(match).", name))
		}
		if re, ok := asLiveRegExp(v, patArg); ok {
			return liveRegExpReplace(v, c, recv, s, re, rep, callable, all)
		}
		pat, err := ltext(v, patArg)
		if err != nil {
			return jsvm.UndefVal(), err
		}

		// Read the template text and find the match positions. A callback
		// hands the matches to the reference's prelude replaceWith, which
		// returns the string unchanged when none match.
		template := ""
		if !callable {
			if template, err = ltext(v, rep); err != nil {
				return jsvm.UndefVal(), err
			}
		}

		// An ASCII subject and template splice as bytes, a short result on
		// the stack and copied into the string table's text block.
		if !callable && isASCII(s) && isASCII(template) {
			var buf [64]byte
			switch out, res := appendReplaceText(buf[:0], s, pat, template, all, DefaultMaxStringLength); res {
			case replaceNone:
				return same(v, recv, s, s), nil
			case replaceTooLong:
				return jsvm.UndefVal(), v.ThrowRangeError(fmt.Sprintf("String.%s result is too long.", name))
			default:
				return v.BytesVal(out), nil
			}
		}
		subject, needle := units(s), units(pat)
		positions := matchPositions(subject, needle, all)
		if callable {
			c.Handoff(v)
		}
		if len(positions) == 0 {
			if callable {
				v.BytecodeBuiltin()
			}
			return same(v, recv, s, s), nil
		}
		if callable {
			return replaceWith(v, rep, lstr(v, pat), same(v, recv, s, s), subject, needle, positions)
		}

		// Rebuild the string from the gaps and the expanded templates,
		// enforcing the maximum string length.
		tmpl := units(template)
		var out []uint16
		last := 0
		for _, pos := range positions {
			out = append(out, subject[last:pos]...)
			out = expandReplacement(out, tmpl, needle, pos, subject)
			if len(out) > DefaultMaxStringLength {
				return jsvm.UndefVal(), v.ThrowRangeError(fmt.Sprintf("String.%s result is too long.", name))
			}
			last = pos + len(needle)
		}
		out = append(out, subject[last:]...)
		return v.StrVal(jsvm.StringFromUnits(out)), nil
	}
}

// replaceWith replaces each of the string matches at positions with what
// the callback rep returns for it, as psychoscript's replace_with_step: a
// counted call, the result as text, then fifty and a back edge per match,
// and a bytecode built-in at the end.
func replaceWith(v *jsvm.Vm, rep, patVal, sVal jsvm.Value, subject, needle []uint16, positions []int) (jsvm.Value, error) {
	// Call the callback for each match between its gaps.
	var out []uint16
	last := 0
	run := v.PrepareCallback(rep)
	defer run.Release()
	for _, pos := range positions {
		out = append(out, subject[last:pos]...)
		r, err := run.Invoke(jsvm.UndefVal(), []jsvm.Value{patVal, jsvm.NumVal(float64(pos)), sVal})
		if err != nil {
			return jsvm.UndefVal(), err
		}
		text, err := ltext(v, r)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		v.Fuel(jsvm.NativeFuel)
		v.FuelStep()
		out = append(out, units(text)...)
		last = pos + len(needle)
	}

	// Append the tail and end as a bytecode built-in.
	out = append(out, subject[last:]...)
	v.BytecodeBuiltin()
	return v.StrVal(jsvm.StringFromUnits(out)), nil
}

// ---------- locale and Unicode ----------

func lNormalize(v *jsvm.Vm, _ jsvm.Conversions, recv jsvm.Value, s string, args []jsvm.Value) (jsvm.Value, error) {
	// Default the form to NFC, reject an unknown form name, and normalize.
	name := "NFC"
	if x := jsvm.Arg(args, 0); !isUndef(x) {
		var err error
		if name, err = ltext(v, x); err != nil {
			return jsvm.UndefVal(), err
		}
	}
	form, ok := parseNormalForm(name)
	if !ok {
		return jsvm.UndefVal(), v.ThrowRangeError(fmt.Sprintf(
			"String.normalize expects the form \"NFC\", \"NFD\", \"NFKC\", or \"NFKD\" (got %s).", quoteString(name)))
	}

	// Text that normalizing leaves equal is the receiver, as the
	// reference's normalize compares its result (string.rs 1621, 1625).
	out := normalize(s, form)
	if out == s {
		out = s
	}
	return same(v, recv, s, out), nil
}
