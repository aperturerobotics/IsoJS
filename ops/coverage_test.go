package ops

import (
	"errors"
	"math"
	"math/big"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/value"
)

// ---------- helpers ----------

// textOf returns the contents of string value v.
func textOf(vm *VM, v Value) string {
	if v.Tag != TagStr {
		return "<" + v.String() + ">"
	}
	return vm.Atoms.Get(v.Str)
}

// wantErr fails unless err is non-nil and its message contains sub.
func wantErr(t *testing.T, err error, sub string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), sub) {
		t.Fatalf("error = %v, want one containing %q", err, sub)
	}
}

// wantNoErr fails when err is non-nil.
func wantNoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// fnVal allocates a native function value.
func fnVal(vm *VM, name string, fn NativeFn) Value {
	return ObjVal(vm.NewNative(name, 0, fn))
}

// constFn returns a native function that always returns v.
func constFn(vm *VM, v Value) Value {
	return fnVal(vm, "f", func(*VM, Value, []Value) (Value, error) { return v, nil })
}

// throwFn returns a native function that throws v.
func throwFn(vm *VM, v Value) Value {
	return fnVal(vm, "thrower", func(*VM, Value, []Value) (Value, error) {
		return Value{}, &ThrownError{Val: v}
	})
}

// defineAccessor installs an accessor property with the given getter and setter on id.
func defineAccessor(vm *VM, id ID, key Atom, get, set Value) {
	pair := vm.Heap.Alloc(&Obj{Kind: KindAccessorPair, GetFn: get, SetFn: set})
	o := vm.Heap.Get(id)
	o.Flags |= ObjAccessors
	o.Props.Insert(key, ObjVal(pair), PropAccessor|PropEnumerable)
}

// bigOf returns a BigInt value for n.
func bigOf(vm *VM, n int64) Value { return vm.NewBigInt(big.NewInt(n)) }

// thrownVal extracts the thrown value of err.
func thrownVal(t *testing.T, err error) Value {
	t.Helper()
	var te *ThrownError
	if !errors.As(err, &te) {
		t.Fatalf("error %v is not a *ThrownError", err)
	}
	return te.Val
}

// ---------- property reads ----------

func TestStackReads(t *testing.T) {
	vm := NewVM()

	// A pending stack is read once through its flag and stays readable afterwards.
	errID := vm.Heap.Alloc(&Obj{Kind: KindError, Proto: vm.Realm.ErrorProto})
	vm.Heap.Get(errID).Props.Insert(vm.Names.Stack, vm.NewString("trace"), PropHidden|PropPendingStack)
	got, err := vm.Get(ObjVal(errID), vm.Names.Stack)
	wantNoErr(t, err)
	if textOf(vm, got) != "trace" {
		t.Fatalf("stack = %q", textOf(vm, got))
	}
	if vm.Heap.Get(errID).Props.Prop(vm.Names.Stack).Flags&PropPendingStack != 0 {
		t.Fatalf("pending stack flag not cleared")
	}
	if got, _ := vm.Get(ObjVal(errID), vm.Names.Stack); textOf(vm, got) != "trace" {
		t.Fatalf("second stack read = %v", got)
	}

	// A child inherits its prototype's pending stack.
	child := vm.Heap.Alloc(&Obj{Kind: KindError, Proto: errID})
	vm.Heap.Get(errID).Props.Prop(vm.Names.Stack).Flags |= PropPendingStack
	if got, _ := vm.Get(ObjVal(child), vm.Names.Stack); textOf(vm, got) != "trace" {
		t.Fatalf("inherited stack = %v", got)
	}

	// A host-items object without a stack asks its get hook.
	var asked string
	get := fnVal(vm, "get", func(vm *VM, _ Value, args []Value) (Value, error) {
		asked = textOf(vm, args[0])
		return vm.NewString("hosted"), nil
	})
	host := vm.NewHostItems(get, UndefVal(), UndefVal())
	got, err = vm.Get(ObjVal(host), vm.Names.Stack)
	wantNoErr(t, err)
	if textOf(vm, got) != "hosted" || asked != "stack" {
		t.Fatalf("host stack = %v (asked %q)", got, asked)
	}

	// A plain object has no stack.
	if got, _ := vm.Get(ObjVal(vm.NewOrdinary()), vm.Names.Stack); got.Tag != TagUndef {
		t.Fatalf("ordinary stack = %v", got)
	}
}

func TestAccessorReadsAndWrites(t *testing.T) {
	vm := NewVM()
	k := vm.Atoms.Intern("acc")
	obj := vm.NewOrdinary()

	// Getter results, swallowed getter errors, missing and non-callable getters.
	var setThis, setArg Value
	setter := fnVal(vm, "set", func(_ *VM, this Value, args []Value) (Value, error) {
		setThis, setArg = this, args[0]
		return UndefVal(), nil
	})
	defineAccessor(vm, obj, k, constFn(vm, NumVal(5)), setter)
	if got, err := vm.Get(ObjVal(obj), k); err != nil || got.Num != 5 {
		t.Fatalf("getter read = (%v, %v)", got, err)
	}
	thrower := vm.NewOrdinary()
	defineAccessor(vm, thrower, k, throwFn(vm, NumVal(1)), UndefVal())
	if got := vm.GetObj(thrower, k); got.Tag != TagUndef {
		t.Fatalf("throwing getter read = %v, want undefined", got)
	}
	noGet := vm.NewOrdinary()
	defineAccessor(vm, noGet, k, NullVal(), UndefVal())
	if got := vm.GetObj(noGet, k); got.Tag != TagUndef {
		t.Fatalf("missing getter read = %v", got)
	}
	badGet := vm.NewOrdinary()
	defineAccessor(vm, badGet, k, NumVal(3), UndefVal())
	if got := vm.GetObj(badGet, k); got.Tag != TagUndef {
		t.Fatalf("non-callable getter read = %v", got)
	}

	// Own setter is called with the receiver.
	wantNoErr(t, vm.Set(ObjVal(obj), k, NumVal(9)))
	if setThis.ID != obj || setArg.Num != 9 {
		t.Fatalf("setter got this=%v arg=%v", setThis, setArg)
	}

	// A getter-only accessor refuses writes.
	wantErr(t, vm.Set(ObjVal(noGet), k, NumVal(1)), "which has only a getter")

	// OpAccess records the setter instead of calling it.
	setArg = Value{}
	vm.OpAccess = true
	wantNoErr(t, vm.Set(ObjVal(obj), k, NumVal(4)))
	vm.OpAccess = false
	if vm.SetterHit == nil || vm.SetterHit.ID != setter.ID || setArg.Tag != TagUndef {
		t.Fatalf("OpAccess did not record setter: hit=%v arg=%v", vm.SetterHit, setArg)
	}

	// A non-callable setter records a read fault.
	badSet := vm.NewOrdinary()
	defineAccessor(vm, badSet, k, UndefVal(), NumVal(1))
	wantNoErr(t, vm.Set(ObjVal(badSet), k, NumVal(1)))
	if vm.ReadFault == nil || *vm.ReadFault != k {
		t.Fatalf("ReadFault = %v", vm.ReadFault)
	}

	// Inherited setters receive the child as this.
	child := vm.Heap.Alloc(&Obj{Proto: obj})
	wantNoErr(t, vm.Set(ObjVal(child), k, NumVal(11)))
	if setThis.ID != child || setArg.Num != 11 {
		t.Fatalf("inherited setter got this=%v arg=%v", setThis, setArg)
	}
	if vm.HasOwn(child, k) {
		t.Fatalf("inherited setter must not create an own property")
	}

	// Setter errors propagate.
	throwSet := vm.NewOrdinary()
	defineAccessor(vm, throwSet, k, UndefVal(), throwFn(vm, NumVal(2)))
	if err := vm.Set(ObjVal(throwSet), k, NumVal(1)); err == nil || thrownVal(t, err).Num != 2 {
		t.Fatalf("throwing setter err = %v", err)
	}
}

func TestPrimitiveAccessors(t *testing.T) {
	vm := NewVM()
	k := vm.Atoms.Intern("prim")
	var this Value
	setter := fnVal(vm, "set", func(_ *VM, th Value, _ []Value) (Value, error) {
		this = th
		return UndefVal(), nil
	})

	// Accessors on each primitive prototype see the primitive as this.
	cases := []struct {
		proto ID
		v     Value
	}{
		{vm.Realm.StringProto, vm.NewString("s")},
		{vm.Realm.NumberProto, NumVal(1)},
		{vm.Realm.BooleanProto, BoolVal(true)},
		{vm.Realm.SymbolProto, SymVal(SymIterator)},
	}
	for _, c := range cases {
		defineAccessor(vm, c.proto, k, constFn(vm, NumVal(7)), setter)
		this = Value{}
		wantNoErr(t, vm.Set(c.v, k, NumVal(1)))
		if this.Tag != c.v.Tag {
			t.Fatalf("primitive setter this = %v, want tag %v", this, c.v.Tag)
		}
		if got, err := vm.Get(c.v, k); err != nil || got.Num != 7 {
			t.Fatalf("primitive getter = (%v, %v)", got, err)
		}
	}

	// A BigInt uses Object.prototype until its own prototype is in use.
	b := bigOf(vm, 7)
	defineAccessor(vm, vm.Realm.ObjectProto, k, UndefVal(), setter)
	this = Value{}
	wantNoErr(t, vm.Set(b, k, NumVal(1)))
	if this.Tag != TagBig {
		t.Fatalf("bigint setter this = %v", this)
	}
	vm.Realm.BigIntLoaded = true
	defineAccessor(vm, vm.Realm.BigIntProto, k, UndefVal(), UndefVal())
	wantErr(t, vm.Set(b, k, NumVal(1)), "which has only a getter")
}

func TestBuiltinAccessorWrites(t *testing.T) {
	vm := NewVM()
	k := vm.Atoms.Intern("href")

	// A prototype's unmaterialised accessor makes writes getter-only.
	proto := vm.NewOrdinary()
	vm.Heap.Get(proto).Props.Insert(k, UninitVal(), PropHidden)
	child := vm.Heap.Alloc(&Obj{Proto: proto})
	wantErr(t, vm.Set(ObjVal(child), k, NumVal(1)), "which has only a getter")

	// URL.prototype names the incompatible receiver.
	vm.Heap.Get(vm.Realm.URLProto).Props.Insert(k, UninitVal(), PropHidden)
	urlChild := vm.Heap.Alloc(&Obj{Proto: vm.Realm.URLProto})
	wantErr(t, vm.Set(ObjVal(urlChild), k, NumVal(1)), "Incompatible receiver for URL.prototype.href.")
	wantErr(t, vm.Set(ObjVal(vm.Realm.URLProto), k, NumVal(1)), "Incompatible receiver for URL.prototype.href.")
	wantErr(t, vm.Set(ObjVal(proto), k, NumVal(1)), "which has only a getter")

	// A shadowing data property ends the search.
	mid := vm.Heap.Alloc(&Obj{Proto: proto})
	vm.Define(mid, k, NumVal(1))
	leaf := vm.Heap.Alloc(&Obj{Proto: mid})
	wantNoErr(t, vm.Set(ObjVal(leaf), k, NumVal(2)))

	// Uninitialised slots on reads go through AccessorRead, or read as undefined.
	if got, err := vm.Get(ObjVal(proto), k); err != nil || got.Tag != TagUndef {
		t.Fatalf("uninit read without hook = (%v, %v)", got, err)
	}
	vm.Hooks.AccessorRead = func(vm *VM, id ID, key Atom) (Value, error) {
		return vm.NewString("materialised"), nil
	}
	if got, _ := vm.Get(ObjVal(proto), k); textOf(vm, got) != "materialised" {
		t.Fatalf("uninit read with hook = %v", got)
	}
	vm.Heap.Get(vm.Realm.SymbolProto).Props.Insert(k, UninitVal(), PropHidden)
	if got, _ := vm.Get(SymVal(SymIterator), k); textOf(vm, got) != "materialised" {
		t.Fatalf("symbol uninit read = %v", got)
	}
}

