package builtins

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func newTestVM(t *testing.T) *VM {
	// Create and initialize a VM with String, Number, and Math builtins.
	t.Helper()
	vm := NewVM()
	Setup(vm)
	return vm
}

func mustStr(t *testing.T, vm *VM, v Value) string {
	t.Helper()
	if v.Kind != KindStr {
		t.Fatalf("expected string Value, got kind %d", v.Kind)
	}
	return vm.Text(v.Str)
}

func mustNum(t *testing.T, v Value) float64 {
	t.Helper()
	if v.Kind != KindNum {
		t.Fatalf("expected number Value, got kind %d", v.Kind)
	}
	return v.Num
}

func mustBool(t *testing.T, v Value) bool {
	t.Helper()
	if v.Kind != KindBool {
		t.Fatalf("expected bool Value, got kind %d", v.Kind)
	}
	return v.Bool
}

func assertJSError(t *testing.T, err error, kind, substr string) {
	// Verify err is a *JSError matching kind and optional message substring.
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s containing %q, got nil", kind, substr)
	}
	var je *JSError
	if !errors.As(err, &je) {
		t.Fatalf("expected *JSError, got %T: %v", err, err)
	}
	if je.Kind != kind {
		t.Fatalf("expected error kind %q, got %q (%s)", kind, je.Kind, je.Message)
	}
	if substr != "" && !strings.Contains(je.Message, substr) {
		t.Fatalf("expected error message containing %q, got %q", substr, je.Message)
	}
}

func TestSetupRegistersGlobalsAndMethods(t *testing.T) {
	// Verify String, Number, and Math globals and key methods are installed.
	vm := newTestVM(t)
	for _, g := range []string{"String", "Number", "Math"} {
		if _, ok := vm.Globals[g]; !ok {
			t.Fatalf("missing global %s", g)
		}
	}
	sp := vm.Realm.StringProto
	if _, ok := vm.Heap[sp].Hidden[SymIterator]; !ok {
		t.Fatalf("missing String.prototype[Symbol.iterator]")
	}
	cc := vm.Heap[sp].Props["charCodeAt"]
	if vm.Heap[cc.Obj].Fast != FastMathStrCharCodeAt {
		t.Fatalf("expected FastMathStrCharCodeAt on charCodeAt, got %v", vm.Heap[cc.Obj].Fast)
	}
}

