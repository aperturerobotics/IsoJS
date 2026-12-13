package strbuiltin

import (
	"errors"
	"math"
	"math/big"
	"testing"
)

// nativeFn wraps fn as a native function value.
func nativeFn(vm *VM, fn func(this Value, args []Value) (Value, error)) Value {
	return vm.NewFunction("f", 0, func(_ *VM, this Value, args []Value, _ ObjID) (Value, error) {
		return fn(this, args)
	})
}

func TestVMObjectsAndGlobals(t *testing.T) {
	vm := newSetupVM()
	d := vm.NewDate(1234.5)
	o := vm.Object(d.Obj)
	if o == nil || o.Kind != ObjDate || o.Time != 1234.5 || o.Proto != vm.Realm.ObjectProto {
		t.Fatalf("NewDate = %+v", o)
	}
	if got := vm.DescribeData(d); got != "a Date" {
		t.Errorf("DescribeData(date) = %q", got)
	}
	if s, err := vm.ToString(d); err != nil || s != "[object Object]" {
		t.Errorf("ToString(date) = %q, %v", s, err)
	}
	if got := vm.builtinString(d); got != "1234.5" {
		t.Errorf("builtinString(date) = %q", got)
	}
	if n, err := vm.builtinNumber(d); err != nil || n != 1234.5 {
		t.Errorf("builtinNumber(date) = %v, %v", n, err)
	}
	if n, err := vm.builtinNumber(vm.NewNamespace()); err != nil || !math.IsNaN(n) {
		t.Errorf("builtinNumber(namespace) = %v, %v", n, err)
	}
	if n, err := vm.builtinNumber(vm.NewArray([]Value{num(4)})); err != nil || n != 4 {
		t.Errorf("builtinNumber([4]) = %v, %v", n, err)
	}
	if n, err := vm.builtinNumber(str(" 7 ")); err != nil || n != 7 {
		t.Errorf("builtinNumber(' 7 ') = %v, %v", n, err)
	}

	if vm.Object(0) != nil || vm.Object(ObjID(len(vm.Heap))) != nil {
		t.Error("Object of an invalid id is not nil")
	}
	if got := vm.GetGlobal("String"); got.Kind != KindObj {
		t.Errorf("GetGlobal(String) = %#v", got)
	}
	if got := vm.GetGlobal("nope"); got.Kind != KindUndef {
		t.Errorf("GetGlobal(nope) = %#v", got)
	}
	vm.Global("answer", num(42))
	wantNum(t, vm.GetGlobal("answer"), 42, "GetGlobal(answer)")

	// Defining on a missing object is a no-op.
	vm.Define(0, Key("x"), num(1))
	vm.DefineHidden(0, Key("x"), num(1))
	vm.DefineGetter(0, Key("x"), num(1))
	vm.Constant(0, "x", num(1))

	id := vm.NewObject()
	vm.Define(id, Key("a"), num(1))
	vm.DefineHidden(id, Key("b"), num(2))
	vm.Constant(id, "c", num(3))
	calls := 0
	vm.DefineGetter(id, Key("g"), nativeFn(vm, func(this Value, _ []Value) (Value, error) {
		calls++
		if this.Obj != id {
			t.Errorf("getter this = %#v", this)
		}
		return str("got"), nil
	}))
	vm.Define(id, Key("a"), num(10)) // redefining keeps the position
	props := vm.Object(id).Props()
	if len(props) != 4 {
		t.Fatalf("Props = %+v", props)
	}
	wantKeys := []string{"a", "b", "c", "g"}
	for i, p := range props {
		if p.Key.Name != wantKeys[i] {
			t.Errorf("Props[%d] = %q, want %q", i, p.Key.Name, wantKeys[i])
		}
	}
	if !props[0].Enumerable || !props[0].Writable || props[0].Value.Num != 10 {
		t.Errorf("Define = %+v", props[0])
	}
	if props[1].Enumerable || !props[1].Writable || !props[1].Configurable {
		t.Errorf("DefineHidden = %+v", props[1])
	}
	if props[2].Writable || props[2].Enumerable || props[2].Configurable {
		t.Errorf("Constant = %+v", props[2])
	}
	if props[3].Enumerable || !props[3].Configurable || props[3].Getter.Kind != KindObj {
		t.Errorf("DefineGetter = %+v", props[3])
	}
	v, err := vm.Get(ObjectValue(id), Key("g"))
	if err != nil || v.Str != "got" || calls != 1 {
		t.Errorf("getter = %#v, %v, %d calls", v, err, calls)
	}
	// Inherited getters run with the original receiver.
	child := vm.NewObjectWithProto(id)
	vm.Object(id).setProp(Property{Key: Key("g"), Getter: nativeFn(vm, func(this Value, _ []Value) (Value, error) {
		if this.Obj != child {
			t.Errorf("inherited getter this = %#v", this)
		}
		return num(5), nil
	})})
	if v, err := vm.Get(ObjectValue(child), Key("g")); err != nil || v.Num != 5 {
		t.Errorf("inherited getter = %#v, %v", v, err)
	}
	if v, err := vm.Get(ObjectValue(child), Key("missing")); err != nil || v.Kind != KindUndef {
		t.Errorf("missing = %#v, %v", v, err)
	}
	if v, err := vm.Get(ObjectValue(ObjID(len(vm.Heap)+5)), Key("x")); err != nil || v.Kind != KindUndef {
		t.Errorf("Get on a dangling object = %#v, %v", v, err)
	}
	if v, err := vm.Get(BoolValue(true), Key("x")); err != nil || v.Kind != KindUndef {
		t.Errorf("Get on a boolean = %#v, %v", v, err)
	}
	if v, err := vm.Get(num(1), Key("toFixed")); err != nil || !vm.IsCallable(v) {
		t.Errorf("Get(1, toFixed) = %#v, %v", v, err)
	}
	if v, err := vm.Get(str("héllo"), Key("1")); err != nil || v.Str != "é" {
		t.Errorf("Get('héllo', 1) = %#v, %v", v, err)
	}
	if v, err := vm.Get(str("ab"), Key("5")); err != nil || v.Kind != KindUndef {
		t.Errorf("Get('ab', 5) = %#v, %v", v, err)
	}
	arr := vm.NewArray([]Value{num(1), num(2)})
	if v, err := vm.GetIndex(arr, 1); err != nil || v.Num != 2 {
		t.Errorf("GetIndex(arr, 1) = %#v, %v", v, err)
	}
	if v, err := vm.GetIndex(arr, 2); err != nil || v.Kind != KindUndef {
		t.Errorf("GetIndex(arr, 2) = %#v, %v", v, err)
	}
	if _, err := vm.Get(Null(), Key("x")); err == nil || err.Error() != "TypeError: Cannot read properties of null" {
		t.Errorf("Get(null) error = %v", err)
	}
	if _, err := vm.Get(Undefined(), Key("x")); err == nil ||
		err.Error() != "TypeError: Cannot read properties of undefined" {
		t.Errorf("Get(undefined) error = %v", err)
	}
	for _, c := range []struct {
		key string
		n   int
		ok  bool
	}{{"0", 0, true}, {"42", 42, true}, {"", 0, false}, {"01", 0, false}, {"1a", 0, false}, {"12345678901", 0, false},
		{"-1", 0, false}} {
		if n, ok := arrayIndex(Key(c.key)); n != c.n || ok != c.ok {
			t.Errorf("arrayIndex(%q) = %d, %v", c.key, n, ok)
		}
	}
	if _, ok := arrayIndex(SymKey(SymbolIterator)); ok {
		t.Error("arrayIndex(symbol) ok")
	}
}

