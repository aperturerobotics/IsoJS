package strbuiltin

import (
	"errors"
	"math"
	"testing"
)

// call invokes the method name of receiver with args.
func call(t *testing.T, vm *VM, receiver Value, name string, args ...Value) Value {
	t.Helper()
	v, err := callMethod(vm, receiver, name, args...)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

// callMethod looks up name on receiver and calls it, returning any error.
func callMethod(vm *VM, receiver Value, name string, args ...Value) (Value, error) {
	fn, err := vm.Get(receiver, Key(name))
	if err != nil {
		return Undefined(), err
	}
	return vm.Call(fn, receiver, args...)
}

// callWith calls the method name found on holder with an arbitrary receiver.
func callWith(vm *VM, holder Value, name string, this Value, args ...Value) (Value, error) {
	fn, err := vm.Get(holder, Key(name))
	if err != nil {
		return Undefined(), err
	}
	return vm.Call(fn, this, args...)
}

// protoCall calls String.prototype[name] with an arbitrary receiver.
func protoCall(t *testing.T, vm *VM, this Value, name string, args ...Value) Value {
	t.Helper()
	v, err := callWith(vm, ObjectValue(vm.Realm.StringProto), name, this, args...)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

// wantError fails unless err is a JSError named name.
func wantError(t *testing.T, err error, name, what string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: no error, want %s", what, name)
		return
	}
	var js *JSError
	if !errors.As(err, &js) || js.Name != name {
		t.Errorf("%s: error %v, want %s", what, err, name)
	}
}

// callError calls the method name of receiver and checks that it throws an error named name.
func callError(t *testing.T, vm *VM, receiver Value, name, errName string, args ...Value) {
	t.Helper()
	_, err := callMethod(vm, receiver, name, args...)
	wantError(t, err, errName, name)
}

func newSetupVM() *VM {
	vm := NewVM()
	Setup(vm)
	return vm
}

// str is shorthand for a string value.
func str(s string) Value { return StringValue(s) }

// num is shorthand for a number value.
func num(n float64) Value { return NumberValue(n) }

// wtf builds a string from UTF-16 code units, which may include lone surrogates.
func wtf(us ...uint16) string { return fromUnits(us) }

// wantStr fails unless v is the string want.
func wantStr(t *testing.T, v Value, want, what string) {
	t.Helper()
	if v.Kind != KindStr || v.Str != want {
		t.Errorf("%s = %#v, want %q", what, v, want)
	}
}

// sameValue is ECMAScript SameValue for numbers: NaN equals NaN and +0 differs from -0.
func sameValue(a, b float64) bool {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.IsNaN(a) && math.IsNaN(b)
	}
	return a == b && math.Signbit(a) == math.Signbit(b)
}

// wantNum fails unless v is a number that is SameValue to want.
func wantNum(t *testing.T, v Value, want float64, what string) {
	t.Helper()
	if v.Kind != KindNum || !sameValue(v.Num, want) {
		t.Errorf("%s = %#v, want %v", what, v, want)
	}
}

// wantBool fails unless v is the boolean want.
func wantBool(t *testing.T, v Value, want bool, what string) {
	t.Helper()
	if v.Kind != KindBool || v.Bool != want {
		t.Errorf("%s = %#v, want %v", what, v, want)
	}
}

// stringsOf returns the items of an array whose items are strings; undefined items read as "<undefined>".
func stringsOf(t *testing.T, vm *VM, v Value) []string {
	t.Helper()
	o := vm.objectOf(v)
	if o == nil || o.Kind != ObjArray {
		t.Fatalf("not an array: %#v", v)
	}
	out := make([]string, len(o.Items))
	for i, item := range o.Items {
		switch item.Kind {
		case KindStr:
			out[i] = item.Str
		case KindUndef:
			out[i] = "<undefined>"
		default:
			t.Fatalf("item %d is not a string: %#v", i, item)
		}
	}
	return out
}

// wantStrings fails unless v is an array of exactly want.
func wantStrings(t *testing.T, vm *VM, v Value, want []string, what string) {
	t.Helper()
	got := stringsOf(t, vm, v)
	if len(got) != len(want) {
		t.Errorf("%s = %q, want %q", what, got, want)
		return
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("%s = %q, want %q", what, got, want)
			return
		}
	}
}

// constFn returns a native function that always returns v.
func constFn(vm *VM, v Value) Value {
	return vm.NewFunction("f", 0, func(*VM, Value, []Value, ObjID) (Value, error) { return v, nil })
}

// objectWith returns a plain object whose named methods return the given values.
func objectWith(vm *VM, methods map[string]Value) Value {
	id := vm.NewObject()
	for name, v := range methods {
		vm.Define(id, Key(name), constFn(vm, v))
	}
	return ObjectValue(id)
}

// mustRegExp compiles a RegExp value.
func mustRegExp(t *testing.T, vm *VM, pattern, flags string) Value {
	t.Helper()
	re, err := vm.NewRegExp(pattern, flags)
	if err != nil {
		t.Fatalf("NewRegExp(%q, %q): %v", pattern, flags, err)
	}
	return re
}

func TestStringMethods(t *testing.T) {
	vm := newSetupVM()
	s := StringValue("Hello, World")
	cases := []struct {
		name string
		args []Value
		want string
	}{
		{"slice", []Value{NumberValue(-5)}, "World"},
		{"substring", []Value{NumberValue(5), NumberValue(0)}, "Hello"},
		{"substr", []Value{NumberValue(7), NumberValue(3)}, "Wor"},
		{"toUpperCase", nil, "HELLO, WORLD"},
		{"padStart", []Value{NumberValue(15), StringValue("ab")}, "abaHello, World"},
		{"repeat", []Value{NumberValue(2)}, "Hello, WorldHello, World"},
		{"replace", []Value{StringValue("o"), StringValue("[$&]")}, "Hell[o], World"},
		{"replaceAll", []Value{StringValue("o"), StringValue("0")}, "Hell0, W0rld"},
		{"charAt", []Value{NumberValue(1)}, "e"},
		{"at", []Value{NumberValue(-1)}, "d"},
		{"concat", []Value{StringValue("!"), NumberValue(1)}, "Hello, World!1"},
	}
	for _, c := range cases {
		if got := call(t, vm, s, c.name, c.args...); got.Kind != KindStr || got.Str != c.want {
			t.Errorf("%s = %#v, want %q", c.name, got, c.want)
		}
	}
	if got := call(t, vm, s, "indexOf", StringValue("o"), NumberValue(5)); got.Num != 8 {
		t.Errorf("indexOf = %v", got.Num)
	}
	if got := call(t, vm, s, "lastIndexOf", StringValue("o")); got.Num != 8 {
		t.Errorf("lastIndexOf = %v", got.Num)
	}
	if got := call(t, vm, s, "endsWith", StringValue("Hello"), NumberValue(5)); !got.Bool {
		t.Errorf("endsWith = false")
	}
	parts := call(t, vm, StringValue("a,b,c"), "split", StringValue(","), NumberValue(2))
	if n, _ := vm.Get(parts, Key("length")); n.Num != 2 {
		t.Errorf("split length = %v", n.Num)
	}
	if got := call(t, vm, StringValue("\U0001F600"), "codePointAt", NumberValue(0)); got.Num != 0x1F600 {
		t.Errorf("codePointAt = %v", got.Num)
	}
	if got := call(t, vm, StringValue("a"), "localeCompare", StringValue("b")); got.Num != -1 {
		t.Errorf("localeCompare = %v", got.Num)
	}
}