func TestPrimitivePropertyReads(t *testing.T) {
	vm := NewVM()
	k := vm.Atoms.Intern("tag")
	vm.Define(vm.Realm.NumberProto, k, vm.NewString("num"))
	vm.Define(vm.Realm.BooleanProto, k, vm.NewString("bool"))
	vm.Define(vm.Realm.SymbolProto, k, vm.NewString("sym"))
	vm.Define(vm.Realm.BigIntProto, k, vm.NewString("big"))
	vm.Define(vm.Realm.StringProto, k, vm.NewString("str"))

	for want, v := range map[string]Value{
		"num": NumVal(1), "bool": BoolVal(false), "sym": SymVal(SymToPrimitive),
		"big": bigOf(vm, 1), "str": vm.NewString("x"),
	} {
		got, err := vm.Get(v, k)
		if err != nil || textOf(vm, got) != want {
			t.Fatalf("Get(%v).tag = (%v, %v), want %s", v, got, err, want)
		}
	}
	if !vm.Realm.BigIntLoaded {
		t.Fatalf("BigInt read did not load its prototype")
	}

	// Strings index by UTF-16 code unit.
	s := vm.NewString("a😀b")
	if n, _ := vm.Get(s, vm.Names.Length); n.Num != 4 {
		t.Fatalf("length = %v", n)
	}
	hi, _ := vm.GetElem(s, NumVal(1))
	lo, _ := vm.Get(s, vm.Atoms.Intern("2"))
	if textOf(vm, hi) != EncodeUTF16Unit(0xD83D) || textOf(vm, lo) != EncodeUTF16Unit(0xDE00) {
		t.Fatalf("surrogate halves = %q %q", textOf(vm, hi), textOf(vm, lo))
	}
	if b, _ := vm.GetElem(s, NumVal(3)); textOf(vm, b) != "b" {
		t.Fatalf("s[3] = %v", b)
	}
	if u, _ := vm.GetElem(s, NumVal(9)); u.Tag != TagUndef {
		t.Fatalf("s[9] = %v", u)
	}
	if u, _ := vm.Get(s, vm.Atoms.Intern("9")); u.Tag != TagUndef {
		t.Fatalf("s['9'] = %v", u)
	}
	if u, _ := vm.GetElem(s, NumVal(1.5)); u.Tag != TagUndef {
		t.Fatalf("s[1.5] = %v", u)
	}
	if got, _ := vm.GetElem(s, vm.NewString("tag")); textOf(vm, got) != "str" {
		t.Fatalf("s['tag'] = %v", got)
	}

	// Nullish bases report the key and the object site.
	_, err := vm.Get(UndefVal(), k)
	wantErr(t, err, "Cannot read properties of undefined (reading 'tag')")
	if te := err.(*ThrownError); te.Site != SiteObject || te.Kind != DiagTypeError {
		t.Fatalf("nullish read site=%v kind=%v", te.Site, te.Kind)
	}
	_, err = vm.GetElem(NullVal(), NumVal(3))
	wantErr(t, err, "Cannot read properties of null (reading '3')")
	_, err = vm.GetElem(NullVal(), ObjVal(vm.NewOrdinary()))
	wantErr(t, err, "(reading 'a data object')")
	_, err = vm.Get(UninitVal(), SymIterator)
	wantErr(t, err, "(reading 'Symbol(Symbol.iterator)')")

	// Namespace paths reject numeric and symbol keys.
	ns := vm.NewNamespace("host")
	_, err = vm.GetElem(ObjVal(ns), NumVal(0))
	wantErr(t, err, "host paths must use string property names.")
	_, err = vm.GetElem(ObjVal(ns), SymVal(SymIterator))
	wantErr(t, err, "host paths must use string property names.")
	if got, _ := vm.Get(ObjVal(ns), SymIterator); got.Tag != TagUndef {
		t.Fatalf("namespace symbol read = %v", got)
	}

	// Typed arrays read their elements directly.
	view := vm.Heap.Alloc(&Obj{Kind: KindBytes, Bytes: &BytesView{HasElements: true, Data: []float64{1, 2}}})
	if got, _ := vm.GetElem(ObjVal(view), NumVal(1)); got.Num != 2 {
		t.Fatalf("view[1] = %v", got)
	}
	if got, _ := vm.GetElem(ObjVal(view), NumVal(5)); got.Tag != TagUndef {
		t.Fatalf("view[5] = %v", got)
	}

	// Array holes fall back to the prototype's elements.
	vm.Heap.Get(vm.Realm.ArrayProto).Items = []Value{NumVal(0), NumVal(100)}
	arr := vm.NewArray([]Value{NumVal(1), UninitVal()})
	if got, _ := vm.GetElem(ObjVal(arr), NumVal(1)); got.Num != 100 {
		t.Fatalf("hole read = %v, want inherited 100", got)
	}
	vm.Heap.Get(vm.Realm.ArrayProto).Items = nil
}

// ---------- property writes ----------

func TestSetOnPrimitivesAndNullish(t *testing.T) {
	vm := NewVM()
	k := vm.Atoms.Intern("k")

	wantErr(t, vm.Set(UndefVal(), k, NumVal(1)), "Cannot read properties of undefined (reading 'k').")
	wantErr(t, vm.Set(NullVal(), k, NumVal(1)), "Cannot read properties of null (reading 'k').")
	wantErr(t, vm.Set(UninitVal(), k, NumVal(1)), "of undefined")

	s := vm.NewString("abc")
	wantErr(t, vm.Set(s, vm.Names.Length, NumVal(1)), "Only data fields may be assigned.")
	wantErr(t, vm.SetElem(s, NumVal(0), NumVal(1)), "Only data fields may be assigned.")
	wantErr(t, vm.Set(s, k, NumVal(1)), "Cannot create property 'k' on string 'abc'.")
	wantErr(t, vm.Set(NumVal(5), k, NumVal(1)), "Cannot create property 'k' on number '5'.")
	wantErr(t, vm.Set(BoolVal(true), k, NumVal(1)), "Cannot create property 'k' on boolean 'true'.")
	wantErr(t, vm.Set(SymVal(SymIterator), k, NumVal(1)), "on symbol 'Symbol(Symbol.iterator)'.")
	wantErr(t, vm.Set(bigOf(vm, 3), k, NumVal(1)), "Cannot create property 'k' on bigint '3'.")

	// SetElem on nullish bases names the computed key.
	wantErr(t, vm.SetElem(UndefVal(), NumVal(2), NumVal(1)), "Cannot read properties of undefined (reading '2').")
	wantErr(t, vm.SetElem(NullVal(), vm.NewString("x"), NumVal(1)), "Cannot read properties of null (reading 'x').")
}

func TestArrayWrites(t *testing.T) {
	vm := NewVM()
	length := func(id ID) int { return vm.ArrayLen(id) }

	// Dense writes, appends and gaps past the end.
	arr := vm.NewArray([]Value{NumVal(1)})
	wantNoErr(t, vm.SetElem(ObjVal(arr), NumVal(0), NumVal(10)))
	wantNoErr(t, vm.SetElem(ObjVal(arr), NumVal(1), NumVal(11)))
	wantNoErr(t, vm.SetElem(ObjVal(arr), NumVal(4), NumVal(14)))
	if length(arr) != 5 || vm.Heap.Get(arr).Items[2].Tag != TagUninit {
		t.Fatalf("array after writes = %v", vm.Heap.Get(arr).Items)
	}
	wantNoErr(t, vm.SetElem(ObjVal(arr), NumVal(2), NumVal(12)))
	wantNoErr(t, vm.SetElem(ObjVal(arr), vm.NewString("3"), NumVal(13)))
	for i, want := range []float64{10, 11, 12, 13, 14} {
		if got := vm.Heap.Get(arr).Items[i]; got.Num != want {
			t.Fatalf("arr[%d] = %v, want %v", i, got, want)
		}
	}
	// A string key that is not an index becomes a property.
	wantNoErr(t, vm.SetElem(ObjVal(arr), NumVal(1.5), NumVal(1)))
	if !vm.HasOwn(arr, vm.Atoms.Intern("1.5")) {
		t.Fatalf("fractional key not stored as property")
	}

	// Length shrinks, grows and rejects invalid values.
	wantNoErr(t, vm.Set(ObjVal(arr), vm.Names.Length, NumVal(2)))
	if length(arr) != 2 {
		t.Fatalf("shrunk length = %d", length(arr))
	}
	before := vm.Heap.Bytes
	wantNoErr(t, vm.Set(ObjVal(arr), vm.Names.Length, vm.NewString("4")))
	if length(arr) != 4 || vm.Heap.Bytes != before+2*ElementBytes {
		t.Fatalf("grown length = %d, bytes delta %d", length(arr), vm.Heap.Bytes-before)
	}
	for _, bad := range []Value{NumVal(math.NaN()), NumVal(-1), NumVal(1.5), NumVal(MaxArrayLen + 1), vm.NewString("x")} {
		wantErr(t, vm.Set(ObjVal(arr), vm.Names.Length, bad), "Invalid array length")
	}
	sym := vm.NewOrdinary()
	vm.Define(sym, SymToPrimitive, throwFn(vm, NumVal(1)))
	if err := vm.Set(ObjVal(arr), vm.Names.Length, ObjVal(sym)); err == nil {
		t.Fatalf("length conversion error not propagated")
	}

	// Far indices switch to sparse storage, which length then densifies.
	sp := vm.NewArray([]Value{NumVal(0)})
	wantNoErr(t, vm.SetElem(ObjVal(sp), NumVal(MaxArrayLen+5), NumVal(1)))
	if vm.Heap.Get(sp).Flags&ObjSparse == 0 || length(sp) != MaxArrayLen+6 {
		t.Fatalf("sparse write: flags=%v len=%d", vm.Heap.Get(sp).Flags, length(sp))
	}
	wantNoErr(t, vm.SetElem(ObjVal(sp), NumVal(3), NumVal(3)))
	if tail := vm.SparseTail(sp); len(tail) != 2 || tail[0].Index != 3 {
		t.Fatalf("sparse tail = %v", tail)
	}
	if err := vm.Densify(sp); err == nil {
		t.Fatalf("Densify of an oversized array succeeded")
	}
	wantNoErr(t, vm.Set(ObjVal(sp), vm.Names.Length, NumVal(5)))
	o := vm.Heap.Get(sp)
	if o.Flags&ObjSparse != 0 || len(o.Items) != 5 || o.Items[3].Num != 3 || o.Items[1].Tag != TagUninit {
		t.Fatalf("unsparse result = %v flags=%v", o.Items, o.Flags)
	}
	wantNoErr(t, vm.Densify(sp))

	// Densify fills holes up to the recorded length.
	small := vm.NewArray(nil)
	vm.Heap.Get(small).Flags |= ObjSparse
	vm.Heap.Get(small).Props.Insert(vm.Atoms.Intern("2"), NumVal(2), PropDefault)
	vm.Heap.Get(small).Props.Insert(vm.Names.Length, NumVal(3), 0)
	wantNoErr(t, vm.Densify(small))
	if items := vm.Heap.Get(small).Items; len(items) != 3 || items[2].Num != 2 {
		t.Fatalf("densified = %v", items)
	}

	// Frozen and non-extensible arrays refuse writes.
	frozen := vm.NewArray([]Value{NumVal(1)})
	vm.Heap.Get(frozen).Flags |= ObjFrozen
	wantErr(t, vm.SetElem(ObjVal(frozen), NumVal(0), NumVal(2)), "Cannot assign to read only property '0'.")
	wantErr(t, vm.Set(ObjVal(frozen), vm.Names.Length, NumVal(0)), "read only property 'length'")
	sealed := vm.NewArray([]Value{NumVal(1), UninitVal()})
	vm.Heap.Get(sealed).Flags |= ObjNonExtensible
	wantNoErr(t, vm.SetElem(ObjVal(sealed), NumVal(0), NumVal(2)))
	wantErr(t, vm.SetElem(ObjVal(sealed), NumVal(1), NumVal(2)), "Cannot add property 1, object is not extensible.")
	wantErr(t, vm.SetElem(ObjVal(sealed), NumVal(5), NumVal(2)), "not extensible")

	// Holes consult inherited setters.
	var got Value
	defineAccessor(vm, vm.Realm.ArrayProto, vm.Atoms.Intern("1"), UndefVal(), fnVal(vm, "s",
		func(_ *VM, _ Value, args []Value) (Value, error) { got = args[0]; return UndefVal(), nil }))
	holey := vm.NewArray([]Value{NumVal(0), UninitVal()})
	vm.Heap.Get(holey).Flags |= ObjNonExtensible
	wantNoErr(t, vm.SetElem(ObjVal(holey), NumVal(1), NumVal(42)))
	if got.Num != 42 || vm.Heap.Get(holey).Items[1].Tag != TagUninit {
		t.Fatalf("inherited index setter got %v", got)
	}
	vm.Heap.Get(vm.Realm.ArrayProto).Props.Remove(vm.Atoms.Intern("1"))
}

func TestSetElemOtherReceivers(t *testing.T) {
	vm := NewVM()

	// Typed views store numbers directly; non-index keys fall through to properties.
	view := vm.Heap.Alloc(&Obj{Kind: KindBytes, Bytes: &BytesView{HasElements: true, Data: []float64{0, 0}}})
	wantNoErr(t, vm.SetElem(ObjVal(view), NumVal(1), NumVal(9)))
	if n, _ := vm.Heap.Get(view).Bytes.GetNum(1); n != 9 {
		t.Fatalf("view[1] = %v", vm.Heap.Get(view).Bytes.Data)
	}
	wantNoErr(t, vm.SetElem(ObjVal(view), NumVal(-1), NumVal(9)))
	if !vm.HasOwn(view, vm.Atoms.Intern("-1")) {
		t.Fatalf("negative view key not stored as property")
	}

	// Ordinary objects take string, number, symbol, bool and object keys.
	obj := vm.NewOrdinary()
	wantNoErr(t, vm.SetElem(ObjVal(obj), vm.NewString("a"), NumVal(1)))
	wantNoErr(t, vm.SetElem(ObjVal(obj), NumVal(2), NumVal(2)))
	wantNoErr(t, vm.SetElem(ObjVal(obj), SymVal(SymToStringTag), NumVal(3)))
	wantNoErr(t, vm.SetElem(ObjVal(obj), BoolVal(true), NumVal(4)))
	for _, key := range []Atom{vm.Atoms.Intern("a"), vm.Atoms.Intern("2"), SymToStringTag, vm.Atoms.Intern("true")} {
		if !vm.HasOwn(obj, key) {
			t.Fatalf("missing key %s", vm.KeyText(key))
		}
	}
	badKey := vm.NewOrdinary()
	vm.Define(badKey, SymToPrimitive, throwFn(vm, NumVal(1)))
	if err := vm.SetElem(ObjVal(obj), ObjVal(badKey), NumVal(1)); err == nil {
		t.Fatalf("key conversion error not propagated")
	}

	// Namespaces reject numeric keys and any writes.
	ns := vm.NewNamespace("env")
	wantErr(t, vm.SetElem(ObjVal(ns), NumVal(1), NumVal(1)), "env paths must use string property names.")
	wantErr(t, vm.SetElem(ObjVal(ns), vm.NewString("x"), NumVal(1)), "Only data fields may be assigned.")

	// Functions refuse writes to name and length.
	fn := vm.NewNative("f", 0, nil)
	wantErr(t, vm.Set(ObjVal(fn), vm.Names.Name, NumVal(1)), "read only property 'name'")

	// Frozen and non-writable properties refuse writes; non-extensible objects refuse new keys.
	frozen := vm.NewOrdinary()
	vm.Define(frozen, vm.Atoms.Intern("a"), NumVal(1))
	vm.Heap.Get(frozen).Flags |= ObjFrozen | ObjNonExtensible
	wantErr(t, vm.Set(ObjVal(frozen), vm.Atoms.Intern("a"), NumVal(2)), "read only property 'a'")
	wantErr(t, vm.Set(ObjVal(frozen), vm.Atoms.Intern("b"), NumVal(2)), "Cannot add property b, object is not extensible.")
	ro := vm.NewOrdinary()
	vm.Heap.Get(ro).Props.Insert(vm.Atoms.Intern("c"), NumVal(1), PropEnumerable)
	wantErr(t, vm.Set(ObjVal(ro), vm.Atoms.Intern("c"), NumVal(2)), "read only property 'c'")

	// Promises refuse unknown keys.
	p := vm.NewPromise()
	if err := vm.Set(ObjVal(p), vm.Atoms.Intern("x"), NumVal(1)); err == nil {
		t.Fatalf("write to promise succeeded")
	}

	// Arguments objects write indices in place.
	args := vm.Heap.Alloc(&Obj{Kind: KindArguments, Items: []Value{NumVal(1), UninitVal()}})
	wantNoErr(t, vm.SetElem(ObjVal(args), NumVal(0), NumVal(5)))
	vm.Heap.Get(args).Flags |= ObjNonExtensible
	wantErr(t, vm.SetElem(ObjVal(args), NumVal(1), NumVal(5)), "not extensible")
	vm.Heap.Get(args).Flags |= ObjFrozen
	wantErr(t, vm.SetElem(ObjVal(args), NumVal(0), NumVal(5)), "read only")

	// Exotic objects defer to their set hook.
	ex := vm.Heap.Alloc(&Obj{Kind: KindExotic})
	var hookKey Atom
	vm.Hooks.ExoticSet = func(_ *VM, _ ID, key Atom, _ Value) (bool, error) {
		hookKey = key
		return key == vm.Atoms.Intern("hooked"), nil
	}
	wantNoErr(t, vm.Set(ObjVal(ex), vm.Atoms.Intern("hooked"), NumVal(1)))
	if hookKey != vm.Atoms.Intern("hooked") || vm.HasOwn(ex, hookKey) {
		t.Fatalf("exotic hook not used")
	}
	wantNoErr(t, vm.Set(ObjVal(ex), vm.Atoms.Intern("plain"), NumVal(1)))

	// Writing Symbol.iterator on Array.prototype resets the array walk cache.
	vm.ArraysWalked = true
	wantNoErr(t, vm.Set(ObjVal(vm.Realm.ArrayProto), SymIterator, NumVal(0)))
	if vm.ArraysWalked {
		t.Fatalf("guard did not reset ArraysWalked")
	}
}