func TestVMCalls(t *testing.T) {
	vm := newSetupVM()
	if _, err := vm.Call(num(1), Undefined()); ErrorNameOf(err) != TypeErrorName {
		t.Errorf("Call(1) error = %v", err)
	}
	s, err := vm.CallMethod(str("abc"), "toUpperCase")
	wantStr(t, s, "ABC", "CallMethod(toUpperCase)")
	if err != nil {
		t.Error(err)
	}
	_, err = vm.CallMethod(str("abc"), "length")
	if err == nil || err.Error() != "TypeError: length is not a function" {
		t.Errorf("CallMethod(length) error = %v", err)
	}
	_, err = vm.CallMethod(Null(), "x")
	wantError(t, err, TypeErrorName, "CallMethod(null)")
	fail := objectWith(vm, map[string]Value{})
	vm.Define(fail.Obj, Key("m"), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.RangeError("boom")
	}))
	_, err = vm.CallMethod(fail, "m")
	wantError(t, err, RangeErrorName, "CallMethod(throwing)")

	if got := ErrorNameOf(vm.SyntaxError("x")); got != SyntaxErrorName {
		t.Errorf("ErrorNameOf(SyntaxError) = %q", got)
	}
	if got := ErrorNameOf(errors.Join(errors.New("ctx"), vm.Error("x"))); got != ErrorName {
		t.Errorf("ErrorNameOf(wrapped) = %q", got)
	}
	if got := ErrorNameOf(errors.New("plain")); got != "" {
		t.Errorf("ErrorNameOf(plain) = %q", got)
	}
	if got := ErrorNameOf(nil); got != "" {
		t.Errorf("ErrorNameOf(nil) = %q", got)
	}
	if got := (&JSError{Name: "E"}).Error(); got != "E" {
		t.Errorf("JSError without a message = %q", got)
	}
	if got := vm.UnsupportedCallable("Array.map", "callback", "x => f(x)").Error(); got !=
		"TypeError: Array.map cannot use this callable as a callback; wrap it in an arrow function, e.g. x => f(x)." {
		t.Errorf("UnsupportedCallable = %q", got)
	}
	f := vm.NewFunction("f", 0, nil)
	if vm.IsCallable(f) || vm.SupportedCallback(f) {
		t.Error("function without a body is callable")
	}
	g := vm.NewFunction("g", 0, func(*VM, Value, []Value, ObjID) (Value, error) { return Undefined(), nil })
	if !vm.SupportedCallback(g) {
		t.Error("native function is not a supported callback")
	}
	vm.Object(g.Obj).NotCallback = true
	if vm.SupportedCallback(g) || !vm.IsCallable(g) {
		t.Error("NotCallback")
	}
	if vm.SupportedCallback(num(1)) {
		t.Error("number is a supported callback")
	}
}

