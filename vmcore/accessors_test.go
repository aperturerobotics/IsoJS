package vmcore

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// atom interns s as a property key.
func atom(vm *VM, s string) object.Atom { return vm.Strings.Intern(s) }

// bp returns a pointer to b, for a Descriptor field.
func bp(b bool) *bool { return &b }

// vp returns a pointer to v, for a Descriptor field.
func vp(v value.Value) *value.Value { return &v }

// textOf returns a string value's text, or "" for anything else.
func textOf(vm *VM, v value.Value) string {
	if v.Kind != value.KindStr {
		return ""
	}
	return vm.Text(v.Str)
}

// threwText fails unless r threw, and returns its "name: message".
func threwText(t *testing.T, vm *VM, r Result) string {
	t.Helper()
	if !r.Threw {
		t.Fatalf("expected a throw, got %v", r.Value)
	}
	return valueErrText(vm, r.Value)
}

// mustErrText fails unless err is set, and returns its "name: message".
func mustErrText(t *testing.T, vm *VM, err error) string {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	return errText(vm, err)
}

// counter is a program function that records the receivers and arguments of
// its calls, and gives ret.
type counter struct {
	this []value.Value
	args [][]value.Value
	ret  Result
}

func (c *counter) fn(vm *VM) value.Value {
	return fn(vm, "counted", func(_ *VM, this value.Value, args []value.Value, _ value.Id) Result {
		c.this = append(c.this, this)
		c.args = append(c.args, append([]value.Value(nil), args...))
		return c.ret
	})
}

// newMap makes a Map with n live entries.
func newMap(vm *VM, n int) value.Value {
	m := object.NewOrderedMap()
	for i := range n {
		m.Set(object.MapKeyNumVal(float64(i)), num(float64(i)), num(float64(i)))
	}
	return value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindMap{Map: m})))
}

// keyTexts renders keys as their text, symbols as "@n".
func keyTexts(vm *VM, keys []object.Atom) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		if IsSymbolAtom(k) {
			parts[i] = "@" + string(rune('0'+k))
			continue
		}
		parts[i] = vm.KeyText(k)
	}
	return strings.Join(parts, ",")
}

// ---------------------------------------------------------------------------
// Descriptors, halves, and companions
// ---------------------------------------------------------------------------

func TestDescriptorKinds(t *testing.T) {
	v := num(1)
	cases := []struct {
		d              Descriptor
		accessor, data bool
	}{
		{Descriptor{}, false, false},
		{Descriptor{Value: &v}, false, true},
		{Descriptor{Writable: bp(false)}, false, true},
		{Descriptor{Get: &v}, true, false},
		{Descriptor{Set: &v}, true, false},
		{Descriptor{Get: &v, Value: &v}, true, true},
		{Descriptor{Enumerable: bp(true), Configurable: bp(true)}, false, false},
	}
	for i, c := range cases {
		if c.d.IsAccessor() != c.accessor || c.d.IsData() != c.data {
			t.Errorf("case %d: accessor %v data %v", i, c.d.IsAccessor(), c.d.IsData())
		}
	}
	if boolOr(nil, true) != true || boolOr(bp(false), true) != false {
		t.Error("boolOr")
	}
	if valueOr(nil, num(2)) != num(2) || valueOr(&v, num(2)) != v {
		t.Error("valueOr")
	}
}

func TestRestrictedAccessor(t *testing.T) {
	vm := NewVM()
	r := RestrictedAccessor(vm, value.Undef(), nil, 0)
	if got := threwText(t, vm, r); got != "TypeError: "+restrictedMessage {
		t.Errorf("got %q", got)
	}
	f := fn(vm, "f", nil)
	caller := atom(vm, "caller")
	// Reading caller through a function throws the restricted error.
	if got := threwText(t, vm, vm.Get(f, caller)); !strings.Contains(got, "strict mode") {
		t.Errorf("read: %q", got)
	}
	if vm.RestrictedHit {
		t.Error("RestrictedHit left set after the read")
	}
	// Writing it throws too.
	if got := mustErrText(t, vm, vm.Set(f, caller, num(1))); !strings.Contains(got, "strict mode") {
		t.Errorf("write: %q", got)
	}
	// Peek reads it as the refusal, leaving no hit behind.
	if v := vm.Peek(f.Obj, caller); v.Kind != value.KindUninit || vm.RestrictedHit {
		t.Errorf("peek %v hit %v", v, vm.RestrictedHit)
	}
	a, ok := vm.AccessorOnChain(f.Obj, caller)
	if !ok || !vm.IsRestricted(a.Get) || !vm.IsCompanion(a.Set) || vm.IsProgramHalf(a.Get) {
		t.Errorf("halves %+v", a)
	}
	if vm.IsProgramAccessor(vm.NewPair(a.Get, a.Set)) {
		t.Error("restricted pair counted as a program accessor")
	}
	if vm.IsRestricted(num(1)) || vm.IsRestricted(f) || vm.IsCompanion(value.ObjVal(NoObject)) {
		t.Error("IsRestricted/IsCompanion on other values")
	}
}

func TestCompanions(t *testing.T) {
	vm := NewVM()
	get, set := vm.NewCompanions(vm.Names.Size)
	if !vm.IsCompanion(get) || !vm.IsCompanion(set) || vm.IsProgramHalf(get) || vm.IsRestricted(get) {
		t.Fatal("companions not recognized")
	}
	if name := vm.functionName(get.Obj); name != "get size" {
		t.Errorf("getter name %q", name)
	}
	if name := vm.functionName(set.Obj); name != "set size" {
		t.Errorf("setter name %q", name)
	}
	if vm.companionKey(get.Obj) != vm.Names.Size {
		t.Error("companion key")
	}
	// A function that is not a companion has no key.
	if vm.companionKey(fn(vm, "f", nil).Obj) != 0 {
		t.Error("non-companion key")
	}
	m := newMap(vm, 3)
	if r := vm.CallWithThis(get, m, nil); r.Threw || r.Value != num(3) {
		t.Errorf("size of a map: %v", r)
	}
	if got := threwText(t, vm, vm.CallWithThis(get, newObj(vm), nil)); !strings.Contains(got, "Method get object.prototype.size called on incompatible receiver a data object") {
		t.Errorf("incompatible: %q", got)
	}
	if got := threwText(t, vm, vm.CallWithThis(set, m, []value.Value{num(1)})); !strings.Contains(got, "Cannot set property size of #<Object> which has only a getter") {
		t.Errorf("setter: %q", got)
	}
	if !vm.IsProgramHalf(fn(vm, "p", nil)) || vm.IsProgramHalf(value.Undef()) {
		t.Error("IsProgramHalf")
	}
	if !vm.IsProgramAccessor(vm.NewPair(value.Undef(), fn(vm, "s", nil))) || vm.IsProgramAccessor(vm.NewPair(get, set)) {
		t.Error("IsProgramAccessor")
	}
}

func TestCompanionValue(t *testing.T) {
	vm := NewVM()
	sym := value.SymVal(vm.Strings.Alloc("tag"))
	if v := vm.CompanionValue(sym, vm.Names.Description); textOf(vm, v) != "tag" {
		t.Errorf("description %v", v)
	}
	if vm.CompanionValue(sym, vm.Names.Size).Kind != value.KindUninit {
		t.Error("symbol size")
	}
	if vm.CompanionValue(num(1), vm.Names.Size).Kind != value.KindUninit {
		t.Error("number size")
	}
	if vm.CompanionValue(newMap(vm, 2), vm.Names.Length).Kind != value.KindUninit {
		t.Error("map length")
	}
	if v := vm.CompanionValue(newMap(vm, 2), vm.Names.Size); v != num(2) {
		t.Errorf("map size %v", v)
	}
	if v := vm.CompanionValue(newSet(vm, num(1), num(2), num(3)), vm.Names.Size); v != num(3) {
		t.Errorf("set size %v", v)
	}
	nilMap := value.ObjVal(vm.Alloc(object.NewObj(nil, &object.KindMap{})))
	nilSet := value.ObjVal(vm.Alloc(object.NewObj(nil, &object.KindSet{})))
	for _, v := range []value.Value{nilMap, nilSet, newObj(vm), value.ObjVal(NoObject)} {
		if vm.CompanionValue(v, vm.Names.Size).Kind != value.KindUninit {
			t.Errorf("size of %v served", v)
		}
	}
	// A symbol's description reads through Symbol.prototype's built-in
	// accessor.
	if r := vm.Get(sym, vm.Names.Description); r.Threw || textOf(vm, r.Value) != "tag" {
		t.Errorf("Get description %v", r)
	}
}

func TestCompanionError(t *testing.T) {
	vm := NewVM()
	owner := vm.NewObject()
	vm.Heap[owner].Props.PushNew(vm.Names.Constructor, fn(vm, "Map", nil), object.FlagHidden)
	vm.DefineBuiltinAccessor(owner, vm.Names.Size)
	e := vm.companionError(owner, vm.Names.Size, num(1))
	if got := valueErrText(vm, e); got != "TypeError: Method get Map.prototype.size called on incompatible receiver a number" {
		t.Errorf("got %q", got)
	}
	// A read of the built-in accessor by a receiver it does not serve names
	// the owner's constructor.
	recv := vm.newOrdinary(owner)
	if got := threwText(t, vm, vm.Get(value.ObjVal(recv), vm.Names.Size)); !strings.Contains(got, "Map.prototype.size") {
		t.Errorf("refused read %q", got)
	}
	// An owner without a constructor function is "object".
	plain := vm.NewObject()
	vm.Heap[plain].Props.PushNew(vm.Names.Constructor, num(1), object.FlagHidden)
	if got := valueErrText(vm, vm.companionError(plain, vm.Names.Size, num(1))); !strings.Contains(got, "get object.prototype") {
		t.Errorf("plain owner %q", got)
	}
}

// ---------------------------------------------------------------------------
// Reading accessors and reading ahead
// ---------------------------------------------------------------------------