// ---------- deletion ----------

func TestDeleteRules(t *testing.T) {
	vm := NewVM()
	k := vm.Atoms.Intern("k")

	// Primitives refuse deletion; nullish bases report a read error.
	_, err := vm.Delete(NumVal(1), k)
	wantErr(t, err, "Only data fields may be deleted.")
	_, err = vm.Delete(vm.NewString("abc"), vm.Names.Length)
	wantErr(t, err, "Only data fields may be deleted.")
	_, err = vm.Delete(vm.NewString("abc"), vm.Atoms.Intern("0"))
	wantErr(t, err, "Only data fields may be deleted.")
	_, err = vm.Delete(NullVal(), k)
	wantErr(t, err, "Cannot read properties of null (reading 'k').")
	_, err = vm.Delete(UndefVal(), k)
	wantErr(t, err, "of undefined")

	// Ordinary properties delete unless fixed, frozen or sealed.
	obj := vm.NewOrdinary()
	vm.Define(obj, k, NumVal(1))
	vm.Heap.Get(obj).Props.Insert(vm.Atoms.Intern("fixed"), NumVal(1), PropDefault|PropFixed)
	if ok, err := vm.Delete(ObjVal(obj), k); !ok || err != nil || vm.HasOwn(obj, k) {
		t.Fatalf("delete = (%v, %v)", ok, err)
	}
	if ok, err := vm.Delete(ObjVal(obj), vm.Atoms.Intern("missing")); !ok || err != nil {
		t.Fatalf("delete of missing key = (%v, %v)", ok, err)
	}
	_, err = vm.Delete(ObjVal(obj), vm.Atoms.Intern("fixed"))
	wantErr(t, err, "Cannot delete property 'fixed'.")
	for _, flag := range []uint8{ObjFrozen, ObjSealed} {
		o := vm.NewOrdinary()
		vm.Define(o, k, NumVal(1))
		vm.Heap.Get(o).Flags |= flag
		_, err = vm.Delete(ObjVal(o), k)
		wantErr(t, err, "Cannot delete property 'k'.")
	}

	// Arrays delete elements into holes but keep length and frozen elements.
	arr := vm.NewArray([]Value{NumVal(1), NumVal(2)})
	vm.Define(arr, k, NumVal(1))
	if ok, _ := vm.Delete(ObjVal(arr), vm.Atoms.Intern("0")); !ok || vm.Heap.Get(arr).Items[0].Tag != TagUninit {
		t.Fatalf("array element delete failed")
	}
	if ok, _ := vm.Delete(ObjVal(arr), vm.Atoms.Intern("0")); !ok {
		t.Fatalf("hole delete failed")
	}
	if ok, _ := vm.Delete(ObjVal(arr), vm.Atoms.Intern("9")); !ok {
		t.Fatalf("out of range delete failed")
	}
	if ok, _ := vm.Delete(ObjVal(arr), k); !ok {
		t.Fatalf("array property delete failed")
	}
	_, err = vm.Delete(ObjVal(arr), vm.Names.Length)
	wantErr(t, err, "Cannot delete property 'length'.")
	vm.Heap.Get(arr).Flags |= ObjFrozen
	_, err = vm.Delete(ObjVal(arr), vm.Atoms.Intern("1"))
	wantErr(t, err, "Cannot delete property '1'.")

	// Sparse array entries live in props and delete normally unless frozen.
	sp := vm.NewArray(nil)
	wantNoErr(t, vm.SetElem(ObjVal(sp), NumVal(MaxArrayLen+1), NumVal(1)))
	far := vm.Atoms.Intern(value.NumToString(MaxArrayLen + 1))
	vm.Heap.Get(sp).Flags |= ObjSealed
	_, err = vm.Delete(ObjVal(sp), far)
	wantErr(t, err, "Cannot delete property")
	vm.Heap.Get(sp).Flags &^= ObjSealed
	if ok, _ := vm.Delete(ObjVal(sp), far); !ok || vm.HasOwn(sp, far) {
		t.Fatalf("sparse delete failed")
	}

	// Arguments objects mirror array element rules.
	args := vm.Heap.Alloc(&Obj{Kind: KindArguments, Items: []Value{NumVal(1), NumVal(2)}})
	vm.Define(args, k, NumVal(1))
	if ok, _ := vm.Delete(ObjVal(args), vm.Atoms.Intern("0")); !ok {
		t.Fatalf("arguments element delete failed")
	}
	if ok, _ := vm.Delete(ObjVal(args), vm.Atoms.Intern("7")); !ok {
		t.Fatalf("arguments far delete failed")
	}
	if ok, _ := vm.Delete(ObjVal(args), k); !ok {
		t.Fatalf("arguments property delete failed")
	}
	vm.Heap.Get(args).Flags |= ObjFrozen
	_, err = vm.Delete(ObjVal(args), vm.Atoms.Intern("1"))
	wantErr(t, err, "Cannot delete property '1'.")

	// Functions mark name and length as deleted.
	fn := vm.NewNative("f", 1, nil)
	vm.Define(fn, k, NumVal(1))
	for _, key := range []Atom{vm.Names.Name, vm.Names.Length, k} {
		if ok, err := vm.Delete(ObjVal(fn), key); !ok || err != nil {
			t.Fatalf("function delete %s = (%v, %v)", vm.KeyText(key), ok, err)
		}
		if vm.HasOwn(fn, key) {
			t.Fatalf("function still owns %s", vm.KeyText(key))
		}
	}
	frozenFn := vm.NewNative("g", 0, nil)
	vm.Heap.Get(frozenFn).Flags |= ObjFrozen
	_, err = vm.Delete(ObjVal(frozenFn), vm.Names.Name)
	wantErr(t, err, "Cannot delete property 'name'.")

	// Namespaces refuse deletion.
	_, err = vm.Delete(ObjVal(vm.NewNamespace("env")), k)
	wantErr(t, err, "Only data fields may be deleted.")

	// Host items defer to their delete hook for unknown keys.
	del := fnVal(vm, "del", func(vm *VM, _ Value, args []Value) (Value, error) {
		return BoolVal(textOf(vm, args[0]) == "yes"), nil
	})
	host := vm.NewHostItems(UndefVal(), UndefVal(), del)
	if ok, err := vm.Delete(ObjVal(host), vm.Atoms.Intern("yes")); !ok || err != nil {
		t.Fatalf("host delete = (%v, %v)", ok, err)
	}
	_, err = vm.Delete(ObjVal(host), vm.Atoms.Intern("no"))
	wantErr(t, err, "Cannot delete property 'no'.")
	throwHost := vm.NewHostItems(UndefVal(), UndefVal(), throwFn(vm, NumVal(3)))
	if _, err := vm.Delete(ObjVal(throwHost), k); err == nil || thrownVal(t, err).Num != 3 {
		t.Fatalf("host delete error = %v", err)
	}

	// Exotic objects defer to their delete hook.
	ex := vm.Heap.Alloc(&Obj{Kind: KindExotic})
	vm.Hooks.ExoticDelete = func(_ *VM, _ ID, key Atom) (bool, bool, error) { return key == k, false, nil }
	if ok, _ := vm.Delete(ObjVal(ex), k); ok {
		t.Fatalf("exotic hook result ignored")
	}
	if ok, _ := vm.Delete(ObjVal(ex), vm.Atoms.Intern("other")); !ok {
		t.Fatalf("exotic fallthrough failed")
	}
}

// ---------- membership ----------

func TestHasPropertyAndHasOwn(t *testing.T) {
	vm := NewVM()

	arr := vm.NewArray([]Value{NumVal(1), UninitVal()})
	cases := []struct {
		k    Value
		want bool
	}{
		{NumVal(0), true}, {NumVal(1), false}, {NumVal(5), false},
		{vm.NewString("length"), true}, {vm.NewString("0"), true},
	}
	for _, c := range cases {
		if got, err := vm.HasProperty(ObjVal(arr), c.k); err != nil || got != c.want {
			t.Fatalf("%v in arr = (%v, %v), want %v", c.k, got, err, c.want)
		}
	}

	// Sparse arrays find far elements in their props.
	sp := vm.NewArray(nil)
	wantNoErr(t, vm.SetElem(ObjVal(sp), NumVal(1000), NumVal(1)))
	vm.Heap.Get(sp).Flags |= ObjSparse
	vm.Heap.Get(sp).Props.Insert(vm.Atoms.Intern("7"), NumVal(7), PropDefault)
	if got, _ := vm.HasProperty(ObjVal(sp), NumVal(7)); !got {
		t.Fatalf("sparse element not found")
	}

	// Primitive right-hand sides are TypeErrors; opaque keys are data errors.
	_, err := vm.HasProperty(vm.NewString("abc"), NumVal(0))
	wantErr(t, err, "The 'in' operator requires a data object on the right-hand side.")
	_, err = vm.HasProperty(NumVal(1), vm.NewString("x"))
	wantErr(t, err, "'in' operator")
	_, err = vm.HasProperty(ObjVal(vm.NewOrdinary()), ObjVal(vm.NewPromise()))
	wantErr(t, err, "Binary operators require data values.")
	_, err = vm.HasProperty(ObjVal(vm.NewNamespace("env")), vm.NewString("x"))
	wantErr(t, err, "Binary operators require data values.")

	// Symbol and object keys convert.
	obj := vm.NewOrdinary()
	vm.Define(obj, SymToStringTag, NumVal(1))
	if got, _ := vm.HasProperty(ObjVal(obj), SymVal(SymToStringTag)); !got {
		t.Fatalf("symbol key not found")
	}
	badKey := vm.NewOrdinary()
	vm.Define(badKey, SymToPrimitive, throwFn(vm, NumVal(1)))
	if _, err := vm.HasProperty(ObjVal(obj), ObjVal(badKey)); err == nil {
		t.Fatalf("key conversion error not propagated")
	}

	// Functions own name and length until deleted; inherited keys count for 'in'.
	fn := vm.NewNative("f", 0, nil)
	if !vm.HasOwn(fn, vm.Names.Name) || !vm.HasOwn(fn, vm.Names.Length) {
		t.Fatalf("function lacks name/length")
	}
	child := vm.Heap.Alloc(&Obj{Proto: obj})
	if vm.HasOwn(child, SymToStringTag) || !vm.HasKey(child, SymToStringTag) {
		t.Fatalf("inherited key ownership wrong")
	}

	// Arguments own their live indices; exotic objects ask their hook.
	args := vm.Heap.Alloc(&Obj{Kind: KindArguments, Items: []Value{NumVal(1)}})
	if !vm.HasOwn(args, vm.Atoms.Intern("0")) || vm.HasOwn(args, vm.Names.Length) {
		t.Fatalf("arguments ownership wrong")
	}
	ex := vm.Heap.Alloc(&Obj{Kind: KindExotic})
	vm.Hooks.ExoticHasOwn = func(_ *VM, _ ID, key Atom) bool { return key == vm.Names.Value }
	if !vm.HasOwn(ex, vm.Names.Value) || vm.HasOwn(ex, vm.Names.Done) {
		t.Fatalf("exotic ownership wrong")
	}
}

// ---------- keys ----------

