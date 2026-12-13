package convert

import (
	"math"
	stdstrings "strings"
	"testing"

	pstr "github.com/aperturerobotics/isojs/strings"
	rt "github.com/aperturerobotics/isojs/vmrt"
)

func TestFromDataAndToDataRoundTrip(t *testing.T) {
	// Round-trip nested host Data through VM values and back.
	vm := rt.NewVM()
	input := rt.ObjectData([]rt.DataField{
		{Key: rt.NewHostString("num"), Value: rt.NumberData(42)},
		{Key: rt.NewHostString("flt"), Value: rt.NumberData(3.5)},
		{Key: rt.NewHostString("ok"), Value: rt.BoolData(true)},
		{Key: rt.NewHostString("nil"), Value: rt.NullData()},
		{Key: rt.NewHostString("arr"), Value: rt.ArrayData([]rt.Data{
			rt.StrData(rt.NewHostString("hi")),
			rt.StrData(rt.HostString{Units: []uint16{0xd800}}),
		})},
	})

	val, thrown := FromDataBounded(vm, input)
	if thrown != nil {
		t.Fatalf("FromDataBounded threw: %s", rt.FormatThrown(vm, *thrown))
	}

	out, thrown := ToData(vm, val)
	if thrown != nil {
		t.Fatalf("ToData threw: %s", rt.FormatThrown(vm, *thrown))
	}
	if out.Tag != rt.DataObject || len(out.Fields) != 5 {
		t.Fatalf("unexpected DataObject: %+v", out)
	}
	if out.Fields[0].Value.Int64 != 42 || !out.Fields[0].Value.IsInt {
		t.Fatalf("expected int 42, got %+v", out.Fields[0].Value)
	}
	arr := out.Fields[4].Value.Items
	if len(arr) != 2 || len(arr[1].Str.Units) != 1 || arr[1].Str.Units[0] != 0xd800 {
		t.Fatalf("expected preserved lone surrogate, got %+v", arr)
	}
}

func TestFromDataAndToDataDepthAndCycles(t *testing.T) {
	// Enforce depth limits on FromDataBounded and circularity on ToData.
	vm := rt.NewVM()
	depth := 2
	vm.Limits.MaxValueDepth = &depth

	deep := rt.ArrayData([]rt.Data{rt.ArrayData([]rt.Data{rt.ArrayData([]rt.Data{rt.NullData()})})})
	if _, thrown := FromDataBounded(vm, deep); thrown == nil {
		t.Fatal("expected TypeError for exceeding MaxValueDepth")
	}
	v := FromData(vm, deep)
	if v.Tag != rt.ValObj {
		t.Fatal("expected object from unbounded FromData")
	}

	// Circular object fails ToData with TypeError.
	cyc := vm.NewObject()
	vm.Define(cyc, vm.Atoms.Intern("self"), rt.ObjVal(cyc))
	if _, thrown := ToData(vm, rt.ObjVal(cyc)); thrown == nil {
		t.Fatal("expected TypeError for circular structure")
	}

	// Set and Error conversion.
	setID := vm.Alloc(rt.Obj{
		Kind:    rt.KindSet,
		Entries: []rt.MapEntry{{Key: rt.NumVal(1)}, {Key: rt.Undef()}},
	})
	setData, thrown := ToData(vm, rt.ObjVal(setID))
	if thrown != nil || setData.Tag != rt.DataArray || len(setData.Items) != 2 || setData.Items[1].Tag != rt.DataNull {
		t.Fatalf("unexpected Set ToData: %+v (%v)", setData, thrown)
	}

	errVal := vm.NewError("CustomError", "boom")
	vm.Define(errVal.ID, vm.Atoms.Intern("code"), rt.NumVal(500))
	errData, thrown := ToData(vm, errVal)
	if thrown != nil || errData.Tag != rt.DataObject || len(errData.Fields) != 3 {
		t.Fatalf("unexpected Error ToData: %+v (%v)", errData, thrown)
	}
}

func TestErrorPartsAndHoldsRuntimeReference(t *testing.T) {
	// Test ErrorToString edge cases and O(n) HoldsRuntimeReference traversal.
	vm := rt.NewVM()
	e1 := vm.Alloc(rt.Obj{Kind: rt.KindError})
	if got := ErrorToString(vm, e1); got != "Error" {
		t.Fatalf("default ErrorToString = %q, want Error", got)
	}
	vm.Define(e1, vm.Names.Name, vm.StringVal(""))
	vm.Define(e1, vm.Names.Message, vm.StringVal("only msg"))
	if got := ErrorToString(vm, e1); got != "only msg" {
		t.Fatalf("empty-name ErrorToString = %q, want 'only msg'", got)
	}
	vm.Define(e1, vm.Names.Name, vm.StringVal("TypeError"))
	if got := ErrorToString(vm, e1); got != "TypeError: only msg" {
		t.Fatalf("ErrorToString = %q", got)
	}

	// Cyclic ordinary object without runtime references returns false.
	a := vm.NewObject()
	b := vm.NewObject()
	vm.Define(a, vm.Atoms.Intern("b"), rt.ObjVal(b))
	vm.Define(b, vm.Atoms.Intern("a"), rt.ObjVal(a))
	if HoldsRuntimeReference(vm, rt.ObjVal(a)) {
		t.Fatal("cyclic plain objects should not hold a runtime reference")
	}

	// Adding a function inside an array triggers HoldsRuntimeReference.
	fn := vm.NewNative(nil)
	vm.Define(b, vm.Atoms.Intern("arr"), vm.NewArray([]rt.Value{fn}))
	if !HoldsRuntimeReference(vm, rt.ObjVal(a)) {
		t.Fatal("expected HoldsRuntimeReference to detect nested function")
	}
}

func TestStringifyFastAndGeneralWalk(t *testing.T) {
	// Test fast StringifyValue path, indentation, fallback triggers, and EnterStringify.
	vm := rt.NewVM()
	obj := vm.NewObject()
	vm.Define(obj, vm.Atoms.Intern("a"), rt.NumVal(1))
	vm.Define(obj, vm.Atoms.Intern("skip"), rt.Undef())
	vm.Define(obj, vm.Atoms.Intern("nan"), rt.NumVal(math.NaN()))
	vm.Define(obj, vm.Atoms.Intern("arr"), vm.NewArray([]rt.Value{rt.BoolVal(true), rt.Undef(), vm.StringVal("x\ny")}))

	got, ok, needsWalk, thrown := StringifyValue(vm, rt.ObjVal(obj), Stringify{})
	if thrown != nil || !ok || needsWalk {
		t.Fatalf("unexpected fast stringify result: ok=%v walk=%v err=%v", ok, needsWalk, thrown)
	}
	want := "{\"a\":1,\"nan\":null,\"arr\":[true,null,\"x\\ny\"]}"
	if got != want {
		t.Fatalf("stringify got %s, want %s", got, want)
	}

	// Pretty-printing with indentation.
	pretty, ok, needsWalk, thrown := StringifyValue(vm, rt.ObjVal(obj), Stringify{Indent: "  "})
	if thrown != nil || !ok || needsWalk || !stdstrings.Contains(pretty, "\n  \"a\": 1") {
		t.Fatalf("unexpected indented stringify: %q", pretty)
	}

	// Replacer triggers needsWalk on fast path and works in EnterStringify.
	replacer := vm.NewNative(func(vm *rt.VM, _ rt.Value, args []rt.Value) (rt.Value, *rt.Value) {
		if len(args) >= 2 && args[1].Tag == rt.ValNum {
			return rt.NumVal(args[1].Num * 10), nil
		}
		return args[1], nil
	})
	_, _, needsWalk, _ = StringifyValue(vm, rt.ObjVal(obj), Stringify{ReplacerFn: &replacer})
	if !needsWalk {
		t.Fatal("replacer must request general walk")
	}
	res, thrown := EnterStringify(vm, 0, rt.ObjVal(obj), Stringify{
		ReplacerFn: &replacer,
		Allow:      []pstr.Atom{vm.Atoms.Intern("a")},
	})
	if thrown != nil || vm.Text(res.ID) != "{\"a\":10}" {
		t.Fatalf("EnterStringify replacer+allow got %v (%v)", res, thrown)
	}

	// Custom toJSON triggers fallback and executes in EnterStringify.
	custom := vm.NewObject()
	vm.Define(custom, vm.Names.ToJSON, vm.NewNative(func(vm *rt.VM, _ rt.Value, _ []rt.Value) (rt.Value, *rt.Value) {
		return vm.StringVal("custom"), nil
	}))
	_, _, needsWalk, thrown = StringifyValue(vm, rt.ObjVal(custom), Stringify{})
	if thrown != nil || !needsWalk {
		t.Fatalf("custom toJSON should request general walk")
	}
	res, thrown = EnterStringify(vm, 0, rt.ObjVal(custom), Stringify{})
	if thrown != nil || vm.Text(res.ID) != "\"custom\"" {
		t.Fatalf("EnterStringify toJSON got %q (%v)", vm.Text(res.ID), thrown)
	}
}