func TestAccessorRead(t *testing.T) {
	vm := NewVM()
	o := newObj(vm)
	key := atom(vm, "x")
	g := constFn(vm, num(7))
	get, set := vm.NewCompanions(vm.Names.Size)

	if v := vm.AccessorRead(vm.NewPair(value.Undef(), g), o, key); v.Kind != value.KindUndef {
		t.Errorf("setter only %v", v)
	}
	if v := vm.AccessorRead(vm.NewPair(get, set), newMap(vm, 4), vm.Names.Size); v != num(4) {
		t.Errorf("companion %v", v)
	}
	// Under OpAccess, the getter is left for the instruction to call.
	vm.OpAccess = true
	if v := vm.AccessorRead(vm.NewPair(g, value.Undef()), o, key); v.Kind != value.KindUndef || vm.GetterHit != g {
		t.Errorf("op access %v hit %v", v, vm.GetterHit)
	}
	vm.OpAccess = false
	vm.GetterHit = value.Undef()

	// Read ahead: the table answers.
	vm.Reads.Table = []ReadEntry{{Receiver: o, Key: key, Value: num(9)}}
	if v := vm.AccessorRead(vm.NewPair(g, value.Undef()), o, key); v != num(9) {
		t.Errorf("read ahead %v", v)
	}
	vm.Reads.Table = nil

	// Outside WithReads and not restartable: a fault, the first kept.
	other := atom(vm, "y")
	vm.AccessorRead(vm.NewPair(g, value.Undef()), o, key)
	vm.AccessorRead(vm.NewPair(g, value.Undef()), o, other)
	if !vm.Reads.HasFault || vm.Reads.Fault != key {
		t.Errorf("fault %v %d", vm.Reads.HasFault, vm.Reads.Fault)
	}
	if got := threwText(t, vm, vm.CheckedNative(OkResult(num(1)))); got != "TypeError: A built-in cannot call the getter or setter 'x' here; read the property into a variable first." {
		t.Errorf("checked %q", got)
	}
	if r := vm.CheckedNative(OkResult(num(1))); r.Threw || r.Value != num(1) {
		t.Errorf("fault not cleared: %v", r)
	}

	// Restartable: the read is requested, once.
	vm.Restartable = true
	vm.AccessorRead(vm.NewPair(g, value.Undef()), o, key)
	vm.AccessorRead(vm.NewPair(g, value.Undef()), o, key)
	vm.Restartable = false
	if len(vm.ReadRequest) != 1 || vm.ReadRequest[0].Key != key || vm.ReadRequest[0].Receiver != o {
		t.Errorf("read request %v", vm.ReadRequest)
	}
	if vm.Reads.HasFault {
		t.Error("restartable read faulted")
	}
}

func TestCheckedNativeThroughCall(t *testing.T) {
	vm := NewVM()
	o := newObj(vm)
	getter(vm, o, "x", num(1))
	key := atom(vm, "x")
	// A native body that reads a program getter fails as one that met it.
	reader := fn(vm, "reader", func(vm *VM, _ value.Value, _ []value.Value, _ value.Id) Result {
		return OkResult(vm.GetObj(o.Obj, key))
	})
	if got := threwText(t, vm, vm.Call(reader, nil)); !strings.Contains(got, "'x'") {
		t.Errorf("got %q", got)
	}
	// A fault the caller left is kept for it.
	vm.Reads.noteFault(atom(vm, "outer"))
	if r := vm.Call(constFn(vm, num(1)), nil); r.Threw {
		t.Error("callee failed with its caller's fault")
	}
	if !vm.Reads.HasFault || vm.KeyText(vm.Reads.Fault) != "outer" {
		t.Error("caller's fault lost")
	}
}

func TestUnreachableAccessor(t *testing.T) {
	vm := NewVM()
	if got := valueErrText(vm, vm.UnreachableAccessor(atom(vm, "k"))); !strings.HasPrefix(got, "TypeError: A built-in cannot call the getter or setter 'k'") {
		t.Errorf("got %q", got)
	}
}

func TestWithReads(t *testing.T) {
	vm := NewVM()
	o := newObj(vm)
	getter(vm, o, "x", num(7))
	key := atom(vm, "x")
	runs := 0
	pending := false
	body := func(vm *VM) (value.Value, error) {
		runs++
		v := vm.GetObj(o.Obj, key)
		vm.GetObj(o.Obj, key) // A second read is recorded once.
		pending = vm.ReadsPending()
		return v, nil
	}
	outer := []MissingRead{{Receiver: num(0), Key: 0}}
	vm.Reads.Missing = outer
	out := vm.WithReads(body)
	if out.Done() || len(out.Missing) != 1 || out.Missing[0].Key != key || out.Value.Kind != value.KindUndef || !pending {
		t.Fatalf("first round %+v pending %v", out, pending)
	}
	if len(vm.Reads.Missing) != 1 || vm.Reads.Depth != 0 {
		t.Errorf("outer round not restored: %v depth %d", vm.Reads.Missing, vm.Reads.Depth)
	}
	vm.Reads.Missing = nil
	vm.Reads.Table = append(vm.Reads.Table, ReadEntry{Receiver: o, Key: key, Value: num(7)})
	out = vm.WithReads(body)
	if !out.Done() || out.Value != num(7) || out.Err != nil || pending || runs != 2 {
		t.Errorf("second round %+v pending %v runs %d", out, pending, runs)
	}
	if vm.ReadsPending() {
		t.Error("pending after the round")
	}
	// The body's error is passed on when it finished.
	boom := errors.New("boom")
	out = vm.WithReads(func(*VM) (value.Value, error) { return num(1), boom })
	if !out.Done() || out.Err != boom {
		t.Errorf("error %+v", out)
	}
}

func TestPrefetchAndReading(t *testing.T) {
	vm := NewVM()
	o := newObj(vm)
	getter(vm, o, "x", num(7))
	key := atom(vm, "x")
	missing := []MissingRead{{Receiver: o, Key: key}, {Receiver: o, Key: key}}

	if got := mustErrText(t, vm, vm.Prefetch(missing)); !strings.Contains(got, "'x'") {
		t.Errorf("not restartable %q", got)
	}
	if got := mustErrText(t, vm, vm.Prefetch(nil)); !strings.Contains(got, "getter or setter") {
		t.Errorf("empty %q", got)
	}
	vm.Restartable = true
	if err := vm.Prefetch(missing); !errors.Is(err, ErrReadAhead) {
		t.Errorf("restartable %v", err)
	}
	if len(vm.ReadRequest) != 1 {
		t.Errorf("request %v", vm.ReadRequest)
	}
	vm.Restartable = false

	read := func(vm *VM) (value.Value, error) { return vm.GetObj(o.Obj, key), nil }
	if _, err := vm.Reading(read); err == nil {
		t.Error("Reading with a getter not read ahead succeeded")
	}
	vm.Reads.Table = []ReadEntry{{Receiver: o, Key: key, Value: num(3)}}
	if v, err := vm.Reading(read); err != nil || v != num(3) {
		t.Errorf("Reading %v %v", v, err)
	}
}

// ---------------------------------------------------------------------------
// Accessors on chains
// ---------------------------------------------------------------------------

func TestDefineAccessorHalf(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"x", num(1)})
	key := atom(vm, "x")
	g, s := constFn(vm, num(1)), fn(vm, "s", nil)
	// A data property becomes an accessor with only this half.
	vm.DefineAccessorHalf(o.Obj, key, false, g, false)
	p, _ := vm.Heap[o.Obj].Props.Prop(key)
	if p.Flags != object.FlagAccessor || vm.Heap[o.Obj].Flags&object.FlagAccessors == 0 {
		t.Errorf("flags %d %d", p.Flags, vm.Heap[o.Obj].Flags)
	}
	if a := vm.Pair(p.Value()); a.Get != g || a.Set.Kind != value.KindUndef {
		t.Errorf("pair %+v", a)
	}
	// The other half keeps the first.
	vm.DefineAccessorHalf(o.Obj, key, true, s, true)
	p, _ = vm.Heap[o.Obj].Props.Prop(key)
	if a := vm.Pair(p.Value()); a.Get != g || a.Set != s || p.Flags != object.FlagAccessor|object.FlagEnumerable {
		t.Errorf("pair %+v flags %d", a, p.Flags)
	}
	// A new key gets a setter alone.
	vm.DefineAccessorHalf(o.Obj, atom(vm, "y"), true, s, true)
	if a, ok := vm.AccessorOnChain(o.Obj, atom(vm, "y")); !ok || a.Get.Kind != value.KindUndef || a.Set != s {
		t.Errorf("new %+v %v", a, ok)
	}
	// Pair of something that is no accessor gives two undefined.
	if a := vm.Pair(num(1)); a.Get.Kind != value.KindUndef || a.Set.Kind != value.KindUndef {
		t.Error("pair of a number")
	}
	if a := vm.Pair(newObj(vm)); a.Get.Kind != value.KindUndef {
		t.Error("pair of an object")
	}
}

func TestAccessorsOnChain(t *testing.T) {
	vm := NewVM()
	proto := vm.NewObject()
	child := vm.newOrdinary(proto)
	if vm.AccessorsOnChain(child) {
		t.Error("plain chain")
	}
	x, y, z := atom(vm, "x"), atom(vm, "y"), atom(vm, "z")
	getter(vm, value.ObjVal(proto), "x", num(1))
	vm.DefineAccessorHalf(proto, y, true, fn(vm, "s", nil), false)
	if !vm.AccessorsOnChain(child) {
		t.Error("inherited accessors")
	}
	if _, ok := vm.AccessorOnChain(child, x); !ok {
		t.Error("inherited x")
	}
	if !vm.HasProgramGetter(child, x) || vm.HasProgramGetter(child, y) || vm.HasProgramGetter(child, z) {
		t.Error("HasProgramGetter")
	}
	if !vm.SetterOnly(child, y) || vm.SetterOnly(child, x) || vm.SetterOnly(child, z) {
		t.Error("SetterOnly")
	}
	// An own data property shadows the accessor.
	vm.Define(child, x, num(2))
	if _, ok := vm.AccessorOnChain(child, x); ok || vm.HasProgramGetter(child, x) {
		t.Error("shadowed by data")
	}
	// A virtual own property, such as an array's length, shadows too.
	arrProto := vm.NewObject()
	vm.DefineAccessorHalf(arrProto, vm.Names.Length, false, constFn(vm, num(1)), false)
	arr := vm.Alloc(object.NewObj(&arrProto, &object.KindArray{}))
	if _, ok := vm.AccessorOnChain(arr, vm.Names.Length); ok {
		t.Error("shadowed by an array's length")
	}
	// A companion getter is no program getter.
	vm.DefineBuiltinAccessor(proto, vm.Names.Size)
	vm.OwnSlotOf(proto, vm.Names.Size)
	vm.Heap[proto].Flags |= object.FlagAccessors
	if vm.HasProgramGetter(child, vm.Names.Size) {
		t.Error("companion counted as a program getter")
	}
}