func TestVMConversions(t *testing.T) {
	vm := newSetupVM()
	sym := SymbolValue(&Symbol{Description: "s"})
	fn := constFn(vm, num(1))
	truthy := []struct {
		v    Value
		want bool
	}{
		{Undefined(), false}, {Uninit(), false}, {Null(), false}, {BoolValue(true), true}, {BoolValue(false), false},
		{num(0), false}, {num(negZero), false}, {num(nan), false}, {num(-1), true}, {num(posInf), true},
		{str(""), false}, {str("0"), true}, {BigIntValue(big.NewInt(0)), false}, {BigIntValue(big.NewInt(-3)), true},
		{sym, true}, {ObjectValue(vm.NewObject()), true}, {vm.NewArray(nil), true},
	}
	for _, c := range truthy {
		if got := vm.Truthy(c.v); got != c.want {
			t.Errorf("Truthy(%#v) = %v", c.v, got)
		}
	}
	typeOf := []struct {
		v    Value
		want string
	}{
		{Undefined(), "undefined"}, {Null(), "object"}, {BoolValue(true), "boolean"}, {num(1), "number"},
		{str(""), "string"}, {BigIntValue(big.NewInt(1)), "bigint"}, {sym, "symbol"}, {fn, "function"},
		{vm.NewArray(nil), "object"},
	}
	for _, c := range typeOf {
		if got := vm.TypeOf(c.v); got != c.want {
			t.Errorf("TypeOf(%#v) = %q, want %q", c.v, got, c.want)
		}
	}
	describe := []struct {
		v    Value
		want string
	}{
		{Null(), "null"}, {Undefined(), "undefined"}, {Uninit(), "undefined"}, {BoolValue(false), "a boolean"},
		{num(1), "a number"}, {str("x"), "a string"}, {sym, "a symbol"}, {BigIntValue(big.NewInt(1)), "a bigint"},
		{vm.NewArray(nil), "an array"}, {vm.NewPromise(), "a Promise"}, {fn, "a function"},
		{ObjectValue(vm.NewObject()), "a data object"}, {vm.NewNamespace(), "a data object"},
		{ObjectValue(ObjID(len(vm.Heap) + 9)), "a value"},
	}
	for _, c := range describe {
		if got := vm.DescribeData(c.v); got != c.want {
			t.Errorf("DescribeData(%#v) = %q, want %q", c.v, got, c.want)
		}
	}
	builtin := []struct {
		v    Value
		want string
	}{
		{sym, "Symbol(s)"}, {num(1.5), "1.5"}, {vm.NewArray([]Value{num(1), Null(), Undefined(), str("x")}), "1,,,x"},
		{fn, "function f() { [native code] }"}, {mustRegExp(t, vm, "a/b", "gi"), "/a\\/b/gi"},
		{vm.NewPromise(), "[object Promise]"}, {vm.NewNamespace(), "[object Module]"},
		{ObjectValue(vm.NewObject()), "[object Object]"},
	}
	for _, c := range builtin {
		if got := vm.builtinString(c.v); got != c.want {
			t.Errorf("builtinString(%#v) = %q, want %q", c.v, got, c.want)
		}
	}

	toString := []struct {
		v    Value
		want string
	}{
		{Undefined(), "undefined"}, {Uninit(), "undefined"}, {Null(), "null"}, {BoolValue(true), "true"},
		{BoolValue(false), "false"}, {num(-0.5), "-0.5"}, {BigIntValue(big.NewInt(-12)), "-12"},
		{BigIntValue(nil), "0"}, {vm.NewPromise(), "[object Promise]"},
		{vm.NewArray([]Value{num(1), vm.NewArray([]Value{num(2), num(3)})}), "1,2,3"},
	}
	for _, c := range toString {
		if got, err := vm.ToString(c.v); err != nil || got != c.want {
			t.Errorf("ToString(%#v) = %q, %v; want %q", c.v, got, err, c.want)
		}
	}
	if _, err := vm.ToString(sym); ErrorNameOf(err) != TypeErrorName {
		t.Errorf("ToString(symbol) error = %v", err)
	}
	if _, err := vm.ToString(vm.NewArray([]Value{sym})); ErrorNameOf(err) != TypeErrorName {
		t.Errorf("ToString([symbol]) error = %v", err)
	}
	toNumber := []struct {
		v    Value
		want float64
	}{
		{Undefined(), nan}, {Uninit(), nan}, {Null(), 0}, {BoolValue(true), 1}, {BoolValue(false), 0},
		{str(" 0x10 "), 16}, {vm.NewPromise(), nan}, {vm.NewNamespace(), nan},
	}
	for _, c := range toNumber {
		if got, err := vm.ToNumber(c.v); err != nil || !sameValue(got, c.want) {
			t.Errorf("ToNumber(%#v) = %v, %v; want %v", c.v, got, err, c.want)
		}
	}
	if _, err := vm.ToNumber(BigIntValue(big.NewInt(1))); ErrorNameOf(err) != TypeErrorName {
		t.Errorf("ToNumber(bigint) error = %v", err)
	}
	if _, err := vm.ToNumber(sym); ErrorNameOf(err) != TypeErrorName {
		t.Errorf("ToNumber(symbol) error = %v", err)
	}
	if _, err := vm.ToNumber(objectWith(vm, map[string]Value{"valueOf": sym})); ErrorNameOf(err) != TypeErrorName {
		t.Errorf("ToNumber({valueOf: symbol}) error = %v", err)
	}

	// ToPrimitive: Symbol.toPrimitive, then valueOf/toString in hint order.
	exotic := ObjectValue(vm.NewObject())
	var hints []string
	vm.Define(exotic.Obj, SymKey(SymbolToPrimitive), nativeFn(vm, func(_ Value, args []Value) (Value, error) {
		hints = append(hints, args[0].Str)
		return num(9), nil
	}))
	for _, h := range []Hint{HintDefault, HintNumber, HintString} {
		if v, err := vm.ToPrimitive(exotic, h); err != nil || v.Num != 9 {
			t.Errorf("ToPrimitive(exotic, %v) = %#v, %v", h, v, err)
		}
	}
	if len(hints) != 3 || hints[0] != "default" || hints[1] != "number" || hints[2] != "string" {
		t.Errorf("hints = %q", hints)
	}
	badExotic := ObjectValue(vm.NewObject())
	vm.Define(badExotic.Obj, SymKey(SymbolToPrimitive), num(1))
	if _, err := vm.ToPrimitive(badExotic, HintDefault); err == nil ||
		err.Error() != "TypeError: Symbol.toPrimitive is not a function" {
		t.Errorf("ToPrimitive(non-callable toPrimitive) error = %v", err)
	}
	objExotic := ObjectValue(vm.NewObject())
	vm.Define(objExotic.Obj, SymKey(SymbolToPrimitive), constFn(vm, ObjectValue(vm.NewObject())))
	if _, err := vm.ToPrimitive(objExotic, HintDefault); ErrorNameOf(err) != TypeErrorName {
		t.Errorf("ToPrimitive(object-returning toPrimitive) error = %v", err)
	}
	throwExotic := ObjectValue(vm.NewObject())
	vm.Define(throwExotic.Obj, SymKey(SymbolToPrimitive), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.RangeError("x")
	}))
	if _, err := vm.ToPrimitive(throwExotic, HintDefault); ErrorNameOf(err) != RangeErrorName {
		t.Errorf("ToPrimitive(throwing toPrimitive) error = %v", err)
	}
	nullExotic := objectWith(vm, map[string]Value{"valueOf": num(4)})
	vm.Define(nullExotic.Obj, SymKey(SymbolToPrimitive), Null())
	if v, err := vm.ToPrimitive(nullExotic, HintDefault); err != nil || v.Num != 4 {
		t.Errorf("ToPrimitive(null toPrimitive) = %#v, %v", v, err)
	}
	getterThrows := ObjectValue(vm.NewObject())
	vm.DefineGetter(getterThrows.Obj, SymKey(SymbolToPrimitive), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.Error("getter")
	}))
	if _, err := vm.ToPrimitive(getterThrows, HintDefault); ErrorNameOf(err) != ErrorName {
		t.Errorf("ToPrimitive(throwing getter) error = %v", err)
	}
	valueOfGetter := ObjectValue(vm.NewObject())
	vm.DefineGetter(valueOfGetter.Obj, Key("valueOf"), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.Error("valueOf getter")
	}))
	if _, err := vm.ToPrimitive(valueOfGetter, HintNumber); ErrorNameOf(err) != ErrorName {
		t.Errorf("ToPrimitive(throwing valueOf getter) error = %v", err)
	}
	ordered := objectWith(vm, map[string]Value{"valueOf": num(1), "toString": str("s")})
	if v, _ := vm.ToPrimitive(ordered, HintString); v.Str != "s" {
		t.Errorf("ToPrimitive(string hint) = %#v", v)
	}
	if v, _ := vm.ToPrimitive(ordered, HintDefault); v.Num != 1 {
		t.Errorf("ToPrimitive(default hint) = %#v", v)
	}
	noPrim := objectWith(vm, map[string]Value{"valueOf": ObjectValue(vm.NewObject()),
		"toString": ObjectValue(vm.NewObject())})
	if _, err := vm.ToPrimitive(noPrim, HintDefault); err == nil ||
		err.Error() != "TypeError: Cannot convert object to primitive value" {
		t.Errorf("ToPrimitive(no primitive) error = %v", err)
	}
	throwsValueOf := ObjectValue(vm.NewObject())
	vm.Define(throwsValueOf.Obj, Key("valueOf"), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.RangeError("valueOf")
	}))
	if _, err := vm.ToPrimitive(throwsValueOf, HintNumber); ErrorNameOf(err) != RangeErrorName {
		t.Errorf("ToPrimitive(throwing valueOf) error = %v", err)
	}
	if v, err := vm.ToPrimitive(vm.NewPromise(), HintNumber); err != nil || v.Kind != KindObj {
		t.Errorf("ToPrimitive(promise) = %#v, %v", v, err)
	}

	values := []Value{ordered, num(2), ordered}
	if err := vm.convertList([]Hint{HintString}, values); err != nil || values[0].Str != "s" || values[2].Num != 1 {
		t.Errorf("convertList = %#v, %v", values, err)
	}
	values = []Value{noPrim, ordered}
	if err := vm.convertList(nil, values); err == nil || values[1].Kind != KindObj {
		t.Errorf("convertList stops at the first failure: %#v, %v", values, err)
	}

	for _, h := range []struct {
		h    Hint
		want string
	}{{HintDefault, "default"}, {HintNumber, "number"}, {HintString, "string"}, {Hint(9), "default"}} {
		if got := h.h.String(); got != h.want {
			t.Errorf("Hint(%d) = %q", h.h, got)
		}
	}
	if bigText(nil) != "0" || bigText(big.NewInt(-5)) != "-5" {
		t.Error("bigText")
	}
	if bigToFloat(nil) != 0 || bigToFloat(new(big.Int).Lsh(big.NewInt(1), 2000)) != posInf {
		t.Error("bigToFloat")
	}
	tie := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 53), big.NewInt(1))
	if got := bigToFloat(tie); got != math.Ldexp(1, 53) {
		t.Errorf("bigToFloat(2^53+1) = %v", got)
	}
}