func TestKeyOf(t *testing.T) {
	vm := NewVM()
	toStr := vm.NewOrdinary()
	vm.Define(toStr, vm.Names.ToString, constFn(vm, vm.NewString("fromToString")))
	valOf := vm.NewOrdinary()
	vm.Define(valOf, vm.Names.ToString, constFn(vm, ObjVal(vm.NewOrdinary())))
	vm.Define(valOf, vm.Names.ValueOf, constFn(vm, NumVal(12)))
	prim := vm.NewOrdinary()
	vm.Define(prim, SymToPrimitive, constFn(vm, SymVal(SymAsyncIterator)))

	cases := []struct {
		k    Value
		want string
	}{
		{vm.NewString("s"), "s"},
		{NumVal(3), "3"},
		{NumVal(1.5), "1.5"},
		{NumVal(math.NaN()), "NaN"},
		{NumVal(math.Copysign(0, -1)), "0"},
		{NumVal(math.Inf(-1)), "-Infinity"},
		{BoolVal(true), "true"},
		{BoolVal(false), "false"},
		{NullVal(), "null"},
		{UndefVal(), "undefined"},
		{bigOf(vm, 123), "123"},
		{ObjVal(toStr), "fromToString"},
		{ObjVal(valOf), "12"},
	}
	for _, c := range cases {
		a, err := vm.KeyOf(c.k)
		if err != nil || vm.Atoms.Text(a) != c.want {
			t.Fatalf("KeyOf(%v) = (%q, %v), want %q", c.k, vm.Atoms.Text(a), err, c.want)
		}
	}
	if a, _ := vm.KeyOf(SymVal(SymIterator)); a != SymIterator {
		t.Fatalf("KeyOf(symbol) = %v", a)
	}
	if a, _ := vm.KeyOf(ObjVal(prim)); a != SymAsyncIterator {
		t.Fatalf("KeyOf(toPrimitive symbol) = %v", a)
	}

	// Conversion failures are reported at the key site.
	bad := vm.NewOrdinary()
	vm.Define(bad, SymToPrimitive, throwFn(vm, NumVal(1)))
	_, err := vm.KeyOf(ObjVal(bad))
	if te, ok := err.(*ThrownError); !ok || te.Site != SiteKey {
		t.Fatalf("KeyOf error = %#v", err)
	}
}

func TestOwnKeysAndCopyProps(t *testing.T) {
	vm := NewVM()
	a, b := vm.Atoms.Intern("a"), vm.Atoms.Intern("b")

	// Index keys sort ahead of insertion-ordered string keys; hidden and symbol keys are skipped.
	obj := vm.NewOrdinary()
	vm.Define(obj, b, NumVal(1))
	vm.Define(obj, vm.Atoms.Intern("10"), NumVal(2))
	vm.Define(obj, a, NumVal(3))
	vm.Define(obj, vm.Atoms.Intern("2"), NumVal(4))
	vm.DefineHidden(obj, vm.Atoms.Intern("hidden"), NumVal(5))
	vm.Define(obj, SymToStringTag, vm.NewString("T"))
	var names []string
	for _, k := range vm.OwnKeys(obj) {
		names = append(names, vm.Atoms.Text(k))
	}
	if strings.Join(names, ",") != "2,10,b,a" {
		t.Fatalf("OwnKeys = %v", names)
	}

	// Arrays list live elements, exotic objects list their length, functions lead with length/name.
	arr := vm.NewArray([]Value{NumVal(1), UninitVal(), NumVal(3)})
	if keys := vm.OwnKeys(arr); len(keys) != 2 {
		t.Fatalf("array OwnKeys = %v", keys)
	}
	ex := vm.Heap.Alloc(&Obj{Kind: KindExotic, ExoticLen: 2})
	if keys := vm.OwnKeys(ex); len(keys) != 2 {
		t.Fatalf("exotic OwnKeys = %v", keys)
	}
	fn := vm.NewNative("f", 0, nil)
	vm.Define(fn, a, NumVal(1))
	vm.Define(fn, vm.Names.Name, vm.NewString("n"))
	vm.Define(fn, vm.Names.Length, NumVal(1))
	if keys := vm.OwnKeys(fn); len(keys) != 3 || keys[0] != vm.Names.Length || keys[1] != vm.Names.Name || keys[2] != a {
		t.Fatalf("function OwnKeys = %v", keys)
	}

	// Namespaces use their names hook and return nothing on error or without one.
	ns := vm.NewNamespace("env")
	if keys := vm.OwnKeys(ns); keys != nil {
		t.Fatalf("namespace without hook = %v", keys)
	}
	vm.Hooks.NamespaceNames = func(*VM, ID) ([]Atom, error) { return []Atom{a}, nil }
	if keys := vm.OwnKeys(ns); len(keys) != 1 || keys[0] != a {
		t.Fatalf("namespace keys = %v", keys)
	}
	vm.Hooks.NamespaceNames = func(*VM, ID) ([]Atom, error) { return nil, errors.New("boom") }
	if keys := vm.OwnKeys(ns); keys != nil {
		t.Fatalf("namespace error keys = %v", keys)
	}

	// CopyProps honours small and large exclusion lists and copies symbols.
	dst := vm.NewOrdinary()
	wantNoErr(t, vm.CopyProps(dst, ObjVal(obj), []Atom{a}))
	if vm.HasOwn(dst, a) || !vm.HasOwn(dst, b) || !vm.HasOwn(dst, SymToStringTag) || vm.HasOwn(dst, vm.Atoms.Intern("hidden")) {
		t.Fatalf("CopyProps small exclusion wrong: %v", vm.OwnKeys(dst))
	}
	dst2 := vm.NewOrdinary()
	many := []Atom{a, b, vm.Atoms.Intern("x"), vm.Atoms.Intern("y"), SymToStringTag}
	wantNoErr(t, vm.CopyProps(dst2, ObjVal(obj), many))
	if vm.HasOwn(dst2, a) || vm.HasOwn(dst2, b) || vm.HasOwn(dst2, SymToStringTag) || !vm.HasOwn(dst2, vm.Atoms.Intern("2")) {
		t.Fatalf("CopyProps large exclusion wrong: %v", vm.OwnKeys(dst2))
	}

	// Nullish and non-string primitive sources copy nothing; strings copy code units.
	for _, src := range []Value{NullVal(), UndefVal(), NumVal(1), BoolVal(true)} {
		d := vm.NewOrdinary()
		wantNoErr(t, vm.CopyProps(d, src, nil))
		if vm.Heap.Get(d).Props.Len() != 0 {
			t.Fatalf("CopyProps(%v) copied keys", src)
		}
	}
	ds := vm.NewOrdinary()
	wantNoErr(t, vm.CopyProps(ds, vm.NewString("x😀"), []Atom{vm.Atoms.Intern("0")}))
	if vm.HasOwn(ds, vm.Atoms.Intern("0")) || textOf(vm, vm.GetObj(ds, vm.Atoms.Intern("1"))) != EncodeUTF16Unit(0xD83D) {
		t.Fatalf("string CopyProps = %v", vm.OwnKeys(ds))
	}

	// Empty maps and functions are skipped; accessor sources run getters.
	wantNoErr(t, vm.CopyProps(vm.NewOrdinary(), ObjVal(vm.NewMap()), nil))
	wantNoErr(t, vm.CopyProps(vm.NewOrdinary(), ObjVal(vm.NewNative("g", 0, nil)), nil))
	acc := vm.NewOrdinary()
	defineAccessor(vm, acc, a, constFn(vm, NumVal(8)), UndefVal())
	vm.Define(acc, b, NumVal(2))
	vm.Define(acc, SymToStringTag, NumVal(3))
	da := vm.NewOrdinary()
	wantNoErr(t, vm.CopyProps(da, ObjVal(acc), []Atom{b}))
	if vm.GetObj(da, a).Num != 8 || vm.HasOwn(da, b) || !vm.HasOwn(da, SymToStringTag) {
		t.Fatalf("accessor CopyProps = %v", vm.OwnKeys(da))
	}
	bad := vm.NewOrdinary()
	defineAccessor(vm, bad, a, throwFn(vm, NumVal(1)), UndefVal())
	if err := vm.CopyProps(vm.NewOrdinary(), ObjVal(bad), nil); err == nil {
		t.Fatalf("throwing getter in CopyProps not propagated")
	}
}

func TestCheckAssignmentAt(t *testing.T) {
	vm := NewVM()
	k := vm.Atoms.Intern("k")

	// Storing a container into itself is rejected.
	obj := vm.NewOrdinary()
	if err := vm.CheckAssignmentAt(ObjVal(obj), k, ObjVal(obj)); err == nil {
		t.Fatalf("self assignment allowed")
	}
	wantNoErr(t, vm.CheckAssignmentAt(ObjVal(obj), k, NumVal(1)))

	// Accessors on the chain and host-item setters may accept anything.
	acc := vm.NewOrdinary()
	defineAccessor(vm, acc, k, UndefVal(), constFn(vm, UndefVal()))
	wantNoErr(t, vm.CheckAssignmentAt(ObjVal(acc), k, ObjVal(acc)))
	host := vm.NewHostItems(UndefVal(), constFn(vm, BoolVal(true)), UndefVal())
	wantNoErr(t, vm.CheckAssignmentAt(ObjVal(host), k, ObjVal(host)))
	if err := vm.CheckAssignmentAt(ObjVal(host), SymIterator, ObjVal(host)); err == nil {
		t.Fatalf("symbol host assignment allowed")
	}
}

// ---------- conversions ----------

func TestStringOfOpaqueAndPrimitives(t *testing.T) {
	vm := NewVM()
	str := func(v Value) string {
		t.Helper()
		sid, err := vm.StringOf(v)
		wantNoErr(t, err)
		return vm.Atoms.Get(sid)
	}

	opaque := map[ObjKindTag]string{
		KindPromise:        "[object Promise]",
		KindGenerator:      "[object Generator]",
		KindAsyncGenerator: "[object Generator]",
		KindIterHelper:     "[object Generator]",
		KindAsyncFromSync:  "[object AsyncFromSyncIterator]",
		KindArrayIter:      "[object Array Iterator]",
		KindMapIter:        "[object Map Iterator]",
		KindStrIter:        "[object String Iterator]",
		KindListIter:       "[object Iterator]",
	}
	for kind, want := range opaque {
		if got := str(ObjVal(vm.Heap.Alloc(&Obj{Kind: kind}))); got != want {
			t.Fatalf("StringOf(kind %v) = %q, want %q", kind, got, want)
		}
	}
	if got := str(ObjVal(vm.Heap.Alloc(&Obj{Kind: KindExoticIter, Tag: "Segmenter"}))); got != "[object Segmenter]" {
		t.Fatalf("tagged iterator = %q", got)
	}
	if got := str(ObjVal(vm.NewNamespace("env"))); got != "[object Object]" {
		t.Fatalf("namespace = %q", got)
	}
	if got := str(ObjVal(vm.NewNative("go", 0, nil))); got != "function go() { [native code] }" {
		t.Fatalf("native = %q", got)
	}
	if got := vm.opaqueText(vm.NewNative("f", 0, nil)); got != "[object Function]" {
		t.Fatalf("opaqueText(function) = %q", got)
	}

	for want, v := range map[string]Value{
		"7": NumVal(7), "12.5": NumVal(12.5), "-3": NumVal(-3), "true": BoolVal(true), "false": BoolVal(false),
		"null": NullVal(), "undefined": UndefVal(), "Symbol(Symbol.toPrimitive)": SymVal(SymToPrimitive),
		"99": bigOf(vm, 99),
	} {
		if got := str(v); got != want {
			t.Fatalf("StringOf(%v) = %q, want %q", v, got, want)
		}
	}
	if got := str(UninitVal()); got != "undefined" {
		t.Fatalf("StringOf(uninit) = %q", got)
	}

	// Objects convert through toString, then valueOf, and fail when both return objects.
	o := vm.NewOrdinary()
	vm.Define(o, vm.Names.ValueOf, constFn(vm, NumVal(4)))
	if got := str(ObjVal(o)); got != "4" {
		t.Fatalf("valueOf fallback = %q", got)
	}
	none := vm.NewOrdinary()
	vm.Define(none, vm.Names.ToString, constFn(vm, ObjVal(none)))
	_, err := vm.StringOf(ObjVal(none))
	wantErr(t, err, "Cannot convert object to primitive value.")
	badPrim := vm.NewOrdinary()
	vm.Define(badPrim, SymToPrimitive, NumVal(1))
	_, err = vm.StringOf(ObjVal(badPrim))
	wantErr(t, err, "Symbol.toPrimitive must be a function.")
	objPrim := vm.NewOrdinary()
	vm.Define(objPrim, SymToPrimitive, constFn(vm, ObjVal(objPrim)))
	_, err = vm.StringOf(ObjVal(objPrim))
	wantErr(t, err, "Cannot convert object to primitive value.")
	throwing := vm.NewOrdinary()
	vm.Define(throwing, vm.Names.ToString, throwFn(vm, NumVal(1)))
	if _, err := vm.StringOf(ObjVal(throwing)); err == nil {
		t.Fatalf("throwing toString not propagated")
	}

	// Dates prefer toString for the default hint.
	date := vm.Heap.Alloc(&Obj{Kind: KindDate})
	vm.Define(date, vm.Names.ToString, constFn(vm, vm.NewString("date")))
	vm.Define(date, vm.Names.ValueOf, constFn(vm, NumVal(1)))
	if p, _ := vm.PrimitiveOf(ObjVal(date), HintDefault); textOf(vm, p) != "date" {
		t.Fatalf("date default primitive = %v", p)
	}
	for _, h := range []Hint{HintDefault, HintNumber, HintString} {
		if h.Name() == "" {
			t.Fatalf("hint %v has no name", h)
		}
	}
}

func TestNumberOf(t *testing.T) {
	vm := NewVM()
	cases := []struct {
		v    Value
		want float64
	}{
		{NumVal(2), 2}, {vm.NewString(" 42 "), 42}, {BoolVal(true), 1}, {BoolVal(false), 0},
		{NullVal(), 0}, {vm.NewString(""), 0},
	}
	for _, c := range cases {
		if got, err := vm.NumberOf(c.v); err != nil || got != c.want {
			t.Fatalf("NumberOf(%v) = (%v, %v), want %v", c.v, got, err, c.want)
		}
	}
	for _, v := range []Value{UndefVal(), UninitVal(), vm.NewString("x"), ObjVal(vm.NewPromise())} {
		if got, err := vm.NumberOf(v); err != nil || !math.IsNaN(got) {
			t.Fatalf("NumberOf(%v) = (%v, %v), want NaN", v, got, err)
		}
	}
	_, err := vm.NumberOf(SymVal(SymIterator))
	wantErr(t, err, "Cannot convert a symbol to a number.")
	_, err = vm.NumberOf(bigOf(vm, 1))
	wantErr(t, err, "Cannot convert a BigInt value to a number.")
	o := vm.NewOrdinary()
	vm.Define(o, vm.Names.ValueOf, constFn(vm, vm.NewString("8")))
	if got, _ := vm.NumberOf(ObjVal(o)); got != 8 {
		t.Fatalf("NumberOf(object) = %v", got)
	}
	bad := vm.NewOrdinary()
	vm.Define(bad, vm.Names.ValueOf, throwFn(vm, NumVal(1)))
	if _, err := vm.NumberOf(ObjVal(bad)); err == nil {
		t.Fatalf("throwing valueOf not propagated")
	}
}