func TestAccessorLabel(t *testing.T) {
	vm := NewVM()
	f := fn(vm, "f", nil)
	cases := []struct {
		get, set value.Value
		want     string
	}{
		{value.Undef(), f, LabelSetter},
		{f, value.Undef(), LabelGetter},
		{f, f, LabelGetterSetter},
	}
	for _, c := range cases {
		if got := vm.AccessorLabel(vm.NewPair(c.get, c.set)); got != c.want {
			t.Errorf("got %s want %s", got, c.want)
		}
	}
}

func TestPeek(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"a", num(1)})
	getter(vm, o, "g", num(2))
	if v := vm.Peek(o.Obj, atom(vm, "a")); v != num(1) {
		t.Errorf("data %v", v)
	}
	if v := vm.Peek(o.Obj, atom(vm, "g")); v.Kind != value.KindUndef || vm.GetterHit.Kind != value.KindUndef {
		t.Errorf("getter %v hit %v", v, vm.GetterHit)
	}
	if vm.OpAccess || vm.Reads.HasFault {
		t.Error("Peek left state behind")
	}
}

func TestShownEntries(t *testing.T) {
	vm := NewVM()
	plain := newObj(vm, kv{"a", num(1)}, kv{"b", num(2)})
	got := vm.ShownEntries(plain.Obj)
	if len(got) != 2 || got[0].Value != num(1) || got[1].Label != "" {
		t.Errorf("plain %+v", got)
	}
	o := newObj(vm, kv{"a", num(1)})
	getter(vm, o, "g", num(2))
	vm.DefineAccessorHalf(o.Obj, atom(vm, "s"), true, fn(vm, "s", nil), true)
	// A companion accessor is read, not labelled.
	get, set := vm.NewCompanions(vm.Names.Size)
	vm.Heap[o.Obj].Props.PushNew(vm.Names.Size, vm.NewPair(get, set), object.FlagAccessor|object.FlagEnumerable)
	got = vm.ShownEntries(o.Obj)
	if len(got) != 4 {
		t.Fatalf("entries %+v", got)
	}
	if got[0].Value != num(1) || got[1].Label != LabelGetter || got[2].Label != LabelSetter {
		t.Errorf("accessors %+v", got)
	}
	if got[3].Label != "" || got[3].Value.Kind != value.KindUninit {
		t.Errorf("companion %+v", got[3])
	}
}

func TestShownProperty(t *testing.T) {
	vm := NewVM()
	proto := vm.NewObject()
	child := vm.newOrdinary(proto)
	getter(vm, value.ObjVal(proto), "g", num(1))
	vm.Define(proto, atom(vm, "d"), num(5))
	if v, label, ok := vm.ShownProperty(child, atom(vm, "g")); ok || label != LabelGetter || v.Kind != value.KindUndef {
		t.Errorf("inherited getter %v %q %v", v, label, ok)
	}
	if v, label, ok := vm.ShownProperty(child, atom(vm, "d")); !ok || label != "" || v != num(5) {
		t.Errorf("inherited data %v %q %v", v, label, ok)
	}
	if v, _, ok := vm.ShownProperty(child, atom(vm, "missing")); !ok || v.Kind != value.KindUndef {
		t.Errorf("missing %v", v)
	}
	// An array's own length stops the search before an inherited accessor.
	arrProto := vm.NewObject()
	vm.DefineAccessorHalf(arrProto, vm.Names.Length, false, constFn(vm, num(1)), false)
	arr := vm.Alloc(object.NewObj(&arrProto, &object.KindArray{Items: []value.Value{num(1)}}))
	if v, _, ok := vm.ShownProperty(arr, vm.Names.Length); !ok || v != num(1) {
		t.Errorf("array length %v %v", v, ok)
	}
}

// ---------------------------------------------------------------------------
// Reads and writes that call program accessors
// ---------------------------------------------------------------------------

func TestGetStepping(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"a", num(1)})
	g := constFn(vm, num(2))
	vm.DefineAccessorHalf(o.Obj, atom(vm, "g"), false, g, true)

	got, err := vm.GetStepping(o.Obj, atom(vm, "a"))
	if err != nil || got.Call || got.Value != num(1) {
		t.Errorf("data %+v %v", got, err)
	}
	got, err = vm.GetStepping(o.Obj, atom(vm, "g"))
	if err != nil || !got.Call || got.Step.Kind != StepCall || got.Step.Argc != 0 {
		t.Fatalf("getter %+v %v", got, err)
	}
	if len(vm.Stack) != 2 || vm.Stack[0].Get() != g || vm.Stack[1].Get() != o {
		t.Errorf("stack %v", vm.Stack)
	}
	if vm.OpAccess {
		t.Error("OpAccess left set")
	}
	vm.Stack = nil

	// Any value: a string's length, a getter, and a throw.
	got, err = vm.GetSteppingValue(str(vm, "abc"), vm.Names.Length)
	if err != nil || got.Value != num(3) {
		t.Errorf("string %+v %v", got, err)
	}
	got, err = vm.GetSteppingValue(o, atom(vm, "g"))
	if err != nil || !got.Call || len(vm.Stack) != 2 {
		t.Errorf("value getter %+v %v", got, err)
	}
	if _, err := vm.GetSteppingValue(value.Undef(), atom(vm, "a")); err == nil || !strings.Contains(errText(vm, err), "Cannot read properties of undefined") {
		t.Errorf("undefined: %v", err)
	}
}

func TestGetCalling(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"a", num(1)})
	c := &counter{ret: OkResult(num(9))}
	vm.DefineAccessorHalf(o.Obj, atom(vm, "g"), false, c.fn(vm), true)

	if r := vm.GetCalling(o.Obj, atom(vm, "a")); r.Threw || r.Value != num(1) {
		t.Errorf("data %v", r)
	}
	if r := vm.GetCalling(o.Obj, atom(vm, "g")); r.Threw || r.Value != num(9) || len(c.this) != 1 || c.this[0] != o {
		t.Errorf("getter %v this %v", r, c.this)
	}
	vm.OpAccess = true
	vm.GetCalling(o.Obj, atom(vm, "g"))
	if !vm.OpAccess {
		t.Error("outer OpAccess not restored")
	}
	vm.OpAccess = false

	// For any value: the getter is called on that value.
	if r := vm.GetCallingValue(o, atom(vm, "g")); r.Threw || r.Value != num(9) {
		t.Errorf("value getter %v", r)
	}
	if r := vm.GetCallingValue(str(vm, "xy"), vm.Names.Length); r.Value != num(2) {
		t.Errorf("string %v", r)
	}
	if r := vm.GetCallingValue(value.Null(), vm.Names.Length); !r.Threw {
		t.Error("null read did not throw")
	}
	// A getter that throws makes the read throw.
	c.ret = ErrResult(str(vm, "bad"))
	if r := vm.GetCalling(o.Obj, atom(vm, "g")); !r.Threw || textOf(vm, r.Value) != "bad" {
		t.Errorf("throwing getter %v", r)
	}
}

func TestOpRead(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"a", num(1)})
	g := constFn(vm, num(2))
	vm.DefineAccessorHalf(o.Obj, atom(vm, "g"), false, g, true)

	if r, err := vm.OpRead(o, atom(vm, "a")); err != nil || r.IsGetter || r.Value != num(1) {
		t.Errorf("data %+v %v", r, err)
	}
	if r, err := vm.OpRead(o, atom(vm, "g")); err != nil || !r.IsGetter || r.Getter != g {
		t.Errorf("getter %+v %v", r, err)
	}
	if _, err := vm.OpRead(value.Undef(), atom(vm, "a")); err == nil {
		t.Error("undefined read")
	}
	if r, err := vm.OpReadElem(o, str(vm, "g")); err != nil || !r.IsGetter {
		t.Errorf("elem getter %+v %v", r, err)
	}
	arr := newArr(vm, num(5), num(6))
	if r, err := vm.OpReadElem(arr, num(1)); err != nil || r.Value != num(6) {
		t.Errorf("elem %+v %v", r, err)
	}
	if _, err := vm.OpReadElem(arr, value.SymVal(vm.Strings.Alloc("s"))); err != nil {
		t.Errorf("symbol key %v", err)
	}
	if _, err := vm.OpReadElem(value.Null(), num(0)); err == nil {
		t.Error("null elem read")
	}
	if vm.OpAccess || vm.GetterHit.Kind != value.KindUndef {
		t.Error("state left behind")
	}
}

func TestOpWrite(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"a", num(1)})
	s := fn(vm, "s", nil)
	vm.DefineAccessorHalf(o.Obj, atom(vm, "s"), true, s, true)

	if hit, err := vm.OpWrite(o, atom(vm, "a"), num(2)); err != nil || hit.Ok {
		t.Errorf("data %v %v", hit, err)
	}
	if v := vm.GetObj(o.Obj, atom(vm, "a")); v != num(2) {
		t.Errorf("written %v", v)
	}
	if hit, err := vm.OpWrite(o, atom(vm, "s"), num(3)); err != nil || !hit.Ok || hit.Val != s {
		t.Errorf("setter %v %v", hit, err)
	}
	if _, err := vm.OpWrite(value.Undef(), atom(vm, "a"), num(1)); err == nil {
		t.Error("undefined write")
	}
	if hit, err := vm.OpWriteComputed(o, atom(vm, "s"), num(3), true); err != nil || !hit.Ok {
		t.Errorf("computed %v %v", hit, err)
	}
	if hit, err := vm.OpWriteElem(o, str(vm, "s"), num(3)); err != nil || !hit.Ok {
		t.Errorf("elem %v %v", hit, err)
	}
	arr := newArr(vm, num(1))
	if _, err := vm.OpWriteElem(arr, num(0), num(8)); err != nil || vm.Heap[arr.Obj].Kind.(*object.KindArray).Items[0] != num(8) {
		t.Errorf("elem write %v", err)
	}
	// A failed write drops a setter hit, should one be left.
	vm.SetterHit = s
	if hit, err := vm.OpWriteElem(value.Null(), num(0), num(1)); err == nil || hit.Ok {
		t.Errorf("null elem write %v %v", hit, err)
	}
	if vm.SetterHit.Kind != value.KindUndef {
		t.Error("setter hit left")
	}
	// Symbol keys that cannot convert fail before the write.
	sym := value.SymVal(object.SymIterator)
	if _, err := vm.OpWriteElem(o, newArr(vm, sym), num(1)); err == nil {
		t.Error("array of a symbol as a key")
	}
}