func TestVMObjectToStringAndJoin(t *testing.T) {
	vm := newSetupVM()
	objProto := ObjectValue(vm.Realm.ObjectProto)
	cases := []struct {
		this Value
		want string
	}{
		{Undefined(), "[object Undefined]"}, {Uninit(), "[object Undefined]"}, {Null(), "[object Null]"},
		{vm.NewArray(nil), "[object Array]"}, {ObjectValue(vm.NewObject()), "[object Object]"},
		{num(1), "[object Object]"},
	}
	for _, c := range cases {
		v, err := callWith(vm, objProto, "toString", c.this)
		if err != nil {
			t.Fatal(err)
		}
		wantStr(t, v, c.want, "Object.prototype.toString")
	}
	arrProto := ObjectValue(vm.Realm.ArrayProto)
	v, err := callWith(vm, arrProto, "toString", Null())
	if err != nil {
		t.Fatal(err)
	}
	wantStr(t, v, "[object Null]", "Array.prototype.toString(null)")
	v, err = callWith(vm, arrProto, "toString", vm.NewArray([]Value{num(1), Null(), str("a"), Undefined(), num(2)}))
	if err != nil {
		t.Fatal(err)
	}
	wantStr(t, v, "1,,a,,2", "Array.prototype.toString")
	sym := SymbolValue(&Symbol{Description: "s"})
	_, err = callWith(vm, arrProto, "toString", vm.NewArray([]Value{num(1), sym}))
	wantError(t, err, TypeErrorName, "join with a symbol")
	v, _ = callWith(vm, ObjectValue(vm.Realm.FunctionProto), "toString", constFn(vm, num(1)))
	wantStr(t, v, "function f() { [native code] }", "Function.prototype.toString")
	v, _ = callWith(vm, ObjectValue(vm.Realm.RegExpProto), "toString", mustRegExp(t, vm, "x", "m"))
	wantStr(t, v, "/x/m", "RegExp.prototype.toString")
}