func TestQuoteAndParseAndRevivable(t *testing.T) {
	// Test Quote with lone surrogates and Parse / ParseRevivable round-trips.
	var b stdstrings.Builder
	Quote(&b, "a\"b\\\x01")
	if b.String() != "\"a\\\"b\\\\\\u0001\"" {
		t.Fatalf("Quote plain got %s", b.String())
	}

	b.Reset()
	Quote(&b, pstr.FromUnits([]uint16{'a', 0xd800, 0xd83d, 0xde00}))
	if b.String() != "\"a\\ud800\U0001f600\"" {
		t.Fatalf("Quote units got %q", b.String())
	}

	vm := rt.NewVM()
	val, snap, thrown := ParseRevivable(vm, " {\"x\": 12.5, \"s\": \"\\ud83d\\ude00\\ud800\", \"a\": [true, false, null]} ")
	if thrown != nil {
		t.Fatalf("ParseRevivable threw: %s", rt.FormatThrown(vm, *thrown))
	}
	if val.Tag != rt.ValObj || snap.Tag != rt.ValObj {
		t.Fatal("expected object value and snapshot")
	}
	sVal := vm.Peek(val.ID, vm.Atoms.Intern("s"))
	if !vm.Atoms.IsWTF(sVal.ID) {
		t.Fatal("parsed string with lone surrogate should be WTF")
	}

	// Reject malformed JSON inputs.
	badInputs := []string{"", "01", "1.", "1e+", "{a:1}", "[1,]", "\"bad\x01\"", "\"\\u123\"", "true false"}
	for _, bad := range badInputs {
		if _, thrown := Parse(vm, bad); thrown == nil {
			t.Fatalf("expected SyntaxError for %q", bad)
		}
	}
}

func TestFormatValueAndTextTooLong(t *testing.T) {
	// Exercise console formatting across primitives, arrays, objects, Map/Set, Promise, and cycles.
	vm := rt.NewVM()
	if TextTooLong("short") {
		t.Fatal("short string must not be too long")
	}
	if FormatValue(vm, rt.Undef()) != "undefined" || FormatValue(vm, vm.StringVal("raw")) != "raw" {
		t.Fatal("unexpected top-level FormatValue")
	}

	obj := vm.NewObject()
	vm.Heap[obj].ClassName = "Widget"
	vm.Define(obj, vm.Atoms.Intern("big"), vm.NewBigInt("99"))
	vm.Define(obj, vm.Atoms.Intern("self"), rt.ObjVal(obj))
	vm.DefineAccessor(obj, vm.Atoms.Intern("prop"), vm.NewNative(nil), rt.Undef())

	got, thrown := FormatValueBounded(vm, rt.ObjVal(obj))
	if thrown != nil {
		t.Fatalf("FormatValueBounded threw: %v", thrown)
	}
	want := "Widget {\"big\":99n,\"self\":[Circular],\"prop\":[Getter]}"
	if got != want {
		t.Fatalf("FormatValue got %q, want %q", got, want)
	}

	arr := vm.Alloc(rt.Obj{
		Kind:  rt.KindArray,
		Items: []rt.Value{rt.NumVal(1), rt.Uninit(), rt.NumVal(3)},
		Flags: rt.FlagSparse,
	})
	if got := FormatValue(vm, rt.ObjVal(arr)); got != "[1,,3,\u2026]" {
		t.Fatalf("sparse array FormatValue got %q", got)
	}

	prom := vm.Alloc(rt.Obj{Kind: rt.KindPromise})
	if got := FormatValue(vm, rt.ObjVal(prom)); got != "[Promise (await it to get its value)]" {
		t.Fatalf("promise FormatValue got %q", got)
	}
}

// --- helpers ---------------------------------------------------------------

func thrownMessage(vm *rt.VM, v *rt.Value) string {
	if v == nil {
		return ""
	}
	if id, ok := v.AsObj(); ok {
		return vm.QuietString(vm.Peek(id, vm.Names.Message))
	}
	return vm.QuietString(*v)
}

func thrownName(vm *rt.VM, v *rt.Value) string {
	if v == nil {
		return ""
	}
	if id, ok := v.AsObj(); ok {
		return vm.QuietString(vm.Peek(id, vm.Names.Name))
	}
	return ""
}

func fastJSON(t *testing.T, vm *rt.VM, v rt.Value, opts Stringify) string {
	t.Helper()
	got, ok, needsWalk, thrown := StringifyValue(vm, v, opts)
	if thrown != nil || needsWalk || !ok {
		t.Fatalf("fast stringify: ok=%v walk=%v err=%s", ok, needsWalk, thrownMessage(vm, thrown))
	}
	return got
}

func walkJSONText(t *testing.T, vm *rt.VM, v rt.Value, opts Stringify) string {
	t.Helper()
	res, thrown := EnterStringify(vm, 0, v, opts)
	if thrown != nil {
		t.Fatalf("EnterStringify threw %s: %s", thrownName(vm, thrown), thrownMessage(vm, thrown))
	}
	if res.Tag != rt.ValStr {
		t.Fatalf("EnterStringify returned non-string %+v", res)
	}
	return vm.Text(res.ID)
}

func nestArrays(vm *rt.VM, n int) rt.Value {
	v := rt.NumVal(1)
	for i := 0; i < n; i++ {
		v = vm.NewArray([]rt.Value{v})
	}
	return v
}

// --- numbers and quoting ---------------------------------------------------

func TestWriteNumberForms(t *testing.T) {
	cases := []struct {
		n    float64
		want string
	}{
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{42, "42"},
		{-7, "-7"},
		{1.5, "1.5"},
		{-0.25, "-0.25"},
		{math.NaN(), "null"},
		{math.Inf(1), "null"},
		{math.Inf(-1), "null"},
		{9007199254740991, "9007199254740991"},
		{1e21, "1e+21"},
		{-1e21, "-1e+21"},
	}
	for _, c := range cases {
		var b stdstrings.Builder
		writeNumber(&b, c.n)
		if b.String() != c.want {
			t.Errorf("writeNumber(%v) = %q, want %q", c.n, b.String(), c.want)
		}
	}
	// 2^53 is no longer a safe integer and takes the general number path.
	var b, w stdstrings.Builder
	writeNumber(&b, 9007199254740992)
	pstr.WriteNum(&w, 9007199254740992)
	if b.String() != w.String() {
		t.Errorf("writeNumber(2^53) = %q, want %q", b.String(), w.String())
	}
}

func TestQuoteEscapes(t *testing.T) {
	var b stdstrings.Builder
	Quote(&b, "q\"b\\n\nr\rt\tb\bf\f\x01\x1f é/")
	want := "\"q\\\"b\\\\n\\nr\\rt\\tb\\bf\\f\\u0001\\u001f é/\""
	if b.String() != want {
		t.Fatalf("Quote plain = %q, want %q", b.String(), want)
	}

	// The same characters through the code-unit path, which a lone surrogate selects.
	units := []uint16{0xdc00, '"', '\\', '\n', '\r', '\t', 0x08, 0x0c, 0x01, 0x1f, 0xe9, 0xd800, 'x', 0xd83d, 0xde00, 0xdbff}
	b.Reset()
	Quote(&b, pstr.FromUnits(units))
	want = "\"\\udc00\\\"\\\\\\n\\r\\t\\b\\f\\u0001\\u001fé\\ud800x\U0001f600\\udbff\""
	if b.String() != want {
		t.Fatalf("Quote units = %q, want %q", b.String(), want)
	}

	b.Reset()
	Quote(&b, "")
	if b.String() != "\"\"" {
		t.Fatalf("Quote empty = %q", b.String())
	}

	// quoteStr picks the code-unit path only for carrier strings.
	vm := rt.NewVM()
	b.Reset()
	quoteStr(vm, &b, vm.StringVal(pstr.FromUnits([]uint16{'a', 0xdfff})).ID)
	if b.String() != "\"a\\udfff\"" {
		t.Fatalf("quoteStr carrier = %q", b.String())
	}
	b.Reset()
	quoteStr(vm, &b, vm.StringVal("tab\t").ID)
	if b.String() != "\"tab\\t\"" {
		t.Fatalf("quoteStr plain = %q", b.String())
	}
}

// --- fast stringify path ---------------------------------------------------