func TestEnterGetterMethod(t *testing.T) {
	vm := NewVM()
	o := newObj(vm)
	method := fn(vm, "m", nil)
	c := &counter{ret: OkResult(method)}
	g := c.fn(vm)
	if err := vm.EnterGetterMethod(g, o); err != nil {
		t.Fatal(errText(vm, err))
	}
	if len(vm.Stack) != 2 || vm.Stack[0].Get() != method || vm.Stack[1].Get() != o {
		t.Errorf("stack %v", vm.Stack)
	}
	if len(c.this) != 1 || c.this[0] != o || len(c.args[0]) != 0 {
		t.Errorf("call %v %v", c.this, c.args)
	}
	vm.Stack = nil
	c.ret = ErrResult(str(vm, "nope"))
	if err := vm.EnterGetterMethod(g, o); err == nil || textOf(vm, vm.ThrownValue(err)) != "nope" {
		t.Errorf("throw %v", err)
	}
	if vm.FrameDepth() != 0 {
		t.Error("frame left running")
	}
}

func TestEnterSetter(t *testing.T) {
	vm := NewVM()
	o := newObj(vm)
	c := &counter{ret: OkResult(num(99))}
	s := c.fn(vm)
	if err := vm.EnterSetter(s, o, num(4)); err != nil {
		t.Fatal(errText(vm, err))
	}
	if len(vm.Stack) != 1 || vm.Stack[0].Get() != num(4) {
		t.Errorf("stack %v", vm.Stack)
	}
	if len(c.this) != 1 || c.this[0] != o || len(c.args[0]) != 1 || c.args[0][0] != num(4) {
		t.Errorf("call %v %v", c.this, c.args)
	}
	vm.Stack = nil
	if err := vm.EnterSetterDrop(s, o, num(5)); err != nil || len(vm.Stack) != 0 {
		t.Errorf("drop %v stack %v", err, vm.Stack)
	}
	c.ret = ErrResult(str(vm, "no"))
	if err := vm.EnterSetter(s, o, num(1)); err == nil {
		t.Error("throwing setter")
	}
	if err := vm.EnterSetterDrop(s, o, num(1)); err == nil {
		t.Error("throwing dropped setter")
	}
	if len(vm.Stack) != 0 || vm.FrameDepth() != 0 {
		t.Errorf("left %v %d", vm.Stack, vm.FrameDepth())
	}
}

func TestAccessorStepsEarlyInputs(t *testing.T) {
	vm := NewVM()
	for i := 0; i < CopySlots; i++ {
		vm.push(value.Undef())
	}
	fr := Frame{Op: NativeOpCallbacks, base: 0, size: CopySlots}
	steps := []StepFn{GetterMethodStep, SetterStep, SetterDropStep, CopyStep}
	for i, step := range steps {
		// A finished frame gives nothing more.
		s, err := step(vm, fr, FinishedInput(value.Undef()))
		if err != nil || (s.Kind != StepDone && s.Kind != StepDoneEmpty) || s.Value.Kind != value.KindUndef {
			t.Errorf("step %d finished: %+v %v", i, s, err)
		}
		// A throw passes on.
		if _, err := step(vm, fr, ThrewInput(num(1))); err == nil || vm.ThrownValue(err) != num(1) {
			t.Errorf("step %d threw: %v", i, err)
		}
	}
	// The getter-method step's write beneath a frame at the bottom of the
	// stack is skipped.
	if s, err := GetterMethodStep(vm, fr, ReturnedInput(num(1))); err != nil || s.Kind != StepDone {
		t.Errorf("returned %+v %v", s, err)
	}
}

// ---------------------------------------------------------------------------
// Copies
// ---------------------------------------------------------------------------

func TestCopyAssign(t *testing.T) {
	vm := NewVM()
	src := newObj(vm, kv{"a", num(1)})
	getter(vm, src, "b", num(2))
	vm.Heap[src.Obj].Props.PushNew(atom(vm, "hidden"), num(3), object.FlagHidden)
	vm.Heap[src.Obj].Props.PushNew(object.SymAsyncIterator, num(4), object.FlagDefault)
	vm.Heap[src.Obj].Props.PushNew(object.SymToStringTag, num(5), object.FlagDefault)
	target := newObj(vm)
	c := &counter{ret: OkResult(value.Undef())}
	vm.DefineAccessorHalf(target.Obj, atom(vm, "a"), true, c.fn(vm), true)

	r := vm.CopyByFrame(CopyAssign, target, []value.Value{src, num(1), str(vm, "hi"), value.Null()}, nil)
	if r.Threw || r.Value != target {
		t.Fatalf("copy %v", r)
	}
	if len(c.args) != 1 || c.args[0][0] != num(1) || c.this[0] != target {
		t.Errorf("setter %v %v", c.this, c.args)
	}
	if v := vm.GetObj(target.Obj, atom(vm, "b")); v != num(2) {
		t.Errorf("b %v", v)
	}
	if _, ok := vm.Heap[target.Obj].Props.Find(atom(vm, "hidden")); ok {
		t.Error("non-enumerable copied")
	}
	if v, _ := vm.Heap[target.Obj].Props.Get(object.SymAsyncIterator); v != num(4) {
		t.Errorf("asyncIterator %v", v)
	}
	if _, ok := vm.Heap[target.Obj].Props.Find(object.SymToStringTag); ok {
		t.Error("other symbol copied")
	}
	if textOf(vm, vm.GetObj(target.Obj, atom(vm, "0"))) != "h" || textOf(vm, vm.GetObj(target.Obj, atom(vm, "1"))) != "i" {
		t.Error("string indices")
	}
	// The frame leaves its value in place of its callee.
	if len(vm.Stack) != 1 || vm.Stack[0].Get() != target {
		t.Errorf("stack %v", vm.Stack)
	}
}

func TestCopyAssignFailures(t *testing.T) {
	vm := NewVM()
	src := newObj(vm, kv{"a", num(1)})
	// A target that refuses the write fails the copy.
	target := newObj(vm)
	vm.Heap[target.Obj].Flags |= object.FlagNonExtensible
	if got := threwText(t, vm, vm.CopyByFrame(CopyAssign, target, []value.Value{src}, nil)); !strings.Contains(got, "not extensible") {
		t.Errorf("non-extensible %q", got)
	}
	// A getter or setter that throws fails the copy.
	bad := newObj(vm)
	vm.DefineAccessorHalf(bad.Obj, atom(vm, "x"), false, fn(vm, "g", func(vm *VM, _ value.Value, _ []value.Value, _ value.Id) Result {
		return ErrResult(str(vm, "getter"))
	}), true)
	if r := vm.CopyByFrame(CopyAssign, newObj(vm), []value.Value{bad}, nil); !r.Threw || textOf(vm, r.Value) != "getter" {
		t.Errorf("getter throw %v", r)
	}
	t2 := newObj(vm)
	vm.DefineAccessorHalf(t2.Obj, atom(vm, "a"), true, fn(vm, "s", func(vm *VM, _ value.Value, _ []value.Value, _ value.Id) Result {
		return ErrResult(str(vm, "setter"))
	}), true)
	if r := vm.CopyByFrame(CopyAssign, t2, []value.Value{src}, nil); !r.Threw || textOf(vm, r.Value) != "setter" {
		t.Errorf("setter throw %v", r)
	}
	// A target that is no object takes nothing.
	if r := vm.CopyByFrame(CopyAssign, num(1), []value.Value{src}, nil); r.Threw || r.Value != num(1) {
		t.Errorf("number target %v", r)
	}
	if vm.FrameDepth() != 0 {
		t.Error("frames left")
	}
}

func TestCopySpreadAndRest(t *testing.T) {
	vm := NewVM()
	src := newObj(vm, kv{"a", num(1)}, kv{"b", num(2)}, kv{"c", num(3)})
	getter(vm, src, "g", num(4))
	target := newObj(vm)
	// A setter on the target is defined over, not called.
	c := &counter{}
	vm.DefineAccessorHalf(target.Obj, atom(vm, "a"), true, c.fn(vm), true)

	r := vm.CopyByFrame(CopySpread, target, []value.Value{src}, nil)
	if r.Threw || r.Value.Kind != value.KindUndef || len(vm.Stack) != 0 {
		t.Fatalf("spread %v stack %v", r, vm.Stack)
	}
	if len(c.args) != 0 || vm.GetCalling(target.Obj, atom(vm, "a")).Value != num(1) {
		t.Error("spread called the setter")
	}
	if vm.GetObj(target.Obj, atom(vm, "g")) != num(4) {
		t.Error("spread getter value")
	}

	rest := newObj(vm)
	r = vm.CopyByFrame(CopyRest, rest, []value.Value{src}, []object.Atom{atom(vm, "b"), atom(vm, "g")})
	if r.Threw || r.Value != rest {
		t.Fatalf("rest %v", r)
	}
	if got := keyTexts(vm, vm.OwnPropertyKeys(rest.Obj)); got != "a,c" {
		t.Errorf("rest keys %s", got)
	}
}

