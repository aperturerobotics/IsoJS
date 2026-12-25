package vm

import (
	"errors"
	"math"
	"math/big"
	"strings"
	"testing"
)

func TestAPIValueConstructorsAndPredicates(t *testing.T) {
	v := NewDefault()
	sID := v.Atoms.Alloc("hi")
	objID := v.NewPlain()

	if !Undef().IsUndef() || !UndefVal().IsUndef() || !UndefVal().IsNullish() {
		t.Fatal("Undef/UndefVal predicates failed")
	}
	if !UninitVal().IsUninit() || !UninitVal().IsNullish() {
		t.Fatal("UninitVal predicates failed")
	}
	if !NullVal().IsNull() || !NullVal().IsNullish() {
		t.Fatal("NullVal predicates failed")
	}
	if BoolVal(true).Kind != KindBool || !BoolVal(true).Bool || BoolVal(false).Bool {
		t.Fatal("BoolVal failed")
	}
	if NumVal(3.5).Kind != KindNum || NumVal(3.5).Num != 3.5 {
		t.Fatal("NumVal failed")
	}
	if StrVal(sID).Kind != KindStr || StrVal(sID).Str() != sID {
		t.Fatal("StrVal failed")
	}
	if ObjVal(objID).Kind != KindObj || ObjVal(objID).Obj() != objID {
		t.Fatal("ObjVal failed")
	}
	if !NumVal(1).IsPrimitive() || ObjVal(objID).IsPrimitive() {
		t.Fatal("IsPrimitive failed")
	}
	if Arg([]Value{NumVal(7)}, 0).Num != 7 || !Arg([]Value{NumVal(7)}, 1).IsUndef() || !Arg(nil, -1).IsUndef() {
		t.Fatal("Arg failed")
	}
	if FormatNumber(42) != "42" || FormatNumber(math.NaN()) != "NaN" {
		t.Fatal("FormatNumber failed")
	}
}