func TestStringifyFastScalarsAndContainers(t *testing.T) {
	vm := rt.NewVM()
	if got := fastJSON(t, vm, rt.Null(), Stringify{}); got != "null" {
		t.Fatalf("null = %q", got)
	}
	if got := fastJSON(t, vm, rt.BoolVal(false), Stringify{}); got != "false" {
		t.Fatalf("false = %q", got)
	}
	if got := fastJSON(t, vm, rt.BoolVal(true), Stringify{}); got != "true" {
		t.Fatalf("true = %q", got)
	}
	if got := fastJSON(t, vm, rt.SymVal(pstr.SymIterator), Stringify{}); got != "{}" {
		t.Fatalf("symbol = %q", got)
	}
	if got := fastJSON(t, vm, vm.StringVal("a\"b"), Stringify{}); got != "\"a\\\"b\"" {
		t.Fatalf("string = %q", got)
	}

	// Undefined, holes, and functions are omitted at top level.
	for _, v := range []rt.Value{rt.Undef(), rt.Uninit(), vm.NewNative(nil)} {
		out, ok, walk, thrown := StringifyValue(vm, v, Stringify{})
		if out != "" || ok || walk || thrown != nil {
			t.Fatalf("expected undefined result for %+v: %q %v %v %v", v, out, ok, walk, thrown)
		}
	}

	fn := vm.NewNative(nil)
	arr := vm.Alloc(rt.Obj{Kind: rt.KindArray, Items: []rt.Value{
		rt.NumVal(1), rt.Uninit(), rt.Undef(), fn, vm.NewArray(nil), nestArrays(vm, 2),
	}})
	if got := fastJSON(t, vm, rt.ObjVal(arr), Stringify{}); got != "[1,null,null,null,[],[[1]]]" {
		t.Fatalf("array = %q", got)
	}
	pretty := fastJSON(t, vm, vm.NewArray([]rt.Value{rt.NumVal(1), vm.NewArray([]rt.Value{rt.NumVal(2)}), vm.NewArray(nil)}), Stringify{Indent: "  "})
	if want := "[\n  1,\n  [\n    2\n  ],\n  []\n]"; pretty != want {
		t.Fatalf("indented array = %q, want %q", pretty, want)
	}

	obj := vm.NewObject()
	vm.Define(obj, vm.Atoms.Intern("f"), fn)
	vm.Define(obj, vm.Atoms.Intern("u"), rt.Undef())
	vm.Define(obj, vm.Atoms.Intern("n"), rt.Null())
	inner := vm.NewObject()
	vm.Define(inner, vm.Atoms.Intern("k"), vm.StringVal("v"))
	vm.Define(obj, vm.Atoms.Intern("o"), rt.ObjVal(inner))
	vm.Define(obj, vm.Atoms.Intern("e"), rt.ObjVal(vm.NewObject()))
	vm.Define(obj, pstr.SymIterator, rt.NumVal(9))
	if got := fastJSON(t, vm, rt.ObjVal(obj), Stringify{}); got != "{\"n\":null,\"o\":{\"k\":\"v\"},\"e\":{}}" {
		t.Fatalf("object = %q", got)
	}
	pretty = fastJSON(t, vm, rt.ObjVal(obj), Stringify{Indent: "\t"})
	if want := "{\n\t\"n\": null,\n\t\"o\": {\n\t\t\"k\": \"v\"\n\t},\n\t\"e\": {}\n}"; pretty != want {
		t.Fatalf("indented object = %q, want %q", pretty, want)
	}

	// Objects with no serializable entries stay compact even with an indent.
	only := vm.NewObject()
	vm.Define(only, vm.Atoms.Intern("u"), rt.Undef())
	if got := fastJSON(t, vm, rt.ObjVal(only), Stringify{Indent: "  "}); got != "{}" {
		t.Fatalf("all-undefined object = %q", got)
	}

	// Maps and other exotic kinds serialize as empty objects.
	m := vm.Alloc(rt.Obj{Kind: rt.KindMap, Entries: []rt.MapEntry{{Key: rt.NumVal(1), Value: rt.NumVal(2)}}})
	if got := fastJSON(t, vm, rt.ObjVal(m), Stringify{}); got != "{}" {
		t.Fatalf("map = %q", got)
	}

	// Errors put their name and message first, then other own entries.
	errV := vm.NewError("TypeError", "bad")
	vm.Define(errV.ID, vm.Atoms.Intern("code"), rt.NumVal(7))
	if got := fastJSON(t, vm, errV, Stringify{}); got != "{\"name\":\"TypeError\",\"message\":\"bad\",\"code\":7}" {
		t.Fatalf("error = %q", got)
	}
	bare := vm.Alloc(rt.Obj{Kind: rt.KindError})
	if got := fastJSON(t, vm, rt.ObjVal(bare), Stringify{}); got != "{\"name\":\"Error\",\"message\":\"\"}" {
		t.Fatalf("bare error = %q", got)
	}
}

func TestStringifyFastErrorsAndRestarts(t *testing.T) {
	vm := rt.NewVM()

	// BigInts throw unless BigInt.prototype.toJSON exists.
	_, _, walk, thrown := StringifyValue(vm, vm.NewArray([]rt.Value{vm.NewBigInt("1")}), Stringify{})
	if thrown == nil || walk || !stdstrings.Contains(thrownMessage(vm, thrown), "BigInt") {
		t.Fatalf("expected BigInt TypeError, walk=%v err=%s", walk, thrownMessage(vm, thrown))
	}
	vm.BigIntHasToJSON = true
	if _, _, walk, thrown = StringifyValue(vm, vm.NewBigInt("1"), Stringify{}); !walk || thrown != nil {
		t.Fatal("BigInt with toJSON must request the general walk")
	}
	vm.BigIntHasToJSON = false

	// Circular references throw a TypeError.
	cyc := vm.NewObject()
	vm.Define(cyc, vm.Atoms.Intern("me"), rt.ObjVal(cyc))
	if _, _, _, thrown = StringifyValue(vm, rt.ObjVal(cyc), Stringify{}); thrownName(vm, thrown) != "TypeError" ||
		!stdstrings.Contains(thrownMessage(vm, thrown), "circular") {
		t.Fatalf("expected circular TypeError, got %s", thrownMessage(vm, thrown))
	}
	cycArr := vm.Alloc(rt.Obj{Kind: rt.KindArray})
	vm.Heap[cycArr].Items = []rt.Value{rt.ObjVal(cycArr)}
	if _, _, _, thrown = StringifyValue(vm, rt.ObjVal(cycArr), Stringify{}); thrownName(vm, thrown) != "TypeError" {
		t.Fatal("expected circular array TypeError")
	}

	// The configured value depth bounds the fast path.
	depth := 2
	vm.Limits.MaxValueDepth = &depth
	if got := fastJSON(t, vm, nestArrays(vm, 2), Stringify{}); got != "[[1]]" {
		t.Fatalf("depth-2 array = %q", got)
	}
	_, _, _, thrown = StringifyValue(vm, nestArrays(vm, 3), Stringify{})
	if thrownName(vm, thrown) != "RangeError" || thrownMessage(vm, thrown) != "Value exceeds the maximum depth of 2." {
		t.Fatalf("expected depth RangeError, got %s", thrownMessage(vm, thrown))
	}
	vm.Limits.MaxValueDepth = nil

	restarts := map[string]rt.Value{}
	acc := vm.NewObject()
	vm.DefineAccessor(acc, vm.Atoms.Intern("g"), vm.NewNative(nil), rt.Undef())
	restarts["accessor"] = rt.ObjVal(acc)
	restarts["promise"] = vm.NewArray([]rt.Value{rt.ObjVal(vm.Alloc(rt.Obj{Kind: rt.KindPromise}))})
	custom := vm.NewObject()
	vm.Define(custom, vm.Names.ToJSON, vm.NewNative(nil))
	restarts["toJSON"] = vm.NewArray([]rt.Value{rt.NumVal(1), rt.ObjVal(custom)})
	getterProto := vm.NewObject()
	vm.DefineAccessor(getterProto, vm.Names.ToJSON, vm.NewNative(nil), rt.Undef())
	inherits := vm.Alloc(rt.Obj{Kind: rt.KindOrdinary, Proto: getterProto, HasProto: true})
	restarts["toJSON getter"] = rt.ObjVal(inherits)
	errProto := vm.NewObject()
	vm.DefineAccessor(errProto, vm.Names.Message, vm.NewNative(nil), rt.Undef())
	errObj := vm.Alloc(rt.Obj{Kind: rt.KindError, Proto: errProto, HasProto: true})
	restarts["error message getter"] = rt.ObjVal(errObj)
	nameProto := vm.NewObject()
	vm.DefineAccessor(nameProto, vm.Names.Name, vm.NewNative(nil), rt.Undef())
	errObj2 := vm.Alloc(rt.Obj{Kind: rt.KindError, Proto: nameProto, HasProto: true})
	restarts["error name getter"] = rt.ObjVal(errObj2)
	for name, v := range restarts {
		out, ok, walk, thrown := StringifyValue(vm, v, Stringify{})
		if !walk || ok || out != "" || thrown != nil {
			t.Errorf("%s: expected restart, got ok=%v walk=%v err=%v", name, ok, walk, thrown)
		}
	}
	// A replacer or property list never runs on the fast path.
	if _, _, walk, _ = StringifyValue(vm, rt.Null(), Stringify{Allow: []pstr.Atom{}}); !walk {
		t.Fatal("empty allow-list must still request the general walk")
	}

	// A built-in Date toJSON runs on the fast path.
	dateProto := vm.NewObject()
	vm.Define(dateProto, vm.Names.ToJSON, vm.NewNative(func(vm *rt.VM, this rt.Value, args []rt.Value) (rt.Value, *rt.Value) {
		return vm.StringVal("date:" + vm.QuietString(args[0])), nil
	}))
	vm.DateProtoID = dateProto
	date := vm.Alloc(rt.Obj{Kind: rt.KindOrdinary, Proto: dateProto, HasProto: true})
	holder := vm.NewObject()
	vm.Define(holder, vm.Atoms.Intern("when"), rt.ObjVal(date))
	vm.Define(holder, vm.Atoms.Intern("list"), vm.NewArray([]rt.Value{rt.ObjVal(date)}))
	if got := fastJSON(t, vm, rt.ObjVal(holder), Stringify{}); got != "{\"when\":\"date:when\",\"list\":[\"date:0\"]}" {
		t.Fatalf("native toJSON = %q", got)
	}
	if got := fastJSON(t, vm, rt.ObjVal(date), Stringify{}); got != "\"date:\"" {
		t.Fatalf("top-level native toJSON = %q", got)
	}
	vm.URLProtoID = dateProto
	vm.DateProtoID = 0
	if got := fastJSON(t, vm, rt.ObjVal(date), Stringify{}); got != "\"date:\"" {
		t.Fatalf("URL native toJSON = %q", got)
	}
	vm.URLProtoID = 0
	if _, _, walk, _ = StringifyValue(vm, rt.ObjVal(date), Stringify{}); !walk {
		t.Fatal("toJSON from an unknown prototype must request the general walk")
	}

	// A native toJSON that throws propagates its error.
	boom := vm.NewObject()
	vm.Define(boom, vm.Names.ToJSON, vm.NewNative(func(vm *rt.VM, _ rt.Value, _ []rt.Value) (rt.Value, *rt.Value) {
		e := vm.TypeError("toJSON failed")
		return rt.Undef(), &e
	}))
	vm.DateProtoID = boom
	failing := vm.Alloc(rt.Obj{Kind: rt.KindOrdinary, Proto: boom, HasProto: true})
	if _, _, _, thrown = StringifyValue(vm, vm.NewArray([]rt.Value{rt.ObjVal(failing)}), Stringify{}); thrownMessage(vm, thrown) != "toJSON failed" {
		t.Fatalf("expected toJSON error, got %q", thrownMessage(vm, thrown))
	}
}