func TestStringRegExp(t *testing.T) {
	vm := newSetupVM()
	re, err := vm.NewRegExp("(\\d+)", "g")
	if err != nil {
		t.Fatal(err)
	}
	got := call(t, vm, StringValue("a1b22c333"), "replace", re, StringValue("<$1>"))
	if got.Str != "a<1>b<22>c<333>" {
		t.Errorf("replace = %q", got.Str)
	}
	parts := call(t, vm, StringValue("a1b22c"), "split", re)
	if n, _ := vm.Get(parts, Key("length")); n.Num != 5 {
		t.Errorf("split length = %v", n.Num)
	}
}

func TestStringConstructor(t *testing.T) {
	vm := newSetupVM()
	ctor := vm.Globals["String"]
	conv := func(args ...Value) Value {
		t.Helper()
		v, err := vm.Call(ctor, Undefined(), args...)
		if err != nil {
			t.Fatalf("String(%v): %v", args, err)
		}
		return v
	}
	wantStr(t, conv(), "", "String()")
	wantStr(t, conv(Undefined()), "undefined", "String(undefined)")
	wantStr(t, conv(Null()), "null", "String(null)")
	wantStr(t, conv(BoolValue(true)), "true", "String(true)")
	wantStr(t, conv(num(math.Copysign(0, -1))), "0", "String(-0)")
	wantStr(t, conv(num(1e21)), "1e+21", "String(1e21)")
	wantStr(t, conv(num(math.NaN())), "NaN", "String(NaN)")
	wantStr(t, conv(SymbolValue(&Symbol{Description: "tag"})), "Symbol(tag)", "String(Symbol)")
	wantStr(t, conv(vm.NewArray([]Value{num(1), str("a")})), "1,a", "String([1, 'a'])")

	obj := objectWith(vm, map[string]Value{"toString": str("custom"), "valueOf": num(42)})
	wantStr(t, conv(obj), "custom", "String(object with toString)")
	onlyValueOf := objectWith(vm, map[string]Value{"toString": ObjectValue(vm.NewObject()), "valueOf": num(42)})
	wantStr(t, conv(onlyValueOf), "42", "String(object whose toString returns an object)")
	prim := ObjectValue(vm.NewObject())
	vm.Define(prim.Obj, SymKey(SymbolToPrimitive), constFn(vm, str("prim")))
	wantStr(t, conv(prim), "prim", "String(object with Symbol.toPrimitive)")

	_, err := vm.Construct(ctor, str("x"))
	wantError(t, err, TypeErrorName, "new String")
	bad := objectWith(vm, map[string]Value{"toString": ObjectValue(vm.NewObject()), "valueOf": ObjectValue(vm.NewObject())})
	_, err = vm.Call(ctor, Undefined(), bad)
	wantError(t, err, TypeErrorName, "String(unconvertible object)")
}

func TestStringFromCharCodeAndCodePoint(t *testing.T) {
	vm := newSetupVM()
	ctor := vm.Globals["String"]
	wantStr(t, call(t, vm, ctor, "fromCharCode"), "", "fromCharCode()")
	wantStr(t, call(t, vm, ctor, "fromCharCode", num(72), num(105)), "Hi", "fromCharCode(72, 105)")
	wantStr(t, call(t, vm, ctor, "fromCharCode", num(0x10041)), "A", "fromCharCode wraps to 16 bits")
	wantStr(t, call(t, vm, ctor, "fromCharCode", num(-1)), "\uFFFF", "fromCharCode(-1)")
	wantStr(t, call(t, vm, ctor, "fromCharCode", str("65"), num(66.9)), "AB", "fromCharCode converts")
	wantStr(t, call(t, vm, ctor, "fromCharCode", num(0xD83D), num(0xDE00)), "\U0001F600", "fromCharCode pair")
	wantStr(t, call(t, vm, ctor, "fromCharCode", num(0xD800)), wtf(0xD800), "fromCharCode lone surrogate")

	wantStr(t, call(t, vm, ctor, "fromCodePoint"), "", "fromCodePoint()")
	wantStr(t, call(t, vm, ctor, "fromCodePoint", num(0x1F600), num(97)), "\U0001F600a", "fromCodePoint astral")
	wantStr(t, call(t, vm, ctor, "fromCodePoint", str("0x41")), "A", "fromCodePoint string")
	wantStr(t, call(t, vm, ctor, "fromCodePoint", num(0x10FFFF)), "\U0010FFFF", "fromCodePoint max")
	wantStr(t, call(t, vm, ctor, "fromCodePoint", num(0xDC00)), wtf(0xDC00), "fromCodePoint lone surrogate")
	for _, bad := range []Value{num(-1), num(1.5), num(0x110000), num(math.Inf(1)), num(math.NaN()), str("x"), Undefined()} {
		callError(t, vm, ctor, "fromCodePoint", RangeErrorName, bad)
	}
}

func TestStringRaw(t *testing.T) {
	vm := newSetupVM()
	ctor := vm.Globals["String"]
	template := func(raw Value) Value {
		id := vm.NewObject()
		vm.Define(id, Key("raw"), raw)
		return ObjectValue(id)
	}
	tpl := template(vm.NewArray([]Value{str("a"), str("\\n"), str("c")}))
	wantStr(t, call(t, vm, ctor, "raw", tpl, num(1), num(2)), "a1\\n2c", "raw with substitutions")
	wantStr(t, call(t, vm, ctor, "raw", tpl, num(1)), "a1\\nc", "raw with too few substitutions")
	wantStr(t, call(t, vm, ctor, "raw", tpl, num(1), num(2), num(3)), "a1\\n2c", "raw with extra substitutions")
	wantStr(t, call(t, vm, ctor, "raw", template(vm.NewArray(nil)), num(1)), "", "raw of empty template")
	wantStr(t, call(t, vm, ctor, "raw", template(str("xyz")), str("-"), str("+")), "x-y+z", "raw as a string")
	obj := objectWith(vm, map[string]Value{"toString": str("S")})
	wantStr(t, call(t, vm, ctor, "raw", tpl, obj, Null()), "aS\\nnullc", "raw converts substitutions")

	callError(t, vm, ctor, "raw", TypeErrorName)
	callError(t, vm, ctor, "raw", TypeErrorName, Undefined())
	callError(t, vm, ctor, "raw", TypeErrorName, Null())
	callError(t, vm, ctor, "raw", TypeErrorName, str("abc"))
	callError(t, vm, ctor, "raw", TypeErrorName, ObjectValue(vm.NewObject()))
	callError(t, vm, ctor, "raw", TypeErrorName, template(Null()))
}