func TestDescribeErrorTextAndMapKeys(t *testing.T) {
	vm := NewVM()
	describe := map[string]Value{
		"null": NullVal(), "undefined": UndefVal(), "a boolean": BoolVal(true), "a number": NumVal(1),
		"a string": vm.NewString("s"), "a symbol": SymVal(SymIterator), "a bigint": bigOf(vm, 1),
		"an array": ObjVal(vm.NewArray(nil)), "a Date": ObjVal(vm.Heap.Alloc(&Obj{Kind: KindDate})),
		"a Promise": ObjVal(vm.NewPromise()), "a Map": ObjVal(vm.NewMap()), "a Set": ObjVal(vm.NewSet()),
		"an Error":   ObjVal(vm.Heap.Alloc(&Obj{Kind: KindError})),
		"a function": ObjVal(vm.NewNative("f", 0, nil)), "a data object": ObjVal(vm.NewOrdinary()),
	}
	for want, v := range describe {
		if got := vm.DescribeData(v); got != want {
			t.Fatalf("DescribeData(%v) = %q, want %q", v, got, want)
		}
	}
	if got := vm.DescribeData(UninitVal()); got != "undefined" {
		t.Fatalf("DescribeData(uninit) = %q", got)
	}

	// ErrorText reads Error messages and stringifies everything else quietly.
	_, err := vm.NumberOf(SymVal(SymIterator))
	if got := vm.ErrorText(thrownVal(t, err)); got != "Cannot convert a symbol to a number." {
		t.Fatalf("ErrorText(error) = %q", got)
	}
	if got := vm.ErrorText(NumVal(3)); got != "3" {
		t.Fatalf("ErrorText(3) = %q", got)
	}
	bad := vm.NewOrdinary()
	vm.Define(bad, vm.Names.ToString, throwFn(vm, NumVal(1)))
	if got := vm.ErrorText(ObjVal(bad)); got != "" {
		t.Fatalf("ErrorText(throwing) = %q", got)
	}
	noMsg := vm.Heap.Alloc(&Obj{Kind: KindError})
	vm.Define(noMsg, vm.Names.ToString, constFn(vm, vm.NewString("custom")))
	if got := vm.ErrorText(ObjVal(noMsg)); got != "custom" {
		t.Fatalf("ErrorText(error without message) = %q", got)
	}

	// Map keys canonicalise numbers and look up strings without interning.
	negZero, _ := vm.LookupMapKey(NumVal(math.Copysign(0, -1)))
	posZero, _ := vm.LookupMapKey(NumVal(0))
	nan1, _ := vm.LookupMapKey(NumVal(math.NaN()))
	nan2, _ := vm.LookupMapKey(NumVal(math.Float64frombits(0x7ff8000000000001)))
	if negZero != posZero || nan1 != nan2 {
		t.Fatalf("number keys not canonical")
	}
	if _, ok := vm.LookupMapKey(StrVal(vm.Atoms.AllocStr("never-interned-key"))); ok {
		t.Fatalf("lookup interned a new string")
	}
	if mk := vm.MapKey(StrVal(vm.Atoms.AllocStr("now-interned"))); mk.Kind != MapKeyStr {
		t.Fatalf("MapKey(string) = %v", mk)
	}
	if mk, ok := vm.LookupMapKey(vm.NewString("now-interned")); !ok || mk.Kind != MapKeyStr {
		t.Fatalf("lookup after intern = (%v, %v)", mk, ok)
	}
	kinds := map[MapKeyKind]Value{
		MapKeyUndef: UndefVal(), MapKeyNull: NullVal(), MapKeyBool: BoolVal(true),
		MapKeyObj: ObjVal(vm.NewOrdinary()), MapKeySym: SymVal(SymIterator),
	}
	for want, v := range kinds {
		if mk, ok := vm.LookupMapKey(v); !ok || mk.Kind != want {
			t.Fatalf("LookupMapKey(%v) = %v", v, mk)
		}
	}
	if mk, _ := vm.LookupMapKey(UninitVal()); mk.Kind != MapKeyUndef {
		t.Fatalf("LookupMapKey(uninit) = %v", mk)
	}
	if mk, _ := vm.LookupMapKey(bigOf(vm, 5)); mk.Kind != MapKeyObj {
		t.Fatalf("LookupMapKey(bigint) = %v", mk)
	}
	if mk := vm.MapKey(StrVal(vm.Atoms.AllocStr("x"))); textOf(vm, vm.MapEntryKey(mk, UndefVal())) != "x" {
		t.Fatalf("MapEntryKey(string) wrong")
	}
	if got := vm.MapEntryKey(vm.MapKey(NumVal(1)), NumVal(1)); got.Num != 1 {
		t.Fatalf("MapEntryKey(number) = %v", got)
	}
}

// ---------- operators ----------

func TestAddVariants(t *testing.T) {
	vm := NewVM()
	add := func(a, b Value) Value {
		t.Helper()
		v, err := vm.Add(a, b)
		wantNoErr(t, err)
		return v
	}
	if got := add(vm.NewString("a"), vm.NewString("b")); textOf(vm, got) != "ab" {
		t.Fatalf("str+str = %v", got)
	}
	if got := add(vm.NewString("a"), NumVal(1.5)); textOf(vm, got) != "a1.5" {
		t.Fatalf("str+num = %v", got)
	}
	if got := add(NumVal(2), vm.NewString("b")); textOf(vm, got) != "2b" {
		t.Fatalf("num+str = %v", got)
	}
	if got := add(BoolVal(true), NullVal()); got.Num != 1 {
		t.Fatalf("true+null = %v", got)
	}
	if got := add(vm.NewString("x"), bigOf(vm, 5)); textOf(vm, got) != "x5" {
		t.Fatalf("str+bigint = %v", got)
	}
	if got := add(bigOf(vm, 2), bigOf(vm, 3)); vm.Heap.BigInts[got.ID].Int64() != 5 {
		t.Fatalf("big+big = %v", got)
	}
	_, err := vm.Add(bigOf(vm, 2), NumVal(3))
	wantErr(t, err, "Cannot mix BigInt and other types")
	_, err = vm.Add(vm.NewString("s"), SymVal(SymIterator))
	wantErr(t, err, "Cannot convert a symbol to a string")
	_, err = vm.Add(NumVal(1), SymVal(SymIterator))
	wantErr(t, err, "Cannot convert a symbol to a number")
	_, err = vm.Add(ObjVal(vm.NewPromise()), NumVal(1))
	wantErr(t, err, "Binary operators require data values.")

	// Symbol.toPrimitive receives the default hint.
	var hint string
	o := vm.NewOrdinary()
	vm.Define(o, SymToPrimitive, fnVal(vm, "p", func(vm *VM, _ Value, args []Value) (Value, error) {
		hint = textOf(vm, args[0])
		return NumVal(10), nil
	}))
	if got := add(ObjVal(o), NumVal(1)); got.Num != 11 || hint != "default" {
		t.Fatalf("toPrimitive add = %v hint %q", got, hint)
	}
	if got := add(NumVal(1), ObjVal(o)); got.Num != 11 {
		t.Fatalf("reverse toPrimitive add = %v", got)
	}
	bad := vm.NewOrdinary()
	vm.Define(bad, SymToPrimitive, throwFn(vm, NumVal(1)))
	if _, err := vm.Add(ObjVal(bad), NumVal(1)); err == nil {
		t.Fatalf("left conversion error lost")
	}
	if _, err := vm.Add(NumVal(1), ObjVal(bad)); err == nil {
		t.Fatalf("right conversion error lost")
	}

	// Concatenation beyond the maximum string length is a RangeError.
	long := vm.NewString(strings.Repeat("x", MaxStringLen))
	_, err = vm.Add(long, vm.NewString("y"))
	wantErr(t, err, "Invalid string length")
	_, err = vm.Add(long, NumVal(1))
	wantErr(t, err, "Invalid string length")
}

func TestArithOps(t *testing.T) {
	vm := NewVM()
	num := func(op ArithOp, a, b Value) float64 {
		t.Helper()
		v, err := vm.Arith(op, a, b)
		wantNoErr(t, err)
		return v.Num
	}
	if num(ArithAdd, NumVal(1), NumVal(2)) != 3 || num(ArithSub, NumVal(5), vm.NewString("2")) != 3 ||
		num(ArithMul, NumVal(4), BoolVal(true)) != 4 || num(ArithDiv, NumVal(9), NumVal(3)) != 3 ||
		num(ArithMod, NumVal(-7), NumVal(3)) != -1 {
		t.Fatalf("number arithmetic wrong")
	}
	if !math.IsInf(num(ArithDiv, NumVal(1), NumVal(0)), 1) || !math.IsNaN(num(ArithMod, NumVal(1), NumVal(0))) {
		t.Fatalf("number division by zero wrong")
	}

	// BigInt arithmetic, including division by zero.
	b := func(op ArithOp, x, y int64) int64 {
		t.Helper()
		v, err := vm.Arith(op, bigOf(vm, x), bigOf(vm, y))
		wantNoErr(t, err)
		return vm.Heap.BigInts[v.ID].Int64()
	}
	if b(ArithSub, 5, 7) != -2 || b(ArithMul, 6, 7) != 42 || b(ArithDiv, -7, 2) != -3 || b(ArithMod, -7, 2) != -1 {
		t.Fatalf("bigint arithmetic wrong")
	}
	for _, op := range []ArithOp{ArithDiv, ArithMod} {
		_, err := vm.Arith(op, bigOf(vm, 1), bigOf(vm, 0))
		wantErr(t, err, "Division by zero")
	}
	_, err := vm.Arith(ArithMul, bigOf(vm, 1), NumVal(1))
	wantErr(t, err, "Cannot mix BigInt")
	_, err = vm.Arith(ArithSub, SymVal(SymIterator), NumVal(1))
	wantErr(t, err, "Cannot convert a symbol to a number")
	_, err = vm.Arith(ArithSub, NumVal(1), SymVal(SymIterator))
	wantErr(t, err, "Cannot convert a symbol to a number")
	_, err = vm.Arith(ArithSub, ObjVal(vm.NewPromise()), NumVal(1))
	wantErr(t, err, "Binary operators require data values.")
	bad := vm.NewOrdinary()
	vm.Define(bad, vm.Names.ValueOf, throwFn(vm, NumVal(1)))
	for _, op := range []ArithOp{ArithSub, ArithLt, ArithGt, ArithLe, ArithGe} {
		if _, err := vm.Arith(op, ObjVal(bad), NumVal(1)); err == nil {
			t.Fatalf("op %v lost left conversion error", op)
		}
		if _, err := vm.Arith(op, NumVal(1), ObjVal(bad)); err == nil {
			t.Fatalf("op %v lost right conversion error", op)
		}
	}

	// Relational and equality operators.
	boolOf := func(op ArithOp, a, b Value) bool {
		t.Helper()
		v, err := vm.Arith(op, a, b)
		wantNoErr(t, err)
		return v.Bool
	}
	if !boolOf(ArithLt, NumVal(1), NumVal(2)) || boolOf(ArithGt, NumVal(1), NumVal(2)) ||
		!boolOf(ArithLe, NumVal(2), NumVal(2)) || !boolOf(ArithGe, NumVal(2), NumVal(2)) ||
		boolOf(ArithLe, NumVal(math.NaN()), NumVal(1)) || boolOf(ArithGe, NumVal(1), NumVal(math.NaN())) {
		t.Fatalf("relational operators wrong")
	}
	if !boolOf(ArithStrictEq, vm.NewString("a"), vm.NewString("a")) || !boolOf(ArithStrictNe, NumVal(1), vm.NewString("1")) {
		t.Fatalf("strict equality wrong")
	}
	if v, _ := vm.Arith(ArithOp(255), NumVal(1), NumVal(1)); v.Tag != TagUndef {
		t.Fatalf("unknown op = %v", v)
	}
}

func TestLessThanVariants(t *testing.T) {
	vm := NewVM()
	lt := func(a, b Value) (bool, bool) {
		t.Helper()
		less, ok, err := vm.LessThan(a, b, true)
		wantNoErr(t, err)
		return less, ok
	}

	// Strings compare by UTF-16 code units, so a surrogate sorts below U+FFFF.
	if l, _ := lt(vm.NewString("😀"), vm.NewString("￿")); !l {
		t.Fatalf("surrogate should sort before U+FFFF")
	}
	if l, _ := lt(vm.NewString("b"), vm.NewString("a")); l {
		t.Fatalf("b < a")
	}
	if l, _ := lt(vm.NewString("ab"), vm.NewString("abc")); !l {
		t.Fatalf("prefix ordering wrong")
	}
	if _, ok := lt(NumVal(math.NaN()), NumVal(1)); ok {
		t.Fatalf("NaN comparison should be invalid")
	}

	// BigInt comparisons against BigInts, numbers, strings, infinities and NaN.
	big1, big2 := bigOf(vm, 1), bigOf(vm, 2)
	cases := []struct {
		a, b     Value
		less, ok bool
	}{
		{big1, big2, true, true},
		{big2, big1, false, true},
		{big1, NumVal(1.5), true, true},
		{NumVal(1.5), big1, false, true},
		{NumVal(0.5), big1, true, true},
		{big2, NumVal(math.Inf(1)), true, true},
		{big2, NumVal(math.Inf(-1)), false, true},
		{NumVal(math.Inf(1)), big2, false, true},
		{NumVal(math.Inf(-1)), big2, true, true},
		{big1, NumVal(math.NaN()), false, false},
		{big1, vm.NewString("3"), true, true},
		{vm.NewString("x"), big1, false, false},
	}
	for i, c := range cases {
		less, ok := lt(c.a, c.b)
		if less != c.less || ok != c.ok {
			t.Fatalf("case %d: LessThan = (%v, %v), want (%v, %v)", i, less, ok, c.less, c.ok)
		}
	}
	_, _, err := vm.LessThan(big1, SymVal(SymIterator), true)
	wantErr(t, err, "symbol")
	_, _, err = vm.LessThan(SymVal(SymIterator), big1, false)
	wantErr(t, err, "symbol")
	_, _, err = vm.LessThan(SymVal(SymIterator), NumVal(1), true)
	wantErr(t, err, "symbol")
	_, _, err = vm.LessThan(NumVal(1), SymVal(SymIterator), true)
	wantErr(t, err, "symbol")
	if c := Cmp16("a", "a"); c != 0 {
		t.Fatalf("Cmp16 equal = %d", c)
	}
	if c := Cmp16("￿", "😀"); c <= 0 {
		t.Fatalf("Cmp16 surrogate = %d", c)
	}
	if c := Cmp16("abc", "ab"); c <= 0 {
		t.Fatalf("Cmp16 longer = %d", c)
	}
}