func TestAPINumToStringAndWhitespace(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{math.NaN(), "NaN"},
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
		{1e21, "1e+21"},
		{1e-7, "1e-7"},
		{1.5, "1.5"},
	}
	for _, tc := range cases {
		if got := NumToString(tc.in); got != tc.want {
			t.Fatalf("NumToString(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if !IsJSWhitespace(' ') || !IsJSWhitespace('\u2003') || !IsJSWhitespace('\ufeff') || IsJSWhitespace('a') || IsJSWhitespace('\u0085') {
		t.Fatal("IsJSWhitespace failed")
	}
	if ToInteger(math.NaN()) != 0 || ToInteger(-0.5) != 0 || ToInteger(math.Inf(1)) != math.Inf(1) || ToInteger(-3.9) != -3 {
		t.Fatal("ToInteger failed")
	}
	// QuoteString is psychoscript's convert::quote: double quotes, JSON's
	// escapes, a single quote left as it is.
	if got, want := QuoteString("a\\'\n\t\x01"), `"a\\'\n\t\u0001"`; got != want {
		t.Fatalf("QuoteString = %s, want %s", got, want)
	}
}

func TestAPISameValue(t *testing.T) {
	v := NewDefault()
	s1 := v.Atoms.Alloc("x")
	s2 := v.Atoms.Alloc("x")
	o1 := v.NewPlain()
	o2 := v.NewPlain()
	negZero := NumVal(math.Copysign(0, -1))
	nan := NumVal(math.NaN())
	b1 := v.BigVal(BigSmall(5))
	b2 := v.BigVal(BigSmall(5))
	b3 := v.BigVal(BigSmall(6))
	bi1 := v.bigVal(big.NewInt(5))
	huge := new(big.Int).Lsh(big.NewInt(1), 80)
	bh1 := v.bigVal(huge)
	bh2 := v.bigVal(new(big.Int).Set(huge))

	if SameValue(NumVal(1), BoolVal(true)) {
		t.Fatal("mismatched kinds must not be SameValue")
	}
	if !SameValue(nan, nan) || SameValue(negZero, NumVal(0)) || !SameValue(NumVal(2), NumVal(2)) {
		t.Fatal("SameValue number cases failed")
	}
	// bigVal canonicalizes small values to the inline form, and interns
	// larger ones, so equal values share one id either way.
	if !SameValue(b1, b2) || SameValue(b1, b3) || !SameValue(b1, bi1) || !SameValue(bh1, bh2) || SameValue(b1, bh1) {
		t.Fatal("SameValue bigint cases failed")
	}
	if !SameValue(StrVal(s1), StrVal(s1)) || SameValue(StrVal(s1), StrVal(s2)) {
		t.Fatal("SameValue string cases failed")
	}
	if !SameValue(ObjVal(o1), ObjVal(o1)) || SameValue(ObjVal(o1), ObjVal(o2)) {
		t.Fatal("SameValue object cases failed")
	}
	if !SameValue(BoolVal(true), BoolVal(true)) || SameValue(BoolVal(true), BoolVal(false)) {
		t.Fatal("SameValue bool cases failed")
	}
	if !SameValue(SymValue(1), SymValue(1)) || SameValue(SymValue(1), SymValue(2)) {
		t.Fatal("SameValue symbol cases failed")
	}
	if !SameValue(Undef(), Undef()) || !SameValue(NullVal(), NullVal()) {
		t.Fatal("SameValue undef/null cases failed")
	}
}

func TestAPIErrorsAndDescribeThrown(t *testing.T) {
	v := NewDefault()

	te := v.ThrowTypeError("bad type")
	if !strings.Contains(te.Error(), "TypeError: bad type") {
		t.Fatalf("unexpected TypeError: %q", te.Error())
	}
	re := v.ThrowRangeError("out of range")
	if !strings.Contains(re.Error(), "RangeError: out of range") {
		t.Fatalf("unexpected RangeError: %q", re.Error())
	}
	ue := v.ThrowURIError("malformed")
	if !strings.Contains(ue.Error(), "URIError: malformed") {
		t.Fatalf("unexpected URIError: %q", ue.Error())
	}
	ne := v.NewError(v.Realm.ErrorProto, "AbortError", "aborted")
	if ne.Error() != "AbortError: aborted" {
		t.Fatalf("unexpected NewError: %q", ne.Error())
	}

	// describeThrown with name-only, message-only, and primitive values.
	nameOnly := v.NewPlain()
	v.Define(nameOnly, v.Names.Name, v.StrVal("Custom"))
	if got := v.Throw(ObjVal(nameOnly)).Error(); got != "Custom" {
		t.Fatalf("nameOnly = %q", got)
	}
	msgOnly := v.NewPlain()
	v.Define(msgOnly, v.Names.Message, v.StrVal("only msg"))
	if got := v.Throw(ObjVal(msgOnly)).Error(); got != "only msg" {
		t.Fatalf("msgOnly = %q", got)
	}
	if got := v.Throw(NumVal(99)).Error(); got != "99" {
		t.Fatalf("primitive thrown = %q", got)
	}

	// ErrorValue extracts RuntimeError.Val or wraps a generic Go error.
	if ev := v.ErrorValue(te); ev.Kind != KindObj || ev.Obj() != te.(*RuntimeError).Val.Obj() {
		t.Fatal("ErrorValue must unwrap RuntimeError")
	}
	gen := v.ErrorValue(errors.New("plain go err"))
	if gen.Kind != KindObj || v.Text(v.GetObj(gen.Obj(), v.Names.Message).Str()) != "plain go err" {
		t.Fatal("ErrorValue must wrap generic error")
	}
}

func TestAPIObjectsPropertiesMethodsAndConstruct(t *testing.T) {
	v := NewDefault()
	if v.Obj(Id(999999)) != nil {
		t.Fatal("out-of-range Obj must be nil")
	}

	id := v.NewPlain()
	k := v.Atoms.Intern("x")
	v.Define(id, k, NumVal(10))
	if got := v.GetObj(id, k); got.Num != 10 {
		t.Fatalf("GetObj = %+v", got)
	}
	// Replace existing own property via DefineHidden.
	v.DefineHidden(id, k, NumVal(20))
	if got, err := v.Get(id, k); err != nil || got.Num != 20 {
		t.Fatalf("Get = %+v, %v", got, err)
	}

	// DefineGetter: create and then replace with a throwing getter.
	gk := v.Atoms.Intern("g")
	getter1 := v.NativeFunction("get g", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return NumVal(77), nil
	}, Undef())
	v.DefineGetter(id, gk, getter1)
	if got, err := v.Get(id, gk); err != nil || got.Num != 77 {
		t.Fatalf("getter1 = %+v, %v", got, err)
	}
	getter2 := v.NativeFunction("get g", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return Undef(), m.ThrowTypeError("boom")
	}, Undef())
	v.DefineGetter(id, gk, getter2)
	if _, err := v.Get(id, gk); err == nil {
		t.Fatal("expected throwing getter error")
	}

	// IterResult helper.
	ir := v.IterResult(NumVal(5), true)
	if v.GetObj(ir.Obj(), v.Names.Value).Num != 5 || !v.GetObj(ir.Obj(), v.Names.Done).Bool {
		t.Fatal("IterResult failed")
	}

	// CalleeData, Method, Methods, SupportedCallback, Truthy, TypeOf.
	nf := v.NativeFunction("fn", 1, func(m *Vm, _ Value, _ []Value, callee Id) (Value, error) {
		return m.CalleeData(callee), nil
	}, NumVal(123))
	if got, err := v.Invoke(nf, Undef(), nil); err != nil || got.Num != 123 {
		t.Fatalf("CalleeData via Invoke = %+v, %v", got, err)
	}
	if !v.CalleeData(id).IsUndef() {
		t.Fatal("CalleeData on non-native must be undefined")
	}
	v.Methods(id, []MethodSpec{
		{Name: "m1", Length: 0, Fn: func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) { return NumVal(1), nil }},
	})
	if !v.SupportedCallback(nf) {
		t.Fatal("nf should be a supported callback")
	}
	v.Heap.Get(nf.Obj()).Flags |= FlagNotCallback
	if v.SupportedCallback(nf) {
		t.Fatal("FlagNotCallback function must not be supported callback")
	}
	if v.IsCallable(NumVal(1)) || v.IsCallable(ObjVal(id)) {
		t.Fatal("non-callables reported callable")
	}
	if !v.Truthy(NumVal(1)) || v.Truthy(NumVal(0)) || v.TypeOf(nf) != "function" {
		t.Fatal("Truthy/TypeOf failed")
	}

	// Invoke error path.
	if _, err := v.Invoke(NumVal(1), Undef(), nil); err == nil {
		t.Fatal("Invoke on non-function must error")
	}

	// Construct: non-callable, FlagConstructor, ordinary function returning primitive, ordinary returning object, throwing.
	if _, err := v.Construct(NumVal(1), nil); err == nil {
		t.Fatal("Construct on non-callable must error")
	}
	proto := v.Plain(v.Realm.ObjectProto)
	ctor := v.Ctor("Box", 1, func(m *Vm, this Value, args []Value, _ Id) (Value, error) {
		if !this.IsUninit() {
			return Undef(), m.ThrowTypeError("expected uninit")
		}
		o := m.Plain(proto)
		m.Define(o, m.Atoms.Intern("v"), Arg(args, 0))
		return ObjVal(o), nil
	}, proto, Undef())
	inst, err := v.Construct(ctor, []Value{NumVal(9)})
	if err != nil || v.GetObj(inst.Obj(), v.Atoms.Intern("v")).Num != 9 {
		t.Fatalf("Construct FlagConstructor failed: %+v, %v", inst, err)
	}
	// Only class constructors and natives flagged as constructors construct,
	// as in psychoscript; other natives are told to drop new.
	plain := v.NativeFunction("Ord", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return NumVal(0), nil
	}, Undef())
	if _, err := v.Construct(plain, nil); err == nil || !strings.Contains(err.Error(), "is not supported; call") {
		t.Fatalf("Construct of a plain native must be refused: %v", err)
	}
}