func TestStringifyFastRevisitBudget(t *testing.T) {
	vm := rt.NewVM()
	shared := vm.NewObject()
	vm.Define(shared, vm.Atoms.Intern("a"), rt.NumVal(1))
	repeat := func(v rt.Value, n int) rt.Value {
		items := make([]rt.Value, n)
		for i := range items {
			items[i] = v
		}
		return vm.NewArray(items)
	}

	// The first visit stamps the object; the walk gives up on the 2048th revisit.
	got := fastJSON(t, vm, repeat(rt.ObjVal(shared), int(maxRevisits)), Stringify{})
	if !stdstrings.HasPrefix(got, "[{\"a\":1},{\"a\":1}") {
		t.Fatalf("unexpected shared output prefix %q", got[:20])
	}
	if _, _, walk, _ := StringifyValue(vm, repeat(rt.ObjVal(shared), int(maxRevisits)+1), Stringify{}); !walk {
		t.Fatal("expected restart once the revisit budget is spent")
	}

	// Functions are not counted against the budget.
	fn := vm.NewNative(nil)
	got = fastJSON(t, vm, repeat(fn, 3*int(maxRevisits)), Stringify{})
	if !stdstrings.HasPrefix(got, "[null,null") || stdstrings.Count(got, "null") != 3*int(maxRevisits) {
		t.Fatal("functions inside arrays must serialize as null without restarting")
	}

	// Each stringify starts a fresh walk.
	if got = fastJSON(t, vm, repeat(rt.ObjVal(shared), 10), Stringify{}); stdstrings.Count(got, "\"a\"") != 10 {
		t.Fatalf("fresh walk output %q", got)
	}
}

// --- general stringify walk -------------------------------------------------

func TestEnterStringifyArraysAndReplacer(t *testing.T) {
	vm := rt.NewVM()
	var keys []string
	var holders []rt.Value
	replacer := vm.NewNative(func(vm *rt.VM, this rt.Value, args []rt.Value) (rt.Value, *rt.Value) {
		keys = append(keys, vm.QuietString(args[0]))
		holders = append(holders, this)
		if args[1].Tag == rt.ValNum && args[1].Num == 2 {
			return rt.Undef(), nil
		}
		return args[1], nil
	})
	inner := vm.NewArray([]rt.Value{rt.NumVal(3), vm.NewNative(nil)})
	top := vm.Alloc(rt.Obj{Kind: rt.KindArray, Items: []rt.Value{rt.NumVal(1), rt.NumVal(2), inner, rt.Uninit(), vm.NewArray(nil)}})
	got := walkJSONText(t, vm, rt.ObjVal(top), Stringify{ReplacerFn: &replacer})
	if got != "[1,null,[3,null],null,[]]" {
		t.Fatalf("replacer array = %q", got)
	}
	if stdstrings.Join(keys, "|") != "|0|1|2|0|1|3|4" {
		t.Fatalf("replacer keys = %q", keys)
	}
	if hid, _ := holders[0].AsObj(); vm.Heap[hid].Kind != rt.KindOrdinary || vm.Peek(hid, vm.Atoms.Intern("")).ID != top {
		t.Fatal("the root holder must be {\"\": value}")
	}
	if hid, _ := holders[1].AsObj(); hid != top {
		t.Fatal("array elements must be replaced with the array as holder")
	}

	pretty := walkJSONText(t, vm, rt.ObjVal(top), Stringify{Indent: "--"})
	if want := "[\n--1,\n--2,\n--[\n----3,\n----null\n--],\n--null,\n--[]\n]"; pretty != want {
		t.Fatalf("indented walk = %q, want %q", pretty, want)
	}

	// Scalars, symbols, and empty containers through the general walk.
	for _, c := range []struct {
		v    rt.Value
		want string
	}{
		{rt.Null(), "null"},
		{rt.BoolVal(true), "true"},
		{rt.BoolVal(false), "false"},
		{rt.NumVal(math.Inf(1)), "null"},
		{rt.NumVal(-2.5), "-2.5"},
		{rt.SymVal(pstr.SymIterator), "{}"},
		{vm.StringVal(pstr.FromUnits([]uint16{0xd800})), "\"\\ud800\""},
		{rt.ObjVal(vm.NewObject()), "{}"},
	} {
		if got := walkJSONText(t, vm, c.v, Stringify{Indent: " "}); got != c.want {
			t.Errorf("walk %+v = %q, want %q", c.v, got, c.want)
		}
	}

	// Values that serialize to undefined at top level.
	for _, v := range []rt.Value{rt.Undef(), rt.Uninit(), vm.NewNative(nil)} {
		res, thrown := EnterStringify(vm, 0, v, Stringify{})
		if thrown != nil || res.Tag != rt.ValUndef {
			t.Fatalf("expected undefined for %+v", v)
		}
	}
}

func TestEnterStringifyObjectsAndErrors(t *testing.T) {
	vm := rt.NewVM()
	obj := vm.NewObject()
	vm.Define(obj, vm.Atoms.Intern("a"), rt.NumVal(1))
	vm.Define(obj, vm.Atoms.Intern("b"), rt.Undef())
	vm.Define(obj, vm.Atoms.Intern("c"), vm.NewArray([]rt.Value{rt.BoolVal(true)}))
	calls := 0
	vm.DefineAccessor(obj, vm.Atoms.Intern("g"), vm.NewNative(func(vm *rt.VM, this rt.Value, _ []rt.Value) (rt.Value, *rt.Value) {
		calls++
		return vm.StringVal("got"), nil
	}), rt.Undef())
	vm.Define(obj, pstr.SymToStringTag, rt.NumVal(0))

	if got := walkJSONText(t, vm, rt.ObjVal(obj), Stringify{}); got != "{\"a\":1,\"c\":[true],\"g\":\"got\"}" {
		t.Fatalf("object walk = %q", got)
	}
	if calls != 1 {
		t.Fatalf("getter calls = %d, want 1", calls)
	}
	pretty := walkJSONText(t, vm, rt.ObjVal(obj), Stringify{Indent: "  "})
	if want := "{\n  \"a\": 1,\n  \"c\": [\n    true\n  ],\n  \"g\": \"got\"\n}"; pretty != want {
		t.Fatalf("indented object walk = %q, want %q", pretty, want)
	}

	// Allow-lists pick present keys in list order.
	allow := []pstr.Atom{vm.Atoms.Intern("g"), vm.Atoms.Intern("missing"), vm.Atoms.Intern("a")}
	if got := walkJSONText(t, vm, rt.ObjVal(obj), Stringify{Allow: allow}); got != "{\"g\":\"got\",\"a\":1}" {
		t.Fatalf("allow walk = %q", got)
	}

	// Errors list name and message first.
	errV := vm.NewError("RangeError", "far")
	vm.Define(errV.ID, vm.Atoms.Intern("extra"), rt.BoolVal(true))
	if got := walkJSONText(t, vm, errV, Stringify{}); got != "{\"name\":\"RangeError\",\"message\":\"far\",\"extra\":true}" {
		t.Fatalf("error walk = %q", got)
	}
	if got := walkJSONText(t, vm, errV, Stringify{Allow: []pstr.Atom{vm.Names.Message}}); got != "{\"message\":\"far\"}" {
		t.Fatalf("error allow walk = %q", got)
	}

	// Getter failures propagate.
	bad := vm.NewObject()
	vm.DefineAccessor(bad, vm.Atoms.Intern("x"), vm.NewNative(func(vm *rt.VM, _ rt.Value, _ []rt.Value) (rt.Value, *rt.Value) {
		e := vm.TypeError("getter failed")
		return rt.Undef(), &e
	}), rt.Undef())
	if _, thrown := EnterStringify(vm, 0, rt.ObjVal(bad), Stringify{}); thrownMessage(vm, thrown) != "getter failed" {
		t.Fatalf("expected getter error, got %q", thrownMessage(vm, thrown))
	}
}

