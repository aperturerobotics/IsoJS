package object

import (
	"math"
	"strings"
	"testing"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

func tryStatic(vm *runtime.VM, global, method string, args ...runtime.Value) (runtime.Value, error) {
	g := vm.GetGlobal(global)
	fn, err := vm.GetProp(g.Obj, method)
	if err != nil {
		return runtime.UndefValue(), err
	}
	return vm.Call(fn, g, args)
}

func callOn(t *testing.T, vm *runtime.VM, recv runtime.Value, holder runtime.Id, method string, args ...runtime.Value) (runtime.Value, error) {
	t.Helper()
	fn, err := vm.GetProp(holder, method)
	if err != nil {
		t.Fatalf("lookup %s failed: %v", method, err)
	}
	return vm.Call(fn, recv, args)
}

func plain(vm *runtime.VM, kv ...any) runtime.Value {
	id := vm.NewPlainObject()
	for i := 0; i+1 < len(kv); i += 2 {
		vm.Obj(id).SetOwn(kv[i].(string), kv[i+1].(runtime.Value), runtime.PropDefault)
	}
	return runtime.ObjValue(id)
}

func nativeFn(vm *runtime.VM, name string, f func(this runtime.Value, args []runtime.Value) runtime.Value) runtime.Value {
	return vm.NewNativeFn(name, 2, func(_ *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return f(this, args), nil
	}, runtime.UndefValue())
}

func str(s string) runtime.Value  { return runtime.StrValue(s) }
func num(n float64) runtime.Value { return runtime.NumValue(n) }

func TestObjectStaticsEdgeCases(t *testing.T) {
	vm := setupVM()
	undef, null := runtime.UndefValue(), runtime.NullValue()

	// Object() constructor variants.
	objCtor := vm.GetGlobal("Object")
	o := plain(vm, "a", num(1))
	if v, err := vm.Call(objCtor, undef, []runtime.Value{o}); err != nil || v.Obj != o.Obj {
		t.Fatalf("Object(obj) = %+v, %v", v, err)
	}
	for _, arg := range []runtime.Value{null, num(3)} {
		if v, err := vm.Call(objCtor, undef, []runtime.Value{arg}); err != nil || !v.IsObj() {
			t.Fatalf("Object(%+v) = %+v, %v", arg, v, err)
		}
	}

	// Errors for nullish inputs.
	for _, m := range []string{"keys", "values", "entries", "fromEntries", "hasOwn", "getPrototypeOf", "getOwnPropertyDescriptor", "getOwnPropertyDescriptors", "getOwnPropertyNames", "assign"} {
		if _, err := tryStatic(vm, "Object", m, null); err == nil {
			t.Fatalf("Object.%s(null) should throw", m)
		}
	}
	if _, err := tryStatic(vm, "Object", "assign", num(1)); err == nil {
		t.Fatal("Object.assign(1) should throw")
	}
	if _, err := tryStatic(vm, "Object", "fromEntries", vm.NewArray([]runtime.Value{num(1)})); err == nil {
		t.Fatal("fromEntries with non-entry should throw")
	}

	// Strings and arrays expose index keys.
	keys := callStatic(t, vm, "Object", "keys", str("hé"))
	if items := vm.Obj(keys.Obj).ArrayItems; len(items) != 2 || items[1].Str != "1" {
		t.Fatalf("Object.keys(string) = %+v", items)
	}
	arr := vm.NewArray([]runtime.Value{str("x"), str("y")})
	vals := callStatic(t, vm, "Object", "values", arr)
	if items := vm.Obj(vals.Obj).ArrayItems; len(items) != 2 || items[0].Str != "x" {
		t.Fatalf("Object.values(array) = %+v", items)
	}
	if v := callStatic(t, vm, "Object", "keys", num(5)); len(vm.Obj(v.Obj).ArrayItems) != 0 {
		t.Fatal("Object.keys(5) should be empty")
	}

	// hasOwn on strings and arrays.
	for _, c := range []struct {
		target runtime.Value
		key    string
		want   bool
	}{
		{str("abc"), "length", true},
		{str("abc"), "2", true},
		{str("abc"), "3", false},
		{arr, "length", true},
		{arr, "1", true},
		{arr, "5", false},
		{num(1), "x", false},
	} {
		if got := callStatic(t, vm, "Object", "hasOwn", c.target, str(c.key)).Bool; got != c.want {
			t.Fatalf("hasOwn(%+v, %q) = %v", c.target, c.key, got)
		}
	}

	// assign skips nullish sources and copies strings and accessors.
	getter := nativeFn(vm, "get", func(runtime.Value, []runtime.Value) runtime.Value { return num(42) })
	src := vm.NewPlainObject()
	vm.Obj(src).DefineAccessor("acc", getter, undef, runtime.PropEnumerable|runtime.PropConfigurable)
	target := plain(vm)
	callStatic(t, vm, "Object", "assign", target, null, runtime.ObjValue(src), str("q"))
	if v, _ := vm.GetProp(target.Obj, "acc"); v.Num != 42 {
		t.Fatalf("assign accessor value = %+v", v)
	}
	if v, _ := vm.GetProp(target.Obj, "0"); v.Str != "q" {
		t.Fatalf("assign string index = %+v", v)
	}

	// Primitive and null-prototype handling.
	if v := callStatic(t, vm, "Object", "getPrototypeOf", num(1)); v.Obj != vm.Realm.ObjectProto {
		t.Fatal("getPrototypeOf(1) should be Object.prototype")
	}
	bare := callStatic(t, vm, "Object", "create", null)
	if v := callStatic(t, vm, "Object", "getPrototypeOf", bare); !v.IsNull() {
		t.Fatalf("getPrototypeOf(create(null)) = %+v", v)
	}
	if _, err := tryStatic(vm, "Object", "create", num(1)); err == nil {
		t.Fatal("Object.create(1) should throw")
	}
	withProps := callStatic(t, vm, "Object", "create", null, plain(vm, "p", plain(vm, "value", num(7), "enumerable", runtime.BoolValue(true))))
	if v, _ := vm.GetProp(withProps.Obj, "p"); v.Num != 7 {
		t.Fatalf("create with props = %+v", v)
	}
	if _, err := tryStatic(vm, "Object", "create", null, plain(vm, "p", num(1))); err == nil {
		t.Fatal("create with non-object descriptor should throw")
	}

	// Integrity on primitives.
	if !callStatic(t, vm, "Object", "isFrozen", num(1)).Bool || !callStatic(t, vm, "Object", "isSealed", num(1)).Bool {
		t.Fatal("primitives are frozen and sealed")
	}
	if callStatic(t, vm, "Object", "isExtensible", num(1)).Bool {
		t.Fatal("primitives are not extensible")
	}
	sealed := plain(vm, "s", num(1))
	callStatic(t, vm, "Object", "seal", sealed)
	if !callStatic(t, vm, "Object", "isSealed", sealed).Bool || callStatic(t, vm, "Object", "isFrozen", sealed).Bool {
		t.Fatal("seal should seal but not freeze")
	}
	ne := plain(vm)
	callStatic(t, vm, "Object", "preventExtensions", ne)
	if callStatic(t, vm, "Object", "isExtensible", ne).Bool {
		t.Fatal("preventExtensions had no effect")
	}
	if _, err := tryStatic(vm, "Object", "defineProperty", ne, str("x"), plain(vm, "value", num(1))); err == nil {
		t.Fatal("defineProperty on non-extensible should throw")
	}
	for _, m := range []string{"freeze", "seal", "preventExtensions"} {
		if v := callStatic(t, vm, "Object", m, num(2)); v.Num != 2 {
			t.Fatalf("Object.%s(2) = %+v", m, v)
		}
	}
}

func TestObjectDescriptorsAndNames(t *testing.T) {
	vm := setupVM()
	undef := runtime.UndefValue()
	o := plain(vm)
	getter := nativeFn(vm, "get", func(runtime.Value, []runtime.Value) runtime.Value { return str("got") })
	callStatic(t, vm, "Object", "defineProperty", o, str("acc"), plain(vm, "get", getter, "enumerable", runtime.BoolValue(true)))
	callStatic(t, vm, "Object", "defineProperties", o, plain(vm,
		"w", plain(vm, "value", num(1), "writable", runtime.BoolValue(true), "configurable", runtime.BoolValue(true)),
		"h", plain(vm, "value", num(2)),
	))
	if v, _ := vm.GetProp(o.Obj, "acc"); v.Str != "got" {
		t.Fatalf("accessor get = %+v", v)
	}
	if _, err := tryStatic(vm, "Object", "defineProperty", num(1), str("x"), plain(vm)); err == nil {
		t.Fatal("defineProperty on primitive should throw")
	}
	if _, err := tryStatic(vm, "Object", "defineProperties", num(1), plain(vm)); err == nil {
		t.Fatal("defineProperties on primitive should throw")
	}
	if _, err := tryStatic(vm, "Object", "defineProperties", o, runtime.NullValue()); err == nil {
		t.Fatal("defineProperties(o, null) should throw")
	}

	accDesc := callStatic(t, vm, "Object", "getOwnPropertyDescriptor", o, str("acc"))
	if g, _ := vm.GetProp(accDesc.Obj, "get"); !g.IsObj() {
		t.Fatalf("accessor descriptor get = %+v", g)
	}
	hDesc := callStatic(t, vm, "Object", "getOwnPropertyDescriptor", o, str("h"))
	for _, k := range []string{"writable", "enumerable", "configurable"} {
		if v, _ := vm.GetProp(hDesc.Obj, k); v.Bool {
			t.Fatalf("h.%s should be false", k)
		}
	}
	if v := callStatic(t, vm, "Object", "getOwnPropertyDescriptor", o, str("missing")); !v.IsUndef() {
		t.Fatal("missing descriptor should be undefined")
	}
	if v := callStatic(t, vm, "Object", "getOwnPropertyDescriptor", num(1), str("x")); !v.IsUndef() {
		t.Fatal("primitive descriptor should be undefined")
	}
	all := callStatic(t, vm, "Object", "getOwnPropertyDescriptors", o)
	if len(vm.Obj(all.Obj).Props) != 3 {
		t.Fatalf("getOwnPropertyDescriptors count = %d", len(vm.Obj(all.Obj).Props))
	}
	callStatic(t, vm, "Object", "getOwnPropertyDescriptors", num(1))

	names := callStatic(t, vm, "Object", "getOwnPropertyNames", o)
	if n := len(vm.Obj(names.Obj).ArrayItems); n != 3 {
		t.Fatalf("getOwnPropertyNames count = %d", n)
	}
	arrNames := callStatic(t, vm, "Object", "getOwnPropertyNames", vm.NewArray([]runtime.Value{num(1)}))
	if items := vm.Obj(arrNames.Obj).ArrayItems; len(items) != 2 || items[1].Str != "length" {
		t.Fatalf("array names = %+v", items)
	}
	callStatic(t, vm, "Object", "getOwnPropertyNames", num(1))

	// Object.prototype methods.
	op := vm.Realm.ObjectProto
	if v, _ := callOn(t, vm, o, op, "hasOwnProperty", str("h")); !v.Bool {
		t.Fatal("hasOwnProperty(h) = false")
	}
	if v, _ := callOn(t, vm, o, op, "propertyIsEnumerable", str("acc")); !v.Bool {
		t.Fatal("acc should be enumerable")
	}
	if v, _ := callOn(t, vm, o, op, "propertyIsEnumerable", str("h")); v.Bool {
		t.Fatal("h should not be enumerable")
	}
	if v, _ := callOn(t, vm, num(1), op, "propertyIsEnumerable", str("h")); v.Bool {
		t.Fatal("primitive propertyIsEnumerable should be false")
	}
	if v, _ := callOn(t, vm, runtime.ObjValue(op), op, "isPrototypeOf", o); !v.Bool {
		t.Fatal("Object.prototype.isPrototypeOf(o) = false")
	}
	if v, _ := callOn(t, vm, o, op, "isPrototypeOf", plain(vm)); v.Bool {
		t.Fatal("o.isPrototypeOf(other) = true")
	}
	if v, _ := callOn(t, vm, o, op, "isPrototypeOf", num(1)); v.Bool {
		t.Fatal("isPrototypeOf(primitive) = true")
	}
	for _, m := range []string{"hasOwnProperty", "isPrototypeOf", "propertyIsEnumerable", "valueOf"} {
		if _, err := callOn(t, vm, undef, op, m, str("x")); err == nil {
			t.Fatalf("%s on undefined should throw", m)
		}
	}
	if v, _ := callOn(t, vm, o, op, "valueOf"); v.Obj != o.Obj {
		t.Fatal("valueOf should return this")
	}
	for _, c := range []struct {
		recv runtime.Value
		want string
	}{
		{o, "[object Object]"},
		{vm.NewArray(nil), "[object Array]"},
		{runtime.NullValue(), "[object Null]"},
		{vm.GetGlobal("JSON"), "[object JSON]"},
	} {
		if v, _ := callOn(t, vm, c.recv, op, "toString"); v.Str != c.want {
			t.Fatalf("toString = %q, want %q", v.Str, c.want)
		}
	}
	if v, _ := callOn(t, vm, o, op, "toLocaleString"); v.Str != "[object Object]" {
		t.Fatalf("toLocaleString = %q", v.Str)
	}
}

func TestFunctionPrototypeEdgeCases(t *testing.T) {
	vm := setupVM()
	undef := runtime.UndefValue()
	fp := vm.Realm.FunctionProto
	collect := nativeFn(vm, "collect", func(this runtime.Value, args []runtime.Value) runtime.Value {
		total := this.Num
		for _, a := range args {
			total += a.Num
		}
		return num(total)
	})
	if v, err := callOn(t, vm, collect, fp, "call", num(1), num(2), num(3)); err != nil || v.Num != 6 {
		t.Fatalf("call = %+v, %v", v, err)
	}
	if v, err := callOn(t, vm, collect, fp, "apply", num(1), vm.NewArray([]runtime.Value{num(4)})); err != nil || v.Num != 5 {
		t.Fatalf("apply = %+v, %v", v, err)
	}
	if v, err := callOn(t, vm, collect, fp, "apply", num(9)); err != nil || v.Num != 9 {
		t.Fatalf("apply without args = %+v, %v", v, err)
	}
	arrayLike := plain(vm, "length", num(2), "0", num(1), "1", num(1))
	if v, err := callOn(t, vm, collect, fp, "apply", num(0), arrayLike); err != nil || v.Num != 2 {
		t.Fatalf("apply(array-like) = %+v, %v", v, err)
	}
	if v, err := callOn(t, vm, collect, fp, "toString"); err != nil || !strings.Contains(v.Str, "collect") {
		t.Fatalf("toString = %+v, %v", v, err)
	}
	if _, err := callOn(t, vm, num(1), fp, "toString"); err == nil {
		t.Fatal("toString on non-function should throw")
	}
	if _, err := callOn(t, vm, plain(vm), fp, "toString"); err == nil {
		t.Fatal("toString on plain object should throw")
	}
	if _, err := callOn(t, vm, num(1), fp, "bind"); err == nil {
		t.Fatal("bind on primitive should throw")
	}
	if _, err := callOn(t, vm, plain(vm), fp, "bind"); err == nil {
		t.Fatal("bind on plain object should throw")
	}
	bound, _ := callOn(t, vm, collect, fp, "bind", num(0), num(1), num(2), num(3))
	if l, _ := vm.GetProp(bound.Obj, "length"); l.Num != 0 {
		t.Fatalf("bound length = %v", l.Num)
	}
	if _, err := vm.GetProp(fp, "caller"); err == nil {
		t.Fatal("caller accessor should throw")
	}
	if _, err := vm.Call(vm.GetGlobal("Function"), undef, nil); err == nil {
		t.Fatal("Function() should throw")
	}
}

func TestErrorsBooleanSymbol(t *testing.T) {
	vm := setupVM()
	undef := runtime.UndefValue()
	for _, name := range []string{"Error", "TypeError", "RangeError", "SyntaxError", "URIError"} {
		e, err := vm.Construct(vm.GetGlobal(name), []runtime.Value{str("boom")})
		if err != nil {
			t.Fatalf("new %s failed: %v", name, err)
		}
		if got, _ := callOn(t, vm, e, vm.Realm.ErrorProto, "toString"); got.Str != name+": boom" {
			t.Fatalf("%s toString = %q", name, got.Str)
		}
		if v := callStatic(t, vm, "Error", "isError", e); !v.Bool {
			t.Fatalf("Error.isError(%s) = false", name)
		}
	}
	bare, _ := vm.Construct(vm.GetGlobal("RangeError"), nil)
	if got, _ := callOn(t, vm, bare, vm.Realm.ErrorProto, "toString"); got.Str != "RangeError" {
		t.Fatalf("bare RangeError toString = %q", got.Str)
	}
	if v := callStatic(t, vm, "Error", "isError", plain(vm)); v.Bool {
		t.Fatal("isError(plain) = true")
	}
	if _, err := callOn(t, vm, num(1), vm.Realm.ErrorProto, "toString"); err == nil {
		t.Fatal("Error toString on primitive should throw")
	}
	noName := plain(vm, "name", str(""), "message", str("only msg"))
	if got, _ := callOn(t, vm, noName, vm.Realm.ErrorProto, "toString"); got.Str != "only msg" {
		t.Fatalf("nameless toString = %q", got.Str)
	}
	anon := runtime.ObjValue(vm.Alloc(0, runtime.ObjPlain))
	if got, _ := callOn(t, vm, anon, vm.Realm.ErrorProto, "toString"); got.Str != "Error" {
		t.Fatalf("anonymous toString = %q", got.Str)
	}

	// Boolean called and constructed.
	boolCtor := vm.GetGlobal("Boolean")
	if v, _ := vm.Call(boolCtor, undef, []runtime.Value{str("x")}); v.Kind != runtime.KindBool || !v.Bool {
		t.Fatalf("Boolean('x') = %+v", v)
	}
	boxed, err := vm.Construct(boolCtor, []runtime.Value{num(0)})
	if err != nil || !boxed.IsObj() {
		t.Fatalf("new Boolean(0) = %+v, %v", boxed, err)
	}
	bp := vm.Realm.BooleanProto
	if v, _ := callOn(t, vm, boxed, bp, "valueOf"); v.Bool {
		t.Fatal("new Boolean(0).valueOf() = true")
	}
	if v, _ := callOn(t, vm, boxed, bp, "toString"); v.Str != "false" {
		t.Fatalf("boxed toString = %q", v.Str)
	}
	if v, _ := callOn(t, vm, runtime.BoolValue(true), bp, "toString"); v.Str != "true" {
		t.Fatalf("true.toString() = %q", v.Str)
	}
	for _, m := range []string{"toString", "valueOf"} {
		if _, err := callOn(t, vm, num(1), bp, m); err == nil {
			t.Fatalf("Boolean.prototype.%s on number should throw", m)
		}
	}

	// Symbol produces unique values and is not constructible.
	symCtor := vm.GetGlobal("Symbol")
	a, _ := vm.Call(symCtor, undef, nil)
	b, _ := vm.Call(symCtor, undef, nil)
	if a.Kind != runtime.KindSym || a.Sym == b.Sym {
		t.Fatalf("Symbol() should produce unique symbols: %+v %+v", a, b)
	}
	if _, err := vm.Construct(symCtor, nil); err == nil {
		t.Fatal("new Symbol() should throw")
	}
	if v, _ := callOn(t, vm, a, vm.Realm.SymbolProto, "toString"); v.Str != "Symbol()" {
		t.Fatalf("symbol toString = %q", v.Str)
	}
	if _, err := callOn(t, vm, num(1), vm.Realm.SymbolProto, "toString"); err == nil {
		t.Fatal("Symbol toString on number should throw")
	}
	if it, _ := vm.GetProp(symCtor.Obj, "iterator"); it.Kind != runtime.KindSym {
		t.Fatalf("Symbol.iterator = %+v", it)
	}
}

func TestJSONEdgeCases(t *testing.T) {
	vm := setupVM()
	if _, err := tryStatic(vm, "JSON", "parse", str("{bad")); err == nil {
		t.Fatal("JSON.parse should reject invalid input")
	}
	for _, c := range []struct {
		in   runtime.Value
		want string
	}{
		{num(math.NaN()), "null"},
		{num(math.Inf(1)), "null"},
		{runtime.NullValue(), "null"},
		{runtime.BoolValue(false), "false"},
		{str("<a&b>"), "\"<a&b>\""},
		{vm.NewArray([]runtime.Value{runtime.UndefValue(), num(1)}), "[null,1]"},
	} {
		if got := callStatic(t, vm, "JSON", "stringify", c.in); got.Str != c.want {
			t.Fatalf("stringify(%+v) = %q, want %q", c.in, got.Str, c.want)
		}
	}
	if v := callStatic(t, vm, "JSON", "stringify", runtime.UndefValue()); !v.IsUndef() {
		t.Fatal("stringify(undefined) should be undefined")
	}
	fn := nativeFn(vm, "f", func(runtime.Value, []runtime.Value) runtime.Value { return runtime.UndefValue() })
	if v := callStatic(t, vm, "JSON", "stringify", fn); !v.IsUndef() {
		t.Fatal("stringify(function) should be undefined")
	}
	withSkips := plain(vm, "f", fn, "n", num(1))
	vm.Obj(withSkips.Obj).SetOwn("hidden", num(2), runtime.PropHidden)
	if got := callStatic(t, vm, "JSON", "stringify", withSkips); got.Str != "{\"n\":1}" {
		t.Fatalf("stringify skips = %q", got.Str)
	}
	if _, err := tryStatic(vm, "JSON", "stringify", runtime.BigValue(runtime.NewBigNum(1))); err == nil {
		t.Fatal("stringify(BigInt) should throw")
	}
	if _, err := tryStatic(vm, "JSON", "stringify", vm.NewArray([]runtime.Value{runtime.BigValue(runtime.NewBigNum(1))})); err == nil {
		t.Fatal("stringify([BigInt]) should throw")
	}
	if _, err := tryStatic(vm, "JSON", "stringify", plain(vm, "b", runtime.BigValue(runtime.NewBigNum(1)))); err == nil {
		t.Fatal("stringify({b: BigInt}) should throw")
	}
	cyc := plain(vm)
	vm.Obj(cyc.Obj).SetOwn("self", cyc, runtime.PropDefault)
	if _, err := tryStatic(vm, "JSON", "stringify", cyc); err == nil || !strings.Contains(err.Error(), "circular") {
		t.Fatalf("stringify(cycle) error = %v", err)
	}
	shared := plain(vm, "v", num(1))
	if got := callStatic(t, vm, "JSON", "stringify", vm.NewArray([]runtime.Value{shared, shared})); got.Str != "[{\"v\":1},{\"v\":1}]" {
		t.Fatalf("stringify(shared refs) = %q", got.Str)
	}
	parsed := callStatic(t, vm, "JSON", "parse", str("[\"s\", 1.5, false, null, {\"k\": []}]"))
	if items := vm.Obj(parsed.Obj).ArrayItems; len(items) != 5 || items[0].Str != "s" || !items[3].IsNull() {
		t.Fatalf("parse array = %+v", items)
	}
}

func TestConsoleExtras(t *testing.T) {
	vm := setupVM()
	for _, m := range []string{"info", "debug", "warn", "error", "dir"} {
		callStatic(t, vm, "console", m, str("x"), num(1))
	}
	want := []string{"x 1", "[debug] x 1", "[warn] x 1", "[error] x 1", "x"}
	if len(vm.Logs) != len(want) {
		t.Fatalf("logs = %q", vm.Logs)
	}
	for i, w := range want {
		if !strings.Contains(vm.Logs[i], w) {
			t.Fatalf("log %d = %q, want %q", i, vm.Logs[i], w)
		}
	}
	vm.Logs = nil
	callStatic(t, vm, "console", "count")
	callStatic(t, vm, "console", "countReset")
	callStatic(t, vm, "console", "count")
	callStatic(t, vm, "console", "group")
	callStatic(t, vm, "console", "group")
	callStatic(t, vm, "console", "log", str("deep"))
	callStatic(t, vm, "console", "groupEnd")
	callStatic(t, vm, "console", "groupEnd")
	callStatic(t, vm, "console", "groupEnd")
	callStatic(t, vm, "console", "time")
	callStatic(t, vm, "console", "timeEnd")
	callStatic(t, vm, "console", "timeEnd", str("never-started"))
	if vm.Logs[0] != "default: 1" || vm.Logs[1] != "default: 1" || vm.Logs[2] != "    deep" || vm.Logs[3] != "default: 0ms" {
		t.Fatalf("logs = %q", vm.Logs)
	}
	if len(vm.Logs) != 4 {
		t.Fatalf("unexpected extra logs: %q", vm.Logs)
	}
	if NewConsoleState().Counts == nil {
		t.Fatal("NewConsoleState should initialise maps")
	}
}

func TestGlobalsAndHelpers(t *testing.T) {
	vm := setupVM()
	undef := runtime.UndefValue()
	for _, c := range []struct {
		s     string
		radix float64
		want  float64
	}{
		{"+42abc", 0, 42},
		{"0xff", 16, 255},
		{"z", 36, 35},
		{"Z", 36, 35},
		{"7", 1, math.NaN()},
		{"7", 37, math.NaN()},
		{"", 10, math.NaN()},
	} {
		v, err := GlobalParseInt(vm, undef, []runtime.Value{str(c.s), num(c.radix)}, 0)
		if err != nil || !(v.Num == c.want || (math.IsNaN(c.want) && math.IsNaN(v.Num))) {
			t.Fatalf("parseInt(%q, %v) = %v, %v", c.s, c.radix, v.Num, err)
		}
	}
	if v, _ := GlobalParseFloat(vm, undef, []runtime.Value{str("abc")}, 0); !math.IsNaN(v.Num) {
		t.Fatalf("parseFloat(abc) = %v", v.Num)
	}
	isNaN, isFinite := vm.GetGlobal("isNaN"), vm.GetGlobal("isFinite")
	if v, _ := vm.Call(isNaN, undef, []runtime.Value{str("x")}); !v.Bool {
		t.Fatal("isNaN('x') = false")
	}
	if v, _ := vm.Call(isFinite, undef, []runtime.Value{num(math.Inf(-1))}); v.Bool {
		t.Fatal("isFinite(-Inf) = true")
	}
	if v, _ := vm.Call(isFinite, undef, []runtime.Value{num(3)}); !v.Bool {
		t.Fatal("isFinite(3) = false")
	}

	// TagOf covers every primitive kind and many object kinds.
	for _, c := range []struct {
		v    runtime.Value
		want string
	}{
		{undef, "Undefined"},
		{runtime.NullValue(), "Null"},
		{num(1), "Number"},
		{str("s"), "String"},
		{runtime.BoolValue(true), "Boolean"},
		{runtime.SymValue(runtime.SymIterator), "Symbol"},
		{runtime.BigValue(runtime.NewBigNum(1)), "BigInt"},
	} {
		if got := TagOf(vm, c.v); got != c.want {
			t.Fatalf("TagOf(%+v) = %q, want %q", c.v, got, c.want)
		}
	}
	kinds := map[runtime.ObjKind]string{
		runtime.ObjArray:        "Array",
		runtime.ObjArguments:    "Arguments",
		runtime.ObjFunction:     "Function",
		runtime.ObjBound:        "Function",
		runtime.ObjError:        "Error",
		runtime.ObjPromise:      "Promise",
		runtime.ObjMap:          "Map",
		runtime.ObjSet:          "Set",
		runtime.ObjGenerator:    "Generator",
		runtime.ObjArrayIter:    "Array Iterator",
		runtime.ObjMapIter:      "Map Iterator",
		runtime.ObjStrIter:      "String Iterator",
		runtime.ObjRegExp:       "RegExp",
		runtime.ObjDate:         "Date",
		runtime.ObjBytes:        "Object",
		runtime.ObjWeakMap:      "WeakMap",
		runtime.ObjWeakSet:      "WeakSet",
		runtime.ObjURL:          "URL",
		runtime.ObjSearchParams: "URLSearchParams",
		runtime.ObjHeaders:      "Headers",
		runtime.ObjExoticIter:   "Iterator",
		runtime.ObjPlain:        "Object",
	}
	for kind, want := range kinds {
		id := vm.Alloc(vm.Realm.ObjectProto, kind)
		if got := TagOf(vm, runtime.ObjValue(id)); got != want {
			t.Fatalf("TagOf(kind %v) = %q, want %q", kind, got, want)
		}
	}
	setID := vm.Alloc(0, runtime.ObjSet)
	it := vm.Alloc(0, runtime.ObjMapIter)
	vm.Obj(it).IterTarget = setID
	if got := TagOf(vm, runtime.ObjValue(it)); got != "Set Iterator" {
		t.Fatalf("set iterator tag = %q", got)
	}
	for kind, want := range map[runtime.ObjKind]string{
		runtime.ObjBytes:        "Array Iterator",
		runtime.ObjSearchParams: "URLSearchParams Iterator",
		runtime.ObjHeaders:      "Headers Iterator",
	} {
		target := vm.Alloc(0, kind)
		ex := vm.Alloc(0, runtime.ObjExoticIter)
		vm.Obj(ex).IterTarget = target
		if got := TagOf(vm, runtime.ObjValue(ex)); got != want {
			t.Fatalf("exotic iterator tag = %q, want %q", got, want)
		}
	}

	// ClassTag for function flavours.
	for _, c := range []struct {
		gen, async bool
		want       string
	}{
		{true, true, "AsyncGeneratorFunction"},
		{true, false, "GeneratorFunction"},
		{false, true, "AsyncFunction"},
		{false, false, "Function"},
	} {
		id := vm.Alloc(vm.Realm.FunctionProto, runtime.ObjFunction)
		vm.Obj(id).IsGen, vm.Obj(id).IsAsync = c.gen, c.async
		if got := ClassTag(vm, runtime.ObjValue(id)); got != c.want {
			t.Fatalf("ClassTag = %q, want %q", got, c.want)
		}
	}
	if got := ClassTag(vm, num(1)); got != "Number" {
		t.Fatalf("ClassTag(1) = %q", got)
	}

	// ArrayLike on primitives, arrays and array-likes.
	if items, err := ArrayLike(vm, num(1)); err != nil || items != nil {
		t.Fatalf("ArrayLike(1) = %+v, %v", items, err)
	}
	items, err := ArrayLike(vm, plain(vm, "length", num(2), "0", str("a")))
	if err != nil || len(items) != 2 || items[0].Str != "a" || !items[1].IsUndef() {
		t.Fatalf("ArrayLike(array-like) = %+v, %v", items, err)
	}
	items, _ = ArrayLike(vm, plain(vm, "length", num(-5)))
	if len(items) != 0 {
		t.Fatalf("negative length should clamp: %+v", items)
	}
}

func TestErrorsSymbolJSONAndConsoleExtras(t *testing.T) {
	// Verify EvalError, AggregateError, and Error cause option.
	vm := setupVM()
	evalErr, err := vm.Construct(vm.GetGlobal("EvalError"), []runtime.Value{str("bad eval")})
	if err != nil {
		t.Fatalf("new EvalError failed: %v", err)
	}
	if s, _ := callOn(t, vm, evalErr, vm.Realm.ErrorProto, "toString"); s.Str != "EvalError: bad eval" {
		t.Fatalf("EvalError.toString = %q", s.Str)
	}

	causeOpts := plain(vm, "cause", str("root"))
	errWithCause, err := vm.Construct(vm.GetGlobal("Error"), []runtime.Value{str("boom"), causeOpts})
	if err != nil {
		t.Fatalf("new Error with cause failed: %v", err)
	}
	if c, _ := vm.GetProp(errWithCause.Obj, "cause"); c.Str != "root" {
		t.Fatalf("Error.cause = %+v", c)
	}

	agg, err := vm.Construct(vm.GetGlobal("AggregateError"), []runtime.Value{
		vm.NewArray([]runtime.Value{str("e1"), str("e2")}),
		str("many"),
		causeOpts,
	})
	if err != nil {
		t.Fatalf("new AggregateError failed: %v", err)
	}
	if errs, _ := vm.GetProp(agg.Obj, "errors"); len(vm.Obj(errs.Obj).ArrayItems) != 2 {
		t.Fatalf("AggregateError.errors = %+v", errs)
	}
	if _, err := vm.Construct(vm.GetGlobal("AggregateError"), []runtime.Value{num(1)}); err == nil {
		t.Fatal("AggregateError(1) should fail")
	}

	// Verify well-known Symbol.prototype.toString formatting.
	for _, tc := range []struct {
		sym  uint32
		want string
	}{
		{runtime.SymIterator, "Symbol(Symbol.iterator)"},
		{runtime.SymAsyncIterator, "Symbol(Symbol.asyncIterator)"},
		{runtime.SymToStringTag, "Symbol(Symbol.toStringTag)"},
	} {
		if got, _ := callOn(t, vm, runtime.SymValue(tc.sym), vm.Realm.SymbolProto, "toString"); got.Str != tc.want {
			t.Fatalf("Symbol(%d).toString() = %q (want %q)", tc.sym, got.Str, tc.want)
		}
	}

	// Verify JSON.parse reviver and key order, plus JSON.stringify toJSON/replacer/space.
	reviver := vm.NewNativeFn("rev", 2, func(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		if runtime.Arg(args, 0).Str == "drop" {
			return runtime.UndefValue(), nil
		}
		if runtime.Arg(args, 0).Str == "n" {
			return num(runtime.Arg(args, 1).Num * 2), nil
		}
		return runtime.Arg(args, 1), nil
	}, runtime.UndefValue())
	revived := callStatic(t, vm, "JSON", "parse", str("{\"n\":5,\"drop\":1,\"arr\":[1,2]}"), reviver)
	if s := callStatic(t, vm, "JSON", "stringify", revived); s.Str != "{\"n\":10,\"arr\":[1,2]}" {
		t.Fatalf("JSON.parse reviver result = %q", s.Str)
	}
	if _, err := tryStatic(vm, "JSON", "parse", str("1 2")); err == nil {
		t.Fatal("JSON.parse should reject trailing data")
	}

	// JSON.stringify with toJSON, array allowlist, function replacer, and space.
	withToJSON := vm.NewPlainObject()
	vm.Obj(withToJSON).SetOwn("toJSON", vm.NewNativeFn("toJSON", 0, func(_ *runtime.VM, _ runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return str("custom"), nil
	}, runtime.UndefValue()), runtime.PropDefault)
	if s := callStatic(t, vm, "JSON", "stringify", runtime.ObjValue(withToJSON)); s.Str != "\"custom\"" {
		t.Fatalf("toJSON stringify = %q", s.Str)
	}
	obj := plain(vm, "b", num(1), "a", num(2), "c", str("x\n\x01"))
	allow := vm.NewArray([]runtime.Value{str("a"), str("c")})
	if s := callStatic(t, vm, "JSON", "stringify", obj, allow, num(2)); s.Str != "{\n  \"a\": 2,\n  \"c\": \"x\\n\\u0001\"\n}" {
		t.Fatalf("allowlist + space stringify = %q", s.Str)
	}
	replFn := vm.NewNativeFn("repl", 2, func(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		if runtime.Arg(args, 0).Str == "b" {
			return runtime.UndefValue(), nil
		}
		return runtime.Arg(args, 1), nil
	}, runtime.UndefValue())
	if s := callStatic(t, vm, "JSON", "stringify", obj, replFn, str("-->")); s.Str != "{\n-->\"a\": 2,\n-->\"c\": \"x\\n\\u0001\"\n}" {
		t.Fatalf("fn replacer + string space stringify = %q", s.Str)
	}

	// Verify console.assert, console.timeLog, console.trace, and console.table.
	now := 10.0
	vm.NowMS = func() float64 { return now }
	callStatic(t, vm, "console", "assert", runtime.BoolValue(true), str("ok"))
	callStatic(t, vm, "console", "assert", runtime.BoolValue(false))
	callStatic(t, vm, "console", "assert", runtime.BoolValue(false), str("failed"))
	callStatic(t, vm, "console", "trace")
	callStatic(t, vm, "console", "trace", str("here"))

	// Verify console.timeLog and console.table formatting.
	callStatic(t, vm, "console", "time", str("t"))
	now = 25.0
	callStatic(t, vm, "console", "timeLog", str("t"), str("step1"))
	callStatic(t, vm, "console", "timeLog", str("missing"))
	callStatic(t, vm, "console", "table", vm.NewArray([]runtime.Value{num(1), num(2)}))
	callStatic(t, vm, "console", "table", plain(vm, "k", str("v")))
	callStatic(t, vm, "console", "table", num(42))
	if len(vm.Logs) < 7 {
		t.Fatalf("expected console extra logs, got %v", vm.Logs)
	}
}

func TestJSONStringifyHugeSpace(t *testing.T) {
	// Verify that a numeric space past the int range clamps to ten spaces;
	// converting it to int first gives a platform dependent result.
	vm := setupVM()
	arr := vm.NewArray([]runtime.Value{num(1)})
	for _, space := range []float64{1e20, math.Inf(1)} {
		if s := callStatic(t, vm, "JSON", "stringify", arr, runtime.UndefValue(), num(space)); s.Str != "[\n          1\n]" {
			t.Fatalf("stringify with space %v = %q", space, s.Str)
		}
	}
	if s := callStatic(t, vm, "JSON", "stringify", arr, runtime.UndefValue(), num(-1e20)); s.Str != "[1]" {
		t.Fatalf("stringify with space -1e20 = %q", s.Str)
	}
}