func TestAPIConversionsAndBigInt(t *testing.T) {
	v := NewDefault()

	// ToPrimitive on primitive, FlagOpaque, HintNumber vs HintString, error paths, fallback, TypeError.
	if p, err := v.ToPrimitive(NumVal(5), HintDefault); err != nil || p.Num != 5 {
		t.Fatalf("ToPrimitive primitive = %+v, %v", p, err)
	}
	opaque := v.NewPlain()
	v.Heap.Get(opaque).Flags |= FlagOpaque
	if p, err := v.ToPrimitive(ObjVal(opaque), HintString); err != nil || v.Text(p.Str()) != "[object Object]" {
		t.Fatalf("ToPrimitive opaque = %+v, %v", p, err)
	}
	plainNoMethods := v.NewPlain()
	if _, err := v.ToPrimitive(ObjVal(plainNoMethods), HintNumber); err == nil || err.Error() != "TypeError: Cannot convert object to primitive value." {
		t.Fatalf("ToPrimitive without methods = %v, want psychoscript's TypeError", err)
	}

	conv := v.NewPlain()
	v.Method(conv, "valueOf", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) { return NumVal(42), nil })
	v.Method(conv, "toString", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) { return m.StrVal("forty-two"), nil })
	if n, err := v.ToNumber(ObjVal(conv)); err != nil || n != 42 {
		t.Fatalf("ToNumber = %v, %v", n, err)
	}
	if s, err := v.ToString(ObjVal(conv)); err != nil || s != "forty-two" {
		t.Fatalf("ToString = %q, %v", s, err)
	}

	// Non-callable valueOf falls through to toString; both returning objects throws TypeError.
	bad := v.NewPlain()
	v.Define(bad, v.Names.ValueOf, NumVal(1))
	v.Method(bad, "toString", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) { return ObjVal(bad), nil })
	if _, err := v.ToPrimitive(ObjVal(bad), HintNumber); err == nil {
		t.Fatal("expected TypeError when conversion returns object")
	}

	// Getter error and method error during toPrimitive.
	errGet := v.NewPlain()
	v.DefineGetter(errGet, v.Names.ValueOf, v.NativeFunction("g", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return Undef(), m.ThrowTypeError("getter err")
	}, Undef()))
	if _, err := v.ToNumber(ObjVal(errGet)); err == nil {
		t.Fatal("expected getter error in ToNumber")
	}
	errCall := v.NewPlain()
	v.Method(errCall, "toString", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return Undef(), m.ThrowTypeError("call err")
	})
	if _, err := v.ToString(ObjVal(errCall)); err == nil {
		t.Fatal("expected call error in ToString")
	}

	// ToNumber on Symbol throws; ToString gives its text, as String(sym) does.
	if _, err := v.ToNumber(SymValue(1)); err == nil {
		t.Fatal("ToNumber(Symbol) must throw")
	}
	if s, err := v.ToString(SymValue(uint32(SymIterator))); err != nil || s != "Symbol(Symbol.iterator)" {
		t.Fatalf("ToString(Symbol.iterator) = (%q, %v)", s, err)
	}

	// BigOf & InlineBig.
	if n, ok := InlineBig(BigValue(5)); ok || n != 0 {
		t.Fatal("InlineBig non-inline should be false")
	}
	if n, ok := InlineBig(BigValue(BigInline | 12)); !ok || n != 12 {
		t.Fatalf("InlineBig positive = %d, %v", n, ok)
	}
	negVal := int32(-7)
	negInline := BigInline | (Id(uint32(negVal)) &^ BigInline)
	if n, ok := InlineBig(BigValue(negInline)); !ok || n != -7 {
		t.Fatalf("InlineBig negative = %d, %v", n, ok)
	}

	// Every int64 round trips inline, and wide values sharing low bits differ.
	for _, n := range []int64{0, -1, 1<<30 - 1, -(1 << 30), 1 << 30, -(1 << 30) - 1, 1 << 31, 1<<31 + 1<<32, math.MaxInt64, math.MinInt64} {
		if got, ok := InlineBig(BigInt64Value(n)); !ok || got != n {
			t.Fatalf("InlineBig(BigInt64Value(%d)) = %d, %v", n, got, ok)
		}
	}
	if SameValue(BigInt64Value(1<<31), BigInt64Value(1<<31+1<<32)) || v.StrictEq(BigInt64Value(1<<31), BigInt64Value(1<<31+1<<32)) {
		t.Fatal("wide inline BigInts sharing low bits compared equal")
	}
	if !SameValue(BigInt64Value(math.MinInt64), BigInt64Value(math.MinInt64)) {
		t.Fatal("equal wide inline BigInts compared unequal")
	}
	if v.BigOf(NumVal(1)).Sign() != 0 {
		t.Fatal("BigOf non-big must be 0")
	}
	if v.BigOf(BigValue(BigInline|9)).String() != "9" {
		t.Fatal("BigOf inline failed")
	}
	if v.BigOf(BigValue(Id(999999))).Sign() != 0 {
		t.Fatal("BigOf invalid id must be 0")
	}

	// ToBigInt.
	if b, err := v.ToBigInt(v.BigVal(BigSmall(11))); err != nil || b.String() != "11" {
		t.Fatalf("ToBigInt(BigInt) = %v, %v", b, err)
	}
	if b, err := v.ToBigInt(BoolVal(true)); err != nil || b.String() != "1" {
		t.Fatalf("ToBigInt(true) = %v, %v", b, err)
	}
	if b, err := v.ToBigInt(BoolVal(false)); err != nil || b.String() != "0" {
		t.Fatalf("ToBigInt(false) = %v, %v", b, err)
	}
	if b, err := v.ToBigInt(v.StrVal(" 123 ")); err != nil || b.String() != "123" {
		t.Fatalf("ToBigInt(str) = %v, %v", b, err)
	}
	if _, err := v.ToBigInt(v.StrVal("nope")); err == nil {
		t.Fatal("ToBigInt(invalid str) must error")
	}
	if _, err := v.ToBigInt(NumVal(5)); err == nil {
		t.Fatal("ToBigInt(num) must error")
	}
	if _, err := v.ToBigInt(SymValue(1)); err == nil {
		t.Fatal("ToBigInt(sym) must error")
	}
	if _, err := v.ToBigInt(NullVal()); err == nil {
		t.Fatal("ToBigInt(null) must error")
	}
	if _, err := v.ToBigInt(ObjVal(errGet)); err == nil {
		t.Fatal("ToBigInt(throwing obj) must error")
	}
}