func TestCopyEntriesAndValues(t *testing.T) {
	vm := NewVM()
	src := newObj(vm, kv{"a", num(1)})
	getter(vm, src, "g", num(2))
	vm.Heap[src.Obj].Props.PushNew(object.SymAsyncIterator, num(4), object.FlagDefault)

	entries := newArr(vm)
	if r := vm.CopyByFrame(CopyEntries, entries, []value.Value{src}, nil); r.Threw {
		t.Fatal(valueErrText(vm, r.Value))
	}
	items := vm.Heap[entries.Obj].Kind.(*object.KindArray).Items
	if len(items) != 2 {
		t.Fatalf("entries %v", items)
	}
	pair := vm.Heap[items[1].Obj].Kind.(*object.KindArray).Items
	if textOf(vm, pair[0]) != "g" || pair[1] != num(2) {
		t.Errorf("entry %v", pair)
	}

	values := newArr(vm)
	vm.Stack = nil
	if r := vm.CopyByFrame(CopyValues, values, []value.Value{src, src}, nil); r.Threw {
		t.Fatal(valueErrText(vm, r.Value))
	}
	items = vm.Heap[values.Obj].Kind.(*object.KindArray).Items
	if len(items) != 4 || items[0] != num(1) || items[1] != num(2) || items[3] != num(2) {
		t.Errorf("values %v", items)
	}
	// A target that is no array takes nothing.
	vm.Stack = nil
	obj := newObj(vm)
	if r := vm.CopyByFrame(CopyValues, obj, []value.Value{src}, nil); r.Threw || len(vm.OwnPropertyKeys(obj.Obj)) != 0 {
		t.Errorf("object target %v", r)
	}
}

func TestListItem(t *testing.T) {
	vm := NewVM()
	arr := newArr(vm, num(1))
	if v, ok := vm.listItem(arr, 0); !ok || v != num(1) {
		t.Error("item 0")
	}
	for _, c := range []struct {
		list value.Value
		i    int
	}{{arr, 1}, {arr, -1}, {num(1), 0}, {newObj(vm), 0}, {value.ObjVal(NoObject), 0}} {
		if _, ok := vm.listItem(c.list, c.i); ok {
			t.Errorf("listItem(%v, %d)", c.list, c.i)
		}
	}
}

// ---------------------------------------------------------------------------
// Own properties
// ---------------------------------------------------------------------------

func TestOwnSlotOfArray(t *testing.T) {
	vm := NewVM()
	arr := newArr(vm, num(1), value.Uninit(), num(3))
	id := arr.Obj
	if s, ok := vm.OwnSlotOf(id, atom(vm, "0")); !ok || s.Value != num(1) || !s.Writable || !s.Enumerable || !s.Configurable {
		t.Errorf("element %+v %v", s, ok)
	}
	if _, ok := vm.OwnSlotOf(id, atom(vm, "1")); ok {
		t.Error("hole")
	}
	if _, ok := vm.OwnSlotOf(id, atom(vm, "7")); ok {
		t.Error("past the end")
	}
	if s, ok := vm.OwnSlotOf(id, vm.Names.Length); !ok || s.Value != num(3) || !s.Writable || s.Enumerable || s.Configurable {
		t.Errorf("length %+v", s)
	}
	vm.Heap[id].Flags |= object.FlagSealed
	if s, _ := vm.OwnSlotOf(id, atom(vm, "0")); !s.Writable || s.Configurable {
		t.Errorf("sealed %+v", s)
	}
	vm.Heap[id].Flags |= object.FlagFrozen
	if s, _ := vm.OwnSlotOf(id, atom(vm, "0")); s.Writable || s.Configurable {
		t.Errorf("frozen %+v", s)
	}
	if s, _ := vm.OwnSlotOf(id, vm.Names.Length); s.Writable {
		t.Error("frozen length writable")
	}
	// A sparse array's far elements and length are own properties.
	sparse := newArr(vm, num(1))
	vm.Heap[sparse.Obj].Flags |= object.FlagSparse
	vm.Heap[sparse.Obj].Props.PushNew(vm.Names.Length, num(100), object.FlagWritable)
	vm.Heap[sparse.Obj].Props.PushNew(atom(vm, "50"), num(5), object.FlagDefault)
	if s, ok := vm.OwnSlotOf(sparse.Obj, atom(vm, "50")); !ok || s.Value != num(5) {
		t.Errorf("far element %+v %v", s, ok)
	}
	if s, ok := vm.OwnSlotOf(sparse.Obj, vm.Names.Length); !ok || s.Value != num(100) {
		t.Errorf("sparse length %+v", s)
	}
	if _, ok := vm.OwnSlotOf(sparse.Obj, atom(vm, "60")); ok {
		t.Error("sparse missing")
	}
}

func TestOwnSlotOfOthers(t *testing.T) {
	vm := NewVM()
	args := vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindArguments{Items: []value.Value{num(1), value.Uninit()}}))
	if s, ok := vm.OwnSlotOf(args, atom(vm, "0")); !ok || s.Value != num(1) || !s.Writable || !s.Configurable {
		t.Errorf("argument %+v", s)
	}
	if _, ok := vm.OwnSlotOf(args, atom(vm, "1")); ok {
		t.Error("deleted argument")
	}
	vm.Heap[args].Flags |= object.FlagFrozen
	if s, _ := vm.OwnSlotOf(args, atom(vm, "0")); s.Writable || s.Configurable {
		t.Errorf("frozen argument %+v", s)
	}

	f := fn(vm, "named", nil)
	if s, ok := vm.OwnSlotOf(f.Obj, vm.Names.Name); !ok || textOf(vm, s.Value) != "named" || s.Writable || s.Enumerable || !s.Configurable {
		t.Errorf("name %+v", s)
	}
	if s, ok := vm.OwnSlotOf(f.Obj, vm.Names.Length); !ok || s.Value != num(0) {
		t.Errorf("length %+v", s)
	}
	vm.Heap[f.Obj].Flags |= object.FlagNameDeleted
	if _, ok := vm.OwnSlotOf(f.Obj, vm.Names.Name); ok {
		t.Error("deleted name")
	}

	// A built-in accessor becomes its companions on first description.
	proto := vm.Realm.SymbolProto
	s, ok := vm.OwnSlotOf(proto, vm.Names.Description)
	if !ok || !s.Accessor || !vm.IsCompanion(s.Get) || !vm.IsCompanion(s.Set) || s.Enumerable || !s.Configurable {
		t.Fatalf("built-in accessor %+v", s)
	}
	again, _ := vm.OwnSlotOf(proto, vm.Names.Description)
	if again.Get != s.Get {
		t.Error("companions made twice")
	}
	sym := value.SymVal(vm.Strings.Alloc("d"))
	if r := vm.Get(sym, vm.Names.Description); textOf(vm, r.Value) != "d" {
		t.Errorf("description after companions %v", r)
	}

	// An error's pending stack is completed first.
	e := vm.ErrorVal("Error", "msg")
	vm.Heap[e.Obj].Props.PushNew(vm.Names.Stack, str(vm, "    at f"), object.FlagPendingStack|object.FlagHidden)
	if s, ok := vm.OwnSlotOf(e.Obj, vm.Names.Stack); !ok || textOf(vm, s.Value) != "Error: msg\n    at f" {
		t.Errorf("stack %+v", s)
	}

	// Ordinary properties: data and accessors, with their attributes.
	o := newObj(vm, kv{"a", num(1)})
	vm.Heap[o.Obj].Props.PushNew(atom(vm, "fixed"), num(2), object.FlagFixed)
	getter(vm, o, "g", num(3))
	if s, _ := vm.OwnSlotOf(o.Obj, atom(vm, "a")); !s.Writable || !s.Enumerable || !s.Configurable {
		t.Errorf("a %+v", s)
	}
	if s, _ := vm.OwnSlotOf(o.Obj, atom(vm, "fixed")); s.Writable || s.Enumerable || s.Configurable {
		t.Errorf("fixed %+v", s)
	}
	if s, _ := vm.OwnSlotOf(o.Obj, atom(vm, "g")); !s.Accessor || s.Get.Kind != value.KindObj || s.Set.Kind != value.KindUndef {
		t.Errorf("g %+v", s)
	}
	vm.Heap[o.Obj].Flags |= object.FlagFrozen
	if s, _ := vm.OwnSlotOf(o.Obj, atom(vm, "a")); s.Writable || s.Configurable {
		t.Errorf("frozen a %+v", s)
	}
}

func TestOwnPropertyKeys(t *testing.T) {
	vm := NewVM()
	arr := newArr(vm, num(1), value.Uninit(), num(3))
	vm.Heap[arr.Obj].Props.PushNew(atom(vm, "x"), num(1), object.FlagDefault)
	vm.Heap[arr.Obj].Props.PushNew(object.SymIterator, num(1), object.FlagDefault)
	if got := keyTexts(vm, vm.OwnPropertyKeys(arr.Obj)); got != "0,2,length,x,@0" {
		t.Errorf("array %s", got)
	}
	// A sparse array's length property is listed once, after its elements.
	sparse := newArr(vm, num(1))
	vm.Heap[sparse.Obj].Flags |= object.FlagSparse
	vm.Heap[sparse.Obj].Props.PushNew(vm.Names.Length, num(100), object.FlagWritable)
	vm.Heap[sparse.Obj].Props.PushNew(atom(vm, "50"), num(5), object.FlagDefault)
	vm.Heap[sparse.Obj].Props.PushNew(atom(vm, "10"), num(5), object.FlagDefault)
	if got := keyTexts(vm, vm.OwnPropertyKeys(sparse.Obj)); got != "0,10,50,length" {
		t.Errorf("sparse %s", got)
	}

	f := fn(vm, "f", nil)
	for _, k := range []string{"b", "2", "1"} {
		vm.Heap[f.Obj].Props.PushNew(atom(vm, k), num(1), object.FlagDefault)
	}
	vm.Heap[f.Obj].Props.PushNew(object.SymAsyncIterator, num(1), object.FlagDefault)
	if got := keyTexts(vm, vm.OwnPropertyKeys(f.Obj)); got != "1,2,length,name,b,@1" {
		t.Errorf("function %s", got)
	}
	vm.Heap[f.Obj].Flags |= object.FlagLengthDeleted
	if got := keyTexts(vm, vm.OwnPropertyKeys(f.Obj)); got != "1,2,name,b,@1" {
		t.Errorf("deleted length %s", got)
	}
	// An own name property keeps its place among the leading keys.
	vm.Heap[f.Obj].Flags |= object.FlagNameDeleted
	vm.Heap[f.Obj].Props.PushNew(vm.Names.Name, str(vm, "own"), object.FlagHidden)
	if got := keyTexts(vm, vm.OwnPropertyKeys(f.Obj)); got != "1,2,name,b,@1" {
		t.Errorf("own name %s", got)
	}

	args := vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindArguments{Items: []value.Value{num(1), value.Uninit(), num(2)}}))
	if got := keyTexts(vm, vm.OwnPropertyKeys(args)); got != "0,2" {
		t.Errorf("arguments %s", got)
	}
}