func TestEnterStringifyFailures(t *testing.T) {
	vm := rt.NewVM()
	fail := func(msg string) rt.Value {
		return vm.NewNative(func(vm *rt.VM, _ rt.Value, _ []rt.Value) (rt.Value, *rt.Value) {
			e := vm.TypeError(msg)
			return rt.Undef(), &e
		})
	}

	// Circular arrays and objects.
	arr := vm.Alloc(rt.Obj{Kind: rt.KindArray})
	vm.Heap[arr].Items = []rt.Value{rt.NumVal(1), rt.ObjVal(arr)}
	if _, thrown := EnterStringify(vm, 0, rt.ObjVal(arr), Stringify{}); !stdstrings.Contains(thrownMessage(vm, thrown), "circular") {
		t.Fatalf("expected circular array error, got %q", thrownMessage(vm, thrown))
	}
	obj := vm.NewObject()
	vm.Define(obj, vm.Atoms.Intern("list"), vm.NewArray([]rt.Value{rt.ObjVal(obj)}))
	if _, thrown := EnterStringify(vm, 0, rt.ObjVal(obj), Stringify{}); !stdstrings.Contains(thrownMessage(vm, thrown), "circular") {
		t.Fatal("expected circular object error")
	}

	// Shared but acyclic references are fine.
	leaf := vm.NewArray([]rt.Value{rt.NumVal(0)})
	if got := walkJSONText(t, vm, vm.NewArray([]rt.Value{leaf, leaf}), Stringify{}); got != "[[0],[0]]" {
		t.Fatalf("shared walk = %q", got)
	}

	// Depth beyond max(value depth, 100) throws.
	if got := walkJSONText(t, vm, nestArrays(vm, 100), Stringify{}); !stdstrings.HasPrefix(got, "[[[") {
		t.Fatal("depth 100 must serialize")
	}
	_, thrown := EnterStringify(vm, 0, nestArrays(vm, 101), Stringify{})
	if thrownName(vm, thrown) != "RangeError" || thrownMessage(vm, thrown) != "Value exceeds the maximum depth of 100." {
		t.Fatalf("expected depth error, got %q", thrownMessage(vm, thrown))
	}
	deep := 150
	vm.Limits.MaxValueDepth = &deep
	if WalkDepth(vm) != 150 {
		t.Fatalf("WalkDepth = %d", WalkDepth(vm))
	}
	if _, thrown = EnterStringify(vm, 0, nestArrays(vm, 101), Stringify{}); thrown != nil {
		t.Fatal("a larger value depth raises the walk depth")
	}
	vm.Limits.MaxValueDepth = nil

	// BigInt values throw.
	if _, thrown = EnterStringify(vm, 0, vm.NewArray([]rt.Value{vm.NewBigInt("5")}), Stringify{}); !stdstrings.Contains(thrownMessage(vm, thrown), "BigInt") {
		t.Fatal("expected BigInt error")
	}

	// toJSON and replacer failures propagate from nested positions.
	custom := vm.NewObject()
	vm.Define(custom, vm.Names.ToJSON, fail("toJSON boom"))
	if _, thrown = EnterStringify(vm, 0, vm.NewArray([]rt.Value{rt.ObjVal(custom)}), Stringify{}); thrownMessage(vm, thrown) != "toJSON boom" {
		t.Fatalf("expected toJSON error, got %q", thrownMessage(vm, thrown))
	}
	wrapper := vm.NewObject()
	vm.Define(wrapper, vm.Atoms.Intern("c"), rt.ObjVal(custom))
	if _, thrown = EnterStringify(vm, 0, rt.ObjVal(wrapper), Stringify{}); thrownMessage(vm, thrown) != "toJSON boom" {
		t.Fatal("expected nested toJSON error in object")
	}
	r := fail("replacer boom")
	if _, thrown = EnterStringify(vm, 0, rt.NumVal(1), Stringify{ReplacerFn: &r}); thrownMessage(vm, thrown) != "replacer boom" {
		t.Fatal("expected replacer error")
	}

	// toJSON gets the key and its result is serialized; functions and promises are not asked.
	var seenKey string
	keyed := vm.NewObject()
	vm.Define(keyed, vm.Names.ToJSON, vm.NewNative(func(vm *rt.VM, _ rt.Value, args []rt.Value) (rt.Value, *rt.Value) {
		seenKey = vm.QuietString(args[0])
		return vm.NewArray([]rt.Value{rt.NumVal(9)}), nil
	}))
	outer := vm.NewObject()
	vm.Define(outer, vm.Atoms.Intern("k"), rt.ObjVal(keyed))
	if got := walkJSONText(t, vm, rt.ObjVal(outer), Stringify{}); got != "{\"k\":[9]}" || seenKey != "k" {
		t.Fatalf("toJSON walk = %q key=%q", got, seenKey)
	}
	fnWithToJSON := vm.NewNative(nil)
	vm.Define(fnWithToJSON.ID, vm.Names.ToJSON, fail("must not run"))
	if res, thrown := EnterStringify(vm, 0, fnWithToJSON, Stringify{}); thrown != nil || res.Tag != rt.ValUndef {
		t.Fatal("functions must not have toJSON applied")
	}
}

// --- parsing ---------------------------------------------------------------