func TestStringToStringAndValueOf(t *testing.T) {
	vm := newSetupVM()
	proto := ObjectValue(vm.Realm.StringProto)
	for _, name := range []string{"toString", "valueOf"} {
		wantStr(t, call(t, vm, str("abc"), name), "abc", name)
		for _, this := range []Value{Undefined(), Null()} {
			_, err := callWith(vm, proto, name, this)
			wantError(t, err, TypeErrorName, name+" on nullish")
		}
	}
}

func TestStringCase(t *testing.T) {
	vm := newSetupVM()
	cases := []struct{ in, lower, upper string }{
		{"Hello, World", "hello, world", "HELLO, WORLD"},
		{"", "", ""},
		{"stra\u00DFe", "stra\u00DFe", "STRASSE"},
		// Final sigma lowers to \u03C2 at the end of a word and to \u03C3 elsewhere.
		{"\u038C\u03A3\u039F\u03A3", "\u03CC\u03C3\u03BF\u03C2", "\u038C\u03A3\u039F\u03A3"},
		{"\u0391\u03A3.", "\u03B1\u03C2.", "\u0391\u03A3."},
		{"\u03A3", "\u03C3", "\u03A3"},
		{"\u0130", "i\u0307", "\u0130"},
		{"\uFB01", "\uFB01", "FI"},
		{"\U00010428", "\U00010428", "\U00010400"},
		{"\u0149", "\u0149", "\u02BCN"},
	}
	for _, c := range cases {
		for _, name := range []string{"toLowerCase", "toLocaleLowerCase"} {
			wantStr(t, call(t, vm, str(c.in), name), c.lower, name+"("+c.in+")")
		}
		for _, name := range []string{"toUpperCase", "toLocaleUpperCase"} {
			wantStr(t, call(t, vm, str(c.in), name), c.upper, name+"("+c.in+")")
		}
	}
	lone := wtf('a', 0xD800, 'B')
	wantStr(t, call(t, vm, str(lone), "toUpperCase"), wtf('A', 0xD800, 'B'), "toUpperCase keeps lone surrogates")
	wantStr(t, protoCall(t, vm, num(1e21), "toLowerCase"), "1e+21", "toLowerCase on a number receiver")
}

func TestStringTrim(t *testing.T) {
	vm := newSetupVM()
	ws := " \t\n\v\f\r\u00A0\u1680\u2000\u200A\u2028\u2029\u202F\u205F\u3000\uFEFF"
	in := ws + "a b" + ws
	wantStr(t, call(t, vm, str(in), "trim"), "a b", "trim")
	for _, name := range []string{"trimStart", "trimLeft"} {
		wantStr(t, call(t, vm, str(in), name), "a b"+ws, name)
	}
	for _, name := range []string{"trimEnd", "trimRight"} {
		wantStr(t, call(t, vm, str(in), name), ws+"a b", name)
	}
	// U+180E and U+200B are not whitespace.
	kept := "\u180E\u200Bx\u200B"
	wantStr(t, call(t, vm, str(kept), "trim"), kept, "trim keeps non-whitespace")
	wantStr(t, call(t, vm, str(ws), "trim"), "", "trim of whitespace")
}

func TestStringNormalize(t *testing.T) {
	vm := newSetupVM()
	cases := []struct {
		in   string
		form Value
		want string
	}{
		{"A\u030A", Undefined(), "\u00C5"},
		{"A\u030A", str("NFC"), "\u00C5"},
		{"\u00C5", str("NFD"), "A\u030A"},
		{"\uFB01", str("NFKC"), "fi"},
		{"\uFB01", str("NFC"), "\uFB01"},
		{"\u1E9B\u0323", str("NFKD"), "s\u0323\u0307"},
		{"\u1E9B\u0323", str("NFC"), "\u1E9B\u0323"},
		{"\u1E9B\u0323", str("NFKC"), "\u1E69"},
		{"\u1E9B\u0323", str("NFD"), "\u017F\u0323\u0307"},
		{"\uAC00", str("NFD"), "\u1100\u1161"},
		{"\u1100\u1161\u11A8", str("NFC"), "\uAC01"},
		{"ascii", str("NFKD"), "ascii"},
	}
	for _, c := range cases {
		wantStr(t, call(t, vm, str(c.in), "normalize", c.form), c.want, "normalize("+c.in+")")
	}
	wantStr(t, call(t, vm, str("A\u030A"), "normalize"), "\u00C5", "normalize()")
	for _, bad := range []Value{str("nfc"), str(""), str("NFX"), Null()} {
		callError(t, vm, str("a"), "normalize", RangeErrorName, bad)
	}
}

// recordingCollator is a CollatorProvider that orders by bytes and records what it was asked.
type recordingCollator struct {
	tags    []string
	options *CollatorOptions
}

func (c *recordingCollator) Compare(a, b string, tags []string) (int, error) {
	return c.CompareWithOptions(a, b, tags, nil)
}

func (c *recordingCollator) CompareWithOptions(a, b string, tags []string, options *CollatorOptions) (int, error) {
	c.tags, c.options = tags, options
	switch {
	case a < b:
		return -7, nil
	case a > b:
		return 7, nil
	}
	return 0, nil
}

func (c *recordingCollator) FormatNumber(x float64, tags []string) (string, error) {
	c.tags = tags
	if x < 0 {
		return "", errors.New("negative")
	}
	return "#" + NumberToString(x), nil
}