// ---------------------------------------------------------------------------
// Descriptors
// ---------------------------------------------------------------------------

func TestToPropertyDescriptor(t *testing.T) {
	vm := NewVM()
	g := fn(vm, "g", nil)
	d, err := vm.ToPropertyDescriptor(newObj(vm, kv{"enumerable", num(1)}, kv{"configurable", num(0)}, kv{"value", num(5)}, kv{"writable", str(vm, "y")}))
	if err != nil || !*d.Enumerable || *d.Configurable || *d.Value != num(5) || !*d.Writable || d.Get != nil || d.Set != nil {
		t.Errorf("data %+v %v", d, err)
	}
	d, err = vm.ToPropertyDescriptor(newObj(vm, kv{"get", g}, kv{"set", value.Undef()}))
	if err != nil || *d.Get != g || d.Set.Kind != value.KindUndef || d.Value != nil {
		t.Errorf("accessor %+v %v", d, err)
	}
	// Fields are read through the chain.
	proto := vm.NewObject()
	vm.Define(proto, vm.Names.Enumerable, value.BoolVal(true))
	child := value.ObjVal(vm.newOrdinary(proto))
	if d, err := vm.ToPropertyDescriptor(child); err != nil || d.Enumerable == nil || !*d.Enumerable {
		t.Errorf("inherited %+v %v", d, err)
	}

	errs := []struct {
		desc value.Value
		want string
	}{
		{num(1), "Property description must be an object: a number"},
		{value.Undef(), "Property description must be an object: undefined"},
		{value.ObjVal(vm.Alloc(object.NewObj(nil, &object.KindNamespace{Path: object.NsPath{Parent: object.NsPathRoot}}))), "Property description must be an object: a namespace reference"},
		{newObj(vm, kv{"get", num(1)}), "Getter must be a function: a number"},
		{newObj(vm, kv{"set", newObj(vm)}), "Setter must be a function: a data object"},
		{newObj(vm, kv{"get", g}, kv{"value", num(1)}), descriptorBothMessage},
		{newObj(vm, kv{"set", g}, kv{"writable", value.BoolVal(false)}), descriptorBothMessage},
	}
	for _, c := range errs {
		_, err := vm.ToPropertyDescriptor(c.desc)
		if got := mustErrText(t, vm, err); got != "TypeError: "+c.want {
			t.Errorf("got %q want %q", got, c.want)
		}
	}
	// A namespace path below a global is callable, yet no getter.
	ns := value.ObjVal(vm.Alloc(object.NewObj(nil, &object.KindNamespace{Path: object.NsPath{Parent: 0, Name: atom(vm, "f")}})))
	if _, err := vm.ToPropertyDescriptor(newObj(vm, kv{"get", ns})); err == nil {
		t.Error("namespace getter accepted")
	}
	// A built-in accessor field that refuses the descriptor fails it.
	refusing := vm.NewObject()
	vm.DefineBuiltinAccessor(refusing, vm.Names.Value)
	if _, err := vm.ToPropertyDescriptor(value.ObjVal(refusing)); err == nil || !strings.Contains(errText(vm, err), "incompatible receiver") {
		t.Errorf("refused field %v", err)
	}
}

func TestDescriptorObject(t *testing.T) {
	vm := NewVM()
	if vm.DescriptorObject(OwnSlot{}, false).Kind != value.KindUndef {
		t.Error("missing")
	}
	o := newObj(vm, kv{"a", num(1)})
	getter(vm, o, "g", num(2))
	d := vm.GetOwnPropertyDescriptor(o.Obj, atom(vm, "a"))
	if keyTexts(vm, vm.OwnPropertyKeys(d.Obj)) != "value,writable,enumerable,configurable" {
		t.Errorf("data keys %s", keyTexts(vm, vm.OwnPropertyKeys(d.Obj)))
	}
	if vm.GetObj(d.Obj, vm.Names.Value) != num(1) || vm.GetObj(d.Obj, vm.Names.Writable) != value.BoolVal(true) {
		t.Error("data fields")
	}
	d = vm.GetOwnPropertyDescriptor(o.Obj, atom(vm, "g"))
	if keyTexts(vm, vm.OwnPropertyKeys(d.Obj)) != "get,set,enumerable,configurable" {
		t.Errorf("accessor keys %s", keyTexts(vm, vm.OwnPropertyKeys(d.Obj)))
	}
	if vm.GetOwnPropertyDescriptor(o.Obj, atom(vm, "none")).Kind != value.KindUndef {
		t.Error("absent")
	}
}

func TestDefineProperty(t *testing.T) {
	vm := NewVM()
	o := newObj(vm)
	key := atom(vm, "x")
	if err := vm.DefineProperty(o.Obj, key, Descriptor{Value: vp(num(1))}); err != nil {
		t.Fatal(errText(vm, err))
	}
	if s, _ := vm.OwnSlotOf(o.Obj, key); s.Value != num(1) || s.Writable || s.Enumerable || s.Configurable {
		t.Errorf("defaults %+v", s)
	}
	if got := mustErrText(t, vm, vm.DefineProperty(o.Obj, key, Descriptor{Value: vp(num(2))})); got != "TypeError: Cannot redefine property: x" {
		t.Errorf("redefine %q", got)
	}
	// The same value on a fixed property is allowed.
	if err := vm.DefineProperty(o.Obj, key, Descriptor{Value: vp(num(1)), Writable: bp(false)}); err != nil {
		t.Errorf("same value %v", errText(vm, err))
	}
	vm.Heap[o.Obj].Flags |= object.FlagNonExtensible
	if got := mustErrText(t, vm, vm.DefineProperty(o.Obj, atom(vm, "y"), Descriptor{Value: vp(num(1))})); got != "TypeError: Cannot define property y, object is not extensible" {
		t.Errorf("non-extensible %q", got)
	}
	if got := mustErrText(t, vm, vm.DefineProperty(o.Obj, key, Descriptor{Configurable: bp(true)})); got != "TypeError: Cannot redefine property: x" {
		t.Errorf("non-extensible redefine %q", got)
	}

	// A value that would make the container reach itself is refused.
	self := newObj(vm)
	if got := mustErrText(t, vm, vm.DefineProperty(self.Obj, key, Descriptor{Value: vp(self)})); got != "TypeError: Object assignment result contains a circular value." {
		t.Errorf("circular object %q", got)
	}
	arr := newArr(vm)
	holder := newObj(vm, kv{"arr", arr})
	if got := mustErrText(t, vm, vm.DefineProperty(arr.Obj, atom(vm, "0"), Descriptor{Value: vp(holder)})); got != "TypeError: Array assignment result contains a circular value." {
		t.Errorf("circular array %q", got)
	}
	if err := vm.DefineProperty(self.Obj, key, Descriptor{Value: vp(newObj(vm))}); err != nil {
		t.Errorf("acyclic object %v", errText(vm, err))
	}
	// An element whose attributes the array cannot hold is a TypeError.
	if err := vm.DefineProperty(arr.Obj, atom(vm, "0"), Descriptor{Value: vp(num(1))}); err == nil {
		t.Error("element with default attributes accepted")
	}
}