func TestLooseEqVariants(t *testing.T) {
	vm := NewVM()
	eq := func(a, b Value) bool {
		t.Helper()
		ok, err := vm.LooseEq(a, b)
		wantNoErr(t, err)
		return ok
	}
	o := vm.NewOrdinary()
	vm.Define(o, vm.Names.ValueOf, constFn(vm, NumVal(5)))
	objOnly := vm.NewOrdinary()
	vm.Define(objOnly, SymToPrimitive, constFn(vm, SymVal(SymIterator)))
	cases := []struct {
		a, b Value
		want bool
	}{
		{NullVal(), UndefVal(), true},
		{NullVal(), NumVal(0), false},
		{NumVal(1), vm.NewString("1"), true},
		{vm.NewString("2"), NumVal(2), true},
		{vm.NewString("a"), vm.NewString("a"), true},
		{BoolVal(true), NumVal(1), true},
		{NumVal(0), BoolVal(false), true},
		{bigOf(vm, 3), NumVal(3), true},
		{NumVal(3.5), bigOf(vm, 3), false},
		{bigOf(vm, 3), NumVal(math.NaN()), false},
		{bigOf(vm, 3), NumVal(math.Inf(1)), false},
		{bigOf(vm, 3), vm.NewString("3"), true},
		{vm.NewString("0x10"), bigOf(vm, 16), true},
		{bigOf(vm, 3), vm.NewString("three"), false},
		{bigOf(vm, 3), bigOf(vm, 3), true},
		{ObjVal(o), NumVal(5), true},
		{vm.NewString("5"), ObjVal(o), true},
		{ObjVal(objOnly), SymVal(SymIterator), true},
		{ObjVal(o), ObjVal(o), true},
		{ObjVal(o), ObjVal(vm.NewOrdinary()), false},
	}
	for i, c := range cases {
		if got := eq(c.a, c.b); got != c.want {
			t.Fatalf("case %d: LooseEq(%v, %v) = %v, want %v", i, c.a, c.b, got, c.want)
		}
	}

	// Objects whose primitive is still an object compare unequal; conversion errors propagate.
	if eq(ObjVal(vm.NewPromise()), NumVal(1)) || eq(NumVal(1), ObjVal(vm.NewPromise())) {
		t.Fatalf("opaque objects compared equal to a number")
	}
	bad := vm.NewOrdinary()
	vm.Define(bad, vm.Names.ValueOf, throwFn(vm, NumVal(1)))
	if _, err := vm.LooseEq(ObjVal(bad), NumVal(1)); err == nil {
		t.Fatalf("left conversion error lost")
	}
	if _, err := vm.LooseEq(NumVal(1), ObjVal(bad)); err == nil {
		t.Fatalf("right conversion error lost")
	}
	if got, err := vm.bigLooseEq(NumVal(2), bigOf(vm, 2)); err != nil || !got {
		t.Fatalf("bigLooseEq(number, bigint) = (%v, %v)", got, err)
	}
	if got, _ := vm.bigLooseEq(bigOf(vm, 2), BoolVal(true)); got {
		t.Fatalf("bigLooseEq(bigint, bool) matched")
	}
}

// ---------- iteration ----------

// iterSpec describes a custom iterator built by makeIter.
type iterSpec struct {
	items     []Value
	ret, thr  bool  // install return/throw methods
	retCalls  *int  // counts return calls
	thrCalls  *int  // counts throw calls
	retResult Value // what return() yields; defaults to a done result
}

// makeIter builds an object iterator yielding spec.items through a native next method.
func makeIter(vm *VM, spec iterSpec) Value {
	it := vm.NewOrdinary()
	pos := 0
	vm.Define(it, vm.Names.Next, fnVal(vm, "next", func(vm *VM, _ Value, _ []Value) (Value, error) {
		if pos >= len(spec.items) {
			return vm.iterResult(UndefVal(), true), nil
		}
		pos++
		return vm.iterResult(spec.items[pos-1], false), nil
	}))
	if spec.ret {
		vm.Define(it, vm.Names.Return, fnVal(vm, "return", func(vm *VM, _ Value, args []Value) (Value, error) {
			if spec.retCalls != nil {
				*spec.retCalls++
			}
			if spec.retResult.Tag != TagUndef {
				return spec.retResult, nil
			}
			v := UndefVal()
			if len(args) > 0 {
				v = args[0]
			}
			return vm.iterResult(v, true), nil
		}))
	}
	if spec.thr {
		vm.Define(it, vm.Names.Throw, fnVal(vm, "throw", func(vm *VM, _ Value, args []Value) (Value, error) {
			if spec.thrCalls != nil {
				*spec.thrCalls++
			}
			return vm.iterResult(args[0], false), nil
		}))
	}
	return ObjVal(it)
}

// makeIterable wraps an iterator in an object whose Symbol.iterator returns it.
func makeIterable(vm *VM, it Value) Value {
	o := vm.NewOrdinary()
	vm.Define(o, SymIterator, constFn(vm, it))
	return ObjVal(o)
}

// nums extracts the numbers from vals.
func nums(vals []Value) []float64 {
	out := make([]float64, len(vals))
	for i, v := range vals {
		out[i] = v.Num
	}
	return out
}

func TestIterateToVecSources(t *testing.T) {
	vm := NewVM()
	vm.ArraysWalked = true

	// Arrays with holes yield undefined for them on the fast path.
	arr := vm.NewArray([]Value{NumVal(1), UninitVal(), NumVal(3)})
	got, err := vm.IterateToVec(ObjVal(arr))
	wantNoErr(t, err)
	if len(got) != 3 || got[1].Tag != TagUndef || got[2].Num != 3 {
		t.Fatalf("holey array = %v", got)
	}

	// Sparse arrays densify first; oversized ones fail.
	sp := vm.NewArray(nil)
	vm.Heap.Get(sp).Flags |= ObjSparse
	vm.Heap.Get(sp).Props.Insert(vm.Atoms.Intern("1"), NumVal(9), PropDefault)
	vm.Heap.Get(sp).Props.Insert(vm.Names.Length, NumVal(2), 0)
	got, err = vm.IterateToVec(ObjVal(sp))
	wantNoErr(t, err)
	if len(got) != 2 || got[0].Tag != TagUndef || got[1].Num != 9 {
		t.Fatalf("sparse array = %v", got)
	}
	huge := vm.NewArray(nil)
	vm.Heap.Get(huge).Flags |= ObjSparse
	vm.Heap.Get(huge).Props.Insert(vm.Names.Length, NumVal(MaxArrayLen+1), 0)
	_, err = vm.IterateToVec(ObjVal(huge))
	wantErr(t, err, "Invalid array length")

	// Maps yield entry pairs, Sets yield raw keys and skip deleted entries.
	m := vm.NewMap()
	md := vm.Heap.Get(m).MapData
	md.Set(vm.MapKey(NumVal(1)), NumVal(1), vm.NewString("one"))
	md.Set(vm.MapKey(NumVal(2)), NumVal(2), vm.NewString("two"))
	md.Set(vm.MapKey(NumVal(1)), NumVal(1), vm.NewString("uno"))
	if v, ok := md.Get(vm.MapKey(NumVal(1))); !ok || textOf(vm, v) != "uno" {
		t.Fatalf("MapData.Get after overwrite = %v", v)
	}
	got, err = vm.IterateToVec(ObjVal(m))
	wantNoErr(t, err)
	if len(got) != 2 || textOf(vm, vm.Heap.Get(got[0].ID).Items[1]) != "uno" {
		t.Fatalf("map entries = %v", got)
	}
	s := vm.NewSet()
	sd := vm.Heap.Get(s).MapData
	for _, n := range []float64{1, 2, 3} {
		sd.Set(vm.MapKey(NumVal(n)), NumVal(n), NumVal(n))
	}
	if !sd.Delete(vm.MapKey(NumVal(2))) || sd.Delete(vm.MapKey(NumVal(2))) {
		t.Fatalf("MapData.Delete results wrong")
	}
	if _, ok := sd.Get(vm.MapKey(NumVal(2))); ok {
		t.Fatalf("deleted key still present")
	}
	got, err = vm.IterateToVec(ObjVal(s))
	wantNoErr(t, err)
	if ns := nums(got); len(ns) != 2 || ns[0] != 1 || ns[1] != 3 {
		t.Fatalf("set values = %v", ns)
	}

	// Strings split by code point, including surrogate pairs and lone surrogates.
	lone := EncodeUTF16Unit(0xD800)
	got, err = vm.IterateToVec(vm.NewString("a😀" + lone + "é"))
	wantNoErr(t, err)
	if len(got) != 4 || textOf(vm, got[1]) != "😀" || textOf(vm, got[2]) != lone || textOf(vm, got[3]) != "é" {
		t.Fatalf("string code points = %v", got)
	}

	// Custom iterables and suspended generators.
	got, err = vm.IterateToVec(makeIterable(vm, makeIter(vm, iterSpec{items: []Value{NumVal(5), NumVal(6)}})))
	wantNoErr(t, err)
	if ns := nums(got); len(ns) != 2 || ns[1] != 6 {
		t.Fatalf("custom iterable = %v", ns)
	}
	vm.Hooks.CollectGen = func(*VM, ID) ([]Value, error) { return []Value{NumVal(7)}, nil }
	got, err = vm.IterateToVec(ObjVal(vm.NewGenerator()))
	wantNoErr(t, err)
	if len(got) != 1 || got[0].Num != 7 {
		t.Fatalf("collected generator = %v", got)
	}
	vm.Hooks.CollectGen = nil

	// Errors from the iterator protocol propagate.
	_, err = vm.IterateToVec(NumVal(1))
	wantErr(t, err, "for...of requires an iterable value, received a number.")
	badNext := vm.NewOrdinary()
	vm.Define(badNext, vm.Names.Next, throwFn(vm, NumVal(4)))
	if _, err := vm.IterateToVec(makeIterable(vm, ObjVal(badNext))); err == nil || thrownVal(t, err).Num != 4 {
		t.Fatalf("throwing next = %v", err)
	}
	nonObj := vm.NewOrdinary()
	vm.Define(nonObj, vm.Names.Next, constFn(vm, NumVal(1)))
	_, err = vm.IterateToVec(makeIterable(vm, ObjVal(nonObj)))
	wantErr(t, err, "Iterator next() result must be an object.")
}

func TestGetIteratorContexts(t *testing.T) {
	vm := NewVM()

	// Each context reports its own non-iterable message.
	msgs := map[uint8]string{
		IterDestructure: "Array destructuring requires a supported iterable value.",
		IterDelegate:    "yield* requires a compatible iterable value.",
		IterSpread:      "Spread requires a synchronous iterable.",
		IterForOf:       "for...of requires an iterable value, received a data object.",
		IterForAwait:    "for await...of requires an iterable value, received a data object.",
	}
	obj := ObjVal(vm.NewOrdinary())
	for ctx, want := range msgs {
		_, err := vm.GetIteratorIn(obj, ctx)
		wantErr(t, err, want)
		if got := vm.ErrorText(vm.NotIterable(obj, ctx)); got != want {
			t.Fatalf("NotIterable(%d) = %q", ctx, got)
		}
	}
	te := vm.notIterableErr(NumVal(1), IterForOf)
	if te.Kind != DiagInvalidDataValue {
		t.Fatalf("for...of error kind = %v", te.Kind)
	}

	// Built-in iterables open the matching iterator kinds.
	vm.ArraysWalked = true
	kinds := map[ObjKindTag]Value{
		KindArrayIter: ObjVal(vm.NewArray(nil)),
		KindStrIter:   vm.NewString("ab"),
	}
	for want, v := range kinds {
		it, err := vm.GetIteratorIn(v, IterForOf)
		wantNoErr(t, err)
		if vm.Heap.Get(it.ID).Kind != want {
			t.Fatalf("GetIterator(%v) kind = %v, want %v", v, vm.Heap.Get(it.ID).Kind, want)
		}
	}
	if it, _ := vm.GetIterator(ObjVal(vm.NewMap())); vm.Heap.Get(it.ID).IterKind != IterEntries {
		t.Fatalf("map iterator kind wrong")
	}
	if it, _ := vm.GetIterator(ObjVal(vm.NewSet())); vm.Heap.Get(it.ID).IterKind != IterValues {
		t.Fatalf("set iterator kind wrong")
	}
	gen := ObjVal(vm.NewGenerator())
	if it, _ := vm.GetIterator(gen); it != gen {
		t.Fatalf("generator is not its own iterator")
	}
	args := vm.Heap.Alloc(&Obj{Kind: KindArguments, Items: []Value{NumVal(1), NumVal(2)}})
	it, err := vm.GetIterator(ObjVal(args))
	wantNoErr(t, err)
	if o := vm.Heap.Get(it.ID); o.Kind != KindListIter || len(o.Items) != 2 {
		t.Fatalf("arguments iterator = %+v", o)
	}
	if !vm.IsIterable(ObjVal(args)) || vm.IsIterable(NumVal(1)) || !vm.IsIterable(makeIterable(vm, obj)) {
		t.Fatalf("IsIterable wrong")
	}

	// Custom Symbol.iterator methods are validated.
	notFn := vm.NewOrdinary()
	vm.Define(notFn, SymIterator, NumVal(1))
	_, err = vm.GetIterator(ObjVal(notFn))
	wantErr(t, err, "Iterator method must be a function.")
	_, err = vm.GetIterator(makeIterable(vm, NumVal(1)))
	wantErr(t, err, "Iterator method result must be an object.")
	_, err = vm.GetIterator(makeIterable(vm, obj))
	wantErr(t, err, "Iterator next must be a function.")
	throwing := vm.NewOrdinary()
	vm.Define(throwing, SymIterator, throwFn(vm, NumVal(2)))
	if _, err := vm.GetIterator(ObjVal(throwing)); err == nil {
		t.Fatalf("throwing Symbol.iterator not propagated")
	}
	getterThrows := vm.NewOrdinary()
	defineAccessor(vm, getterThrows, SymIterator, throwFn(vm, NumVal(2)), UndefVal())
	if _, err := vm.GetIterator(ObjVal(getterThrows)); err == nil {
		t.Fatalf("throwing Symbol.iterator getter not propagated")
	}

	// The opened next method is cached for the first RecordNext.
	custom := makeIter(vm, iterSpec{items: []Value{NumVal(1)}})
	opened, err := vm.GetIterator(makeIterable(vm, custom))
	wantNoErr(t, err)
	next, err := vm.recordNextOf(opened)
	wantNoErr(t, err)
	if !vm.IsCallable(next) || vm.HasOpened {
		t.Fatalf("recordNextOf did not consume the cached next")
	}
}