func TestStringLocaleCompare(t *testing.T) {
	vm := newSetupVM()
	cmp := func(a, b string, rest ...Value) Value {
		t.Helper()
		return call(t, vm, str(a), "localeCompare", append([]Value{str(b)}, rest...)...)
	}
	wantNum(t, cmp("a", "b"), -1, "a vs b")
	wantNum(t, cmp("b", "a"), 1, "b vs a")
	wantNum(t, cmp("a", "a"), 0, "a vs a")
	wantNum(t, cmp("\u00E9", "e\u0301"), 0, "canonically equivalent")
	wantNum(t, cmp("\u00E9", "f"), 1, "code unit order without a provider")
	wantNum(t, call(t, vm, str("undefined"), "localeCompare"), 0, "localeCompare()")
	wantNum(t, cmp("a", "b", str("en-US")), -1, "with a locale")
	wantNum(t, cmp("a", "b", vm.NewArray([]Value{str("de"), str("en")})), -1, "with a locale list")

	opts := func(kv ...any) Value {
		id := vm.NewObject()
		for i := 0; i < len(kv); i += 2 {
			vm.Define(id, Key(kv[i].(string)), kv[i+1].(Value))
		}
		return ObjectValue(id)
	}
	callError(t, vm, str("a"), "localeCompare", RangeErrorName, str("b"), str("en_US"))
	callError(t, vm, str("a"), "localeCompare", RangeErrorName, str("b"), str("not a tag!"))
	callError(t, vm, str("a"), "localeCompare", TypeErrorName, str("b"), Null())
	callError(t, vm, str("a"), "localeCompare", TypeErrorName, str("b"), Undefined(), Null())
	callError(t, vm, str("a"), "localeCompare", TypeErrorName, str("b"), vm.NewArray([]Value{num(1)}))
	for _, bad := range []Value{
		opts("sensitivity", str("bogus")),
		opts("caseFirst", str("both")),
		opts("usage", str("index")),
		opts("localeMatcher", str("best")),
		opts("collation", str("x")),
	} {
		callError(t, vm, str("a"), "localeCompare", RangeErrorName, str("b"), Undefined(), bad)
	}

	rec := &recordingCollator{}
	vm.Locale = rec
	wantNum(t, cmp("a", "b"), -1, "provider result is normalized")
	if rec.options != nil || rec.tags != nil {
		t.Errorf("without locales or options: tags %v, options %+v", rec.tags, rec.options)
	}
	wantNum(t, cmp("b", "a", str("en"), opts(
		"sensitivity", str("base"),
		"numeric", BoolValue(true),
		"caseFirst", str("upper"),
		"ignorePunctuation", ObjectValue(vm.NewObject()),
		"usage", str("search"),
		"collation", str("phonebk"),
	)), 1, "with options")
	o := rec.options
	switch {
	case len(rec.tags) != 1 || rec.tags[0] != "en":
		t.Errorf("tags = %v", rec.tags)
	case o == nil:
		t.Fatal("options not passed")
	case o.Sensitivity == nil || *o.Sensitivity != SensitivityBase:
		t.Errorf("sensitivity = %v", o.Sensitivity)
	case o.Numeric == nil || !*o.Numeric:
		t.Errorf("numeric = %v", o.Numeric)
	case o.CaseFirst == nil || *o.CaseFirst != CaseFirstUpper:
		t.Errorf("caseFirst = %v", o.CaseFirst)
	case !o.IgnorePunctuation:
		t.Error("ignorePunctuation = false")
	case o.Usage != UsageSearch:
		t.Errorf("usage = %v", o.Usage)
	case o.Collation == nil || *o.Collation != "phonebk":
		t.Errorf("collation = %v", o.Collation)
	}
	cmp("a", "b", Undefined(), opts("sensitivity", str("accent"), "caseFirst", str("lower")))
	if o := rec.options; o == nil || o.Sensitivity == nil || *o.Sensitivity != SensitivityAccent ||
		o.CaseFirst == nil || *o.CaseFirst != CaseFirstLower || o.Numeric != nil || o.IgnorePunctuation {
		t.Errorf("options = %+v", rec.options)
	}
}

func TestStringSplit(t *testing.T) {
	vm := newSetupVM()
	split := func(s string, args ...Value) Value {
		t.Helper()
		return call(t, vm, str(s), "split", args...)
	}
	wantStrings(t, vm, split("a,b,c", str(",")), []string{"a", "b", "c"}, "split(',')")
	wantStrings(t, vm, split("a,b,c", str(","), num(2)), []string{"a", "b"}, "split(',', 2)")
	wantStrings(t, vm, split("a,b,c", str(","), num(0)), []string{}, "split(',', 0)")
	wantStrings(t, vm, split("a,b,c", str(","), num(-1)), []string{"a", "b", "c"}, "split(',', -1)")
	wantStrings(t, vm, split("a,b,c", str(","), Undefined()), []string{"a", "b", "c"}, "split(',', undefined)")
	wantStrings(t, vm, split("a,b,c", str(","), Null()), []string{}, "split(',', null)")
	wantStrings(t, vm, split("abc", str("")), []string{"a", "b", "c"}, "split('')")
	wantStrings(t, vm, split("abc", str(""), num(2)), []string{"a", "b"}, "split('', 2)")
	wantStrings(t, vm, split("\U0001F600", str("")), []string{wtf(0xD83D), wtf(0xDE00)}, "split('') of a pair")
	wantStrings(t, vm, split("", str("")), []string{}, "''.split('')")
	wantStrings(t, vm, split("", str(",")), []string{""}, "''.split(',')")
	wantStrings(t, vm, split("abc"), []string{"abc"}, "split()")
	wantStrings(t, vm, split("abc", Undefined(), num(0)), []string{}, "split(undefined, 0)")
	wantStrings(t, vm, split("a--b--", str("--")), []string{"a", "b", ""}, "split('--')")
	wantStrings(t, vm, split("1false2", BoolValue(false)), []string{"1", "2"}, "split(false)")
	wantStrings(t, vm, split("1null2", Null()), []string{"1", "2"}, "split(null)")
	wantStrings(t, vm, split("a\u00E9,b", str(",")), []string{"a\u00E9", "b"}, "split of non-ASCII")
	lone := wtf('a', 0xD83D, 'x', 0xD83D, 'b')
	wantStrings(t, vm, split(lone, str(wtf(0xD83D))), []string{"a", "x", "b"}, "split at lone surrogates")
	wantStrings(t, vm, split(lone, str("x"), num(1)), []string{wtf('a', 0xD83D)}, "split with surrogates and limit")

	digits := mustRegExp(t, vm, "\\d", "")
	wantStrings(t, vm, split("a1b2c", digits), []string{"a", "b", "c"}, "split(/\\d/)")
	wantStrings(t, vm, split("a1b2c", digits, num(2)), []string{"a", "b"}, "split(/\\d/, 2)")
	wantStrings(t, vm, split("a1b2c", digits, num(0)), []string{}, "split(/\\d/, 0)")
	captures := mustRegExp(t, vm, "(\\d)(x)?", "")
	wantStrings(t, vm, split("a1b2xc", captures), []string{"a", "1", "<undefined>", "b", "2", "x", "c"},
		"split with captures")
	wantStrings(t, vm, split("a1b2xc", captures, num(2)), []string{"a", "1"}, "split with captures and limit")
	wantStrings(t, vm, split("abc", mustRegExp(t, vm, "", "")), []string{"a", "b", "c"}, "split(/(?:)/)")
	wantStrings(t, vm, split("", mustRegExp(t, vm, "", "")), []string{}, "''.split(/(?:)/)")
	wantStrings(t, vm, split("", digits), []string{""}, "''.split(/\\d/)")
	wantStrings(t, vm, split("\U0001F600\U0001F601", mustRegExp(t, vm, "", "u")),
		[]string{"\U0001F600", "\U0001F601"}, "split(/(?:)/u) keeps pairs")
}