func TestCompatible(t *testing.T) {
	vm := NewVM()
	g, s := fn(vm, "g", nil), fn(vm, "s", nil)
	data := OwnSlot{Value: num(1)}
	writable := OwnSlot{Value: num(1), Writable: true}
	acc := OwnSlot{Accessor: true, Get: g, Set: s}
	cases := []struct {
		name    string
		current OwnSlot
		desc    Descriptor
		want    bool
	}{
		{"configurable", OwnSlot{Configurable: true}, Descriptor{Get: &g}, true},
		{"make configurable", data, Descriptor{Configurable: bp(true)}, false},
		{"keep configurable false", data, Descriptor{Configurable: bp(false)}, true},
		{"change enumerable", data, Descriptor{Enumerable: bp(true)}, false},
		{"same enumerable", data, Descriptor{Enumerable: bp(false)}, true},
		{"data to accessor", data, Descriptor{Get: &g}, false},
		{"writable anything", writable, Descriptor{Value: vp(num(2)), Writable: bp(false)}, true},
		{"make writable", data, Descriptor{Writable: bp(true)}, false},
		{"other value", data, Descriptor{Value: vp(num(2))}, false},
		{"same value", data, Descriptor{Value: vp(num(1))}, true},
		{"accessor to data", acc, Descriptor{Value: vp(num(1))}, false},
		{"same halves", acc, Descriptor{Get: &g, Set: &s}, true},
		{"other getter", acc, Descriptor{Get: &s}, false},
		{"other setter", acc, Descriptor{Set: &g}, false},
		{"empty", acc, Descriptor{}, true},
	}
	for _, c := range cases {
		if got := vm.compatible(c.current, c.desc); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestApplied(t *testing.T) {
	vm := NewVM()
	g, s := fn(vm, "g", nil), fn(vm, "s", nil)
	if got := vm.applied(nil, Descriptor{Get: &g, Enumerable: bp(true)}); !got.Accessor || got.Get != g || got.Set.Kind != value.KindUndef || !got.Enumerable || got.Configurable {
		t.Errorf("new accessor %+v", got)
	}
	if got := vm.applied(nil, Descriptor{}); got.Accessor || got.Value.Kind != value.KindUndef || got.Writable {
		t.Errorf("new data %+v", got)
	}
	data := OwnSlot{Value: num(1), Writable: true, Enumerable: true, Configurable: true}
	// Data to accessor keeps only the attributes.
	if got := vm.applied(&data, Descriptor{Set: &s}); !got.Accessor || got.Set != s || got.Get.Kind != value.KindUndef || !got.Enumerable || !got.Configurable {
		t.Errorf("data to accessor %+v", got)
	}
	acc := OwnSlot{Accessor: true, Get: g, Set: s, Enumerable: false, Configurable: true}
	// Accessor to data: the value, and writable false unless given.
	if got := vm.applied(&acc, Descriptor{Value: vp(num(2))}); got.Accessor || got.Value != num(2) || got.Writable || got.Enumerable {
		t.Errorf("accessor to data %+v", got)
	}
	// Merges keep what the descriptor leaves out.
	if got := vm.applied(&acc, Descriptor{Get: &s, Configurable: bp(false)}); !got.Accessor || got.Get != s || got.Set != s || got.Configurable {
		t.Errorf("accessor merge %+v", got)
	}
	if got := vm.applied(&data, Descriptor{Writable: bp(false)}); got.Value != num(1) || got.Writable || !got.Enumerable {
		t.Errorf("data merge %+v", got)
	}
}

func TestDefineOwnPropertyTransitions(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"x", num(1)})
	key := atom(vm, "x")
	g := constFn(vm, num(2))
	// Data to a program accessor marks the object.
	if ok, err := vm.DefineOwnProperty(o.Obj, key, Descriptor{Get: &g}); !ok || err != nil {
		t.Fatalf("to accessor %v %v", ok, err)
	}
	if vm.Heap[o.Obj].Flags&object.FlagAccessors == 0 || !vm.HasProgramGetter(o.Obj, key) {
		t.Error("program accessor not marked")
	}
	if s, _ := vm.OwnSlotOf(o.Obj, key); !s.Accessor || !s.Enumerable || !s.Configurable {
		t.Errorf("accessor attributes %+v", s)
	}
	// Back to data.
	if ok, _ := vm.DefineOwnProperty(o.Obj, key, Descriptor{Value: vp(num(3)), Writable: bp(true)}); !ok {
		t.Fatal("to data")
	}
	if s, _ := vm.OwnSlotOf(o.Obj, key); s.Accessor || s.Value != num(3) || !s.Writable {
		t.Errorf("data %+v", s)
	}
	// A companion accessor does not mark the object as having program
	// accessors.
	plain := vm.NewObject()
	get, set := vm.NewCompanions(vm.Names.Size)
	vm.DefineOwnProperty(plain, vm.Names.Size, Descriptor{Get: &get, Set: &set})
	if vm.Heap[plain].Flags&object.FlagAccessors != 0 {
		t.Error("companion marked the object")
	}
	// A non-configurable property refuses a change, answering false.
	vm.DefineOwnProperty(o.Obj, key, Descriptor{Configurable: bp(false), Writable: bp(false)})
	if ok, err := vm.DefineOwnProperty(o.Obj, key, Descriptor{Value: vp(num(4))}); ok || err != nil {
		t.Errorf("fixed %v %v", ok, err)
	}
	// A non-extensible object refuses new properties.
	vm.Heap[o.Obj].Flags |= object.FlagNonExtensible
	if ok, err := vm.DefineOwnProperty(o.Obj, atom(vm, "new"), Descriptor{Value: vp(num(1))}); ok || err != nil {
		t.Errorf("non-extensible %v %v", ok, err)
	}
	// A frozen object's properties are all fixed.
	frozen := newObj(vm, kv{"a", num(1)})
	vm.Heap[frozen.Obj].Flags |= object.FlagFrozen | object.FlagNonExtensible
	if ok, _ := vm.DefineOwnProperty(frozen.Obj, atom(vm, "a"), Descriptor{Value: vp(num(2))}); ok {
		t.Error("frozen changed")
	}
	if ok, _ := vm.DefineOwnProperty(frozen.Obj, atom(vm, "a"), Descriptor{Value: vp(num(1))}); !ok {
		t.Error("frozen same value refused")
	}
}

func TestDefineOwnPropertyArguments(t *testing.T) {
	vm := NewVM()
	k := &object.KindArguments{Items: []value.Value{num(1), num(2)}}
	args := vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, k))
	// Plain data stays an argument.
	if ok, _ := vm.DefineOwnProperty(args, atom(vm, "0"), Descriptor{Value: vp(num(9))}); !ok || k.Items[0] != num(9) {
		t.Errorf("plain %v", k.Items)
	}
	if _, ok := vm.Heap[args].Props.Find(atom(vm, "0")); ok {
		t.Error("plain argument moved")
	}
	// Other attributes make it an ordinary property.
	if ok, _ := vm.DefineOwnProperty(args, atom(vm, "1"), Descriptor{Enumerable: bp(false)}); !ok || k.Items[1].Kind != value.KindUninit {
		t.Errorf("moved %v", k.Items)
	}
	if s, ok := vm.OwnSlotOf(args, atom(vm, "1")); !ok || s.Value != num(2) || s.Enumerable || !s.Writable {
		t.Errorf("moved slot %+v", s)
	}
	// A key past the arguments is an ordinary property.
	if ok, _ := vm.DefineOwnProperty(args, atom(vm, "5"), Descriptor{Value: vp(num(5))}); !ok {
		t.Error("past the end")
	}
	if v, _ := vm.Heap[args].Props.Get(atom(vm, "5")); v != num(5) {
		t.Errorf("past the end value %v", v)
	}
}

func TestDefineOwnPropertyArrayElements(t *testing.T) {
	vm := NewVM()
	arr := newArr(vm, num(1))
	items := func() []value.Value { return vm.Heap[arr.Obj].Kind.(*object.KindArray).Items }
	shared := Descriptor{Writable: bp(true), Enumerable: bp(true), Configurable: bp(true)}
	g := fn(vm, "g", nil)

	_, err := vm.DefineOwnProperty(arr.Obj, atom(vm, "0"), Descriptor{Get: &g})
	if got := mustErrText(t, vm, err); got != "TypeError: "+elementAccessorMessage {
		t.Errorf("accessor %q", got)
	}
	_, err = vm.DefineOwnProperty(arr.Obj, atom(vm, "0"), Descriptor{Enumerable: bp(false)})
	if got := mustErrText(t, vm, err); got != "TypeError: "+elementAttributesMessage {
		t.Errorf("attributes %q", got)
	}
	// An existing element keeps its attributes and, without a value, its
	// value.
	if ok, err := vm.DefineOwnProperty(arr.Obj, atom(vm, "0"), Descriptor{}); !ok || err != nil || items()[0] != num(1) {
		t.Errorf("unchanged %v %v %v", ok, err, items())
	}
	if ok, _ := vm.DefineOwnProperty(arr.Obj, atom(vm, "0"), Descriptor{Value: vp(num(5))}); !ok || items()[0] != num(5) {
		t.Errorf("value %v", items())
	}
	// A new element needs the shared attributes.
	if _, err := vm.DefineOwnProperty(arr.Obj, atom(vm, "2"), Descriptor{Value: vp(num(3))}); err == nil {
		t.Error("new element with default attributes")
	}
	d := shared
	d.Value = vp(num(3))
	if ok, err := vm.DefineOwnProperty(arr.Obj, atom(vm, "2"), d); !ok || err != nil || len(items()) != 3 || items()[2] != num(3) || items()[1].Kind != value.KindUninit {
		t.Errorf("new element %v %v %v", ok, err, items())
	}
	// Without a value a new element is undefined.
	if ok, _ := vm.DefineOwnProperty(arr.Obj, atom(vm, "3"), shared); !ok || items()[3].Kind != value.KindUndef {
		t.Errorf("new undefined %v", items())
	}
	// A frozen array's elements are read-only and fixed.
	frozen := newArr(vm, num(1))
	vm.Heap[frozen.Obj].Flags |= object.FlagFrozen
	if ok, err := vm.DefineOwnProperty(frozen.Obj, atom(vm, "0"), Descriptor{Value: vp(num(1))}); !ok || err != nil {
		t.Errorf("frozen same %v %v", ok, err)
	}
	if ok, err := vm.DefineOwnProperty(frozen.Obj, atom(vm, "0"), Descriptor{Value: vp(num(2))}); ok || err != nil {
		t.Errorf("frozen change %v %v", ok, err)
	}
}

func TestDefineOwnPropertyArrayLength(t *testing.T) {
	vm := NewVM()
	arr := newArr(vm, num(1), num(2), num(3))
	length := vm.Names.Length
	items := func() []value.Value { return vm.Heap[arr.Obj].Kind.(*object.KindArray).Items }
	g := fn(vm, "g", nil)

	refused := []Descriptor{
		{Get: &g},
		{Configurable: bp(true)},
		{Enumerable: bp(true)},
	}
	for i, d := range refused {
		if ok, err := vm.DefineOwnProperty(arr.Obj, length, d); ok || err != nil {
			t.Errorf("refused %d: %v %v", i, ok, err)
		}
	}
	_, err := vm.DefineOwnProperty(arr.Obj, length, Descriptor{Writable: bp(false)})
	if got := mustErrText(t, vm, err); got != "TypeError: "+readOnlyLengthMessage {
		t.Errorf("read-only %q", got)
	}
	if ok, err := vm.DefineOwnProperty(arr.Obj, length, Descriptor{Writable: bp(true)}); !ok || err != nil {
		t.Errorf("no value %v %v", ok, err)
	}
	if ok, _ := vm.DefineOwnProperty(arr.Obj, length, Descriptor{Value: vp(num(3))}); !ok || len(items()) != 3 {
		t.Error("same length")
	}
	lengths := []struct {
		v    value.Value
		want int
	}{
		{num(2), 2},
		{value.BoolVal(true), 1},
		{value.BoolVal(false), 0},
		{str(vm, "4"), 4},
		{value.Null(), 0},
		{newArr(vm, num(2)), 2},
	}
	for _, c := range lengths {
		if ok, err := vm.DefineOwnProperty(arr.Obj, length, Descriptor{Value: &c.v}); !ok || err != nil || len(items()) != c.want {
			t.Errorf("length %v: %v %v %d", c.v, ok, err, len(items()))
		}
	}
	bad := []value.Value{value.Undef(), value.SymVal(object.SymIterator), vm.AllocBigInt(bigOf(1)), num(-1), num(1.5)}
	for _, v := range bad {
		if _, err := vm.DefineOwnProperty(arr.Obj, length, Descriptor{Value: &v}); err == nil {
			t.Errorf("length %v accepted", v)
		}
	}
	// A frozen array's length may be made read-only but not changed.
	vm.Heap[arr.Obj].Flags |= object.FlagFrozen
	n := float64(len(items()))
	if ok, err := vm.DefineOwnProperty(arr.Obj, length, Descriptor{Writable: bp(false), Value: vp(num(n))}); !ok || err != nil {
		t.Errorf("frozen same %v %v", ok, err)
	}
	if ok, err := vm.DefineOwnProperty(arr.Obj, length, Descriptor{Value: vp(num(n + 1))}); ok || err != nil {
		t.Errorf("frozen change %v %v", ok, err)
	}
	// A sparse array's length is an ordinary property.
	sparse := newArr(vm)
	vm.Heap[sparse.Obj].Flags |= object.FlagSparse
	vm.Heap[sparse.Obj].Props.PushNew(length, num(100), object.FlagWritable)
	if ok, err := vm.DefineOwnProperty(sparse.Obj, length, Descriptor{Value: vp(num(200))}); !ok || err != nil || vm.ArrayLen(sparse.Obj) != 200 {
		t.Errorf("sparse %v %v %d", ok, err, vm.ArrayLen(sparse.Obj))
	}
}