func TestParseValuesAndEscapes(t *testing.T) {
	vm := rt.NewVM()
	parse := func(text string) rt.Value {
		t.Helper()
		v, thrown := Parse(vm, text)
		if thrown != nil {
			t.Fatalf("Parse(%q) threw %s", text, thrownMessage(vm, thrown))
		}
		return v
	}
	num := func(text string) float64 {
		t.Helper()
		v := parse(text)
		if v.Tag != rt.ValNum {
			t.Fatalf("Parse(%q) = %+v, want number", text, v)
		}
		return v.Num
	}
	for text, want := range map[string]float64{
		"0": 0, "-1": -1, "12.5": 12.5, "1e2": 100, "1E+2": 100, "25e-1": 2.5, "-0.5": -0.5, "\t\r\n 7 ": 7,
	} {
		if got := num(text); got != want {
			t.Errorf("Parse(%q) = %v, want %v", text, got, want)
		}
	}
	if n := num("-0"); n != 0 || !math.Signbit(n) {
		t.Error("Parse(-0) must keep the sign")
	}
	if n := num("1e400"); !math.IsInf(n, 1) {
		t.Errorf("Parse(1e400) = %v, want +Inf", n)
	}
	if n := num("-1e400"); !math.IsInf(n, -1) {
		t.Errorf("Parse(-1e400) = %v, want -Inf", n)
	}
	if v := parse("true"); v.Tag != rt.ValBool || !v.B {
		t.Error("true")
	}
	if v := parse("false"); v.Tag != rt.ValBool || v.B {
		t.Error("false")
	}
	if v := parse(" null "); v.Tag != rt.ValNull {
		t.Error("null")
	}

	s := parse("\"a\\\"b\\\\c\\/d\\be\\ff\\ng\\rh\\ti\\u0041\\u00e9\\uD83D\\uDE00\"")
	if got := vm.Text(s.ID); got != "a\"b\\c/d\be\ff\ng\rh\tiAé\U0001f600" {
		t.Fatalf("escaped string = %q", got)
	}
	if got := vm.Text(parse("\"plain é\"").ID); got != "plain é" {
		t.Fatalf("plain string = %q", got)
	}
	// Two high surrogates then a low: the first stays lone, the pair combines.
	pair := parse("\"\\ud800\\ud83d\\ude00x\"")
	if units := pstr.UnitsOf(vm.Text(pair.ID)); len(units) != 4 || units[0] != 0xd800 || units[1] != 0xd83d || units[2] != 0xde00 || units[3] != 'x' {
		t.Fatalf("surrogate units = %x", units)
	}
	// A high surrogate followed by an ordinary escape.
	if units := pstr.UnitsOf(vm.Text(parse("\"\\ud800\\n\"").ID)); len(units) != 2 || units[0] != 0xd800 || units[1] != '\n' {
		t.Fatalf("lone high + newline = %x", units)
	}

	obj := parse("{ \"a\" : [ 1 , { \"b\" : [] } , {} ] , \"\" : \"e\" , \"a2\":{\"c\":null}}")
	a := vm.Peek(obj.ID, vm.Atoms.Intern("a"))
	if a.Tag != rt.ValObj || vm.Heap[a.ID].Kind != rt.KindArray || len(vm.Heap[a.ID].Items) != 3 {
		t.Fatalf("nested array = %+v", a)
	}
	b := vm.Peek(vm.Heap[a.ID].Items[1].ID, vm.Atoms.Intern("b"))
	if b.Tag != rt.ValObj || len(vm.Heap[b.ID].Items) != 0 {
		t.Fatal("nested empty array")
	}
	if e := vm.Peek(obj.ID, vm.Atoms.Intern("")); vm.Text(e.ID) != "e" {
		t.Fatal("empty key")
	}
	if got := fastJSON(t, vm, obj, Stringify{}); got != "{\"a\":[1,{\"b\":[]},{}],\"\":\"e\",\"a2\":{\"c\":null}}" {
		t.Fatalf("round trip = %q", got)
	}
	// Duplicate keys keep the last value.
	dup := parse("{\"k\":1,\"k\":2}")
	if v := vm.Peek(dup.ID, vm.Atoms.Intern("k")); v.Num != 2 || len(vm.Heap[dup.ID].Props) != 1 {
		t.Fatal("duplicate keys")
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	vm := rt.NewVM()
	bad := []string{
		" ", "-", "-a", "+1", ".5", "00", "-01", "1.e5", "1e", "1e-", "0x10", "NaN", "Infinity",
		"tru", "fals", "nul", "undefined", "'s'",
		"\"open", "\"a\\", "\"\\x\"", "\"\\u12\"", "\"\\uZZZZ\"", "\"\\u+123\"", "\"\\ud800\\u12\"", "\"tab\there\"",
		"{", "{\"a\"", "{\"a\" 1}", "{\"a\":}", "{\"a\":1", "{\"a\":1 \"b\":2}", "{\"a\":1,}", "{,}", "{1:2}",
		"[", "[1", "[1 2]", "[,1]", "[1,,2]", "]", "}",
		"[] []", "{} x", "1 2",
	}
	for _, text := range bad {
		v, thrown := Parse(vm, text)
		if thrown == nil {
			t.Errorf("Parse(%q) = %+v, want SyntaxError", text, v)
			continue
		}
		if thrownName(vm, thrown) != "SyntaxError" {
			t.Errorf("Parse(%q) threw %s", text, thrownName(vm, thrown))
		}
		if _, _, thrown = ParseRevivable(vm, text); thrown == nil {
			t.Errorf("ParseRevivable(%q) did not throw", text)
		}
	}

	// Nesting past 512 levels is a RangeError for arrays and objects.
	if _, thrown := Parse(vm, stdstrings.Repeat("[", 512)+stdstrings.Repeat("]", 512)); thrown != nil {
		t.Fatalf("512 nested arrays must parse: %s", thrownMessage(vm, thrown))
	}
	if _, thrown := Parse(vm, stdstrings.Repeat("[", 513)+stdstrings.Repeat("]", 513)); thrownName(vm, thrown) != "RangeError" {
		t.Fatal("513 nested arrays must throw RangeError")
	}
	deepObj := stdstrings.Repeat("{\"a\":", 513) + "1" + stdstrings.Repeat("}", 513)
	if _, thrown := Parse(vm, deepObj); thrownName(vm, thrown) != "RangeError" {
		t.Fatal("513 nested objects must throw RangeError")
	}
	okObj := stdstrings.Repeat("{\"a\":", 512) + "1" + stdstrings.Repeat("}", 512)
	if _, thrown := Parse(vm, okObj); thrown != nil {
		t.Fatal("512 nested objects must parse")
	}
	// Depth is released as containers close, so siblings do not accumulate.
	siblings := "[" + stdstrings.TrimSuffix(stdstrings.Repeat("[[]],", 600), ",") + "]"
	if _, thrown := Parse(vm, siblings); thrown != nil {
		t.Fatal("many shallow siblings must parse")
	}
	sibObjs := "[" + stdstrings.TrimSuffix(stdstrings.Repeat("{\"a\":{}},", 600), ",") + "]"
	if _, thrown := Parse(vm, sibObjs); thrown != nil {
		t.Fatal("many shallow object siblings must parse")
	}
}

func TestParseRevivableSnapshots(t *testing.T) {
	vm := rt.NewVM()
	item := func(v rt.Value, i int) rt.Value { return vm.Heap[v.ID].Items[i] }

	v, snap, thrown := ParseRevivable(vm, " 1.50 ")
	if thrown != nil || v.Num != 1.5 {
		t.Fatal("scalar revivable")
	}
	if src := item(snap, 0); vm.Text(src.ID) != "1.50" || item(snap, 1).Num != 1.5 {
		t.Fatalf("scalar snapshot = %q", vm.Text(src.ID))
	}

	v, snap, thrown = ParseRevivable(vm, "[\"x\", [], {\"k\": true}]")
	if thrown != nil {
		t.Fatal(thrownMessage(vm, thrown))
	}
	if item(snap, 0).ID != v.ID {
		t.Fatal("array snapshot must hold the array")
	}
	children := item(snap, 1).ID
	first := vm.Peek(children, vm.Atoms.Intern("0"))
	if vm.Text(item(first, 0).ID) != "\"x\"" || vm.Text(item(first, 1).ID) != "x" {
		t.Fatal("first child snapshot")
	}
	second := vm.Peek(children, vm.Atoms.Intern("1"))
	if item(second, 0).ID != vm.Heap[v.ID].Items[1].ID || len(vm.Heap[item(second, 1).ID].Props) != 0 {
		t.Fatal("empty array child snapshot")
	}
	third := vm.Peek(children, vm.Atoms.Intern("2"))
	k := vm.Peek(item(third, 1).ID, vm.Atoms.Intern("k"))
	if vm.Text(item(k, 0).ID) != "true" || !item(k, 1).B {
		t.Fatal("object child snapshot")
	}

	v, snap, _ = ParseRevivable(vm, "{}")
	if item(snap, 0).ID != v.ID {
		t.Fatal("empty object snapshot")
	}
	// Without snapshots, Parse leaves nothing behind.
	if _, s, _ := parseWith(vm, "[1]", false); s.Tag != rt.ValUndef {
		t.Fatal("plain parse must not record snapshots")
	}
}

// --- console formatting ----------------------------------------------------

func TestFormatValueKinds(t *testing.T) {
	vm := rt.NewVM()
	m := vm.Alloc(rt.Obj{Kind: rt.KindMap, Entries: []rt.MapEntry{
		{Key: vm.StringVal("k"), Value: rt.NumVal(1)},
		{Key: rt.NumVal(2), Value: rt.Null()},
	}})
	s := vm.Alloc(rt.Obj{Kind: rt.KindSet, Entries: []rt.MapEntry{{Key: rt.BoolVal(true)}, {Key: rt.Undef()}}})
	cases := []struct {
		v    rt.Value
		want string
	}{
		{rt.Uninit(), "undefined"},
		{rt.Null(), "null"},
		{rt.NumVal(-1.5), "-1.5"},
		{rt.NumVal(math.NaN()), "NaN"},
		{rt.BoolVal(true), "true"},
		{rt.BoolVal(false), "false"},
		{rt.SymVal(pstr.SymAsyncIterator), "Symbol(Symbol.asyncIterator)"},
		{vm.NewBigInt("-12"), "-12n"},
		{vm.NewArray([]rt.Value{rt.Undef(), rt.Uninit(), rt.Null(), vm.StringVal("s\n")}), "[undefined,,null,\"s\\n\"]"},
		{vm.NewArray(nil), "[]"},
		{rt.ObjVal(m), "Map(2) [[\"k\",1],[2,null]]"},
		{rt.ObjVal(s), "Set(2) [true,undefined]"},
		{rt.ObjVal(vm.Alloc(rt.Obj{Kind: rt.KindMap})), "Map(0) []"},
		{vm.NewError("TypeError", "nope"), "TypeError: nope"},
		{vm.NewNative(nil), "[opaque reference]"},
		{rt.ObjVal(vm.Alloc(rt.Obj{Kind: rt.KindArrayIter, Inspect: "Object [Array Iterator] {}"})), "Object [Array Iterator] {}"},
		{rt.ObjVal(vm.Alloc(rt.Obj{Kind: rt.KindHostItems})), "{}"},
		{rt.ObjVal(vm.Alloc(rt.Obj{Kind: rt.KindArguments, ClassName: "Arguments"})), "Arguments {}"},
		{vm.StringVal(pstr.FromUnits([]uint16{'a', 0xd800})), pstr.FromUnits([]uint16{'a', 0xd800})},
	}
	for _, c := range cases {
		if got := FormatValue(vm, c.v); got != c.want {
			t.Errorf("FormatValue(%+v) = %q, want %q", c.v, got, c.want)
		}
	}

	// Nested strings inside containers are quoted, carriers escaped.
	obj := vm.NewObject()
	vm.Define(obj, vm.Atoms.Intern("s"), vm.StringVal(pstr.FromUnits([]uint16{0xdc00})))
	vm.DefineAccessor(obj, vm.Atoms.Intern("set"), rt.Undef(), vm.NewNative(nil))
	vm.DefineAccessor(obj, vm.Atoms.Intern("both"), vm.NewNative(nil), vm.NewNative(nil))
	vm.Define(obj, pstr.SymIterator, rt.NumVal(1))
	if got := FormatValue(vm, rt.ObjVal(obj)); got != "{\"s\":\"\\udc00\",\"set\":[Setter],\"both\":[Getter/Setter]}" {
		t.Fatalf("object format = %q", got)
	}

	// Shared (non-circular) children print in full; circular ones are marked.
	shared := vm.NewArray([]rt.Value{rt.NumVal(1)})
	if got := FormatValue(vm, vm.NewArray([]rt.Value{shared, shared})); got != "[[1],[1]]" {
		t.Fatalf("shared format = %q", got)
	}
	selfMap := vm.Alloc(rt.Obj{Kind: rt.KindMap})
	vm.Heap[selfMap].Entries = []rt.MapEntry{{Key: rt.ObjVal(selfMap), Value: rt.NumVal(0)}}
	if got := FormatValue(vm, rt.ObjVal(selfMap)); got != "Map(1) [[[Circular],0]]" {
		t.Fatalf("circular map = %q", got)
	}

	// Deep nesting is cut off past the console depth.
	got := FormatValue(vm, nestArrays(vm, 40))
	if !stdstrings.Contains(got, "...") || stdstrings.Count(got, "[") != maxConsoleDepth+1 {
		t.Fatalf("deep format = %q", got)
	}
	got = FormatValue(vm, nestArrays(vm, maxConsoleDepth+1))
	if stdstrings.Contains(got, "...") {
		t.Fatalf("depth %d must print fully: %q", maxConsoleDepth+1, got)
	}
}

func TestFormatValueBoundsAndTextTooLong(t *testing.T) {
	ascii := stdstrings.Repeat("a", rt.MaxStringLen)
	if TextTooLong(ascii) {
		t.Fatal("exactly MaxStringLen ASCII must fit")
	}
	if !TextTooLong(ascii + "b") {
		t.Fatal("MaxStringLen+1 ASCII must be too long")
	}
	// Two bytes per unit: the byte length exceeds the limit but the unit count does not.
	if TextTooLong(stdstrings.Repeat("é", rt.MaxStringLen/2+1)) {
		t.Fatal("two-byte text within the unit limit must fit")
	}
	// Astral characters take two units each.
	if TextTooLong(stdstrings.Repeat("\U0001f600", rt.MaxStringLen/2)) {
		t.Fatal("astral text exactly at the unit limit must fit")
	}
	if !TextTooLong(stdstrings.Repeat("\U0001f600", rt.MaxStringLen/2) + "x") {
		t.Fatal("astral text past the unit limit must be too long")
	}
	if !TextTooLong(stdstrings.Repeat("\u0800", rt.MaxStringLen+1)) {
		t.Fatal("three-byte text past the unit limit must be too long")
	}

	vm := rt.NewVM()
	ok, thrown := FormatValueBounded(vm, vm.NewArray([]rt.Value{rt.NumVal(1)}))
	if thrown != nil || ok != "[1]" {
		t.Fatalf("bounded small = %q", ok)
	}
	big := vm.StringVal(ascii)
	if _, thrown = FormatValueBounded(vm, vm.NewArray([]rt.Value{big})); thrownName(vm, thrown) != "RangeError" {
		t.Fatal("formatted text past the limit must throw RangeError")
	}
	// Output stops growing once it passes three times the limit.
	text := FormatValue(vm, vm.NewArray([]rt.Value{big, big, big, big, big}))
	if len(text) > 4*(rt.MaxStringLen+3) || len(text) <= 3*rt.MaxStringLen {
		t.Fatalf("formatted length %d not bounded", len(text))
	}
}

// --- host data -------------------------------------------------------------

func TestFromDataLeaves(t *testing.T) {
	vm := rt.NewVM()
	cases := []rt.Data{
		rt.NullData(), rt.FunctionMarkerData(), rt.BoolData(true), rt.NumberData(2.5), rt.NumberData(-3),
		rt.StrData(rt.NewHostString("hé")), {Tag: rt.DataTag(99)},
	}
	for i, d := range cases {
		a := FromData(vm, d)
		b, thrown := FromDataBounded(vm, d)
		if thrown != nil {
			t.Fatalf("case %d threw", i)
		}
		if a.Tag != b.Tag || a.B != b.B || a.Num != b.Num {
			t.Fatalf("case %d: FromData %+v differs from FromDataBounded %+v", i, a, b)
		}
	}
	if v := FromData(vm, rt.FunctionMarkerData()); v.Tag != rt.ValUndef {
		t.Fatal("function marker must become undefined")
	}
	if v := FromData(vm, rt.NullData()); v.Tag != rt.ValNull {
		t.Fatal("null")
	}
	if v := FromData(vm, rt.NumberData(-3)); v.Num != -3 {
		t.Fatal("int number")
	}
	if v := FromData(vm, rt.BoolData(true)); !v.B {
		t.Fatal("bool")
	}
	if v := FromData(vm, rt.StrData(rt.NewHostString("hé"))); vm.Text(v.ID) != "hé" {
		t.Fatal("string")
	}
	if v := FromData(vm, rt.Data{Tag: rt.DataTag(99)}); v.Tag != rt.ValUndef {
		t.Fatal("unknown tag")
	}

	// Object field order and nested arrays survive.
	d := rt.ObjectData([]rt.DataField{
		{Key: rt.NewHostString("z"), Value: rt.ArrayData([]rt.Data{rt.NumberData(1), rt.ObjectData(nil)})},
		{Key: rt.NewHostString("a"), Value: rt.StrData(rt.HostString{Units: []uint16{'x', 0xdc00}})},
	})
	for _, v := range []rt.Value{FromData(vm, d), func() rt.Value { v, _ := FromDataBounded(vm, d); return v }()} {
		if got := fastJSON(t, vm, v, Stringify{}); got != "{\"z\":[1,{}],\"a\":\"x\\udc00\"}" {
			t.Fatalf("FromData object = %q", got)
		}
	}

	// The depth bound applies inside objects too, and exactly at the limit passes.
	limit := 1
	vm.Limits.MaxValueDepth = &limit
	if _, thrown := FromDataBounded(vm, rt.ArrayData([]rt.Data{rt.NumberData(1)})); thrown != nil {
		t.Fatal("depth 1 must pass")
	}
	deepObj := rt.ObjectData([]rt.DataField{{Key: rt.NewHostString("a"), Value: rt.ObjectData([]rt.DataField{
		{Key: rt.NewHostString("b"), Value: rt.NullData()},
	})}})
	_, thrown := FromDataBounded(vm, deepObj)
	if thrownName(vm, thrown) != "TypeError" || thrownMessage(vm, thrown) != "Value exceeds the maximum value depth of 1." {
		t.Fatalf("object depth error = %q", thrownMessage(vm, thrown))
	}
	if _, thrown = FromDataBounded(vm, rt.ArrayData([]rt.Data{rt.ArrayData(nil), rt.ArrayData([]rt.Data{rt.NullData()})})); thrown == nil {
		t.Fatal("array depth error in a later element")
	}
	if ValueDepth(vm) != 1 || WalkDepth(vm) != 100 {
		t.Fatal("ValueDepth/WalkDepth with a limit")
	}
	vm.Limits.MaxValueDepth = nil
	if ValueDepth(vm) != DefaultValueDepth {
		t.Fatal("default ValueDepth")
	}
}

func TestToDataKinds(t *testing.T) {
	vm := rt.NewVM()
	conv := func(v rt.Value) rt.Data {
		t.Helper()
		d, thrown := ToData(vm, v)
		if thrown != nil {
			t.Fatalf("ToData threw %s", thrownMessage(vm, thrown))
		}
		return d
	}

	// Top-level values that are not data become null.
	for _, v := range []rt.Value{rt.Undef(), rt.Uninit(), rt.SymVal(pstr.SymIterator), vm.NewNative(nil)} {
		if d := conv(v); d.Tag != rt.DataNull {
			t.Fatalf("ToData(%+v) = %+v, want null", v, d)
		}
	}
	if d := conv(rt.NumVal(math.NaN())); d.Tag != rt.DataNull {
		t.Fatal("NaN must become null")
	}
	if d := conv(rt.NumVal(0.5)); d.Tag != rt.DataNumber || d.IsInt || d.Num != 0.5 {
		t.Fatal("float number")
	}
	if d := conv(rt.BoolVal(true)); d.Tag != rt.DataBool || !d.Bool {
		t.Fatal("bool")
	}
	if d := conv(vm.StringVal(pstr.FromUnits([]uint16{0xd800, 'a'}))); len(d.Str.Units) != 2 || d.Str.Units[0] != 0xd800 {
		t.Fatalf("carrier string = %+v", d.Str)
	}

	// Arrays map holes, undefined, symbols, and functions to null.
	fn := vm.NewNative(nil)
	arr := vm.Alloc(rt.Obj{Kind: rt.KindArray, Items: []rt.Value{rt.Uninit(), rt.Undef(), rt.SymVal(pstr.SymIterator), fn, rt.NumVal(3)}})
	d := conv(rt.ObjVal(arr))
	if d.Tag != rt.DataArray || len(d.Items) != 5 || d.Items[3].Tag != rt.DataNull || d.Items[4].Int64 != 3 {
		t.Fatalf("array = %+v", d)
	}

	// Objects drop undefined/function/symbol-valued entries and __proto__ keys.
	obj := vm.NewObject()
	vm.Define(obj, vm.Atoms.Intern("__proto__"), rt.NumVal(1))
	vm.Define(obj, vm.Atoms.Intern("fn"), fn)
	vm.Define(obj, vm.Atoms.Intern("u"), rt.Undef())
	vm.Define(obj, vm.Atoms.Intern("keep"), rt.Null())
	d = conv(rt.ObjVal(obj))
	if len(d.Fields) != 1 || d.Fields[0].Key.UTF8 != "keep" || d.Fields[0].Value.Tag != rt.DataNull {
		t.Fatalf("object = %+v", d)
	}

	// Marked functions become function markers, everywhere.
	vm.MarkFunctions = true
	d = conv(rt.ObjVal(obj))
	if len(d.Fields) != 2 || d.Fields[0].Key.UTF8 != "fn" || d.Fields[0].Value.Tag != rt.DataFunctionMarker {
		t.Fatalf("marked object = %+v", d)
	}
	if d = conv(fn); d.Tag != rt.DataFunctionMarker {
		t.Fatal("marked top-level function")
	}
	vm.MarkFunctions = false

	// toJSON is applied with the property key.
	var key string
	dated := vm.NewObject()
	vm.Define(dated, vm.Names.ToJSON, vm.NewNative(func(vm *rt.VM, _ rt.Value, args []rt.Value) (rt.Value, *rt.Value) {
		key = vm.QuietString(args[0])
		return vm.StringVal("iso"), nil
	}))
	wrap := vm.NewObject()
	vm.Define(wrap, vm.Atoms.Intern("at"), rt.ObjVal(dated))
	d = conv(vm.NewArray([]rt.Value{rt.ObjVal(wrap)}))
	if key != "at" || d.Items[0].Fields[0].Value.Str.UTF8 != "iso" {
		t.Fatalf("toJSON key=%q data=%+v", key, d)
	}
	conv(vm.NewArray([]rt.Value{rt.NumVal(0), rt.ObjVal(dated)}))
	if key != "1" {
		t.Fatalf("array toJSON key = %q", key)
	}
	conv(rt.ObjVal(dated))
	if key != "" {
		t.Fatalf("top-level toJSON key = %q", key)
	}

	// Errors in toJSON, BigInts, and nested depth propagate.
	bad := vm.NewObject()
	vm.Define(bad, vm.Names.ToJSON, vm.NewNative(func(vm *rt.VM, _ rt.Value, _ []rt.Value) (rt.Value, *rt.Value) {
		e := vm.TypeError("no data")
		return rt.Undef(), &e
	}))
	for _, v := range []rt.Value{
		rt.ObjVal(bad),
		vm.NewArray([]rt.Value{rt.ObjVal(bad)}),
		rt.ObjVal(vm.Alloc(rt.Obj{Kind: rt.KindSet, Entries: []rt.MapEntry{{Key: rt.ObjVal(bad)}}})),
		func() rt.Value {
			o := vm.NewObject()
			vm.Define(o, vm.Atoms.Intern("x"), rt.ObjVal(bad))
			return rt.ObjVal(o)
		}(),
		func() rt.Value {
			e := vm.NewError("E", "m")
			vm.Define(e.ID, vm.Atoms.Intern("x"), rt.ObjVal(bad))
			return e
		}(),
	} {
		if d, thrown := ToData(vm, v); thrownMessage(vm, thrown) != "no data" || d.Tag != rt.DataNull {
			t.Fatalf("expected toJSON error for %+v", v)
		}
	}
	if _, thrown := ToData(vm, vm.NewBigInt("1")); !stdstrings.Contains(thrownMessage(vm, thrown), "BigInt") {
		t.Fatal("BigInt must throw")
	}
	limit := 2
	vm.Limits.MaxValueDepth = &limit
	if _, thrown := ToData(vm, nestArrays(vm, 2)); thrown != nil {
		t.Fatal("depth 2 must pass")
	}
	if _, thrown := ToData(vm, nestArrays(vm, 3)); thrownMessage(vm, thrown) != "Data is nested more than 2 levels deep." {
		t.Fatalf("depth error = %q", thrownMessage(vm, thrown))
	}
	vm.Limits.MaxValueDepth = nil

	// Shared, acyclic references convert fully.
	leaf := vm.NewArray([]rt.Value{rt.NumVal(1)})
	if d = conv(vm.NewArray([]rt.Value{leaf, leaf})); len(d.Items) != 2 || len(d.Items[1].Items) != 1 {
		t.Fatal("shared references")
	}

	// Errors: name/message first, then other own entries, skipping duplicates and undefined.
	e := vm.NewError("TypeError", "m")
	vm.Define(e.ID, vm.Atoms.Intern("__proto__"), rt.NumVal(1))
	vm.Define(e.ID, vm.Atoms.Intern("u"), rt.Undef())
	vm.Define(e.ID, vm.Atoms.Intern("code"), vm.StringVal("E1"))
	d = conv(e)
	if len(d.Fields) != 3 || d.Fields[0].Value.Str.UTF8 != "TypeError" || d.Fields[1].Value.Str.UTF8 != "m" || d.Fields[2].Key.UTF8 != "code" {
		t.Fatalf("error data = %+v", d)
	}

	// Host items and arguments are objects; maps and other kinds are empty objects.
	hi := vm.Alloc(rt.Obj{Kind: rt.KindHostItems})
	vm.Define(hi, vm.Atoms.Intern("h"), rt.NumVal(1))
	args := vm.Alloc(rt.Obj{Kind: rt.KindArguments})
	vm.Define(args, vm.Atoms.Intern("0"), rt.NumVal(2))
	if d = conv(rt.ObjVal(hi)); len(d.Fields) != 1 || d.Fields[0].Key.UTF8 != "h" {
		t.Fatal("host items")
	}
	if d = conv(rt.ObjVal(args)); len(d.Fields) != 1 || d.Fields[0].Key.UTF8 != "0" {
		t.Fatal("arguments")
	}
	m := vm.Alloc(rt.Obj{Kind: rt.KindMap, Entries: []rt.MapEntry{{Key: rt.NumVal(1), Value: rt.NumVal(2)}}})
	if d = conv(rt.ObjVal(m)); d.Tag != rt.DataObject || len(d.Fields) != 0 {
		t.Fatalf("map = %+v", d)
	}
	// Promises skip toJSON and become empty objects.
	p := vm.Alloc(rt.Obj{Kind: rt.KindPromise})
	vm.Define(p, vm.Names.ToJSON, rt.ObjVal(bad))
	if d = conv(rt.ObjVal(p)); d.Tag != rt.DataObject || len(d.Fields) != 0 {
		t.Fatal("promise")
	}
}

func TestHoldsRuntimeReferenceKinds(t *testing.T) {
	vm := rt.NewVM()
	for _, v := range []rt.Value{rt.Undef(), rt.Null(), rt.NumVal(1), vm.StringVal("s"), rt.ObjVal(vm.NewObject()), vm.NewArray(nil)} {
		if HoldsRuntimeReference(vm, v) {
			t.Fatalf("plain value %+v holds no runtime reference", v)
		}
	}
	for _, k := range []rt.KindTag{rt.KindMap, rt.KindSet, rt.KindError, rt.KindPromise, rt.KindNative, rt.KindHostItems, rt.KindGenerator} {
		id := vm.Alloc(rt.Obj{Kind: k})
		if !HoldsRuntimeReference(vm, rt.ObjVal(id)) {
			t.Fatalf("kind %d must hold a runtime reference", k)
		}
	}
	// Arguments objects are traversed like arrays.
	args := vm.Alloc(rt.Obj{Kind: rt.KindArguments, Items: []rt.Value{rt.NumVal(1)}})
	if HoldsRuntimeReference(vm, rt.ObjVal(args)) {
		t.Fatal("plain arguments")
	}
	vm.Heap[args].Items = append(vm.Heap[args].Items, vm.NewNative(nil))
	if !HoldsRuntimeReference(vm, rt.ObjVal(args)) {
		t.Fatal("arguments holding a function")
	}
	// Accessors are not followed; data properties of arrays are.
	obj := vm.NewObject()
	vm.DefineAccessor(obj, vm.Atoms.Intern("g"), vm.NewNative(nil), rt.Undef())
	if HoldsRuntimeReference(vm, rt.ObjVal(obj)) {
		t.Fatal("accessor functions must not count")
	}
	arr := vm.NewArray(nil)
	vm.Define(arr.ID, vm.Atoms.Intern("p"), rt.ObjVal(vm.Alloc(rt.Obj{Kind: rt.KindMap})))
	if !HoldsRuntimeReference(vm, arr) {
		t.Fatal("array property holding a Map")
	}
}

func TestKeyValueAndErrorParts(t *testing.T) {
	vm := rt.NewVM()
	if v := keyValue(vm, Key{Kind: KeyEmpty}); vm.Text(v.ID) != "" {
		t.Fatal("empty key")
	}
	if v := keyValue(vm, Key{Kind: KeyIndex, Index: 12}); vm.Text(v.ID) != "12" {
		t.Fatal("index key")
	}
	if v := keyValue(vm, Key{Kind: KeyAtom, Atom: vm.Atoms.Intern("name")}); vm.Text(v.ID) != "name" {
		t.Fatal("atom key")
	}
	if v := keyValue(vm, Key{Kind: KeyAtom, Atom: pstr.SymIterator}); v.Tag != rt.ValSym {
		t.Fatal("symbol key")
	}
	if v := keyValue(vm, Key{Kind: KeyKind(9)}); vm.Text(v.ID) != "" {
		t.Fatal("unknown key kind")
	}

	e := vm.Alloc(rt.Obj{Kind: rt.KindError})
	vm.Define(e, vm.Names.Message, rt.NumVal(5))
	if name, msg := ErrorParts(vm, e); name != "Error" || msg != "5" {
		t.Fatalf("ErrorParts = %q %q", name, msg)
	}
	vm.Define(e, vm.Names.Name, rt.Null())
	if got := ErrorToString(vm, e); got != "null: 5" {
		t.Fatalf("ErrorToString = %q", got)
	}
	vm.Define(e, vm.Names.Message, vm.StringVal(""))
	if got := ErrorToString(vm, e); got != "null" {
		t.Fatalf("ErrorToString empty message = %q", got)
	}
}

func TestEnterStringifyLargeAllowList(t *testing.T) {
	// Exercise the indexed allow-list path (> allowMapMinCount keys) and verify order.
	vm := rt.NewVM()
	obj := vm.NewObject()
	allow := make([]pstr.Atom, 0, 12)
	keys := [12]string{"k0", "k1", "k2", "k3", "k4", "k5", "k6", "k7", "k8", "k9", "k10", "k11"}
	for i, name := range keys {
		vm.Define(obj, vm.Atoms.Intern(name), rt.NumVal(float64(i)))
	}
	for i := len(keys) - 1; i >= 0; i-- {
		allow = append(allow, vm.Atoms.Intern(keys[i]))
	}
	allow = append(allow, vm.Atoms.Intern("missing"))

	got, thrown := EnterStringify(vm, 0, rt.ObjVal(obj), Stringify{Allow: allow})
	if thrown != nil {
		t.Fatalf("unexpected error: %v", thrown)
	}
	want := `{"k11":11,"k10":10,"k9":9,"k8":8,"k7":7,"k6":6,"k5":5,"k4":4,"k3":3,"k2":2,"k1":1,"k0":0}`
	if vm.Text(got.ID) != want {
		t.Fatalf("got %s, want %s", vm.Text(got.ID), want)
	}
}