func TestStringExtraction(t *testing.T) {
	vm := newSetupVM()
	s := str("Hello, World")
	nan, inf := num(math.NaN()), num(math.Inf(1))
	cases := []struct {
		name string
		args []Value
		want string
	}{
		{"slice", nil, "Hello, World"},
		{"slice", []Value{num(7)}, "World"},
		{"slice", []Value{num(-5)}, "World"},
		{"slice", []Value{num(0), num(-7)}, "Hello"},
		{"slice", []Value{num(5), num(2)}, ""},
		{"slice", []Value{num(-100), num(100)}, "Hello, World"},
		{"slice", []Value{nan, num(2)}, "He"},
		{"slice", []Value{str("1"), str("3")}, "el"},
		{"slice", []Value{num(1.9), num(3.9)}, "el"},
		{"slice", []Value{num(math.Inf(-1)), inf}, "Hello, World"},
		{"substring", []Value{num(7)}, "World"},
		{"substring", []Value{num(5), num(0)}, "Hello"},
		{"substring", []Value{num(-5), num(2)}, "He"},
		{"substring", []Value{num(2), num(100)}, "llo, World"},
		{"substring", []Value{nan, nan}, ""},
		{"substring", []Value{num(3), Undefined()}, "lo, World"},
		{"substring", nil, "Hello, World"},
		{"substr", []Value{num(7), num(3)}, "Wor"},
		{"substr", []Value{num(-5), num(2)}, "Wo"},
		{"substr", []Value{num(-5)}, "World"},
		{"substr", []Value{num(3), num(-1)}, ""},
		{"substr", []Value{num(100)}, ""},
		{"substr", []Value{num(0), inf}, "Hello, World"},
		{"substr", []Value{num(2), nan}, ""},
	}
	for _, c := range cases {
		wantStr(t, call(t, vm, s, c.name, c.args...), c.want, c.name)
	}
	pair := str("a\U0001F600b")
	wantStr(t, call(t, vm, pair, "slice", num(1), num(2)), wtf(0xD83D), "slice cuts a pair")
	wantStr(t, call(t, vm, pair, "substring", num(2)), wtf(0xDE00)+"b", "substring cuts a pair")
	wantStr(t, call(t, vm, pair, "substr", num(1), num(2)), "\U0001F600", "substr keeps a pair")
	wantStr(t, protoCall(t, vm, num(12345), "slice", num(1), num(3)), "23", "slice on a number receiver")
}

func TestStringSearching(t *testing.T) {
	vm := newSetupVM()
	s := str("abcabc")
	nums := []struct {
		name string
		args []Value
		want float64
	}{
		{"indexOf", []Value{str("c")}, 2},
		{"indexOf", []Value{str("c"), num(3)}, 5},
		{"indexOf", []Value{str("c"), num(-10)}, 2},
		{"indexOf", []Value{str("z")}, -1},
		{"indexOf", []Value{str("")}, 0},
		{"indexOf", []Value{str(""), num(100)}, 6},
		{"indexOf", nil, -1},
		{"lastIndexOf", []Value{str("a")}, 3},
		{"lastIndexOf", []Value{str("a"), num(2)}, 0},
		{"lastIndexOf", []Value{str("a"), num(-5)}, 0},
		{"lastIndexOf", []Value{str("a"), num(math.NaN())}, 3},
		{"lastIndexOf", []Value{str("a"), num(math.Inf(1))}, 3},
		{"lastIndexOf", []Value{str("")}, 6},
		{"lastIndexOf", []Value{str("abcabcabc")}, -1},
		{"lastIndexOf", []Value{str("z")}, -1},
	}
	for _, c := range nums {
		wantNum(t, call(t, vm, s, c.name, c.args...), c.want, c.name)
	}
	pair := str("x\U0001F600y\U0001F600")
	wantNum(t, call(t, vm, pair, "indexOf", str("y")), 3, "indexOf counts code units")
	wantNum(t, call(t, vm, pair, "indexOf", str("\U0001F600"), num(2)), 4, "indexOf a pair from inside one")
	wantNum(t, call(t, vm, pair, "lastIndexOf", str("\U0001F600")), 4, "lastIndexOf a pair")
	wantNum(t, call(t, vm, pair, "indexOf", str(wtf(0xDE00))), 2, "indexOf a half of a pair")

	bools := []struct {
		name string
		args []Value
		want bool
	}{
		{"includes", []Value{str("ca")}, true},
		{"includes", []Value{str("ca"), num(3)}, false},
		{"includes", []Value{str("")}, true},
		{"includes", []Value{str("x")}, false},
		{"includes", nil, false},
		{"startsWith", []Value{str("abc")}, true},
		{"startsWith", []Value{str("abc"), num(3)}, true},
		{"startsWith", []Value{str("bc"), num(-1)}, false},
		{"startsWith", []Value{str("c"), num(100)}, false},
		{"startsWith", []Value{str(""), num(100)}, true},
		{"endsWith", []Value{str("bc")}, true},
		{"endsWith", []Value{str("ab"), num(2)}, true},
		{"endsWith", []Value{str("ab"), num(-1)}, false},
		{"endsWith", []Value{str("abc"), num(100)}, true},
		{"endsWith", []Value{str(""), num(0)}, true},
		{"endsWith", []Value{str("abcabcx")}, false},
	}
	for _, c := range bools {
		wantBool(t, call(t, vm, s, c.name, c.args...), c.want, c.name)
	}
	wantBool(t, call(t, vm, pair, "startsWith", str("\U0001F600"), num(1)), true, "startsWith a pair")
	wantBool(t, call(t, vm, pair, "endsWith", str("y"), num(4)), true, "endsWith non-ASCII")
	wantBool(t, call(t, vm, pair, "includes", str("\U0001F600y")), true, "includes non-ASCII")
	wantBool(t, call(t, vm, str("1true"), "endsWith", BoolValue(true)), true, "endsWith converts")

	re := mustRegExp(t, vm, "a", "")
	for _, name := range []string{"includes", "startsWith", "endsWith"} {
		callError(t, vm, s, name, TypeErrorName, re)
	}
}