func TestIterStepKinds(t *testing.T) {
	vm := NewVM()
	vm.ArraysWalked = true

	// Array iterators over keys, values and entries, with holes and sparse tails.
	arr := vm.NewArray([]Value{NumVal(10), UninitVal()})
	for kind, check := range map[IterKind]func(Value) bool{
		IterKeys:    func(v Value) bool { return v.Num == 0 },
		IterValues:  func(v Value) bool { return v.Num == 10 },
		IterEntries: func(v Value) bool { return vm.Heap.Get(v.ID).Items[1].Num == 10 },
	} {
		it := ObjVal(vm.Heap.Alloc(&Obj{Kind: KindArrayIter, IterTarget: arr, IterKind: kind}))
		v, ok, err := vm.IterStep(it)
		if err != nil || !ok || !check(v) {
			t.Fatalf("array iter kind %v first = (%v, %v, %v)", kind, v, ok, err)
		}
		if hole, ok, _ := vm.IterStep(it); !ok || (kind == IterValues && hole.Tag != TagUndef) {
			t.Fatalf("array iter hole = (%v, %v)", hole, ok)
		}
		if _, ok, _ := vm.IterStep(it); ok {
			t.Fatalf("array iter not exhausted")
		}
	}
	sp := vm.NewArray([]Value{NumVal(1)})
	vm.Heap.Get(sp).Flags |= ObjSparse
	vm.Heap.Get(sp).Props.Insert(vm.Atoms.Intern("2"), NumVal(3), PropDefault)
	vm.Heap.Get(sp).Props.Insert(vm.Names.Length, NumVal(3), 0)
	spIt := ObjVal(vm.Heap.Alloc(&Obj{Kind: KindArrayIter, IterTarget: sp}))
	var spVals []Value
	for {
		v, ok, err := vm.IterStep(spIt)
		wantNoErr(t, err)
		if !ok {
			break
		}
		spVals = append(spVals, v)
	}
	if len(spVals) != 3 || spVals[1].Tag != TagUndef || spVals[2].Num != 3 {
		t.Fatalf("sparse iteration = %v", spVals)
	}

	// Map iterators over keys, values and entries; Sets report keys as values.
	m := vm.NewMap()
	vm.Heap.Get(m).MapData.Set(vm.MapKey(NumVal(1)), NumVal(1), NumVal(100))
	for kind, want := range map[IterKind]float64{IterKeys: 1, IterValues: 100} {
		it := ObjVal(vm.Heap.Alloc(&Obj{Kind: KindMapIter, IterTarget: m, IterKind: kind}))
		if v, ok, _ := vm.IterStep(it); !ok || v.Num != want {
			t.Fatalf("map iter kind %v = %v", kind, v)
		}
		if _, ok, _ := vm.IterStep(it); ok {
			t.Fatalf("map iter not exhausted")
		}
	}
	entries := ObjVal(vm.Heap.Alloc(&Obj{Kind: KindMapIter, IterTarget: m, IterKind: IterEntries}))
	if v, _, _ := vm.IterStep(entries); vm.Heap.Get(v.ID).Items[1].Num != 100 {
		t.Fatalf("map entry = %v", vm.Heap.Get(v.ID).Items)
	}
	s := vm.NewSet()
	vm.Heap.Get(s).MapData.Set(vm.MapKey(NumVal(4)), NumVal(4), UndefVal())
	setIt := ObjVal(vm.Heap.Alloc(&Obj{Kind: KindMapIter, IterTarget: s, IterKind: IterValues}))
	if v, _, _ := vm.IterStep(setIt); v.Num != 4 {
		t.Fatalf("set value = %v", v)
	}
	noData := vm.Heap.Alloc(&Obj{Kind: KindMap})
	if _, ok, _ := vm.IterStep(ObjVal(vm.Heap.Alloc(&Obj{Kind: KindMapIter, IterTarget: noData}))); ok {
		t.Fatalf("map without data yielded")
	}

	// String iterators yield code points.
	strIt, _ := vm.GetIterator(vm.NewString("x😀"))
	if v, _, _ := vm.IterStep(strIt); textOf(vm, v) != "x" {
		t.Fatalf("string step 1 = %v", v)
	}
	if v, _, _ := vm.IterStep(strIt); textOf(vm, v) != "😀" {
		t.Fatalf("string step 2 = %v", v)
	}
	if _, ok, _ := vm.IterStep(strIt); ok {
		t.Fatalf("string iterator not exhausted")
	}

	// Generators step through the resume hook.
	gen := ObjVal(vm.NewGenerator())
	if _, ok, _ := vm.IterStep(gen); ok || vm.Heap.Get(gen.ID).GenState != GenCompleted {
		t.Fatalf("hookless generator did not complete")
	}
	count := 0
	vm.Hooks.ResumeGenerator = func(_ *VM, _ ID, mode uint8, received Value) (Value, bool, error) {
		count++
		if mode == 2 {
			return Value{}, false, &ThrownError{Val: received}
		}
		return NumVal(float64(count)), count > 1 || mode == 1, nil
	}
	if v, ok, _ := vm.IterStep(gen); !ok || v.Num != 1 {
		t.Fatalf("hooked generator step = (%v, %v)", v, ok)
	}
	if _, ok, _ := vm.IterStep(gen); ok {
		t.Fatalf("hooked generator did not finish")
	}
	vm.Hooks.ResumeGenerator = func(*VM, ID, uint8, Value) (Value, bool, error) {
		return Value{}, false, &ThrownError{Val: NumVal(5)}
	}
	if _, _, err := vm.IterStep(gen); err == nil {
		t.Fatalf("generator error not propagated")
	}
	vm.Hooks.ResumeGenerator = nil

	// Custom iterators: a cached next, a done result, and errors from done/value getters.
	custom := makeIter(vm, iterSpec{items: []Value{NumVal(1)}})
	next, err := vm.RecordNext(custom)
	wantNoErr(t, err)
	if v, ok, _ := vm.IterStepWith(custom, next); !ok || v.Num != 1 {
		t.Fatalf("custom step = (%v, %v)", v, ok)
	}
	if _, ok, _ := vm.IterStepWith(custom, next); ok {
		t.Fatalf("custom iterator not done")
	}
	for _, key := range []Atom{vm.Names.Done, vm.Names.Value} {
		res := vm.NewOrdinary()
		defineAccessor(vm, res, key, throwFn(vm, NumVal(1)), UndefVal())
		withGetter := vm.NewOrdinary()
		vm.Define(withGetter, vm.Names.Next, constFn(vm, ObjVal(res)))
		if _, _, err := vm.IterStep(ObjVal(withGetter)); err == nil {
			t.Fatalf("throwing %s getter not propagated", vm.KeyText(key))
		}
	}
	helper := vm.Heap.Alloc(&Obj{Kind: KindIterHelper})
	vm.Define(helper, vm.Names.Next, constFn(vm, vm.iterResult(NumVal(8), false)))
	if v, ok, _ := vm.IterStep(ObjVal(helper)); !ok || v.Num != 8 {
		t.Fatalf("iter helper step = (%v, %v)", v, ok)
	}
	if _, ok, _ := vm.IterStep(NumVal(1)); ok {
		t.Fatalf("primitive iterator yielded")
	}

	// RecordNext returns undefined for built-in iterators and primitives.
	for _, v := range []Value{NumVal(1), strIt, gen} {
		if n, _ := vm.RecordNext(v); n.Tag != TagUndef {
			t.Fatalf("RecordNext(%v) = %v", v, n)
		}
	}
}

func TestSyncDelegateStepAndDelegateCall(t *testing.T) {
	vm := NewVM()

	// Generators map requests onto resume modes; return and throw cost fuel.
	gen := ObjVal(vm.NewGenerator())
	res, err := vm.SyncDelegateStep(gen, ReqReturn, NumVal(3))
	wantNoErr(t, err)
	if !res.Handled || !res.Done || res.Val.Num != 3 {
		t.Fatalf("generator return = %+v", res)
	}
	_, err = vm.SyncDelegateStep(ObjVal(vm.NewGenerator()), ReqThrow, NumVal(4))
	if thrownVal(t, err).Num != 4 {
		t.Fatalf("generator throw = %v", err)
	}
	res, _ = vm.SyncDelegateStep(ObjVal(vm.NewGenerator()), ReqNext, UndefVal())
	if !res.Handled || !res.Done {
		t.Fatalf("generator next = %+v", res)
	}

	// Array iterators are handled only once arrays are walked.
	arr := vm.NewArray([]Value{NumVal(1)})
	arrIt := ObjVal(vm.Heap.Alloc(&Obj{Kind: KindArrayIter, IterTarget: arr}))
	vm.ArraysWalked = false
	if res, _ := vm.SyncDelegateStep(arrIt, ReqNext, UndefVal()); res.Handled {
		t.Fatalf("array iterator handled while arrays are unwalked")
	}
	vm.ArraysWalked = true
	if res, _ := vm.SyncDelegateStep(arrIt, ReqReturn, UndefVal()); !res.MethodMissing {
		t.Fatalf("array iterator return should be missing")
	}
	if res, _ := vm.SyncDelegateStep(arrIt, ReqNext, UndefVal()); res.Val.Num != 1 || res.Done {
		t.Fatalf("array iterator next = %+v", res)
	}
	if res, _ := vm.SyncDelegateStep(arrIt, ReqNext, UndefVal()); !res.Done {
		t.Fatalf("array iterator not done = %+v", res)
	}

	// Other built-in iterators step, report missing methods, and finish.
	strIt, _ := vm.GetIterator(vm.NewString("q"))
	if res, _ := vm.SyncDelegateStep(strIt, ReqThrow, UndefVal()); !res.MethodMissing {
		t.Fatalf("string iterator throw should be missing")
	}
	if res, _ := vm.SyncDelegateStep(strIt, ReqNext, UndefVal()); textOf(vm, res.Val) != "q" {
		t.Fatalf("string iterator next = %+v", res)
	}
	if res, _ := vm.SyncDelegateStep(strIt, ReqNext, UndefVal()); !res.Done {
		t.Fatalf("string iterator not done")
	}
	exIt := vm.Heap.Alloc(&Obj{Kind: KindExoticIter})
	vm.Define(exIt, vm.Names.Next, throwFn(vm, NumVal(6)))
	if _, err := vm.SyncDelegateStep(ObjVal(exIt), ReqNext, UndefVal()); err == nil {
		t.Fatalf("exotic iterator error lost")
	}
	if res, _ := vm.SyncDelegateStep(NumVal(1), ReqNext, UndefVal()); res.Handled {
		t.Fatalf("primitive handled")
	}
	if res, _ := vm.SyncDelegateStep(ObjVal(vm.NewOrdinary()), ReqNext, UndefVal()); res.Handled {
		t.Fatalf("ordinary object handled")
	}

	// DelegateCall with methods present.
	var rets, thrs int
	full := makeIter(vm, iterSpec{items: []Value{NumVal(1)}, ret: true, thr: true, retCalls: &rets, thrCalls: &thrs})
	arg := NumVal(9)
	r, called, err := vm.DelegateCall(full, ReqNext, nil, UndefVal(), 0)
	if err != nil || !called || vm.GetObj(r.ID, vm.Names.Value).Num != 1 {
		t.Fatalf("delegate next = (%v, %v, %v)", r, called, err)
	}
	next, _ := vm.RecordNext(full)
	if _, called, _ := vm.DelegateCall(full, ReqNext, &arg, next, 0); !called {
		t.Fatalf("delegate cached next not called")
	}
	r, called, _ = vm.DelegateCall(full, ReqReturn, &arg, UndefVal(), 0)
	if !called || rets != 1 || vm.GetObj(r.ID, vm.Names.Value).Num != 9 {
		t.Fatalf("delegate return = (%v, %v) calls=%d", r, called, rets)
	}
	r, called, _ = vm.DelegateCall(full, ReqThrow, &arg, UndefVal(), 0)
	if !called || thrs != 1 || vm.GetObj(r.ID, vm.Names.Value).Num != 9 {
		t.Fatalf("delegate throw = (%v, %v) calls=%d", r, called, thrs)
	}

	// DelegateCall with methods missing or invalid.
	bare := makeIter(vm, iterSpec{})
	for _, kind := range []uint8{ReqReturn, ReqThrow} {
		if _, called, err := vm.DelegateCall(bare, kind, nil, UndefVal(), 0); called || err != nil {
			t.Fatalf("missing method kind %d = (%v, %v)", kind, called, err)
		}
	}
	bad := vm.NewOrdinary()
	vm.Define(bad, vm.Names.Return, NumVal(1))
	_, _, err = vm.DelegateCall(ObjVal(bad), ReqReturn, nil, UndefVal(), 0)
	wantErr(t, err, "Iterator return must be a function.")
	throwing := vm.NewOrdinary()
	vm.Define(throwing, vm.Names.Next, throwFn(vm, NumVal(2)))
	if _, _, err := vm.DelegateCall(ObjVal(throwing), ReqNext, nil, UndefVal(), 0); err == nil {
		t.Fatalf("throwing next not propagated")
	}
	getter := vm.NewOrdinary()
	defineAccessor(vm, getter, vm.Names.Throw, throwFn(vm, NumVal(2)), UndefVal())
	if _, _, err := vm.DelegateCall(ObjVal(getter), ReqThrow, nil, UndefVal(), 0); err == nil {
		t.Fatalf("throwing getter not propagated")
	}

	// Result parts validate their shape.
	_, _, err = vm.IterResultParts(NumVal(1), ReqThrow)
	wantErr(t, err, "Iterator throw() result must be an object.")
	v, done, err := vm.IterResultParts(vm.iterResult(NumVal(2), true), ReqNext)
	if err != nil || !done || v.Num != 2 {
		t.Fatalf("IterResultParts = (%v, %v, %v)", v, done, err)
	}
}