func TestAPIPromisesProtoCallMethodAndBytes(t *testing.T) {
	v := NewDefault()

	// Fulfill, Reject, PromiseResolve, ResolveWith (self cycle, getter error, non-callable then, intrinsic promise, thenable).
	p1 := v.NewPromise()
	v.Fulfill(p1, NumVal(1))
	if v.PromiseResolve(ObjVal(p1)) != p1 {
		t.Fatal("PromiseResolve on existing promise must return it")
	}
	p2 := v.NewPromise()
	v.Reject(p2, v.StrVal("err"))

	pCycle := v.NewPromise()
	v.ResolveWith(pCycle, ObjVal(pCycle))
	if v.Heap.Get(pCycle).Promise().Status != PromiseRejected {
		t.Fatal("self-resolution must reject")
	}

	pGetErr := v.NewPromise()
	badThen := v.NewPlain()
	v.DefineGetter(badThen, v.Names.Then, v.NativeFunction("g", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return Undef(), m.ThrowTypeError("then err")
	}, Undef()))
	v.ResolveWith(pGetErr, ObjVal(badThen))
	if v.Heap.Get(pGetErr).Promise().Status != PromiseRejected {
		t.Fatal("throwing then getter must reject")
	}

	pNonCall := v.NewPromise()
	nonCall := v.NewPlain()
	v.Define(nonCall, v.Names.Then, NumVal(3))
	v.ResolveWith(pNonCall, ObjVal(nonCall))
	if v.Heap.Get(pNonCall).Promise().Status != PromiseFulfilled {
		t.Fatal("non-callable then must fulfill")
	}

	// Install intrinsic Promise.prototype.then so ResolveWith takes the direct adoption path.
	thenFn := v.Method(v.Realm.PromiseProto, "then", 2, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return Undef(), nil
	})
	v.Realm.PromiseThen = thenFn.Obj()
	pAdopt := v.NewPromise()
	v.ResolveWith(pAdopt, ObjVal(p1))
	if err := v.RunJobs(); err != nil {
		t.Fatalf("RunJobs failed: %v", err)
	}
	if v.Heap.Get(pAdopt).Promise().Status != PromiseFulfilled || v.Heap.Get(pAdopt).Promise().Value.Num != 1 {
		t.Fatal("intrinsic promise adoption failed")
	}

	// Custom thenable enqueues JobThenable.
	customThenable := v.NewPlain()
	v.Method(customThenable, "then", 2, func(m *Vm, _ Value, args []Value, _ Id) (Value, error) {
		return m.Invoke(Arg(args, 0), Undef(), []Value{NumVal(88)})
	})
	pCustom := v.PromiseResolve(ObjVal(customThenable))
	if err := v.RunJobs(); err != nil {
		t.Fatalf("RunJobs custom thenable failed: %v", err)
	}
	if v.Heap.Get(pCustom).Promise().Status != PromiseFulfilled || v.Heap.Get(pCustom).Promise().Value.Num != 88 {
		t.Fatal("custom thenable resolution failed")
	}

	// Custom thenable via CreateResolvers.
	pThen := v.NewPromise()
	resFn, rejFn := v.CreateResolvers(pThen)
	if _, err := v.Invoke(resFn, Undef(), []Value{NumVal(55)}); err != nil {
		t.Fatalf("resolve failed: %v", err)
	}
	// Second call to reject must be ignored.
	if _, err := v.Invoke(rejFn, Undef(), []Value{v.StrVal("ignored")}); err != nil {
		t.Fatalf("reject failed: %v", err)
	}
	if v.Heap.Get(pThen).Promise().Status != PromiseFulfilled || v.Heap.Get(pThen).Promise().Value.Num != 55 {
		t.Fatal("CreateResolvers resolve failed")
	}

	pRej := v.NewPromise()
	_, rej2 := v.CreateResolvers(pRej)
	if _, err := v.Invoke(rej2, Undef(), []Value{v.StrVal("no")}); err != nil {
		t.Fatalf("reject2 failed: %v", err)
	}
	if v.Heap.Get(pRej).Promise().Status != PromiseRejected {
		t.Fatal("CreateResolvers reject failed")
	}

	// RunJobs returns error on fatal condition.
	pFatal := v.NewPromise()
	v.Fulfill(pFatal, NumVal(1))
	v.PerformThen(pFatal, Reaction{Kind: ReactionThen, Derived: v.NewPromise(), OnFul: v.NativeFunction("f", 1, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		m.OutOfMemory()
		return Undef(), nil
	}, Undef())})
	if err := v.RunJobs(); err == nil {
		t.Fatal("RunJobs must return error when VM hits Fatal")
	}

	// Fresh VM for ProtoOf, IsArray, ChargeHeap, CallMethod, NewExoticIter, Bytes helpers.
	v2 := NewDefault()
	v2.ChargeHeap(16)
	arr := v2.NewArray([]Value{NumVal(1)})
	if !v2.IsArray(arr) || v2.IsArray(NumVal(1)) || v2.IsArray(ObjVal(v2.NewPlain())) {
		t.Fatal("IsArray failed")
	}
	if v2.ProtoOf(arr) != v2.Realm.ArrayProto ||
		v2.ProtoOf(ObjVal(Id(999999))) != NoID ||
		v2.ProtoOf(v2.StrVal("a")) != v2.Realm.StringProto ||
		v2.ProtoOf(NumVal(1)) != v2.Realm.NumberProto ||
		v2.ProtoOf(BoolVal(true)) != v2.Realm.BooleanProto ||
		v2.ProtoOf(SymValue(1)) != v2.Realm.SymbolProto ||
		v2.ProtoOf(v2.BigVal(BigSmall(1))) != v2.Realm.BigIntProto ||
		v2.ProtoOf(Undef()) != NoID {
		t.Fatal("ProtoOf failed")
	}

	// CallMethod on object, primitive, nullish, throwing getter, and missing method.
	target := v2.NewPlain()
	v2.Method(target, "echo", 1, func(m *Vm, _ Value, args []Value, _ Id) (Value, error) { return Arg(args, 0), nil })
	if got, err := v2.CallMethod(ObjVal(target), "echo", NumVal(8)); err != nil || got.Num != 8 {
		t.Fatalf("CallMethod obj = %+v, %v", got, err)
	}
	v2.DefineGetter(target, v2.Atoms.Intern("bad"), v2.NativeFunction("g", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return Undef(), m.ThrowTypeError("getter")
	}, Undef()))
	if _, err := v2.CallMethod(ObjVal(target), "bad"); err == nil {
		t.Fatal("CallMethod obj getter error expected")
	}
	if _, err := v2.CallMethod(Undef(), "x"); err == nil {
		t.Fatal("CallMethod nullish error expected")
	}
	v2.Method(v2.Realm.NumberProto, "double", 0, func(m *Vm, this Value, _ []Value, _ Id) (Value, error) {
		return NumVal(this.Num * 2), nil
	})
	if got, err := v2.CallMethod(NumVal(6), "double"); err != nil || got.Num != 12 {
		t.Fatalf("CallMethod primitive = %+v, %v", got, err)
	}
	v2.DefineGetter(v2.Realm.NumberProto, v2.Atoms.Intern("badPrim"), v2.NativeFunction("g", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return Undef(), m.ThrowTypeError("prim getter")
	}, Undef()))
	if _, err := v2.CallMethod(NumVal(6), "badPrim"); err == nil {
		t.Fatal("CallMethod primitive getter error expected")
	}
	if _, err := v2.CallMethod(NumVal(6), "missing"); err == nil {
		t.Fatal("CallMethod missing method error expected")
	}

	// NewExoticIter and Bytes helpers.
	it := v2.NewExoticIter(arr.Obj(), IterValues)
	if v2.Heap.Get(it.Obj()).Kind != ObjExoticIter || v2.Heap.Get(it.Obj()).Exotic().Target != arr.Obj() {
		t.Fatal("NewExoticIter failed")
	}
	v2.Realm.BufferProto = v2.Plain(v2.Realm.ObjectProto)
	buf := v2.NewBytes([]byte{1, 2, 3}, true)
	bd, ok := v2.AsBytes(buf.Obj())
	if !ok || !bd.IsBuffer || len(bd.Slice()) != 3 || bd.Slice()[2] != 3 {
		t.Fatalf("AsBytes buffer failed: %+v, %v", bd, ok)
	}
	if _, ok := v2.AsBytes(arr.Obj()); ok {
		t.Fatal("AsBytes on array must fail")
	}
	brokenView := v2.Alloc(Obj{Kind: ObjBytes, Payload: &BytesView{Store: arr.Obj(), Elem: BytesElemUint8}})
	if _, ok := v2.AsBytes(brokenView); ok {
		t.Fatal("AsBytes with non-storage store must fail")
	}
}

// TestGetterNamed checks that a getter's name matches a symbol key, well known
// or the program's own, only in brackets, and a string key only without them.
func TestGetterNamed(t *testing.T) {
	v := New(RunHost{}, Limits{}, NewStrings())
	own := v.Atoms.NewSymbol("size")
	for _, c := range []struct {
		name string
		key  Atom
		want bool
	}{
		{"get size", v.Atoms.Intern("size"), true},
		{"get [size]", v.Atoms.Intern("size"), false},
		{"size", v.Atoms.Intern("size"), false},
		{"get [size]", own, true},
		{"get size", own, false},
		{"get [Symbol.toStringTag]", SymToStringTag, true},
		{"get [Symbol.toStringTag", SymToStringTag, false},
		{"get Symbol.toStringTag]", SymToStringTag, false},
		{"get Symbol.toStringTag", SymToStringTag, false},
	} {
		if got := v.getterNamed(c.name, c.key); got != c.want {
			t.Errorf("getterNamed(%q, %q) = %v, want %v", c.name, v.Atoms.Text(c.key), got, c.want)
		}
	}
}