func TestStringReplace(t *testing.T) {
	vm := newSetupVM()
	s := str("a-b-c")
	cases := []struct {
		name string
		args []Value
		want string
	}{
		{"replace", []Value{str("-"), str("+")}, "a+b-c"},
		{"replaceAll", []Value{str("-"), str("+")}, "a+b+c"},
		{"replace", []Value{str("x"), str("+")}, "a-b-c"},
		{"replaceAll", []Value{str("x"), str("+")}, "a-b-c"},
		{"replace", []Value{str(""), str("_")}, "_a-b-c"},
		{"replaceAll", []Value{str(""), str("_")}, "_a_-_b_-_c_"},
		{"replace", []Value{str("-"), str("$$")}, "a$b-c"},
		{"replace", []Value{str("-"), str("[$&]")}, "a[-]b-c"},
		{"replace", []Value{str("b"), str("[$\x60]")}, "a-[a-]-c"},
		{"replace", []Value{str("b"), str("[$']")}, "a-[-c]-c"},
		{"replace", []Value{str("b"), str("$1$<x>$")}, "a-$1$<x>$-c"},
		{"replaceAll", []Value{str("-"), str("<$&$'>")}, "a<-b-c>b<-c>c"},
		{"replace", []Value{str("-")}, "aundefinedb-c"},
		{"replace", []Value{Null(), str("x")}, "a-b-c"},
	}
	for _, c := range cases {
		wantStr(t, call(t, vm, s, c.name, c.args...), c.want, c.name)
	}
	wantStr(t, call(t, vm, str("null!"), "replace", Null(), num(1)), "1!", "replace(null, 1)")
	wantStr(t, call(t, vm, str("x\U0001F600x"), "replaceAll", str("x"), str("$'")), "\U0001F600x\U0001F600",
		"replaceAll with non-ASCII")

	var seen [][]Value
	replacer := vm.NewFunction("rep", 3, func(_ *VM, _ Value, args []Value, _ ObjID) (Value, error) {
		seen = append(seen, append([]Value(nil), args...))
		return StringValue("<" + args[0].Str + NumberToString(args[1].Num) + ">"), nil
	})
	wantStr(t, call(t, vm, s, "replaceAll", str("-"), replacer), "a<-1>b<-3>c", "replaceAll with a replacer")
	if len(seen) != 2 || seen[0][2].Str != "a-b-c" {
		t.Errorf("replacer arguments = %v", seen)
	}
	wantStr(t, call(t, vm, s, "replace", str("b"), constFn(vm, num(7))), "a-7-c", "replace with a replacer")
	failing := vm.NewFunction("boom", 0, func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
		return Undefined(), vm.Error("boom")
	})
	callError(t, vm, s, "replace", ErrorName, str("b"), failing)

	g := mustRegExp(t, vm, "(\\w)-", "g")
	wantStr(t, call(t, vm, s, "replace", g, str("$1$1")), "aabbc", "replace(/g/) with $1")
	wantStr(t, call(t, vm, s, "replaceAll", g, str("[$&|$\x60|$']")), "[a-||b-c][b-|a-|c]c", "replaceAll(/g/)")
	one := mustRegExp(t, vm, "(\\w)-", "")
	wantStr(t, call(t, vm, s, "replace", one, str("$2$1$0")), "$2a$0b-c", "replace(/x/) with missing captures")
	callError(t, vm, s, "replaceAll", TypeErrorName, one, str("x"))
	named := mustRegExp(t, vm, "(?<letter>[a-z])", "g")
	wantStr(t, call(t, vm, s, "replace", named, str("$<letter>$<letter>")), "aa-bb-cc", "replace with $<name>")
	upper := vm.NewFunction("up", 1, func(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
		return StringValue(toUpperFull(args[0].Str)), nil
	})
	wantStr(t, call(t, vm, s, "replace", named, upper), "A-B-C", "replace(/g/) with a replacer")
	wantStr(t, call(t, vm, str("abc"), "replace", mustRegExp(t, vm, "", "g"), str("-")), "-a-b-c-",
		"replace with empty global matches")
}