func TestAsyncIteration(t *testing.T) {
	vm := NewVM()
	resolved := map[ID]Value{}
	rejected := map[ID]Value{}
	vm.Hooks.ResolvePromise = func(_ *VM, id ID, v Value) { resolved[id] = v }
	vm.Hooks.RejectPromise = func(_ *VM, id ID, v Value) { rejected[id] = v }
	resultOf := func(p Value) (Value, bool) {
		t.Helper()
		r, ok := resolved[p.ID]
		if !ok {
			t.Fatalf("promise %v not resolved (rejected: %v)", p, rejected[p.ID])
		}
		return vm.GetObj(r.ID, vm.Names.Value), vm.Truthy(vm.GetObj(r.ID, vm.Names.Done))
	}
	call := func(it Value, kind uint8, arg *Value) Value {
		t.Helper()
		p, called, err := vm.DelegateCall(it, kind, arg, UndefVal(), 0)
		if err != nil || !called {
			t.Fatalf("DelegateCall(%d) = (%v, %v)", kind, called, err)
		}
		return p
	}

	// A native Symbol.asyncIterator is used directly.
	asyncSrc := vm.NewOrdinary()
	direct := makeIter(vm, iterSpec{items: []Value{NumVal(1)}})
	vm.Define(asyncSrc, SymAsyncIterator, constFn(vm, direct))
	it, err := vm.GetAsyncIterator(ObjVal(asyncSrc), IterForAwait, 0)
	wantNoErr(t, err)
	if it != direct {
		t.Fatalf("async iterator not used directly")
	}
	badAsync := vm.NewOrdinary()
	vm.Define(badAsync, SymAsyncIterator, constFn(vm, NumVal(1)))
	_, err = vm.GetAsyncIterator(ObjVal(badAsync), IterForAwait, 0)
	wantErr(t, err, "Iterator method result must be an object.")
	throwingGetter := vm.NewOrdinary()
	defineAccessor(vm, throwingGetter, SymAsyncIterator, throwFn(vm, NumVal(1)), UndefVal())
	if _, err := vm.GetAsyncIterator(ObjVal(throwingGetter), IterForAwait, 0); err == nil {
		t.Fatalf("throwing asyncIterator getter not propagated")
	}
	_, err = vm.GetAsyncIterator(NumVal(1), IterForAwait, 0)
	wantErr(t, err, "for await...of requires an iterable value, received a number.")

	// Sync iterables are adapted; next resolves with each step.
	var rets, thrs int
	syncIt := makeIter(vm, iterSpec{items: []Value{NumVal(1)}, ret: true, thr: true, retCalls: &rets, thrCalls: &thrs})
	adapter, err := vm.GetAsyncIterator(makeIterable(vm, syncIt), IterForAwait, 0)
	wantNoErr(t, err)
	if o := vm.Heap.Get(adapter.ID); o.Kind != KindAsyncFromSync || o.AsyncSync != syncIt.ID {
		t.Fatalf("adapter = %+v", o)
	}
	if v, done := resultOf(call(adapter, ReqNext, nil)); v.Num != 1 || done {
		t.Fatalf("adapter next = (%v, %v)", v, done)
	}
	if _, done := resultOf(call(adapter, ReqNext, nil)); !done {
		t.Fatalf("adapter not done")
	}
	arg := NumVal(7)
	if v, done := resultOf(call(adapter, ReqReturn, &arg)); v.Num != 7 || !done || rets != 1 {
		t.Fatalf("adapter return = (%v, %v) calls %d", v, done, rets)
	}
	if v, done := resultOf(call(adapter, ReqThrow, &arg)); v.Num != 7 || done || thrs != 1 {
		t.Fatalf("adapter throw = (%v, %v) calls %d", v, done, thrs)
	}

	// Missing return resolves with the argument; missing throw closes and rejects.
	strAdapter, err := vm.GetAsyncIterator(vm.NewString("z"), IterForAwait, 0)
	wantNoErr(t, err)
	if v, _ := resultOf(call(strAdapter, ReqNext, nil)); textOf(vm, v) != "z" {
		t.Fatalf("string adapter next = %v", v)
	}
	if v, done := resultOf(call(strAdapter, ReqReturn, &arg)); v.Num != 7 || !done {
		t.Fatalf("missing return = (%v, %v)", v, done)
	}
	if v, done := resultOf(call(strAdapter, ReqReturn, nil)); v.Tag != TagUndef || !done {
		t.Fatalf("missing return without arg = (%v, %v)", v, done)
	}
	p := call(strAdapter, ReqThrow, &arg)
	if got := vm.ErrorText(rejected[p.ID]); got != "The delegated iterator does not provide a throw() method." {
		t.Fatalf("missing throw rejection = %q", got)
	}

	// Missing throw whose return() fails rejects with the close error.
	closeFails := vm.NewOrdinary()
	vm.Define(closeFails, vm.Names.Next, constFn(vm, vm.iterResult(UndefVal(), true)))
	vm.Define(closeFails, vm.Names.Return, throwFn(vm, NumVal(13)))
	cfAdapter, _ := vm.GetAsyncIterator(makeIterable(vm, ObjVal(closeFails)), IterForAwait, 0)
	if p := call(cfAdapter, ReqThrow, nil); rejected[p.ID].Num != 13 {
		t.Fatalf("close failure rejection = %v", rejected[p.ID])
	}

	// Failing next, return and malformed results reject the promise.
	failing := vm.NewOrdinary()
	vm.Define(failing, vm.Names.Next, throwFn(vm, NumVal(11)))
	vm.Define(failing, vm.Names.Return, throwFn(vm, NumVal(12)))
	vm.Define(failing, vm.Names.Throw, constFn(vm, NumVal(1)))
	failAdapter, _ := vm.GetAsyncIterator(makeIterable(vm, ObjVal(failing)), IterForAwait, 0)
	if p := call(failAdapter, ReqNext, nil); rejected[p.ID].Num != 11 {
		t.Fatalf("next rejection = %v", rejected[p.ID])
	}
	if p := call(failAdapter, ReqReturn, nil); rejected[p.ID].Num != 12 {
		t.Fatalf("return rejection = %v", rejected[p.ID])
	}
	if p := call(failAdapter, ReqThrow, &arg); vm.ErrorText(rejected[p.ID]) != "Iterator throw() result must be an object." {
		t.Fatalf("malformed throw result rejection = %v", rejected[p.ID])
	}

	// A generator source steps through the resume hook.
	genAdapter := ObjVal(vm.Heap.Alloc(&Obj{Kind: KindAsyncFromSync, AsyncSync: vm.NewGenerator()}))
	vm.Hooks.ResumeGenerator = func(*VM, ID, uint8, Value) (Value, bool, error) { return NumVal(21), false, nil }
	if v, _ := resultOf(call(genAdapter, ReqNext, &arg)); v.Num != 21 {
		t.Fatalf("generator adapter next = %v", v)
	}
	vm.Hooks.ResumeGenerator = nil

	// An ordinary sync iterator without a cached next looks it up.
	lookup := ObjVal(vm.Heap.Alloc(&Obj{Kind: KindAsyncFromSync, AsyncSync: makeIter(vm, iterSpec{items: []Value{NumVal(3)}}).ID}))
	if v, _ := resultOf(call(lookup, ReqNext, &arg)); v.Num != 3 {
		t.Fatalf("lookup adapter next = %v", v)
	}

	// Without hooks the promise stays pending, which is harmless.
	vm.Hooks.RejectPromise = nil
	vm.rejectPromise(vm.NewPromise(), NumVal(1))
	vm.Hooks.ResolvePromise = nil
	vm.resolvePromise(vm.NewPromise(), NumVal(1))
}

func TestCloseIterators(t *testing.T) {
	vm := NewVM()

	// AsyncClose calls return() when present and reports absence otherwise.
	var rets int
	withRet := makeIter(vm, iterSpec{ret: true, retCalls: &rets})
	if _, called, err := vm.AsyncClose(withRet, 0); !called || err != nil || rets != 1 {
		t.Fatalf("AsyncClose with return = (%v, %v) calls %d", called, err, rets)
	}
	if _, called, _ := vm.AsyncClose(makeIter(vm, iterSpec{}), 0); called {
		t.Fatalf("AsyncClose without return called something")
	}
	if _, called, _ := vm.AsyncClose(NullVal(), 0); called {
		t.Fatalf("AsyncClose(null) called something")
	}
	badRet := vm.NewOrdinary()
	vm.Define(badRet, vm.Names.Return, NumVal(1))
	_, _, err := vm.AsyncClose(ObjVal(badRet), 0)
	wantErr(t, err, "Iterator return must be a function.")
	throwRet := vm.NewOrdinary()
	vm.Define(throwRet, vm.Names.Return, throwFn(vm, NumVal(1)))
	if _, _, err := vm.AsyncClose(ObjVal(throwRet), 0); err == nil {
		t.Fatalf("AsyncClose error lost")
	}
	getter := vm.NewOrdinary()
	defineAccessor(vm, getter, vm.Names.Return, throwFn(vm, NumVal(1)), UndefVal())
	if _, _, err := vm.AsyncClose(ObjVal(getter), 0); err == nil {
		t.Fatalf("AsyncClose getter error lost")
	}
	resolved := false
	vm.Hooks.ResolvePromise = func(*VM, ID, Value) { resolved = true }
	adapter := ObjVal(vm.Heap.Alloc(&Obj{Kind: KindAsyncFromSync, AsyncSync: makeIter(vm, iterSpec{}).ID}))
	if _, called, err := vm.AsyncClose(adapter, 0); !called || err != nil || !resolved {
		t.Fatalf("AsyncClose(adapter) = (%v, %v) resolved=%v", called, err, resolved)
	}

	// IterClose resumes suspended generators and ignores built-in iterators.
	gen := vm.NewGenerator()
	wantNoErr(t, vm.IterClose(ObjVal(gen)))
	if vm.Heap.Get(gen).GenState != GenCompleted {
		t.Fatalf("IterClose did not complete the generator")
	}
	wantNoErr(t, vm.IterClose(ObjVal(gen)))
	wantNoErr(t, vm.IterClose(NumVal(1)))
	strIt, _ := vm.GetIterator(vm.NewString("a"))
	wantNoErr(t, vm.IterClose(strIt))

	// IterClose validates return() and its result.
	wantNoErr(t, vm.IterClose(withRet))
	wantNoErr(t, vm.IterClose(makeIter(vm, iterSpec{})))
	wantErr(t, vm.IterClose(ObjVal(badRet)), "Iterator return must be a function.")
	if err := vm.IterClose(ObjVal(throwRet)); err == nil {
		t.Fatalf("IterClose error lost")
	}
	if err := vm.IterClose(ObjVal(getter)); err == nil {
		t.Fatalf("IterClose getter error lost")
	}
	primRet := makeIter(vm, iterSpec{ret: true, retResult: NumVal(1)})
	wantErr(t, vm.IterClose(primRet), "Iterator return() result must be an object.")
}

// ---------- small helpers ----------

func TestValueAndHeapHelpers(t *testing.T) {
	vm := NewVM()
	for _, v := range []Value{UndefVal(), NullVal(), BoolVal(true), NumVal(1.5), vm.NewString("s"),
		ObjVal(vm.NewOrdinary()), SymVal(SymIterator), bigOf(vm, 2), UninitVal()} {
		if v.String() == "" {
			t.Fatalf("Value.String() empty for tag %v", v.Tag)
		}
	}
	n := vm.Heap.Len()
	vm.NewAsyncGenerator()
	if vm.Heap.Len() != n+1 {
		t.Fatalf("Heap.Len did not grow")
	}
	if got := EncodeUTF16Unit('A'); got != "A" {
		t.Fatalf("EncodeUTF16Unit('A') = %q", got)
	}
	if got := EncodeUTF16Unit(0xE9); got != "é" {
		t.Fatalf("EncodeUTF16Unit(0xE9) = %q", got)
	}
	if got, err := vm.concatIDs(vm.Atoms.AllocStr("a"), vm.Atoms.AllocStr("b")); err != nil || textOf(vm, got) != "ab" {
		t.Fatalf("concatIDs = (%v, %v)", got, err)
	}
	if vm.bigintProto() != vm.Realm.BigIntProto || !vm.Realm.BigIntLoaded {
		t.Fatalf("bigintProto did not load")
	}
}