func TestLengthNumber(t *testing.T) {
	vm := NewVM()
	sym := value.SymVal(object.SymIterator)
	if _, err := vm.lengthNumber(sym); err == nil {
		t.Error("symbol")
	}
	// An object whose string conversion fails fails the length.
	if _, err := vm.lengthNumber(newArr(vm, sym)); err == nil {
		t.Error("array of a symbol")
	}
	if n, err := vm.lengthNumber(value.Uninit()); err != nil || n == n {
		t.Errorf("uninit %v %v", n, err)
	}
	if !slices.Contains([]float64{7}, func() float64 { n, _ := vm.lengthNumber(str(vm, " 7 ")); return n }()) {
		t.Error("string with spaces")
	}
}

// TestAccessorsEdgeBranches covers descriptor getters, defineLength rejections, and getter-to-setter copies.
func TestAccessorsEdgeBranches(t *testing.T) {
	vm := NewVM()

	// ToPropertyDescriptor under WithReads serves a pre-read program getter value.
	descObj := vm.NewObject()
	getter := fn(vm, "get", func(_ *VM, _ value.Value, _ []value.Value, _ value.Id) Result {
		return OkResult(num(42))
	})
	vm.DefineAccessorHalf(descObj, vm.Names.Value, false, getter, true)
	vm.Reads.Table = []ReadEntry{{Receiver: value.ObjVal(descObj), Key: vm.Names.Value, Value: num(42)}}
	var d Descriptor
	out := vm.WithReads(func(vm *VM) (value.Value, error) {
		var err error
		d, err = vm.ToPropertyDescriptor(value.ObjVal(descObj))
		return value.Undef(), err
	})
	if out.Err != nil || !out.Done() {
		t.Fatalf("ToPropertyDescriptor WithReads failed: err=%v missing=%+v", out.Err, out.Missing)
	}
	if d.Value == nil || d.Value.Kind != value.KindNum || d.Value.Num != 42 {
		t.Fatalf("expected descriptor value 42, got %+v", d.Value)
	}

	// defineLength rejects accessor, configurable, enumerable, and frozen length changes.
	arr := newArr(vm, num(1), num(2))
	if ok, err := vm.defineLength(arr.Obj, Descriptor{Get: vp(getter)}); ok || err != nil {
		t.Fatalf("defineLength accessor: ok=%v err=%v", ok, err)
	}
	if ok, err := vm.defineLength(arr.Obj, Descriptor{Configurable: bp(true)}); ok || err != nil {
		t.Fatalf("defineLength configurable: ok=%v err=%v", ok, err)
	}
	if ok, err := vm.defineLength(arr.Obj, Descriptor{Enumerable: bp(true)}); ok || err != nil {
		t.Fatalf("defineLength enumerable: ok=%v err=%v", ok, err)
	}
	vm.Heap[arr.Obj].Flags |= object.FlagFrozen
	if ok, err := vm.defineLength(arr.Obj, Descriptor{Value: vp(num(5))}); ok || err != nil {
		t.Fatalf("defineLength frozen: ok=%v err=%v", ok, err)
	}

	// CopyByFrame (CopyAssign) where source has a getter AND target has a setter.
	src := vm.NewObject()
	key := atom(vm, "x")
	vm.DefineAccessorHalf(src, key, false, getter, true)
	dst := vm.NewObject()
	var gotSet value.Value
	setter := fn(vm, "set", func(_ *VM, _ value.Value, args []value.Value, _ value.Id) Result {
		gotSet = Arg(args, 0)
		return OkResult(value.Undef())
	})
	vm.DefineAccessorHalf(dst, key, true, setter, true)

	r := vm.CopyByFrame(CopyAssign, value.ObjVal(dst), []value.Value{value.ObjVal(src)}, nil)
	if r.Threw {
		t.Fatalf("CopyByFrame threw: %v", r.Value)
	}
	if gotSet.Kind != value.KindNum || gotSet.Num != 42 {
		t.Fatalf("expected setter to receive 42, got %+v", gotSet)
	}
}

// TestSymbolAccessorEnterGetterAndExoticHooks covers SymbolAccessor,
// EnterGetter, ExoticGet, KindNamespace, and KindBytes property operations.
func TestSymbolAccessorEnterGetterAndExoticHooks(t *testing.T) {
	vm := NewVM()

	// SymbolAccessor: direct SymbolProto, inherited, shadowed, unrelated key, unrelated object.
	desc := vm.Names.Description
	if !vm.SymbolAccessor(vm.Realm.SymbolProto, desc) {
		t.Fatal("SymbolProto should match SymbolAccessor")
	}
	child := vm.Alloc(object.NewObj(&vm.Realm.SymbolProto, &object.KindOrdinary{}))
	if !vm.SymbolAccessor(child, desc) {
		t.Fatal("child inheriting SymbolProto should match SymbolAccessor")
	}
	if vm.SymbolAccessor(child, atom(vm, "other")) {
		t.Fatal("unrelated key must not match SymbolAccessor")
	}
	vm.Define(child, desc, str(vm, "own"))
	if vm.SymbolAccessor(child, desc) {
		t.Fatal("shadowed description must not match SymbolAccessor")
	}
	plain := vm.NewObject()
	if vm.SymbolAccessor(plain, desc) {
		t.Fatal("plain object must not match SymbolAccessor")
	}

	// EnterGetter calls a program getter with the given receiver.
	getter := fn(vm, "g", func(_ *VM, this value.Value, _ []value.Value, _ value.Id) Result {
		return OkResult(this)
	})
	res := vm.EnterGetter(getter, value.ObjVal(plain))
	if res.Threw || res.Value != value.ObjVal(plain) {
		t.Fatalf("EnterGetter: got %+v", res)
	}

	// CompanionValue with ExoticGet hook.
	exoticKey := atom(vm, "source")
	vm.ExoticGet = func(_ *VM, id value.Id, k object.Atom) (value.Value, bool) {
		if id == plain && k == exoticKey {
			return num(7), true
		}
		return value.Uninit(), false
	}
	if got := vm.CompanionValue(value.ObjVal(plain), exoticKey); got.Kind != value.KindNum || got.Num != 7 {
		t.Fatalf("CompanionValue ExoticGet: got %+v", got)
	}

	// KindNamespace OwnPropertyKeys with and without hook.
	ns := vm.Alloc(object.NewObj(nil, &object.KindNamespace{}))
	if keys := vm.OwnPropertyKeys(ns); keys != nil {
		t.Fatalf("expected nil namespace keys without hook, got %v", keys)
	}
	aKey := atom(vm, "alpha")
	vm.NamespaceNames = func(_ *VM, id value.Id) []object.Atom {
		if id == ns {
			return []object.Atom{aKey}
		}
		return nil
	}
	if keys := vm.OwnPropertyKeys(ns); len(keys) != 1 || keys[0] != aKey {
		t.Fatalf("namespace keys: got %v", keys)
	}

	// KindBytes OwnSlotOf, OwnPropertyKeys, and DefineOwnProperty (defineByte).
	bv := vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindBytes{}))
	vm.BytesIndexLen = func(_ *VM, id value.Id) int {
		if id == bv {
			return 2
		}
		return 0
	}
	vm.Define(bv, atom(vm, "0"), num(10))
	vm.Define(bv, atom(vm, "1"), num(20))
	if slot, ok := vm.OwnSlotOf(bv, atom(vm, "0")); !ok || slot.Value.Num != 10 || !slot.Writable || !slot.Enumerable || !slot.Configurable {
		t.Fatalf("KindBytes OwnSlotOf: ok=%v slot=%+v", ok, slot)
	}
	bKeys := vm.OwnPropertyKeys(bv)
	if len(bKeys) < 2 || vm.KeyText(bKeys[0]) != "0" || vm.KeyText(bKeys[1]) != "1" {
		t.Fatalf("KindBytes OwnPropertyKeys: %v", bKeys)
	}
	if _, err := vm.DefineOwnProperty(bv, atom(vm, "0"), Descriptor{Get: vp(getter)}); err == nil {
		t.Fatal("defineByte should reject accessor descriptor")
	}
	if ok, err := vm.DefineOwnProperty(bv, atom(vm, "5"), Descriptor{Value: vp(num(1))}); ok || err != nil {
		t.Fatalf("defineByte out-of-range: ok=%v err=%v", ok, err)
	}
	if _, err := vm.DefineOwnProperty(bv, atom(vm, "0"), Descriptor{Writable: bp(false)}); err == nil {
		t.Fatal("defineByte should reject non-writable attribute")
	}
	if ok, err := vm.DefineOwnProperty(bv, atom(vm, "0"), Descriptor{Value: vp(num(99))}); !ok || err != nil {
		t.Fatalf("defineByte valid write: ok=%v err=%v", ok, err)
	}
	if got := vm.GetObj(bv, atom(vm, "0")); got.Kind != value.KindNum || got.Num != 99 {
		t.Fatalf("defineByte wrote %+v, want 99", got)
	}
}