func TestVMIteration(t *testing.T) {
	vm := newSetupVM()
	collect := func(v Value) ([]string, error) {
		var out []string
		err := vm.Iterate(v, func(item Value) error {
			s, err := vm.ToString(item)
			out = append(out, s)
			return err
		})
		return out, err
	}
	got, err := collect(vm.NewArray([]Value{num(1), str("b")}))
	if err != nil || len(got) != 2 || got[0] != "1" || got[1] != "b" {
		t.Errorf("Iterate(array) = %q, %v", got, err)
	}
	got, err = collect(str("a😀" + wtf(0xD800) + "b"))
	if err != nil || len(got) != 4 || got[1] != "😀" || got[2] != wtf(0xD800) {
		t.Errorf("Iterate(string) = %q, %v", got, err)
	}
	for _, v := range []Value{num(1), Null(), ObjectValue(vm.NewObject()), BoolValue(true)} {
		_, err := collect(v)
		wantError(t, err, InvalidDataValueName, "Iterate("+vm.DescribeData(v)+")")
	}

	// A custom iterator whose return is called when the consumer stops or fails.
	makeIter := func(next func(n int) (Value, error), method Value) (Value, *int) {
		closed := new(int)
		n := 0
		it := ObjectValue(vm.NewObject())
		vm.Define(it.Obj, Key("next"), nativeFn(vm, func(Value, []Value) (Value, error) {
			n++
			return next(n)
		}))
		vm.Define(it.Obj, Key("return"), nativeFn(vm, func(Value, []Value) (Value, error) {
			*closed++
			return Undefined(), vm.Error("ignored")
		}))
		src := ObjectValue(vm.NewObject())
		if method.Kind == KindUndef {
			method = constFn(vm, it)
		}
		vm.Define(src.Obj, SymKey(SymbolIterator), method)
		return src, closed
	}
	counting := func(n int) (Value, error) { return vm.IterResult(num(float64(n)), n > 3), nil }
	src, closed := makeIter(counting, Undefined())
	got, err = collect(src)
	if err != nil || len(got) != 3 || *closed != 0 {
		t.Errorf("Iterate(custom) = %q, %v, closed %d", got, err, *closed)
	}
	src, closed = makeIter(counting, Undefined())
	err = vm.Iterate(src, func(Value) error { return vm.RangeError("stop") })
	if ErrorNameOf(err) != RangeErrorName || *closed != 1 {
		t.Errorf("Iterate error = %v, closed %d", err, *closed)
	}
	src, closed = makeIter(counting, Undefined())
	seen := 0
	err = vm.Iterate(src, func(Value) error { seen++; return errStopIteration })
	if err != nil || seen != 1 || *closed != 1 {
		t.Errorf("Iterate stop = %v, seen %d, closed %d", err, seen, *closed)
	}
	// Errors from the protocol itself do not close the iterator.
	src, closed = makeIter(func(int) (Value, error) { return Undefined(), vm.SyntaxError("next") }, Undefined())
	_, err = collect(src)
	if ErrorNameOf(err) != SyntaxErrorName || *closed != 0 {
		t.Errorf("throwing next = %v, closed %d", err, *closed)
	}
	src, _ = makeIter(func(int) (Value, error) { return num(1), nil }, Undefined())
	_, err = collect(src)
	if err == nil || err.Error() != "TypeError: Iterator result is not an object" {
		t.Errorf("primitive result = %v", err)
	}
	getterResult := func(key string) func(int) (Value, error) {
		return func(int) (Value, error) {
			r := ObjectValue(vm.NewObject())
			vm.Define(r.Obj, Key("done"), BoolValue(false))
			vm.DefineGetter(r.Obj, Key(key), nativeFn(vm, func(Value, []Value) (Value, error) {
				return Undefined(), vm.Error(key)
			}))
			return r, nil
		}
	}
	for _, key := range []string{"done", "value"} {
		src, _ = makeIter(getterResult(key), Undefined())
		_, err = collect(src)
		if err == nil || err.Error() != "Error: "+key {
			t.Errorf("throwing %s getter = %v", key, err)
		}
	}
	src, _ = makeIter(counting, constFn(vm, num(3)))
	_, err = collect(src)
	if err == nil || err.Error() != "TypeError: Result of the Symbol.iterator method is not an object" {
		t.Errorf("primitive iterator = %v", err)
	}
	src, _ = makeIter(counting, nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.RangeError("iter")
	}))
	_, err = collect(src)
	wantError(t, err, RangeErrorName, "throwing Symbol.iterator")
	src, _ = makeIter(counting, num(3))
	if _, err := vm.GetIterator(src); ErrorNameOf(err) != InvalidDataValueName {
		t.Errorf("non-callable Symbol.iterator = %v", err)
	}
	if _, err := vm.GetIterator(Null()); ErrorNameOf(err) != TypeErrorName {
		t.Errorf("GetIterator(null) = %v", err)
	}
	src, _ = makeIter(counting, Undefined())
	vm.Define(src.Obj, SymKey(SymbolIterator), Null())
	if vm.IsIterable(src) {
		t.Error("null Symbol.iterator is iterable")
	}
	vm.DefineGetter(src.Obj, SymKey(SymbolIterator), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.Error("getter")
	}))
	if !vm.IsIterable(src) {
		t.Error("Symbol.iterator getter is not iterable")
	}
	_, err = collect(src)
	wantError(t, err, ErrorName, "throwing Symbol.iterator getter")
	noNext := ObjectValue(vm.NewObject())
	nextGetter := ObjectValue(vm.NewObject())
	vm.DefineGetter(nextGetter.Obj, Key("next"), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.Error("next getter")
	}))
	vm.Define(noNext.Obj, SymKey(SymbolIterator), constFn(vm, nextGetter))
	_, err = collect(noNext)
	wantError(t, err, ErrorName, "throwing next getter")

	// Built-in iterators refuse foreign receivers and finish cleanly.
	arrIt := vm.NewArrayIterator(vm.NewArray([]Value{num(1)}).Obj)
	_, err = callMethod(vm, arrIt, "next")
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		r := call(t, vm, arrIt, "next")
		if d, _ := vm.Get(r, Key("done")); !d.Bool {
			t.Error("array iterator not done")
		}
	}
	_, err = callWith(vm, arrIt, "next", num(1))
	wantError(t, err, TypeErrorName, "ArrayIterator.next on a number")
	strIt := vm.NewStringIterator("")
	_, err = callWith(vm, strIt, "next", arrIt)
	wantError(t, err, TypeErrorName, "StringIterator.next on an array iterator")
	_, err = callWith(vm, vm.NewArray(nil), "values", str("x"))
	wantError(t, err, TypeErrorName, "Array.prototype.values on a string")
	self, _ := vm.Get(arrIt, SymKey(SymbolIterator))
	if r, err := vm.Call(self, arrIt); err != nil || r.Obj != arrIt.Obj {
		t.Errorf("iterator[Symbol.iterator]() = %#v, %v", r, err)
	}
}