func TestStringMatch(t *testing.T) {
	vm := newSetupVM()
	s := str("a1b22c333")
	wantStrings(t, vm, call(t, vm, s, "match", mustRegExp(t, vm, "\\d+", "g")), []string{"1", "22", "333"},
		"match(/\\d+/g)")
	first := call(t, vm, s, "match", mustRegExp(t, vm, "(\\d)(\\d)", ""))
	wantStrings(t, vm, first, []string{"22", "2", "2"}, "match(/(\\d)(\\d)/)")
	if idx, _ := vm.Get(first, Key("index")); idx.Num != 3 {
		t.Errorf("match index = %v", idx.Num)
	}
	if got := call(t, vm, s, "match", mustRegExp(t, vm, "z", "g")); got.Kind != KindNull {
		t.Errorf("match without matches = %#v", got)
	}
	if got := call(t, vm, s, "match", str("z")); got.Kind != KindNull {
		t.Errorf("match('z') = %#v", got)
	}
	wantStrings(t, vm, call(t, vm, s, "match", str("b2+")), []string{"b22"}, "match(string)")
	wantStrings(t, vm, call(t, vm, s, "match"), []string{""}, "match()")
	wantStrings(t, vm, call(t, vm, str("ab"), "match", mustRegExp(t, vm, "", "g")), []string{"", "", ""},
		"match(/(?:)/g)")

	it := call(t, vm, s, "matchAll", mustRegExp(t, vm, "(\\d)\\d*", "g"))
	var all, groups []string
	err := vm.Iterate(it, func(m Value) error {
		items := stringsOf(t, vm, m)
		all, groups = append(all, items[0]), append(groups, items[1])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[2] != "333" || groups[1] != "2" {
		t.Errorf("matchAll = %q, groups %q", all, groups)
	}
	count := 0
	if err := vm.Iterate(call(t, vm, s, "matchAll", str("\\d")), func(Value) error { count++; return nil }); err != nil {
		t.Fatal(err)
	}
	if count != 6 {
		t.Errorf("matchAll(string) matched %d times", count)
	}
	callError(t, vm, s, "matchAll", TypeErrorName, mustRegExp(t, vm, "\\d", ""))

	wantNum(t, call(t, vm, s, "search", mustRegExp(t, vm, "\\d{2}", "g")), 3, "search(/\\d{2}/g)")
	wantNum(t, call(t, vm, s, "search", str("c")), 5, "search('c')")
	wantNum(t, call(t, vm, s, "search", str("z")), -1, "search('z')")
	wantNum(t, call(t, vm, s, "search"), 0, "search()")
	wantNum(t, call(t, vm, s, "search", mustRegExp(t, vm, "1", "y")), -1, "search(/1/y)")
	callError(t, vm, s, "match", SyntaxErrorName, str("("))
}

func TestStringRepeatAndPad(t *testing.T) {
	vm := newSetupVM()
	wantStr(t, call(t, vm, str("ab"), "repeat", num(3)), "ababab", "repeat(3)")
	wantStr(t, call(t, vm, str("ab"), "repeat", num(0)), "", "repeat(0)")
	wantStr(t, call(t, vm, str("ab"), "repeat", num(2.9)), "abab", "repeat(2.9)")
	wantStr(t, call(t, vm, str("ab"), "repeat", str("2")), "abab", "repeat('2')")
	wantStr(t, call(t, vm, str(""), "repeat", num(1e6)), "", "''.repeat(1e6)")
	wantStr(t, call(t, vm, str(wtf(0xDE00, 0xD83D)), "repeat", num(2)), wtf(0xDE00)+"\U0001F600"+wtf(0xD83D),
		"repeat joins surrogates")
	// The count must be a finite non-negative number: NaN, undefined, and negative fractions are refused too.
	for _, bad := range []Value{num(-1), num(-0.5), num(math.Inf(1)), num(math.NaN()), Undefined()} {
		callError(t, vm, str("ab"), "repeat", RangeErrorName, bad)
	}
	callError(t, vm, str("ab"), "repeat", RangeErrorName, num(1<<30))

	cases := []struct {
		name string
		s    string
		args []Value
		want string
	}{
		{"padStart", "abc", []Value{num(6)}, "   abc"},
		{"padStart", "abc", []Value{num(8), str("12")}, "12121abc"},
		{"padStart", "abc", []Value{num(2), str("x")}, "abc"},
		{"padStart", "abc", []Value{num(6), str("")}, "abc"},
		{"padStart", "abc", []Value{num(5), Undefined()}, "  abc"},
		{"padStart", "abc", []Value{num(5), Null()}, "nuabc"},
		{"padStart", "abc", nil, "abc"},
		{"padEnd", "abc", []Value{num(6)}, "abc   "},
		{"padEnd", "abc", []Value{num(7), str("xy")}, "abcxyxy"},
		{"padEnd", "abc", []Value{num(-1), str("x")}, "abc"},
		{"padEnd", "abc", []Value{num(5.9), str("x")}, "abcxx"},
		{"padEnd", "a", []Value{num(2), str("\U0001F600")}, "a" + wtf(0xD83D)},
	}
	for _, c := range cases {
		wantStr(t, call(t, vm, str(c.s), c.name, c.args...), c.want, c.name)
	}
	callError(t, vm, str("abc"), "padStart", RangeErrorName, num(math.Inf(1)))
	callError(t, vm, str("abc"), "padEnd", RangeErrorName, num(float64(DefaultMaxStringLength)+1))
}

func TestStringCharacterAccess(t *testing.T) {
	vm := newSetupVM()
	s := str("a\U0001F600b")
	strCases := []struct {
		name string
		args []Value
		want string
	}{
		{"charAt", nil, "a"},
		{"charAt", []Value{num(1)}, wtf(0xD83D)},
		{"charAt", []Value{num(2)}, wtf(0xDE00)},
		{"charAt", []Value{num(3.7)}, "b"},
		{"charAt", []Value{num(4)}, ""},
		{"charAt", []Value{num(-1)}, ""},
		{"charAt", []Value{num(math.Inf(1))}, ""},
		{"charAt", []Value{num(math.NaN())}, "a"},
		{"at", []Value{num(0)}, "a"},
		{"at", []Value{num(-1)}, "b"},
		{"at", []Value{num(-2)}, wtf(0xDE00)},
		{"at", nil, "a"},
		{"at", []Value{str("3")}, "b"},
	}
	for _, c := range strCases {
		wantStr(t, call(t, vm, s, c.name, c.args...), c.want, c.name)
	}
	for _, i := range []float64{4, -5, math.Inf(1), math.Inf(-1)} {
		if got := call(t, vm, s, "at", num(i)); got.Kind != KindUndef {
			t.Errorf("at(%v) = %#v", i, got)
		}
	}

	numCases := []struct {
		name string
		args []Value
		want float64
	}{
		{"charCodeAt", nil, 97},
		{"charCodeAt", []Value{num(1)}, 0xD83D},
		{"charCodeAt", []Value{num(2)}, 0xDE00},
		{"charCodeAt", []Value{num(4)}, math.NaN()},
		{"charCodeAt", []Value{num(-1)}, math.NaN()},
		{"codePointAt", []Value{num(0)}, 97},
		{"codePointAt", []Value{num(1)}, 0x1F600},
		{"codePointAt", []Value{num(2)}, 0xDE00},
		{"codePointAt", []Value{num(3)}, 98},
	}
	for _, c := range numCases {
		wantNum(t, call(t, vm, s, c.name, c.args...), c.want, c.name)
	}
	for _, i := range []float64{4, -1, math.Inf(1)} {
		if got := call(t, vm, s, "codePointAt", num(i)); got.Kind != KindUndef {
			t.Errorf("codePointAt(%v) = %#v", i, got)
		}
	}
	wantNum(t, call(t, vm, str(wtf(0xD83D, 'x')), "codePointAt", num(0)), 0xD83D, "codePointAt lone high")
	wantNum(t, call(t, vm, str(wtf(0xD83D)), "codePointAt", num(0)), 0xD83D, "codePointAt high at end")
	wantNum(t, call(t, vm, str("\u00E9"), "charCodeAt", num(0)), 0xE9, "charCodeAt non-ASCII")
}

func TestStringConcatAndWellFormed(t *testing.T) {
	vm := newSetupVM()
	wantStr(t, call(t, vm, str("a"), "concat"), "a", "concat()")
	obj := objectWith(vm, map[string]Value{"toString": str("O")})
	wantStr(t, call(t, vm, str("a"), "concat", num(1), Null(), Undefined(), BoolValue(false), obj),
		"a1nullundefinedfalseO", "concat converts")
	wantStr(t, call(t, vm, str(wtf(0xD83D)), "concat", str(wtf(0xDE00))), "\U0001F600", "concat joins halves")
	callError(t, vm, str("a"), "concat", TypeErrorName, SymbolValue(&Symbol{Description: "s"}))

	const replacement = "\uFFFD"
	cases := []struct {
		in, fixed string
		ok        bool
	}{
		{"abc", "abc", true},
		{"", "", true},
		{"\U0001F600", "\U0001F600", true},
		{wtf('a', 0xD83D), "a" + replacement, false},
		{wtf(0xDE00, 'b'), replacement + "b", false},
		{wtf(0xDE00, 0xD83D), replacement + replacement, false},
		{wtf(0xD83D, 0xD83D, 0xDE00), replacement + "\U0001F600", false},
	}
	for _, c := range cases {
		wantBool(t, call(t, vm, str(c.in), "isWellFormed"), c.ok, "isWellFormed")
		wantStr(t, call(t, vm, str(c.in), "toWellFormed"), c.fixed, "toWellFormed")
	}
}

func TestStringIterator(t *testing.T) {
	vm := newSetupVM()
	iterFn, err := vm.Get(ObjectValue(vm.Realm.StringProto), SymKey(SymbolIterator))
	if err != nil {
		t.Fatal(err)
	}
	collect := func(v Value) []string {
		t.Helper()
		it, err := vm.Call(iterFn, v)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for {
			r := call(t, vm, it, "next")
			if done, _ := vm.Get(r, Key("done")); done.Bool {
				return out
			}
			v, _ := vm.Get(r, Key("value"))
			out = append(out, v.Str)
		}
	}
	got := collect(str("a\U0001F600" + wtf(0xD83D) + "\u00E9" + wtf(0xDE00)))
	want := []string{"a", "\U0001F600", wtf(0xD83D), "\u00E9", wtf(0xDE00)}
	if len(got) != len(want) {
		t.Fatalf("iterated %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %q, want %q", i, got[i], want[i])
		}
	}
	if got := collect(str("")); len(got) != 0 {
		t.Errorf("empty string iterated %q", got)
	}
	if got := collect(num(12)); len(got) != 2 || got[0] != "1" {
		t.Errorf("number receiver iterated %q", got)
	}
	if got := collect(vm.NewArray([]Value{str("x"), str("y")})); len(got) != 3 || got[0] != "x" || got[1] != "," {
		t.Errorf("array receiver iterated %q", got)
	}
	for _, this := range []Value{Undefined(), Null()} {
		_, err := vm.Call(iterFn, this)
		wantError(t, err, TypeErrorName, "[Symbol.iterator] on nullish")
	}
	_, err = callWith(vm, ObjectValue(vm.Realm.StringIteratorProto), "next", ObjectValue(vm.NewObject()))
	wantError(t, err, TypeErrorName, "next on an incompatible receiver")
}

func TestStringNullishReceiver(t *testing.T) {
	vm := newSetupVM()
	proto := ObjectValue(vm.Realm.StringProto)
	names := []string{
		"toString", "valueOf", "toLowerCase", "toUpperCase", "toLocaleLowerCase", "toLocaleUpperCase", "trim",
		"trimStart", "trimLeft", "trimEnd", "trimRight", "localeCompare", "normalize", "split", "slice", "includes",
		"startsWith", "endsWith", "indexOf", "lastIndexOf", "replace", "replaceAll", "match", "matchAll", "search",
		"repeat", "padStart", "padEnd", "charAt", "charCodeAt", "codePointAt", "at", "concat", "substring", "substr",
		"isWellFormed", "toWellFormed",
	}
	obj := ObjectValue(vm.NewObject())
	for _, name := range names {
		for _, this := range []Value{Undefined(), Null()} {
			_, err := callWith(vm, proto, name, this, str("a"))
			wantError(t, err, TypeErrorName, name)
			// The receiver's check comes before any argument converts.
			_, err = callWith(vm, proto, name, this, obj)
			wantError(t, err, TypeErrorName, name+" with an object argument")
		}
	}
	_, err := callWith(vm, proto, "slice", Undefined())
	var js *JSError
	if !errors.As(err, &js) || js.Message != "String.prototype.slice called on null or undefined." {
		t.Errorf("slice on undefined: %v", err)
	}
}

func TestStringObjectArguments(t *testing.T) {
	vm := newSetupVM()
	var order []string
	tracked := func(name string, v Value) Value {
		id := vm.NewObject()
		vm.Define(id, Key("valueOf"), vm.NewFunction("valueOf", 0, func(*VM, Value, []Value, ObjID) (Value, error) {
			order = append(order, name)
			return v, nil
		}))
		vm.Define(id, Key("toString"), vm.NewFunction("toString", 0, func(*VM, Value, []Value, ObjID) (Value, error) {
			order = append(order, name+":s")
			return v, nil
		}))
		return ObjectValue(id)
	}
	wantStr(t, protoCall(t, vm, tracked("this", str("hello")), "slice", tracked("a", num(1)), tracked("b", num(3))), "el",
		"slice with object receiver and arguments")
	if len(order) != 3 || order[0] != "this:s" || order[1] != "a" || order[2] != "b" {
		t.Errorf("slice conversion order = %v", order)
	}
	order = nil
	wantStr(t, call(t, vm, str("abc"), "padStart", tracked("n", num(5)), tracked("f", str("-"))), "--abc",
		"padStart converts its arguments")
	if len(order) != 2 || order[0] != "n" || order[1] != "f:s" {
		t.Errorf("padStart conversion order = %v", order)
	}
	wantNum(t, call(t, vm, str("abc"), "indexOf", tracked("s", str("c")), tracked("p", num(1))), 2,
		"indexOf with objects")
	wantBool(t, call(t, vm, str("abc"), "includes", tracked("s", str("b")), tracked("p", num(2))), false,
		"includes with objects")
	wantStrings(t, vm, call(t, vm, str("a,b"), "split", tracked("sep", str(",")), tracked("n", num(1))),
		[]string{"a"}, "split with objects")
	wantStr(t, call(t, vm, str("a-b"), "replace", tracked("p", str("-")), tracked("r", str("+"))), "a+b",
		"replace with objects")
	wantStr(t, call(t, vm, str("\u00C5"), "normalize", tracked("f", str("NFD"))), "A\u030A", "normalize with object")
	wantNum(t, call(t, vm, str("a"), "localeCompare", tracked("o", str("b"))), -1, "localeCompare with object")
	wantNum(t, call(t, vm, str("abc"), "search", tracked("p", str("c"))), 2, "search with object")
	wantStr(t, call(t, vm, str("abc"), "at", tracked("i", num(-1))), "c", "at with object")
	wantStr(t, protoCall(t, vm, tracked("this", num(42)), "toUpperCase"), "42", "toUpperCase with object receiver")
}

func TestStringLengthLimits(t *testing.T) {
	vm := newSetupVM()
	vm.MaxStringLength = 8
	callError(t, vm, str("abcd"), "repeat", RangeErrorName, num(3))
	// The limit is measured in storage bytes of the result, and reaching it exactly is allowed.
	wantStr(t, call(t, vm, str("abcd"), "repeat", num(2)), "abcdabcd", "repeat up to the limit")
	wantStr(t, call(t, vm, str("abcd"), "repeat", num(2.99)), "abcdabcd", "repeat truncates before the check")
	callError(t, vm, str("éé"), "repeat", RangeErrorName, num(3))
	wantStr(t, call(t, vm, str("éé"), "repeat", num(2)), "éééé", "repeat of two-byte characters")
	wantStr(t, call(t, vm, str(""), "repeat", num(1e300)), "", "empty repeat of a huge count")
	callError(t, vm, str(""), "repeat", RangeErrorName, num(math.Inf(1)))
	wantStr(t, call(t, vm, str(wtf(0xD83D)), "repeat", num(1)), wtf(0xD83D), "lone surrogate repeated once")
	wantStr(t, call(t, vm, str("a"), "repeat", num(-0.0)), "", "repeat(-0)")
	callError(t, vm, str("a"), "repeat", InvalidDataValueName, vm.NewPromise())
	callError(t, vm, str("abcde"), "concat", RangeErrorName, str("fghij"))
	callError(t, vm, str("ab"), "padEnd", RangeErrorName, num(9))
	callError(t, vm, str("aaaa"), "replaceAll", RangeErrorName, str("a"), str("xyz"))
	callError(t, vm, str("aaaa"), "replace", RangeErrorName, mustRegExp(t, vm, "a", "g"), str("xyz"))
	callError(t, vm, vm.Globals["String"], "fromCharCode", RangeErrorName,
		num(1), num(2), num(3), num(4), num(5), num(6), num(7), num(8), num(9))
	vm.MaxArrayLength = 2
	callError(t, vm, str("a,b,c"), "split", RangeErrorName, str(","))
}

func TestStringOpaqueArguments(t *testing.T) {
	vm := newSetupVM()
	promise, namespace := vm.NewPromise(), vm.NewNamespace()
	for _, opaque := range []Value{promise, namespace} {
		for _, name := range []string{"indexOf", "slice", "charAt", "padStart", "repeat", "concat", "split", "match"} {
			callError(t, vm, str("abc"), name, InvalidDataValueName, opaque)
		}
		callError(t, vm, str("abc"), "slice", InvalidDataValueName, num(0), opaque)
		callError(t, vm, str("abc"), "replace", InvalidDataValueName, str("a"), opaque)
		callError(t, vm, str("abc"), "replace", InvalidDataValueName, mustRegExp(t, vm, "a", ""), opaque)
	}
	refused := vm.NewFunction("refused", 1, func(*VM, Value, []Value, ObjID) (Value, error) { return str("x"), nil })
	vm.Object(refused.Obj).NotCallback = true
	_, err := callMethod(vm, str("abc"), "replace", str("a"), refused)
	if err == nil {
		t.Error("replace with a function callbacks do not admit: no error")
	}
}