func TestStringConstructorAndStatics(t *testing.T) {
	// Test String(), new String() rejection, fromCharCode, fromCodePoint, and String.raw.
	vm := newTestVM(t)
	strObj := vm.Globals["String"].Obj
	ctor := vm.Heap[strObj].Fn

	// new String(...) throws TypeError.
	_, err := ctor(vm, UninitValue(), nil, strObj)
	assertJSError(t, err, "TypeError", "new String(...) is not supported")

	// String() with no args returns "".
	res, err := ctor(vm, UndefValue(), nil, strObj)
	if err != nil || mustStr(t, vm, res) != "" {
		t.Fatalf("String() = %v, %v", res, err)
	}

	// String(123) and String(obj with ToPrim).
	res, err = ctor(vm, UndefValue(), []Value{NumValue(123)}, strObj)
	if err != nil || mustStr(t, vm, res) != "123" {
		t.Fatalf("String(123) = %v, %v", res, err)
	}
	objID := vm.NewObject()
	vm.Heap[objID].ToPrim = func(vm *VM, hint Hint) (Value, error) {
		if hint != HintString {
			return UndefValue(), vm.Error("wrong hint")
		}
		return vm.StringVal("custom"), nil
	}
	res, err = ctor(vm, UndefValue(), []Value{ObjValue(objID)}, strObj)
	if err != nil || mustStr(t, vm, res) != "custom" {
		t.Fatalf("String(obj) = %v, %v", res, err)
	}

	// String.fromCharCode single fast path and multi-arg + wrapping.
	res, err = vm.CallMethod(strObj, "fromCharCode", UndefValue(), NumValue(65))
	if err != nil || mustStr(t, vm, res) != "A" {
		t.Fatalf("fromCharCode(65) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(strObj, "fromCharCode", UndefValue(), NumValue(0x10041), NumValue(66))
	if err != nil || mustStr(t, vm, res) != "AB" {
		t.Fatalf("fromCharCode(0x10041, 66) = %v, %v", res, err)
	}

	// Lone surrogate via fromCharCode is preserved.
	res, err = vm.CallMethod(strObj, "fromCharCode", UndefValue(), NumValue(0xD800))
	if err != nil {
		t.Fatalf("fromCharCode(0xD800) err = %v", err)
	}
	if vm.Atoms.SRef(res.Str).WellFormed() {
		t.Fatalf("expected lone surrogate to be ill-formed")
	}

	// String.fromCodePoint valid and invalid code points.
	res, err = vm.CallMethod(strObj, "fromCodePoint", UndefValue(), NumValue(0x1F600), NumValue(65))
	if err != nil || mustStr(t, vm, res) != "😀A" {
		t.Fatalf("fromCodePoint(0x1F600, 65) = %v, %v", res, err)
	}
	for _, bad := range []float64{-1, 1.5, 0x110000, math.NaN(), math.Inf(1)} {
		_, err = vm.CallMethod(strObj, "fromCodePoint", UndefValue(), NumValue(bad))
		assertJSError(t, err, "RangeError", "out of range of code points")
	}

	// String.raw with array raw, string raw, and invalid template.
	tmplID := vm.NewObject()
	vm.Heap[tmplID].Props["raw"] = vm.NewArray([]Value{vm.StringVal("a\\n"), vm.StringVal("b"), vm.StringVal("c")})
	res, err = vm.CallMethod(strObj, "raw", UndefValue(), ObjValue(tmplID), NumValue(1), NumValue(2))
	if err != nil || mustStr(t, vm, res) != "a\\n1b2c" {
		t.Fatalf("String.raw = %v, %v", res, err)
	}

	strRawTmpl := vm.NewObject()
	vm.Heap[strRawTmpl].Props["raw"] = vm.StringVal("xy")
	res, err = vm.CallMethod(strObj, "raw", UndefValue(), ObjValue(strRawTmpl), vm.StringVal("-"))
	if err != nil || mustStr(t, vm, res) != "x-y" {
		t.Fatalf("String.raw(string raw) = %v, %v", res, err)
	}
	_, err = vm.CallMethod(strObj, "raw", UndefValue(), NumValue(42))
	assertJSError(t, err, "TypeError", "String.raw expects a template object")
}

func TestStringNullReceiverAndOpaqueArgs(t *testing.T) {
	// Nullish receivers fail with method name; opaque operands fail dataArg checks.
	vm := newTestVM(t)
	sp := vm.Realm.StringProto

	_, err := vm.CallMethod(sp, "trim", NullValue())
	assertJSError(t, err, "TypeError", "String.prototype.trim called on null or undefined.")
	_, err = vm.CallMethod(sp, "slice", UndefValue(), NumValue(0))
	assertJSError(t, err, "TypeError", "String.prototype.slice called on null or undefined.")

	prom := vm.NewPromise()
	_, err = vm.CallMethod(sp, "indexOf", vm.StringVal("abc"), prom)
	assertJSError(t, err, "TypeError", "String.indexOf expects argument 1 to be a data value.")
}

func TestStringIndexingAndSlicing(t *testing.T) {
	// Test charAt, charCodeAt, codePointAt, at, slice, substring, substr on ASCII and surrogate pairs.
	vm := newTestVM(t)
	sp := vm.Realm.StringProto
	s := vm.StringVal("A😀B")

	res, err := vm.CallMethod(sp, "charAt", s, NumValue(0))
	if err != nil || mustStr(t, vm, res) != "A" {
		t.Fatalf("charAt(0) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "charAt", s, NumValue(-1))
	if err != nil || mustStr(t, vm, res) != "" {
		t.Fatalf("charAt(-1) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "charCodeAt", s, NumValue(1))
	if err != nil || mustNum(t, res) != 0xD83D {
		t.Fatalf("charCodeAt(1) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "charCodeAt", s, NumValue(99))
	if err != nil || !math.IsNaN(mustNum(t, res)) {
		t.Fatalf("charCodeAt(99) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "codePointAt", s, NumValue(1))
	if err != nil || mustNum(t, res) != 0x1F600 {
		t.Fatalf("codePointAt(1) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "codePointAt", s, NumValue(2))
	if err != nil || mustNum(t, res) != 0xDE00 {
		t.Fatalf("codePointAt(2) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "codePointAt", s, NumValue(10))
	if err != nil || res.Kind != KindUndef {
		t.Fatalf("codePointAt(10) = %v, %v", res, err)
	}

	res, err = vm.CallMethod(sp, "at", s, NumValue(-1))
	if err != nil || mustStr(t, vm, res) != "B" {
		t.Fatalf("at(-1) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "at", s, NumValue(-10))
	if err != nil || res.Kind != KindUndef {
		t.Fatalf("at(-10) = %v, %v", res, err)
	}

	// slice, substring, substr.
	res, err = vm.CallMethod(sp, "slice", s, NumValue(1), NumValue(3))
	if err != nil || mustStr(t, vm, res) != "😀" {
		t.Fatalf("slice(1,3) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "slice", vm.StringVal("hello"), NumValue(-3), NumValue(-1))
	if err != nil || mustStr(t, vm, res) != "ll" {
		t.Fatalf("slice(-3,-1) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "substring", vm.StringVal("hello"), NumValue(4), NumValue(1))
	if err != nil || mustStr(t, vm, res) != "ell" {
		t.Fatalf("substring(4,1) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "substr", vm.StringVal("hello"), NumValue(-3), NumValue(2))
	if err != nil || mustStr(t, vm, res) != "ll" {
		t.Fatalf("substr(-3,2) = %v, %v", res, err)
	}
}

func TestStringSearchMethods(t *testing.T) {
	// Test indexOf, lastIndexOf, includes, startsWith, endsWith (including RegExp rejection).
	vm := newTestVM(t)
	sp := vm.Realm.StringProto
	s := vm.StringVal("banana")

	res, err := vm.CallMethod(sp, "indexOf", s, vm.StringVal("an"), NumValue(2))
	if err != nil || mustNum(t, res) != 3 {
		t.Fatalf("indexOf = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "lastIndexOf", s, vm.StringVal("an"), NumValue(2))
	if err != nil || mustNum(t, res) != 1 {
		t.Fatalf("lastIndexOf = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "lastIndexOf", s, vm.StringVal("an"), NumValue(math.NaN()))
	if err != nil || mustNum(t, res) != 3 {
		t.Fatalf("lastIndexOf(NaN) = %v, %v", res, err)
	}

	// UTF-16 non-ASCII search.
	u := vm.StringVal("a😀b😀c")
	res, err = vm.CallMethod(sp, "indexOf", u, vm.StringVal("😀"), NumValue(2))
	if err != nil || mustNum(t, res) != 4 {
		t.Fatalf("UTF-16 indexOf = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "lastIndexOf", u, vm.StringVal("😀"), NumValue(3))
	if err != nil || mustNum(t, res) != 1 {
		t.Fatalf("UTF-16 lastIndexOf = %v, %v", res, err)
	}

	// includes, startsWith, endsWith.
	res, err = vm.CallMethod(sp, "includes", s, vm.StringVal("nan"))
	if err != nil || !mustBool(t, res) {
		t.Fatalf("includes = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "startsWith", s, vm.StringVal("na"), NumValue(2))
	if err != nil || !mustBool(t, res) {
		t.Fatalf("startsWith = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "endsWith", s, vm.StringVal("ana"), NumValue(4))
	if err != nil || !mustBool(t, res) {
		t.Fatalf("endsWith = %v, %v", res, err)
	}

	// RegExp rejection.
	re, err := vm.NewRegExp("a", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []string{"includes", "startsWith", "endsWith"} {
		_, err = vm.CallMethod(sp, m, s, re)
		assertJSError(t, err, "TypeError", "cannot take a regular expression")
	}
}

func TestStringTransformPadRepeatConcatTrim(t *testing.T) {
	// Test case conversion, JS whitespace trimming, padStart/padEnd, repeat, concat, toString/valueOf.
	vm := newTestVM(t)
	sp := vm.Realm.StringProto

	res, err := vm.CallMethod(sp, "toUpperCase", vm.StringVal("abc"))
	if err != nil || mustStr(t, vm, res) != "ABC" {
		t.Fatalf("toUpperCase = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "toLowerCase", vm.StringVal("ABC"))
	if err != nil || mustStr(t, vm, res) != "abc" {
		t.Fatalf("toLowerCase = %v, %v", res, err)
	}
	ws := vm.StringVal("\uFEFF \t\u2003hello\u3000\n")
	res, err = vm.CallMethod(sp, "trim", ws)
	if err != nil || mustStr(t, vm, res) != "hello" {
		t.Fatalf("trim = %q, %v", mustStr(t, vm, res), err)
	}
	res, err = vm.CallMethod(sp, "trimStart", vm.StringVal("  hi  "))
	if err != nil || mustStr(t, vm, res) != "hi  " {
		t.Fatalf("trimStart = %q, %v", mustStr(t, vm, res), err)
	}
	res, err = vm.CallMethod(sp, "trimEnd", vm.StringVal("  hi  "))
	if err != nil || mustStr(t, vm, res) != "  hi" {
		t.Fatalf("trimEnd = %q, %v", mustStr(t, vm, res), err)
	}

	// padStart / padEnd ASCII and UTF-16.
	res, err = vm.CallMethod(sp, "padStart", vm.StringVal("5"), NumValue(4), vm.StringVal("0"))
	if err != nil || mustStr(t, vm, res) != "0005" {
		t.Fatalf("padStart = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "padEnd", vm.StringVal("hi"), NumValue(5), vm.StringVal("ab"))
	if err != nil || mustStr(t, vm, res) != "hiaba" {
		t.Fatalf("padEnd = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "padStart", vm.StringVal("x"), NumValue(3), vm.StringVal("😀"))
	if err != nil || mustStr(t, vm, res) != "😀x" {
		t.Fatalf("padStart UTF-16 = %v, %v", res, err)
	}

	// repeat valid and invalid counts.
	res, err = vm.CallMethod(sp, "repeat", vm.StringVal("ab"), NumValue(3))
	if err != nil || mustStr(t, vm, res) != "ababab" {
		t.Fatalf("repeat(3) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "repeat", vm.StringVal("ab"), NumValue(0))
	if err != nil || mustStr(t, vm, res) != "" {
		t.Fatalf("repeat(0) = %v, %v", res, err)
	}
	_, err = vm.CallMethod(sp, "repeat", vm.StringVal("ab"), NumValue(-1))
	assertJSError(t, err, "RangeError", "finite non-negative count")
	_, err = vm.CallMethod(sp, "repeat", vm.StringVal("ab"), NumValue(math.Inf(1)))
	assertJSError(t, err, "RangeError", "finite non-negative count")

	// concat and toString/valueOf.
	res, err = vm.CallMethod(sp, "concat", vm.StringVal("a"), vm.StringVal("b"), NumValue(3))
	if err != nil || mustStr(t, vm, res) != "ab3" {
		t.Fatalf("concat = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "valueOf", vm.StringVal("ok"))
	if err != nil || mustStr(t, vm, res) != "ok" {
		t.Fatalf("valueOf = %v, %v", res, err)
	}
}

func TestStringSplitAndReplace(t *testing.T) {
	// Test split (string, empty sep, limit, RegExp) and replace/replaceAll (template, callback, RegExp, UTF-16).
	vm := newTestVM(t)
	sp := vm.Realm.StringProto

	res, err := vm.CallMethod(sp, "split", vm.StringVal("a,b,c"), vm.StringVal(","), NumValue(2))
	if err != nil {
		t.Fatal(err)
	}
	items := vm.Heap[res.Obj].Items
	if len(items) != 2 || mustStr(t, vm, items[0]) != "a" || mustStr(t, vm, items[1]) != "b" {
		t.Fatalf("split(limit=2) = %v", items)
	}

	res, err = vm.CallMethod(sp, "split", vm.StringVal("ab"), vm.StringVal(""))
	if err != nil || len(vm.Heap[res.Obj].Items) != 2 {
		t.Fatalf("split('') = %v, %v", res, err)
	}

	reComma, _ := vm.NewRegExp(",\\s*", "")
	res, err = vm.CallMethod(sp, "split", vm.StringVal("a, b,c"), reComma)
	if err != nil || len(vm.Heap[res.Obj].Items) != 3 {
		t.Fatalf("split(regexp) = %v, %v", res, err)
	}

	// replace with template tokens $$, $&, $backtick, $'.
	res, err = vm.CallMethod(sp, "replace", vm.StringVal("abc"), vm.StringVal("b"), vm.StringVal("[$$|$&|$\x60|$']"))
	if err != nil || mustStr(t, vm, res) != "a[$|b|a|c]c" {
		t.Fatalf("replace template = %q, %v", mustStr(t, vm, res), err)
	}

	// replaceAll with empty needle.
	res, err = vm.CallMethod(sp, "replaceAll", vm.StringVal("ab"), vm.StringVal(""), vm.StringVal("-"))
	if err != nil || mustStr(t, vm, res) != "-a-b-" {
		t.Fatalf("replaceAll('') = %q, %v", mustStr(t, vm, res), err)
	}

	// replace with UTF-16 non-ASCII strings.
	res, err = vm.CallMethod(sp, "replaceAll", vm.StringVal("😀x😀"), vm.StringVal("😀"), vm.StringVal("!"))
	if err != nil || mustStr(t, vm, res) != "!x!" {
		t.Fatalf("replaceAll UTF-16 = %q, %v", mustStr(t, vm, res), err)
	}

	// replaceAll with callback frame stepping.
	cb := vm.NewCallback(func(vm *VM, args []Value) (Value, error) {
		m := vm.Text(args[0].Str)
		off := int(args[1].Num)
		return vm.StringVal(strings.ToUpper(m) + string(rune('0'+off))), nil
	})
	res, err = vm.CallMethod(sp, "replaceAll", vm.StringVal("ababa"), vm.StringVal("a"), cb)
	if err != nil || mustStr(t, vm, res) != "A0bA2bA4" {
		t.Fatalf("replaceAll callback = %q, %v", mustStr(t, vm, res), err)
	}

	// replaceAll with non-global RegExp throws TypeError.
	reNonG, _ := vm.NewRegExp("a", "")
	_, err = vm.CallMethod(sp, "replaceAll", vm.StringVal("aaa"), reNonG, vm.StringVal("b"))
	assertJSError(t, err, "TypeError", "non-global RegExp")

	// replaceAll with global RegExp succeeds.
	reG, _ := vm.NewRegExp("a", "g")
	res, err = vm.CallMethod(sp, "replaceAll", vm.StringVal("aba"), reG, vm.StringVal("x"))
	if err != nil || mustStr(t, vm, res) != "xbx" {
		t.Fatalf("replaceAll(/a/g) = %q, %v", mustStr(t, vm, res), err)
	}
}

func TestStringMatchSearchNormalizeWellFormedAndIterator(t *testing.T) {
	// Test match, matchAll, search, normalize, isWellFormed, toWellFormed, and [Symbol.iterator].
	vm := newTestVM(t)
	sp := vm.Realm.StringProto

	reG, _ := vm.NewRegExp("[0-9]+", "g")
	res, err := vm.CallMethod(sp, "match", vm.StringVal("a12b34"), reG)
	if err != nil || len(vm.Heap[res.Obj].Items) != 2 {
		t.Fatalf("match = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "matchAll", vm.StringVal("a12b34"), reG)
	if err != nil || len(vm.Heap[res.Obj].IterItems) != 2 {
		t.Fatalf("matchAll = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "search", vm.StringVal("😀abc"), vm.StringVal("bc"))
	if err != nil || mustNum(t, res) != 3 {
		t.Fatalf("search UTF-16 offset = %v, %v", res, err)
	}

	// normalize NFC, NFD, NFKC, and invalid form.
	decomposed := vm.StringVal("e\u0301")
	res, err = vm.CallMethod(sp, "normalize", decomposed, vm.StringVal("NFC"))
	if err != nil || mustStr(t, vm, res) != "\u00E9" {
		t.Fatalf("normalize NFC = %q, %v", mustStr(t, vm, res), err)
	}
	res, err = vm.CallMethod(sp, "normalize", vm.StringVal("\u00E9"), vm.StringVal("NFD"))
	if err != nil || mustStr(t, vm, res) != "e\u0301" {
		t.Fatalf("normalize NFD = %q, %v", mustStr(t, vm, res), err)
	}
	res, err = vm.CallMethod(sp, "normalize", vm.StringVal("\uFB01"), vm.StringVal("NFKC"))
	if err != nil || mustStr(t, vm, res) != "fi" {
		t.Fatalf("normalize NFKC = %q, %v", mustStr(t, vm, res), err)
	}
	_, err = vm.CallMethod(sp, "normalize", vm.StringVal("a"), vm.StringVal("BAD"))
	assertJSError(t, err, "RangeError", "String.normalize expects the form")

	// isWellFormed and toWellFormed on lone surrogate.
	lone := StrValue(vm.Atoms.AllocUnits([]uint16{'a', 0xD800, 'b'}))
	res, err = vm.CallMethod(sp, "isWellFormed", lone)
	if err != nil || mustBool(t, res) {
		t.Fatalf("isWellFormed(lone) = %v, %v", res, err)
	}
	res, err = vm.CallMethod(sp, "toWellFormed", lone)
	if err != nil || mustStr(t, vm, res) != "a\uFFFDb" {
		t.Fatalf("toWellFormed(lone) = %q, %v", mustStr(t, vm, res), err)
	}

	// [Symbol.iterator] splits by Unicode code points (keeping surrogate pairs intact).
	iterFn := vm.Heap[sp].Hidden[SymIterator]
	iterVal, err := vm.Heap[iterFn.Obj].Fn(vm, vm.StringVal("A😀B"), nil, iterFn.Obj)
	if err != nil {
		t.Fatal(err)
	}
	iterItems := vm.Heap[iterVal.Obj].IterItems
	if len(iterItems) != 3 || mustStr(t, vm, iterItems[1]) != "😀" {
		t.Fatalf("iterator items = %v", iterItems)
	}
}

type mockLocale struct {
	gotTags []string
	gotOpts *CollatorOptions
}

func (m *mockLocale) Compare(a, b string, tags []string, opts *CollatorOptions) (int, error) {
	m.gotTags = tags
	m.gotOpts = opts
	return strings.Compare(a, b), nil
}

func (m *mockLocale) FormatNumber(x float64, _ []Value) (string, error) {
	return "LOC:" + NumToString(x), nil
}

func TestStringLocaleCompareAndOptions(t *testing.T) {
	// Test default NFCOrder and LocaleProvider with validated collator options.
	vm := newTestVM(t)
	sp := vm.Realm.StringProto

	// Default NFCOrder treats precomposed and decomposed accented chars as equal.
	res, err := vm.CallMethod(sp, "localeCompare", vm.StringVal("\u00E9"), vm.StringVal("e\u0301"))
	if err != nil || mustNum(t, res) != 0 {
		t.Fatalf("localeCompare NFC equal = %v, %v", res, err)
	}

	// Null locales or options throw TypeError.
	_, err = vm.CallMethod(sp, "localeCompare", vm.StringVal("a"), vm.StringVal("b"), NullValue())
	assertJSError(t, err, "TypeError", "cannot take null locales or options")

	// Invalid language tag throws RangeError.
	_, err = vm.CallMethod(sp, "localeCompare", vm.StringVal("a"), vm.StringVal("b"), vm.StringVal("en_US"))
	assertJSError(t, err, "RangeError", "invalid language tag")

	// Valid locale and options pass through to LocaleProvider.
	ml := &mockLocale{}
	vm.Locale = ml
	optID := vm.NewObject()
	vm.Heap[optID].Props["usage"] = vm.StringVal("search")
	vm.Heap[optID].Props["sensitivity"] = vm.StringVal("base")
	vm.Heap[optID].Props["numeric"] = BoolValue(true)
	vm.Heap[optID].Props["caseFirst"] = vm.StringVal("upper")
	vm.Heap[optID].Props["ignorePunctuation"] = BoolValue(true)
	res, err = vm.CallMethod(sp, "localeCompare", vm.StringVal("a"), vm.StringVal("b"), vm.StringVal("en-US"), ObjValue(optID))
	if err != nil || mustNum(t, res) != -1 {
		t.Fatalf("localeCompare mock = %v, %v", res, err)
	}
	if len(ml.gotTags) != 1 || ml.gotTags[0] != "en-US" {
		t.Fatalf("got tags %v", ml.gotTags)
	}
	if ml.gotOpts == nil || ml.gotOpts.Usage != UsageSearch || !ml.gotOpts.IgnorePunctuation || ml.gotOpts.Numeric == nil || !*ml.gotOpts.Numeric {
		t.Fatalf("unexpected collator options: %+v", ml.gotOpts)
	}

	// Invalid option value throws RangeError.
	badOpt := vm.NewObject()
	vm.Heap[badOpt].Props["usage"] = vm.StringVal("invalid")
	_, err = vm.CallMethod(sp, "localeCompare", vm.StringVal("a"), vm.StringVal("b"), UndefValue(), ObjValue(badOpt))
	assertJSError(t, err, "RangeError", "usage must be either")
}
