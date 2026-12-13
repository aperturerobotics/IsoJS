package core

import (
	"encoding/binary"
	"errors"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// newVM returns a freshly set-up scratch VM.
func newVM(t *testing.T) *VM {
	t.Helper()
	vm := NewScratchVM()
	vm.Setup()
	return vm
}

// str interns text and returns it as a string Value.
func str(vm *VM, text string) Value { return StrValue(vm.Atoms.InternStr(text)) }

// thrownMessage extracts the message property of a thrown error object.
func thrownMessage(t *testing.T, vm *VM, err error) string {
	t.Helper()
	var thrown *ThrownError
	if !errors.As(err, &thrown) {
		t.Fatalf("expected *ThrownError, got %T (%v)", err, err)
	}
	return errorMessage(t, vm, thrown.Value)
}

// errorMessage reads the message property of an error Value.
func errorMessage(t *testing.T, vm *VM, v Value) string {
	t.Helper()
	if v.Kind != KindObj {
		t.Fatalf("expected error object, got kind %d", v.Kind)
	}
	msg := vm.GetObj(v.ObjID, vm.Names.Message)
	if msg.Kind != KindStr {
		t.Fatalf("error has no string message")
	}
	return vm.Text(msg.Str)
}

// errorName reads the name property of an error Value.
func errorName(vm *VM, v Value) string {
	return vm.Text(vm.GetObj(v.ObjID, vm.Names.Name).Str)
}

// protoOf returns the prototype ID of obj, failing when absent.
func protoOf(t *testing.T, vm *VM, id ID) ID {
	t.Helper()
	p := vm.Heap.Get(id).Proto
	if p == nil {
		t.Fatalf("object %d has no prototype", id)
	}
	return *p
}

// bytesObj allocates an ObjBytes value with the given payload.
func bytesObj(vm *VM, data *BytesData) Value {
	obj := NewObj(nil, ObjBytes)
	obj.Bytes = data
	return ObjValue(vm.Alloc(obj))
}

// kindObj allocates an object of the given kind inheriting Object.prototype.
func kindObj(vm *VM, kind ObjKind) Value {
	proto := vm.Realm.ObjectProto
	return ObjValue(vm.Alloc(NewObj(&proto, kind)))
}

// arrayOf allocates an array holding items.
func arrayOf(vm *VM, items ...Value) Value {
	proto := vm.Realm.ArrayProto
	obj := NewObj(&proto, ObjArray)
	obj.Elements = items
	return ObjValue(vm.Alloc(obj))
}

// errorObj allocates an error object with optional name/message properties.
func errorObj(vm *VM, name, message *Value) Value {
	ep := vm.Realm.ErrorProto
	id := vm.Alloc(NewObj(&ep, ObjError))
	if name != nil {
		vm.Heap.Get(id).Props.Insert(vm.Names.Name, *name, HiddenFlags)
	}
	if message != nil {
		vm.Heap.Get(id).Props.Insert(vm.Names.Message, *message, HiddenFlags)
	}
	return ObjValue(id)
}

func ptr(v Value) *Value { return &v }

func noopNative(_ *VM, _ Value, _ []Value, _ ID) (Value, error) { return UndefValue(), nil }

// ---------------------------------------------------------------------------
// Setup and prototype hierarchy
// ---------------------------------------------------------------------------

func TestSetupPrototypeHierarchy(t *testing.T) {
	vm := newVM(t)
	r := vm.Realm

	if vm.Heap.Get(r.ObjectProto).Proto != nil {
		t.Fatal("Object.prototype must have a null prototype")
	}
	fp := vm.Heap.Get(r.FunctionProto)
	if fp.Kind != ObjNative || fp.Native == nil || fp.Native.Ctor || fp.Native.Length != 0 {
		t.Fatalf("Function.prototype must be a non-constructor native, got %+v", fp)
	}
	if vm.Atoms.Text(fp.Native.Name) != "" {
		t.Fatalf("Function.prototype name = %q", vm.Atoms.Text(fp.Native.Name))
	}
	if vm.Heap.Get(r.ArrayProto).Kind != ObjArray {
		t.Fatal("Array.prototype must be an array")
	}

	// Every ordinary prototype inherits Object.prototype.
	for name, id := range map[string]ID{
		"Function": r.FunctionProto, "Array": r.ArrayProto, "String": r.StringProto,
		"Number": r.NumberProto, "Boolean": r.BooleanProto, "Symbol": r.SymbolProto,
		"Error": r.ErrorProto, "Promise": r.PromiseProto, "Map": r.MapProto,
		"Set": r.SetProto, "Iterator": r.IterProto,
	} {
		if got := protoOf(t, vm, id); got != r.ObjectProto {
			t.Errorf("%s.prototype parent = %d, want Object.prototype", name, got)
		}
	}
	// Error subclasses inherit Error.prototype.
	for name, id := range map[string]ID{
		"TypeError": r.TypeErrorProto, "RangeError": r.RangeErrorProto,
		"SyntaxError": r.SyntaxErrorProto, "ReferenceError": r.ReferenceErrorProto,
		"AggregateError": r.AggregateErrorProto,
	} {
		if got := protoOf(t, vm, id); got != r.ErrorProto {
			t.Errorf("%s.prototype parent = %d, want Error.prototype", name, got)
		}
	}
	if protoOf(t, vm, r.GeneratorProto) != r.IterProto {
		t.Error("GeneratorPrototype must inherit Iterator.prototype")
	}
	if protoOf(t, vm, r.GeneratorFunctionProto) != r.FunctionProto {
		t.Error("GeneratorFunction.prototype must inherit Function.prototype")
	}

	// GeneratorPrototype.constructor is GeneratorFunction.prototype and read-only.
	entry, ok := vm.Heap.Get(r.GeneratorProto).Props.GetEntry(vm.Names.Constructor)
	if !ok || entry.Value.Kind != KindObj || entry.Value.ObjID != r.GeneratorFunctionProto {
		t.Fatalf("GeneratorProto.constructor = %+v", entry)
	}
	if entry.Flags != FixedFlags {
		t.Fatalf("GeneratorProto.constructor flags = %d, want FixedFlags", entry.Flags)
	}

	// argumentsValues helper is a native inheriting Function.prototype.
	av := vm.Heap.Get(r.ArgumentsValues)
	if av.Kind != ObjNative || vm.Atoms.Text(av.Native.Name) != "argumentsValues" {
		t.Fatalf("ArgumentsValues = %+v", av)
	}
}

func TestSetupFunctionProtoCallIsNoop(t *testing.T) {
	vm := newVM(t)
	fp := vm.Heap.Get(vm.Realm.FunctionProto)
	got, err := fp.Native.Fn(vm, NumValue(1), []Value{NumValue(2)}, vm.Realm.FunctionProto)
	if err != nil || got.Kind != KindUndef {
		t.Fatalf("Function.prototype() = %+v, %v", got, err)
	}
}

func TestSetupGlobals(t *testing.T) {
	vm := newVM(t)
	lookup := func(name string) Value {
		a, ok := vm.Atoms.Lookup(name)
		if !ok {
			t.Fatalf("global %q not interned", name)
		}
		v, ok := vm.GlobalMap[a]
		if !ok {
			t.Fatalf("global %q missing", name)
		}
		return v
	}
	if v := lookup("NaN"); v.Kind != KindNum || !math.IsNaN(v.Num) {
		t.Errorf("NaN = %+v", v)
	}
	if v := lookup("Infinity"); v.Kind != KindNum || !math.IsInf(v.Num, 1) {
		t.Errorf("Infinity = %+v", v)
	}
	if v := lookup("undefined"); v.Kind != KindUndef {
		t.Errorf("undefined = %+v", v)
	}
}

func TestSetupIdempotent(t *testing.T) {
	vm := newVM(t)
	before := vm.Heap.Len()
	realm := vm.Realm
	vm.Setup()
	if vm.Heap.Len() != before || vm.Realm != realm {
		t.Fatalf("second Setup mutated the VM: heap %d -> %d", before, vm.Heap.Len())
	}
}

func TestSetupRunsHooksInOrder(t *testing.T) {
	vm := NewScratchVM()
	var order []string
	record := func(name string) func(*VM) { return func(*VM) { order = append(order, name) } }
	vm.Hooks.ObjectSetup = record("object")
	vm.Hooks.ArraySetup = record("array")
	vm.Hooks.StringSetup = record("string")
	vm.Hooks.CollectionsSetup = record("collections")
	vm.Hooks.IteratorSetup = record("iterator")
	vm.Hooks.IteratorSetupHelpers = record("helpers")
	vm.OnSetupAsyncIter = record("async")
	vm.Setup()
	want := []string{"object", "array", "string", "collections", "iterator", "helpers", "async"}
	if !reflect.DeepEqual(order, want) {
		t.Fatalf("hook order = %v, want %v", order, want)
	}
}

// ---------------------------------------------------------------------------
// argumentsValues
// ---------------------------------------------------------------------------

func callArgumentsValues(vm *VM, this Value) (Value, error) {
	fn := vm.Heap.Get(vm.Realm.ArgumentsValues).Native.Fn
	return fn(vm, this, nil, vm.Realm.ArgumentsValues)
}

func argumentsLike(vm *VM, length Value, items ...Value) ID {
	id := vm.NewObject()
	props := &vm.Heap.Get(id).Props
	props.Insert(vm.Names.Length, length, DefaultFlags)
	for i, item := range items {
		props.Insert(vm.Atoms.Intern(strconv.Itoa(i)), item, DefaultFlags)
	}
	return id
}

func TestArgumentsValuesSnapshot(t *testing.T) {
	vm := newVM(t)
	id := argumentsLike(vm, NumValue(3), NumValue(10), str(vm, "x"))
	got, err := callArgumentsValues(vm, ObjValue(id))
	if err != nil {
		t.Fatal(err)
	}
	iter := vm.Heap.Get(got.ObjID)
	if iter.Kind != ObjListIter || iter.IterPos != 0 || protoOf(t, vm, got.ObjID) != vm.Realm.IterProto {
		t.Fatalf("iterator = %+v", iter)
	}
	if len(iter.ListItems) != 3 || iter.ListItems[0].Num != 10 ||
		vm.Text(iter.ListItems[1].Str) != "x" || iter.ListItems[2].Kind != KindUndef {
		t.Fatalf("items = %+v", iter.ListItems)
	}
}

func TestArgumentsValuesDegenerateLengths(t *testing.T) {
	vm := newVM(t)
	for name, length := range map[string]Value{
		"negative":  NumValue(-5),
		"NaN":       NumValue(math.NaN()),
		"-Infinity": NumValue(math.Inf(-1)),
		"undefined": UndefValue(),
		"fraction":  NumValue(0.9),
	} {
		got, err := callArgumentsValues(vm, ObjValue(argumentsLike(vm, length)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := len(vm.Heap.Get(got.ObjID).ListItems); n != 0 {
			t.Errorf("%s: %d items", name, n)
		}
	}
	got, err := callArgumentsValues(vm, ObjValue(argumentsLike(vm, str(vm, " 2 "), NumValue(1), NumValue(2))))
	if err != nil || len(vm.Heap.Get(got.ObjID).ListItems) != 2 {
		t.Fatalf("string length: %v", err)
	}
}

func TestArgumentsValuesNonObject(t *testing.T) {
	vm := newVM(t)
	_, err := callArgumentsValues(vm, NumValue(1))
	if msg := thrownMessage(t, vm, err); msg != "argumentsValues called on a non-object." {
		t.Fatalf("message = %q", msg)
	}
}

func TestArgumentsValuesGetterErrors(t *testing.T) {
	vm := newVM(t)
	id := argumentsLike(vm, NumValue(2), NumValue(1), NumValue(2))
	boom := errors.New("getter failed")
	failKey := vm.Atoms.Intern("1")
	vm.OnGetCalling = func(vm *VM, id ID, key Atom) (Value, error) {
		if key == failKey {
			return UndefValue(), boom
		}
		return vm.GetObj(id, key), nil
	}
	if _, err := callArgumentsValues(vm, ObjValue(id)); !errors.Is(err, boom) {
		t.Fatalf("element getter error = %v", err)
	}

	vm.OnGetCalling = func(*VM, ID, Atom) (Value, error) { return UndefValue(), boom }
	if _, err := callArgumentsValues(vm, ObjValue(id)); !errors.Is(err, boom) {
		t.Fatalf("length getter error = %v", err)
	}

	vm.OnGetCalling = nil
	symLen := argumentsLike(vm, SymbolValue(1))
	if _, err := callArgumentsValues(vm, ObjValue(symLen)); err == nil {
		t.Fatal("symbol length must throw")
	}
}

func TestArgumentsValuesInfiniteLengthIsSafe(t *testing.T) {
	vm := newVM(t)
	const readsBeforeStop = 5
	stop := errors.New("stop")
	for _, length := range []float64{math.Inf(1), 1e300, math.MaxFloat64} {
		id := argumentsLike(vm, NumValue(length))
		reads := 0
		vm.OnGetCalling = func(vm *VM, id ID, key Atom) (Value, error) {
			if key == vm.Names.Length {
				return vm.GetObj(id, key), nil
			}
			reads++
			if reads > readsBeforeStop {
				return UndefValue(), stop
			}
			return NumValue(float64(reads)), nil
		}
		if _, err := callArgumentsValues(vm, ObjValue(id)); !errors.Is(err, stop) {
			t.Fatalf("length %v: err = %v", length, err)
		}
		if reads != readsBeforeStop+1 {
			t.Fatalf("length %v: reads = %d", length, reads)
		}
	}
}

func TestClampLengthToInt(t *testing.T) {
	cases := []struct {
		in   float64
		want int
	}{
		{math.NaN(), 0}, {-1, 0}, {0, 0}, {7, 7},
		{math.Inf(1), math.MaxInt}, {1e300, math.MaxInt}, {maxIntAsFloat, math.MaxInt},
	}
	for _, c := range cases {
		if got := clampLengthToInt(c.in); got != c.want {
			t.Errorf("clampLengthToInt(%v) = %d, want %d", c.in, got, c.want)
		}
	}
}

// ---------------------------------------------------------------------------
// Image
// ---------------------------------------------------------------------------

func TestImageSeeds(t *testing.T) {
	img := CachedImage()

	matching := img.Atoms.Clone()
	if !img.Seeds(&matching) {
		t.Fatal("clone of image atoms must be seeded")
	}
	matching.Intern("extra-atom")
	if !img.Seeds(&matching) {
		t.Fatal("extended atoms must still be seeded")
	}

	fewer := NewStrings()
	InitNames(&fewer)
	if img.Seeds(&fewer) {
		t.Fatal("atoms with fewer entries must not be seeded")
	}

	var zero Strings
	if img.Seeds(&zero) {
		t.Fatal("zero Strings (no buffers) must not be seeded")
	}

	// Same size but with the anchor atoms interned at different positions.
	_, count := img.Atoms.Counts()
	swapped := NewStrings()
	swapped.Intern("buffer")
	swapped.Intern("length")
	for i := 0; swappedCount(&swapped) < count; i++ {
		swapped.Intern("filler-" + strconv.Itoa(i))
	}
	if img.Seeds(&swapped) {
		t.Fatal("mismatched anchor atoms must not be seeded")
	}

	// Enough entries but anchors absent entirely.
	missing := NewStrings()
	for i := 0; swappedCount(&missing) < count; i++ {
		missing.Intern("filler-" + strconv.Itoa(i))
	}
	if img.Seeds(&missing) {
		t.Fatal("atoms lacking anchors must not be seeded")
	}
}

func swappedCount(s *Strings) int {
	_, count := s.Counts()
	return count
}

func TestCachedImageIsSingleton(t *testing.T) {
	a, b := CachedImage(), CachedImage()
	if a != b {
		t.Fatal("CachedImage must return the same pointer")
	}
	if a.Heap.Len() == 0 || len(a.GlobalMap) == 0 {
		t.Fatal("cached image must be initialized")
	}
	fresh := newVM(t)
	if a.Heap.Len() != fresh.Heap.Len() || a.Realm != fresh.Realm {
		t.Fatal("cached image must match a fresh Setup")
	}
}

func TestNewVMFromImageIsolation(t *testing.T) {
	img := CachedImage()
	heapLen := img.Heap.Len()
	_, atomCount := img.Atoms.Counts()
	globals := len(img.GlobalMap)
	objProps := len(img.Heap.Get(img.Realm.ObjectProto).Props.entries)

	vm := NewVMFromImage(img)
	if vm.Realm != img.Realm || vm.Names != img.Names || vm.Hooks.ObjectSetup == nil {
		t.Fatal("VM must copy realm, names and default hooks")
	}
	if !img.Seeds(&vm.Atoms) {
		t.Fatal("VM atoms must be seeded by the image")
	}

	// Setup on a cloned VM is a no-op.
	vm.Setup()
	if vm.Heap.Len() != heapLen {
		t.Fatal("Setup must not rebuild a cloned VM")
	}

	// Mutate every cloned structure and confirm the image is untouched.
	vm.Global("brandNew", NumValue(1))
	vm.Method(vm.Realm.ObjectProto, "added", 0, noopNative)
	vm.Heap.Get(vm.Realm.GeneratorProto).Proto = nil
	vm.NewObject()
	vm.CharStrs = append(vm.CharStrs, 1)

	if img.Heap.Len() != heapLen || len(img.GlobalMap) != globals {
		t.Fatal("image heap/globals mutated")
	}
	if _, c := img.Atoms.Counts(); c != atomCount {
		t.Fatal("image atoms mutated")
	}
	if len(img.Heap.Get(img.Realm.ObjectProto).Props.entries) != objProps {
		t.Fatal("image Object.prototype mutated")
	}
	if img.Heap.Get(img.Realm.GeneratorProto).Proto == nil {
		t.Fatal("image prototype pointer aliased")
	}
	if len(img.CharStrs) != 0 {
		t.Fatal("image CharStrs mutated")
	}

	other := NewVMFromImage(img)
	if _, ok := other.Atoms.Lookup("brandNew"); ok {
		t.Fatal("atoms leaked across VMs")
	}
}

func TestCloneHelpersDeepCopy(t *testing.T) {
	vm := newVM(t)
	proto := vm.Realm.ObjectProto
	obj := NewObj(&proto, ObjBytes)
	obj.Elements = []Value{NumValue(1)}
	obj.Native = &NativeInfo{Length: 1}
	obj.Bytes = &BytesData{Data: []byte{1}}
	obj.ListItems = []Value{NumValue(2)}
	cp := obj.Clone()
	cp.Elements[0] = NumValue(9)
	cp.Native.Length = 9
	cp.Bytes.Data[0] = 9
	cp.ListItems[0] = NumValue(9)
	*cp.Proto = 99
	if obj.Elements[0].Num != 1 || obj.Native.Length != 1 || obj.Bytes.Data[0] != 1 ||
		obj.ListItems[0].Num != 2 || *obj.Proto != proto {
		t.Fatal("Obj.Clone must deep copy")
	}
	var empty Props
	if c := empty.Clone(); c.index != nil {
		t.Fatal("empty Props clone must stay empty")
	}
}

// ---------------------------------------------------------------------------
// StdProtos.TypedProto and lazy loading
// ---------------------------------------------------------------------------

func TestTypedProtoAllElems(t *testing.T) {
	std := StdProtos{Uint8: 100, ArrayBuffer: 200, DataView: 300}
	for i := range std.Typed {
		std.Typed[i] = ID(1000 + i)
	}
	want := map[Elem]ID{
		ElemU8: 100, ElemArrayBuffer: 200, ElemDataView: 300,
		ElemInt8: 1000, ElemUint8Clamped: 1001, ElemInt16: 1002, ElemUint16: 1003,
		ElemInt32: 1004, ElemUint32: 1005, ElemFloat16: 1006, ElemFloat32: 1007,
		ElemFloat64: 1008, ElemBigInt64: 1009, ElemBigUint64: 1010,
	}
	if len(want) != 14 {
		t.Fatalf("expected 14 elem kinds, have %d", len(want))
	}
	for elem, id := range want {
		if got := std.TypedProto(elem); got != id {
			t.Errorf("TypedProto(%d) = %d, want %d", elem, got, id)
		}
	}
	if got := std.TypedProto(Elem(250)); got != std.Typed[0] {
		t.Errorf("unknown elem = %d, want fallback %d", got, std.Typed[0])
	}
	if len(TypedElems) != 12 || TypedElems[0] != ElemU8 || TypedElems[11] != ElemBigUint64 {
		t.Errorf("TypedElems = %v", TypedElems)
	}
}

func TestTypedProtoAfterEnsure(t *testing.T) {
	vm := newVM(t)
	Ensure(vm, LazyTyped)
	Ensure(vm, LazyBytes)
	seen := map[ID]bool{}
	for _, elem := range append(TypedElems[:], ElemArrayBuffer, ElemDataView) {
		id := vm.Realm.Std.TypedProto(elem)
		if id == 0 || seen[id] {
			t.Fatalf("elem %d has non-unique proto %d", elem, id)
		}
		seen[id] = true
	}
}

func TestEnsureEachGroup(t *testing.T) {
	groups := []struct {
		bit   uint16
		check func(vm *VM) bool
	}{
		{LazyRegExp, func(vm *VM) bool { return vm.Realm.Std.RegExp != 0 }},
		{LazyDate, func(vm *VM) bool { return vm.Realm.Std.Date != 0 }},
		{LazyBytes, func(vm *VM) bool {
			s := vm.Realm.Std
			return s.Uint8 != 0 && s.TextEncoder != 0 && s.TextDecoder != 0 &&
				s.Buffer != 0 && *vm.Heap.Get(s.Buffer).Proto == s.Uint8
		}},
		{LazyTyped, func(vm *VM) bool { return vm.Realm.Std.ArrayBuffer != 0 && vm.Realm.Std.Typed[10] != 0 }},
		{LazyCollections, func(vm *VM) bool { return vm.Realm.Std.WeakMap != 0 && vm.Realm.Std.WeakSet != 0 }},
		{LazyURI, func(*VM) bool { return true }},
		{LazyWeb, func(vm *VM) bool {
			return vm.Realm.Std.URL != 0 && vm.Realm.Std.Params != 0 && vm.Realm.Std.Headers != 0
		}},
		{LazyWebGlobals, func(vm *VM) bool { return vm.Realm.Std.Crypto != 0 }},
		{LazyBigInt, func(vm *VM) bool { return vm.Realm.Std.BigInt != 0 }},
		{LazyConsole, func(*VM) bool { return true }},
		{LazySymbols, func(*VM) bool { return true }},
		{LazyFromAsync, func(*VM) bool { return true }},
	}
	if len(groups) != lazyGroupSlotCount {
		t.Fatalf("test covers %d groups, want %d", len(groups), lazyGroupSlotCount)
	}
	for _, g := range groups {
		vm := newVM(t)
		ran := 0
		vm.OnMakingBuiltins = func(vm *VM, fn func(*VM)) { ran++; fn(vm) }
		Ensure(vm, g.bit)
		Ensure(vm, g.bit)
		if ran != 1 || vm.Realm.Std.Loaded != g.bit || !g.check(vm) {
			t.Errorf("group %#x: ran=%d loaded=%#x", g.bit, ran, vm.Realm.Std.Loaded)
		}
	}
}

func TestEnsureInvalidBits(t *testing.T) {
	vm := newVM(t)
	ran := 0
	vm.OnMakingBuiltins = func(vm *VM, fn func(*VM)) { ran++; fn(vm) }
	heapLen := vm.Heap.Len()

	Ensure(vm, 0)
	if vm.Realm.Std.Loaded != 0 || ran != 0 {
		t.Fatal("zero bit must be a no-op")
	}
	Ensure(vm, LazyRegExp|LazyDate)
	if ran != 0 || vm.Heap.Len() != heapLen {
		t.Fatal("non-power-of-two mask must not run any setup")
	}
	Ensure(vm, 1<<15)
	if ran != 0 || vm.Heap.Len() != heapLen {
		t.Fatal("out-of-range bit must not run any setup")
	}
}

func TestHasUnloadedGlobalAndEnsureGlobal(t *testing.T) {
	vm := newVM(t)
	if !HasUnloadedGlobal(vm, "RegExp") {
		t.Fatal("RegExp should be unloaded")
	}
	if HasUnloadedGlobal(vm, "nope") {
		t.Fatal("unknown global must not be unloaded")
	}
	if !EnsureGlobal(vm, "RegExp") || HasUnloadedGlobal(vm, "RegExp") || vm.Realm.Std.RegExp == 0 {
		t.Fatal("EnsureGlobal(RegExp) failed")
	}
	if EnsureGlobal(vm, "definitelyUnknown") {
		t.Fatal("unknown global must report false")
	}

	// "Object" maps to both the collections and symbols groups.
	if !HasUnloadedGlobal(vm, "Object") || !EnsureGlobal(vm, "Object") {
		t.Fatal("EnsureGlobal(Object) failed")
	}
	want := LazyRegExp | LazyCollections | LazySymbols
	if vm.Realm.Std.Loaded != want {
		t.Fatalf("loaded = %#x, want %#x", vm.Realm.Std.Loaded, want)
	}
	if HasUnloadedGlobal(vm, "Object") {
		t.Fatal("Object should now be fully loaded")
	}
	// Partially loaded multi-group names still report unloaded.
	vm2 := newVM(t)
	Ensure(vm2, LazySymbols)
	if !HasUnloadedGlobal(vm2, "Object") {
		t.Fatal("Object with only symbols loaded must still be unloaded")
	}
	// Repeated EnsureGlobal is idempotent.
	heapLen := vm.Heap.Len()
	EnsureGlobal(vm, "Object")
	if vm.Heap.Len() != heapLen {
		t.Fatal("EnsureGlobal must be idempotent")
	}
}

func TestEnsureGlobalsAndProgram(t *testing.T) {
	vm := newVM(t)
	EnsureGlobals(vm, []Atom{
		vm.Atoms.Intern("Date"), vm.Atoms.Intern("Float16Array"),
		vm.Atoms.Intern("notAGlobal"), vm.Atoms.Intern("Date"),
	})
	if vm.Realm.Std.Loaded != LazyDate|LazyTyped {
		t.Fatalf("loaded = %#x", vm.Realm.Std.Loaded)
	}
	EnsureGlobals(vm, nil)

	plain := newVM(t)
	EnsureProgram(plain, &Program{Globals: []Atom{plain.Atoms.Intern("console")}})
	if plain.Realm.Std.Loaded != LazyConsole {
		t.Fatalf("program without constructor loaded %#x", plain.Realm.Std.Loaded)
	}

	ctor := newVM(t)
	EnsureProgram(ctor, &Program{Globals: []Atom{ctor.Atoms.Intern("URL")}, NamesConstructor: true})
	want := LazyWeb | LazyCollections | LazySymbols | LazyFromAsync
	if ctor.Realm.Std.Loaded != want {
		t.Fatalf("program with constructor loaded %#x, want %#x", ctor.Realm.Std.Loaded, want)
	}
	heapLen := ctor.Heap.Len()
	EnsureProgram(ctor, &Program{Globals: []Atom{ctor.Atoms.Intern("URL")}, NamesConstructor: true})
	if ctor.Heap.Len() != heapLen {
		t.Fatal("EnsureProgram must be idempotent")
	}
}

func TestLazyGlobalTableCoversAllNames(t *testing.T) {
	for _, g := range lazyGroups {
		for _, name := range g.names {
			if lazyBitsByGlobal[name]&g.bit == 0 {
				t.Errorf("%s missing bit %#x", name, g.bit)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// VM helpers
// ---------------------------------------------------------------------------

func TestArg(t *testing.T) {
	args := []Value{NumValue(1), NumValue(2)}
	if Arg(args, 1).Num != 2 || Arg(args, 0).Num != 1 {
		t.Fatal("in-range Arg")
	}
	for _, idx := range []int{-1, 2, 100} {
		if Arg(args, idx).Kind != KindUndef {
			t.Fatalf("Arg(%d) must be undefined", idx)
		}
	}
	if Arg(nil, 0).Kind != KindUndef {
		t.Fatal("Arg(nil) must be undefined")
	}
}

func TestBudgetPoint(t *testing.T) {
	const mask = 0xFF
	vm := newVM(t)
	checks := 0
	timeErr := errors.New("time")
	vm.TimeChecker = func() error { checks++; return nil }

	// Fast path skips checks except on the masked iteration.
	if err := BudgetPoint(vm, 1, mask); err != nil || checks != 0 {
		t.Fatal("fast path must not check")
	}
	if err := BudgetPoint(vm, mask, mask); err != nil || checks != 1 {
		t.Fatal("masked iteration must check time")
	}

	vm.TimeChecker = func() error { return timeErr }
	if err := BudgetPoint(vm, mask, mask); !errors.Is(err, timeErr) {
		t.Fatalf("time error = %v", err)
	}
	vm.TimeChecker = nil

	// Heap meter runs; a fatal VM state converts to a thrown error.
	heapCalls := 0
	vm.HeapMeter = func(delta int) {
		heapCalls++
		if delta != 0 {
			t.Errorf("heap delta = %d", delta)
		}
	}
	if err := BudgetPoint(vm, mask, mask); err != nil || heapCalls != 1 {
		t.Fatalf("heap meter without fatal: %v calls=%d", err, heapCalls)
	}
	vm.Fatal = errors.New("oom")
	var thrown *ThrownError
	if err := BudgetPoint(vm, mask, mask); !errors.As(err, &thrown) || heapCalls != 2 {
		t.Fatalf("heap fatal = %v", err)
	}

	// Replay metering suppresses the heap check entirely.
	vm.ReplayMeter = func(int) {}
	if err := BudgetPoint(vm, mask, mask); err != nil || heapCalls != 2 {
		t.Fatalf("replay must suppress heap check: %v calls=%d", err, heapCalls)
	}
}

func TestNativeFnAndFast(t *testing.T) {
	vm := newVM(t)
	data := NumValue(42)
	v := vm.NativeFn("myFn", 3, noopNative, data)
	obj := vm.Heap.Get(v.ObjID)
	if obj.Kind != ObjNative || *obj.Proto != vm.Realm.FunctionProto {
		t.Fatalf("native fn = %+v", obj)
	}
	n := obj.Native
	if vm.Atoms.Text(n.Name) != "myFn" || n.Length != 3 || n.Ctor || n.Fast != FastMathNone || n.Data.Num != 42 || n.Fn == nil {
		t.Fatalf("native info = %+v", n)
	}
	fast := vm.NativeFnFast("fastFn", 1, noopNative, UndefValue(), FastMath(7))
	if vm.Heap.Get(fast.ObjID).Native.Fast != FastMath(7) {
		t.Fatal("fast tag lost")
	}
	if vm.TypeOf(v) != "function" {
		t.Fatal("native fn must be typeof function")
	}
}

func TestMethodHelpers(t *testing.T) {
	vm := newVM(t)
	target := vm.NewObject()

	fm := vm.FastMethod(target, "abs", 1, noopNative, FastMath(2))
	m := vm.Method(target, "plain", 2, noopNative)
	vm.Methods(target, []MethodSpec{{"a", 0, noopNative}, {"b", 1, noopNative}})

	check := func(name string, want *Value, length uint8, fast FastMath) {
		entry, ok := vm.Heap.Get(target).Props.GetEntry(vm.Atoms.Intern(name))
		if !ok || entry.Flags != HiddenFlags {
			t.Fatalf("%s: entry=%+v ok=%v", name, entry, ok)
		}
		if want != nil && entry.Value != *want {
			t.Fatalf("%s: value mismatch", name)
		}
		info := vm.Heap.Get(entry.Value.ObjID).Native
		if info.Length != length || info.Fast != fast || vm.Atoms.Text(info.Name) != name || info.Data.Kind != KindUndef {
			t.Fatalf("%s: info=%+v", name, info)
		}
	}
	check("abs", &fm, 1, FastMath(2))
	check("plain", &m, 2, FastMathNone)
	check("a", nil, 0, FastMathNone)
	check("b", nil, 1, FastMathNone)
}

func TestConstantGlobalPlain(t *testing.T) {
	vm := newVM(t)
	target := vm.NewObject()
	vm.Constant(target, "PI", NumValue(math.Pi))
	entry, ok := vm.Heap.Get(target).Props.GetEntry(vm.Atoms.Intern("PI"))
	if !ok || entry.Flags != FixedFlags || entry.Value.Num != math.Pi {
		t.Fatalf("constant = %+v", entry)
	}
	vm.Global("answer", NumValue(42))
	if vm.GlobalMap[vm.Atoms.Intern("answer")].Num != 42 {
		t.Fatal("global not set")
	}
	vm.Global("answer", NumValue(43))
	if vm.GlobalMap[vm.Atoms.Intern("answer")].Num != 43 {
		t.Fatal("global not overwritten")
	}
	p := vm.Plain(vm.Realm.ArrayProto)
	if vm.Heap.Get(p).Kind != ObjOrdinary || protoOf(t, vm, p) != vm.Realm.ArrayProto {
		t.Fatal("Plain wrong")
	}
}

func TestCtor(t *testing.T) {
	vm := newVM(t)
	proto := vm.NewObject()
	c := vm.Ctor("Widget", 2, noopNative, proto, NumValue(5))
	obj := vm.Heap.Get(c)
	if obj.Kind != ObjNative || !obj.Native.Ctor || obj.Native.Length != 2 ||
		vm.Atoms.Text(obj.Native.Name) != "Widget" || obj.Native.Data.Num != 5 ||
		*obj.Proto != vm.Realm.FunctionProto {
		t.Fatalf("ctor = %+v", obj)
	}
	pe, _ := obj.Props.GetEntry(vm.Names.Prototype)
	if pe.Value.ObjID != proto || pe.Flags != FixedFlags {
		t.Fatalf("ctor.prototype = %+v", pe)
	}
	ce, _ := vm.Heap.Get(proto).Props.GetEntry(vm.Names.Constructor)
	if ce.Value.ObjID != c || ce.Flags != HiddenFlags {
		t.Fatalf("proto.constructor = %+v", ce)
	}
	if g := vm.GlobalMap[vm.Atoms.Intern("Widget")]; g.Kind != KindObj || g.ObjID != c {
		t.Fatal("ctor global missing")
	}
}

func TestNativeData(t *testing.T) {
	vm := newVM(t)
	fn := vm.NativeFn("withData", 0, noopNative, str(vm, "payload"))
	if d := vm.NativeData(fn.ObjID); d.Kind != KindStr || vm.Text(d.Str) != "payload" {
		t.Fatal("NativeData lost payload")
	}
	if vm.NativeData(vm.NewObject()).Kind != KindUndef {
		t.Fatal("non-native must yield undefined")
	}
	broken := vm.Alloc(NewObj(nil, ObjNative))
	if vm.NativeData(broken).Kind != KindUndef {
		t.Fatal("native without info must yield undefined")
	}
}

func TestIterResult(t *testing.T) {
	vm := newVM(t)
	for _, done := range []bool{false, true} {
		r := vm.IterResult(NumValue(7), done)
		obj := vm.Heap.Get(r.ObjID)
		if *obj.Proto != vm.Realm.ObjectProto || len(obj.Props.entries) != 2 {
			t.Fatalf("iter result = %+v", obj)
		}
		first, second := obj.Props.entries[0], obj.Props.entries[1]
		if first.Key != vm.Names.Value || first.Value.Num != 7 || first.Flags != DefaultFlags {
			t.Fatalf("value entry = %+v", first)
		}
		if second.Key != vm.Names.Done || second.Value.Bool != done || second.Flags != DefaultFlags {
			t.Fatalf("done entry = %+v", second)
		}
	}
}

func TestThisObj(t *testing.T) {
	vm := newVM(t)
	id := vm.NewObject()
	got, err := ThisObj(vm, ObjValue(id), "Thing.method")
	if err != nil || got != id {
		t.Fatal("object receiver rejected")
	}
	_, err = ThisObj(vm, NumValue(1), "Thing.method")
	if msg := thrownMessage(t, vm, err); msg != "Thing.method called on a non-object" {
		t.Fatalf("message = %q", msg)
	}
	var thrown *ThrownError
	errors.As(err, &thrown)
	if errorName(vm, thrown.Value) != "TypeError" || protoOf(t, vm, thrown.Value.ObjID) != vm.Realm.TypeErrorProto {
		t.Fatal("expected TypeError")
	}
	if !strings.Contains(err.Error(), "runtime exception") {
		t.Fatalf("Error() = %q", err.Error())
	}
}

type fakeFrame struct {
	base     int
	gotValue Value
	gotHint  Hint
	result   Step
	err      error
}

func (f *fakeFrame) Base() int { return f.base }

func (f *fakeFrame) Convert(_ *VM, v Value, hint Hint) (Step, error) {
	f.gotValue, f.gotHint = v, hint
	return f.result, f.err
}

func TestConvertCatching(t *testing.T) {
	vm := newVM(t)
	vm.Stack = make([]Value, 10)
	fr := &fakeFrame{base: 4, result: Step{Done: true, Value: NumValue(3)}}
	step, err := ConvertCatching(vm, fr, NumValue(1), HintString)
	if err != nil || !step.Done || step.Value.Num != 3 {
		t.Fatalf("step = %+v err=%v", step, err)
	}
	if fr.gotValue.Num != 1 || fr.gotHint != HintString {
		t.Fatal("frame received wrong args")
	}
	if len(vm.Handlers) != 1 || vm.Handlers[0] != (Handler{PC: ThrewPC, SP: 6}) {
		t.Fatalf("handlers = %+v", vm.Handlers)
	}
	boom := errors.New("boom")
	fr.err = boom
	if _, err := ConvertCatching(vm, fr, UndefValue(), HintNumber); !errors.Is(err, boom) || len(vm.Handlers) != 2 {
		t.Fatal("frame error must propagate after pushing a handler")
	}
}

func TestToIndex(t *testing.T) {
	vm := newVM(t)
	const length = 10
	cases := []struct {
		name string
		in   Value
		def  int
		want int
	}{
		{"undefined default", UndefValue(), 7, 7},
		{"zero", NumValue(0), 7, 0},
		{"in range", NumValue(4.9), 0, 4},
		{"negative", NumValue(-3), 0, 7},
		{"negative clamped", NumValue(-30), 0, 0},
		{"clamped", NumValue(30), 0, length},
		{"+Inf", NumValue(math.Inf(1)), 0, length},
		{"-Inf", NumValue(math.Inf(-1)), 0, 0},
		{"NaN", NumValue(math.NaN()), 5, 0},
		{"null", NullValue(), 5, 0},
		{"string", str(vm, "3"), 0, 3},
		{"uninit is not undefined", UninitValue(), 5, 0},
	}
	for _, c := range cases {
		got, err := ToIndex(vm, c.in, length, c.def)
		if err != nil || got != c.want {
			t.Errorf("%s: ToIndex = %d, %v; want %d", c.name, got, err, c.want)
		}
	}
	if _, err := ToIndex(vm, SymbolValue(1), length, 0); err == nil {
		t.Fatal("symbol must throw")
	}
	if _, err := ToIndex(vm, BigIntValue("1"), length, 0); err == nil {
		t.Fatal("bigint must throw")
	}
}

// ---------------------------------------------------------------------------
// Numeric coercions
// ---------------------------------------------------------------------------

func sameNumber(a, b float64) bool {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.IsNaN(a) && math.IsNaN(b)
	}
	return a == b
}

func TestToInteger(t *testing.T) {
	cases := map[float64]float64{
		0: 0, 3.9: 3, -3.9: -3, 1e300: 1e300,
		math.Inf(1): math.Inf(1), math.Inf(-1): math.Inf(-1),
	}
	for in, want := range cases {
		if got := ToInteger(in); got != want {
			t.Errorf("ToInteger(%v) = %v, want %v", in, got, want)
		}
	}
	if got := ToInteger(math.NaN()); got != 0 {
		t.Errorf("ToInteger(NaN) = %v", got)
	}
	if got := ToInteger(math.Copysign(0, -1)); got != 0 || math.Signbit(got) {
		t.Errorf("ToInteger(-0) = %v, want +0", got)
	}
}

func TestStrToNum(t *testing.T) {
	nan := math.NaN()
	cases := []struct {
		in   string
		want float64
	}{
		{"42", 42}, {"  42  ", 42}, {"\t\n\v\f\r 7  \uFEFF ", 7}, {"\u3000 -1 ", -1},
		{"", 0}, {"   ", 0}, {"\uFEFF", 0},
		{"Infinity", math.Inf(1)}, {"+Infinity", math.Inf(1)}, {"-Infinity", math.Inf(-1)},
		{" Infinity ", math.Inf(1)},
		{"0x1F", 31}, {"0X1f", 31}, {"0xZZ", nan}, {"0x", nan}, {"-0x10", nan},
		{"0b101", 5}, {"0B11", 3}, {"0b2", nan},
		{"0o17", 15}, {"0O7", 7}, {"0o9", nan},
		{"0x10000000000000000", 18446744073709551616}, {"0x1_0", nan},
		{"1_000", nan}, {"NaN", nan}, {"nan", nan}, {"inf", nan}, {"Inf", nan},
		{"infinity", nan}, {"+inf", nan}, {"-Inf", nan}, {"INFINITY", nan}, {"0x1p-2", nan},
		{"3.14", 3.14}, {".5", 0.5}, {"5.", 5}, {"-2.5e3", -2500}, {"1E2", 100}, {"+12", 12},
		{"1e400", math.Inf(1)}, {"-1e400", math.Inf(-1)}, {"1e-400", 0},
		{"1e", nan}, {"1.2.3", nan}, {"abc", nan}, {"12px", nan}, {"\u00851", nan},
	}
	for _, c := range cases {
		if got := StrToNum(c.in); !sameNumber(got, c.want) {
			t.Errorf("StrToNum(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestParseRadixIntegerInvalidWide(t *testing.T) {
	if got := parseRadixInteger("1"+strings.Repeat("0", 20)+"z", 16); !math.IsNaN(got) {
		t.Fatalf("invalid digits = %v", got)
	}
	if got := parseRadixInteger(strings.Repeat("1", 70), 2); got != math.Exp2(70)-1 {
		t.Fatalf("wide binary = %v", got)
	}
}

func TestFormatJSNumber(t *testing.T) {
	cases := map[float64]string{
		0: "0", 1: "1", -1.5: "-1.5", 0.1: "0.1", 123456789: "123456789",
		1e20: "100000000000000000000", 1e21: "1e+21", 1.5e300: "1.5e+300",
		1e-7: "1e-7", 1.5e-7: "1.5e-7", 0.000001: "0.000001", -1e-10: "-1e-10",
		math.Inf(1): "Infinity", math.Inf(-1): "-Infinity", math.Copysign(0, -1): "0",
	}
	for in, want := range cases {
		if got := formatJSNumber(in); got != want {
			t.Errorf("formatJSNumber(%v) = %q, want %q", in, got, want)
		}
	}
	if got := formatJSNumber(math.NaN()); got != "NaN" {
		t.Errorf("NaN = %q", got)
	}
}

func TestFloat16ToFloat64(t *testing.T) {
	cases := []struct {
		bits uint16
		want float64
	}{
		{0x0000, 0}, {0x3C00, 1}, {0xC000, -2}, {0x3800, 0.5}, {0x3555, 0.333251953125},
		{0x7BFF, 65504}, {0x0400, math.Exp2(-14)}, {0x0001, math.Exp2(-24)},
		{0x03FF, 1023 * math.Exp2(-24)}, {0x8001, -math.Exp2(-24)},
		{0x7C00, math.Inf(1)}, {0xFC00, math.Inf(-1)},
	}
	for _, c := range cases {
		if got := Float16ToFloat64(c.bits); got != c.want {
			t.Errorf("Float16ToFloat64(%#04x) = %v, want %v", c.bits, got, c.want)
		}
	}
	if got := Float16ToFloat64(0x8000); got != 0 || !math.Signbit(got) {
		t.Errorf("negative zero = %v", got)
	}
	for _, nanBits := range []uint16{0x7E00, 0x7C01, 0xFE00, 0x7FFF} {
		if got := Float16ToFloat64(nanBits); !math.IsNaN(got) {
			t.Errorf("Float16ToFloat64(%#04x) = %v, want NaN", nanBits, got)
		}
	}
}

// ---------------------------------------------------------------------------
// BuiltinString / BuiltinNumber / BuiltinInteger
// ---------------------------------------------------------------------------

func mustString(t *testing.T, vm *VM, v Value) string {
	t.Helper()
	s, err := BuiltinString(vm, v)
	if err != nil {
		t.Fatalf("BuiltinString: %v", err)
	}
	return s
}

func TestBuiltinStringPrimitives(t *testing.T) {
	vm := newVM(t)
	cases := []struct {
		in   Value
		want string
	}{
		{UndefValue(), "undefined"}, {UninitValue(), "undefined"}, {NullValue(), "null"},
		{BoolValue(true), "true"}, {BoolValue(false), "false"},
		{NumValue(1.5), "1.5"}, {NumValue(math.NaN()), "NaN"}, {NumValue(1e21), "1e+21"},
		{str(vm, "hi"), "hi"}, {BigIntValue("123"), "123"},
	}
	for _, c := range cases {
		if got := mustString(t, vm, c.in); got != c.want {
			t.Errorf("BuiltinString(%+v) = %q, want %q", c.in, got, c.want)
		}
	}
	_, err := BuiltinString(vm, SymbolValue(1))
	if msg := thrownMessage(t, vm, err); msg != "Cannot convert a Symbol value to a string" {
		t.Fatalf("symbol message = %q", msg)
	}
}

func TestBuiltinStringArrays(t *testing.T) {
	vm := newVM(t)
	nested := arrayOf(vm, NumValue(2), arrayOf(vm, NumValue(3)))
	arr := arrayOf(vm, NumValue(1), str(vm, "a"), NullValue(), UndefValue(), UninitValue(), nested, BoolValue(true))
	if got := mustString(t, vm, arr); got != "1,a,,,,2,3,true" {
		t.Fatalf("array = %q", got)
	}
	if got := mustString(t, vm, arrayOf(vm)); got != "" {
		t.Fatalf("empty array = %q", got)
	}
	if got := mustString(t, vm, arrayOf(vm, NullValue())); got != "" {
		t.Fatalf("[null] = %q", got)
	}

	// Element conversion errors propagate.
	if _, err := BuiltinString(vm, arrayOf(vm, SymbolValue(1))); err == nil {
		t.Fatal("symbol element must throw")
	}

	// Densify errors propagate, including from nested arrays.
	boom := errors.New("densify")
	failID := nested.ObjID
	vm.OnDensify = func(_ *VM, id ID) error {
		if id == failID {
			return boom
		}
		return nil
	}
	if _, err := BuiltinString(vm, arr); !errors.Is(err, boom) {
		t.Fatalf("densify error = %v", err)
	}
	if _, err := BuiltinNumber(vm, arr); !errors.Is(err, boom) {
		t.Fatalf("BuiltinNumber densify error = %v", err)
	}
	if _, err := BuiltinInteger(vm, arr); !errors.Is(err, boom) {
		t.Fatalf("BuiltinInteger densify error = %v", err)
	}
}

func TestBuiltinStringDatesAndRegExps(t *testing.T) {
	vm := newVM(t)
	date := func(ms float64) Value {
		v := kindObj(vm, ObjDate)
		vm.Heap.Get(v.ObjID).DateMs = ms
		return v
	}
	if got := mustString(t, vm, date(0)); got != "Thu Jan 01 1970 00:00:00 GMT+0000 (Coordinated Universal Time)" {
		t.Fatalf("epoch = %q", got)
	}
	if got := mustString(t, vm, date(86400000*365.0)); !strings.HasPrefix(got, "Fri Jan 01 1971") {
		t.Fatalf("1971 = %q", got)
	}
	for _, ms := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if got := mustString(t, vm, date(ms)); got != "Invalid Date" {
			t.Fatalf("invalid date %v = %q", ms, got)
		}
	}

	regexp := func(src, flags string) Value {
		v := kindObj(vm, ObjRegExp)
		o := vm.Heap.Get(v.ObjID)
		o.RegExpSrc, o.RegExpFlg = src, flags
		return v
	}
	if got := mustString(t, vm, regexp("", "g")); got != "/(?:)/g" {
		t.Fatalf("empty regexp = %q", got)
	}
	if got := mustString(t, vm, regexp("a+b", "gi")); got != "/a+b/gi" {
		t.Fatalf("regexp = %q", got)
	}
}

func le16(vals ...uint16) []byte {
	out := make([]byte, 2*len(vals))
	for i, v := range vals {
		binary.LittleEndian.PutUint16(out[2*i:], v)
	}
	return out
}

func le32(vals ...uint32) []byte {
	out := make([]byte, 4*len(vals))
	for i, v := range vals {
		binary.LittleEndian.PutUint32(out[4*i:], v)
	}
	return out
}

func le64(vals ...uint64) []byte {
	out := make([]byte, 8*len(vals))
	for i, v := range vals {
		binary.LittleEndian.PutUint64(out[8*i:], v)
	}
	return out
}

func TestBuiltinStringBytes(t *testing.T) {
	vm := newVM(t)
	neg := func(v int64) uint64 { return uint64(v) }
	cases := []struct {
		name string
		data BytesData
		want string
	}{
		{"ArrayBuffer", BytesData{Elem: ElemArrayBuffer, Data: []byte{1}}, "[object ArrayBuffer]"},
		{"DataView", BytesData{Elem: ElemDataView, Data: []byte{1}}, "[object DataView]"},
		{"Int8", BytesData{Elem: ElemInt8, Data: []byte{0xFF, 1, 0x80}}, "-1,1,-128"},
		{"Uint8Clamped", BytesData{Elem: ElemUint8Clamped, Data: []byte{255, 0}}, "255,0"},
		{"Int16", BytesData{Elem: ElemInt16, Data: le16(0xFFFE, 300)}, "-2,300"},
		{"Int16 trailing byte", BytesData{Elem: ElemInt16, Data: append(le16(5), 9)}, "5"},
		{"Uint16", BytesData{Elem: ElemUint16, Data: le16(65535, 1)}, "65535,1"},
		{"Int32", BytesData{Elem: ElemInt32, Data: le32(uint32(0xFFFFFFFB), 7)}, "-5,7"},
		{"Uint32", BytesData{Elem: ElemUint32, Data: le32(math.MaxUint32)}, "4294967295"},
		{"Float16", BytesData{Elem: ElemFloat16, Data: le16(0x3C00, 0xC000, 0x7C00, 0xFC00, 0x7E00, 0x0001, 0x8000, 0x7BFF, 0x3555)},
			"1,-2,Infinity,-Infinity,NaN,5.960464477539063e-8,0,65504,0.333251953125"},
		{"Float32", BytesData{Elem: ElemFloat32, Data: le32(math.Float32bits(1.5), math.Float32bits(0.1))}, "1.5,0.10000000149011612"},
		{"Float64", BytesData{Elem: ElemFloat64, Data: le64(math.Float64bits(1e21), math.Float64bits(1e-7), math.Float64bits(0.5), math.Float64bits(math.NaN()))},
			"1e+21,1e-7,0.5,NaN"},
		{"BigInt64", BytesData{Elem: ElemBigInt64, Data: le64(neg(-1), 42)}, "-1,42"},
		{"BigUint64", BytesData{Elem: ElemBigUint64, Data: le64(math.MaxUint64)}, "18446744073709551615"},
		{"Uint8Array", BytesData{Elem: ElemU8, Data: []byte{1, 2, 255}}, "1,2,255"},
		{"Uint8Array empty", BytesData{Elem: ElemU8}, ""},
		{"Uint8Array view", BytesData{Elem: ElemU8, Data: []byte{1, 2, 3, 4}, Offset: 1, Length: 2}, "2,3"},
		{"Uint8Array view past end", BytesData{Elem: ElemU8, Data: []byte{1, 2, 3}, Offset: 2, Length: 5}, "3"},
		{"Uint8Array bad offset", BytesData{Elem: ElemU8, Data: []byte{1}, Offset: 5, Length: 1}, ""},
		{"Buffer UTF-8", BytesData{Elem: ElemU8, Buffer: true, Data: []byte("héllo")}, "héllo"},
		{"Buffer invalid UTF-8", BytesData{Elem: ElemU8, Buffer: true, Data: []byte{0xFF, 'a'}}, "�a"},
		{"Buffer carrier mark", BytesData{Elem: ElemU8, Buffer: true, Data: []byte("a\U0010FFFFb")}, "a\U0010FFFF\U0010FFFFb"},
		{"Buffer invalid UTF-8 and mark", BytesData{Elem: ElemU8, Buffer: true, Data: append([]byte{0xFF}, []byte("\U0010FFFF")...)}, "\uFFFD\U0010FFFF\U0010FFFF"},
		{"Uint8Array negative length", BytesData{Elem: ElemU8, Data: []byte{1, 2, 3}, Offset: 1, Length: -1}, ""},
	}
	for _, c := range cases {
		data := c.data
		if got := mustString(t, vm, bytesObj(vm, &data)); got != c.want {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}
	if got := mustString(t, vm, bytesObj(vm, nil)); got != "[object Object]" {
		t.Errorf("nil bytes = %q", got)
	}
	if got := defaultBytesJoinNums(vm, &BytesData{Elem: ElemInt8, Data: []byte{1, 2}}, " | "); got != "1 | 2" {
		t.Errorf("custom separator = %q", got)
	}
	if got := defaultBytesJoinNums(vm, &BytesData{Elem: ElemU8, Data: []byte{1}}, ","); got != "" {
		t.Errorf("unhandled elem = %q", got)
	}

	var nilBytes *BytesData
	if nilBytes.ToSlice(vm) != nil {
		t.Error("nil ToSlice must be nil")
	}
}

func TestBuiltinStringErrors(t *testing.T) {
	vm := newVM(t)
	cases := []struct {
		name, want  string
		nameV, msgV *Value
	}{
		{"no props", "Error", nil, nil},
		{"name+message", "TypeError: bad", ptr(str(vm, "TypeError")), ptr(str(vm, "bad"))},
		{"empty message", "RangeError", ptr(str(vm, "RangeError")), ptr(str(vm, ""))},
		{"empty name", "only message", ptr(str(vm, "")), ptr(str(vm, "only message"))},
		{"both empty", "", ptr(str(vm, "")), ptr(str(vm, ""))},
		{"non-string name", "Error: m", ptr(NumValue(1)), ptr(str(vm, "m"))},
		{"non-string message", "Custom", ptr(str(vm, "Custom")), ptr(NumValue(5))},
	}
	for _, c := range cases {
		if got := mustString(t, vm, errorObj(vm, c.nameV, c.msgV)); got != c.want {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}
	// Inherited name/message are honoured.
	vm.Heap.Get(vm.Realm.ErrorProto).Props.Insert(vm.Names.Name, str(vm, "BaseError"), HiddenFlags)
	if got := mustString(t, vm, errorObj(vm, nil, ptr(str(vm, "x")))); got != "BaseError: x" {
		t.Errorf("inherited name = %q", got)
	}
}

func TestBuiltinStringOtherObjects(t *testing.T) {
	vm := newVM(t)
	url := kindObj(vm, ObjURL)
	vm.Heap.Get(url.ObjID).URLText = "https://example.com/"
	params := kindObj(vm, ObjSearchParams)
	vm.Heap.Get(params.ObjID).ParamsTxt = "a=1&b=2"
	cases := []struct {
		name string
		in   Value
		want string
	}{
		{"namespace", kindObj(vm, ObjNamespace), "[object Object]"},
		{"URL", url, "https://example.com/"},
		{"SearchParams", params, "a=1&b=2"},
		{"ordinary", ObjValue(vm.NewObject()), "[object Object]"},
		{"function", vm.NativeFn("f", 0, noopNative, UndefValue()), "[object Function]"},
		{"promise", kindObj(vm, ObjPromise), "[object Promise]"},
		{"generator", kindObj(vm, ObjGenerator), "[object Generator]"},
		{"closure", kindObj(vm, ObjClosure), "[object Function]"},
	}
	for _, c := range cases {
		if got := mustString(t, vm, c.in); got != c.want {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBuiltinNumberAndInteger(t *testing.T) {
	vm := newVM(t)
	date := kindObj(vm, ObjDate)
	vm.Heap.Get(date.ObjID).DateMs = 1234.5
	badDate := kindObj(vm, ObjDate)
	vm.Heap.Get(badDate.ObjID).DateMs = math.NaN()
	u8 := bytesObj(vm, &BytesData{Elem: ElemU8, Data: []byte{9}})

	cases := []struct {
		name    string
		in      Value
		num     float64
		integer float64
	}{
		{"undefined", UndefValue(), math.NaN(), 0},
		{"null", NullValue(), 0, 0},
		{"true", BoolValue(true), 1, 1},
		{"number", NumValue(-4.7), -4.7, -4},
		{"string", str(vm, " 12.5 "), 12.5, 12},
		{"date", date, 1234.5, 1234},
		{"invalid date", badDate, math.NaN(), 0},
		{"namespace", kindObj(vm, ObjNamespace), math.NaN(), 0},
		{"array single", arrayOf(vm, NumValue(5)), 5, 5},
		{"array empty", arrayOf(vm), 0, 0},
		{"array multi", arrayOf(vm, NumValue(1), NumValue(2)), math.NaN(), 0},
		{"ordinary", ObjValue(vm.NewObject()), math.NaN(), 0},
		{"uint8 single", u8, 9, 9},
		{"error", errorObj(vm, nil, nil), math.NaN(), 0},
	}
	for _, c := range cases {
		n, err := BuiltinNumber(vm, c.in)
		if err != nil || !sameNumber(n, c.num) {
			t.Errorf("BuiltinNumber(%s) = %v, %v; want %v", c.name, n, err, c.num)
		}
		i, err := BuiltinInteger(vm, c.in)
		if err != nil || !sameNumber(i, c.integer) {
			t.Errorf("BuiltinInteger(%s) = %v, %v; want %v", c.name, i, err, c.integer)
		}
	}
	for _, bad := range []Value{SymbolValue(1), BigIntValue("1"), arrayOf(vm, SymbolValue(2))} {
		if _, err := BuiltinNumber(vm, bad); err == nil {
			t.Errorf("BuiltinNumber(%+v) must throw", bad)
		}
		if _, err := BuiltinInteger(vm, bad); err == nil {
			t.Errorf("BuiltinInteger(%+v) must throw", bad)
		}
	}
}

// ---------------------------------------------------------------------------
// Diagnostics and callbacks
// ---------------------------------------------------------------------------

func TestDescribeValue(t *testing.T) {
	vm := newVM(t)
	errV := errorObj(vm, nil, nil)
	cases := []struct {
		name string
		in   Value
		want string
	}{
		{"undefined", UndefValue(), "undefined"},
		{"uninit", UninitValue(), "undefined"},
		{"null", NullValue(), "null"},
		{"bool", BoolValue(true), "a boolean"},
		{"number", NumValue(1), "a number"},
		{"string", str(vm, "s"), "a string"},
		{"symbol", SymbolValue(1), "a symbol"},
		{"bigint", BigIntValue("1"), "a bigint"},
		{"array", arrayOf(vm), "an array"},
		{"namespace", kindObj(vm, ObjNamespace), "a namespace reference"},
		{"closure", kindObj(vm, ObjClosure), "a function"},
		{"native", vm.NativeFn("f", 0, noopNative, UndefValue()), "a function"},
		{"bound", kindObj(vm, ObjBound), "a function"},
		{"promise", kindObj(vm, ObjPromise), "an un-awaited Promise"},
		{"generator", kindObj(vm, ObjGenerator), "a generator"},
		{"array iter", kindObj(vm, ObjArrayIter), "an iterator"},
		{"map iter", kindObj(vm, ObjMapIter), "an iterator"},
		{"string iter", kindObj(vm, ObjStrIter), "an iterator"},
		{"list iter", kindObj(vm, ObjListIter), "an iterator"},
		{"ordinary", ObjValue(vm.NewObject()), "a data object"},
		{"bytes", bytesObj(vm, &BytesData{}), "a data object"},
		{"date", kindObj(vm, ObjDate), "a Date"},
		{"regexp", kindObj(vm, ObjRegExp), "a RegExp"},
		{"error", errV, "an Error"},
		{"url", kindObj(vm, ObjURL), "a URL"},
		{"params", kindObj(vm, ObjSearchParams), "a URLSearchParams"},
	}
	for _, c := range cases {
		if got := DescribeValue(vm, c.in); got != c.want {
			t.Errorf("DescribeValue(%s) = %q, want %q", c.name, got, c.want)
		}
	}

	// Article selection follows the first letter of custom tags.
	tag := ""
	vm.Hooks.ObjectTagOf = func(*VM, Value) string { return tag }
	obj := ObjValue(vm.NewObject())
	for tagText, want := range map[string]string{
		"ArrayBuffer": "an ArrayBuffer", "Error": "an Error", "Int8Array": "an Int8Array",
		"Other": "an Other", "Uint8Array": "a Uint8Array", "Map": "a Map", "error": "a error",
		"Object": "a data object", "": "a ",
	} {
		tag = tagText
		if got := DescribeValue(vm, obj); got != want {
			t.Errorf("tag %q: %q, want %q", tagText, got, want)
		}
	}
}

func TestIncompatible(t *testing.T) {
	vm := newVM(t)
	errV := Incompatible(vm, "Map.prototype.get", NumValue(1))
	if errorName(vm, errV) != "TypeError" {
		t.Fatal("expected TypeError")
	}
	if msg := errorMessage(t, vm, errV); msg != "Map.prototype.get called on incompatible receiver a number." {
		t.Fatalf("message = %q", msg)
	}
	if msg := errorMessage(t, vm, Incompatible(vm, "X.y", arrayOf(vm))); msg != "X.y called on incompatible receiver an array." {
		t.Fatalf("message = %q", msg)
	}
}

func TestCallbacks(t *testing.T) {
	vm := newVM(t)
	native := vm.NativeFn("cb", 1, noopNative, UndefValue())
	restricted := vm.NativeFn("parseInt", 1, noopNative, UndefValue())
	vm.Heap.Get(restricted.ObjID).Flags |= NotCallback
	closure := kindObj(vm, ObjClosure)
	bound := kindObj(vm, ObjBound)
	namespace := kindObj(vm, ObjNamespace)

	supported := map[string]struct {
		v    Value
		want bool
	}{
		"native": {native, true}, "closure": {closure, true}, "bound": {bound, true},
		"restricted": {restricted, false}, "namespace": {namespace, false},
		"object": {ObjValue(vm.NewObject()), false}, "array": {arrayOf(vm), false},
		"number": {NumValue(1), false}, "undefined": {UndefValue(), false},
	}
	for name, c := range supported {
		if got := SupportedCallback(vm, c.v); got != c.want {
			t.Errorf("SupportedCallback(%s) = %v", name, got)
		}
	}

	for _, ok := range []Value{native, closure, bound} {
		got, err := RequireCallback(vm, ok, "forEach")
		if err != nil || got != ok {
			t.Fatalf("RequireCallback rejected %+v: %v", ok, err)
		}
	}

	_, err := RequireCallback(vm, restricted, "forEach")
	want := "forEach cannot use this callable as a callback; wrap it in an arrow function, e.g. (value) => fn(value)."
	if msg := thrownMessage(t, vm, err); msg != want {
		t.Fatalf("restricted message = %q", msg)
	}
	for _, bad := range []Value{NumValue(1), namespace, UndefValue()} {
		_, err := RequireCallback(vm, bad, "map")
		if msg := thrownMessage(t, vm, err); msg != "map expects a function callback." {
			t.Fatalf("non-function message = %q", msg)
		}
	}

	u := UnsupportedCallable(vm, "sort", "comparator", "(a, b) => cmp(a, b)")
	if msg := errorMessage(t, vm, u); msg != "sort cannot use this callable as a comparator; wrap it in an arrow function, e.g. (a, b) => cmp(a, b)." {
		t.Fatalf("UnsupportedCallable = %q", msg)
	}
	if errorName(vm, u) != "TypeError" {
		t.Fatal("UnsupportedCallable must be a TypeError")
	}
}

// ---------------------------------------------------------------------------
// Accessor dispatch
// ---------------------------------------------------------------------------

func TestAccessorsDeclareUninitSlots(t *testing.T) {
	vm := newVM(t)
	proto := vm.NewObject()
	Accessors(vm, proto, []string{"size", "byteLength"})
	for _, name := range []string{"size", "byteLength"} {
		entry, ok := vm.Heap.Get(proto).Props.GetEntry(vm.Atoms.Intern(name))
		if !ok || entry.Value.Kind != KindUninit || entry.Flags != FixedFlags {
			t.Fatalf("%s slot = %+v", name, entry)
		}
	}
	Accessors(vm, proto, nil)
}

func TestAccessorReadRegExpPrototype(t *testing.T) {
	vm := newVM(t)
	source := vm.Atoms.Intern("source")

	// Before RegExp loads, Std.RegExp is zero (== Object.prototype) and must not match.
	if _, ok := PrototypeRead(vm, vm.Realm.Std.RegExp, source); ok {
		t.Fatal("PrototypeRead must require LazyRegExp")
	}

	Ensure(vm, LazyRegExp)
	rp := vm.Realm.Std.RegExp
	checks := map[string]Value{
		"source": str(vm, "(?:)"), "flags": str(vm, ""),
		"global": BoolValue(false), "ignoreCase": BoolValue(false), "multiline": BoolValue(false),
		"dotAll": BoolValue(false), "unicode": BoolValue(false), "unicodeSets": BoolValue(false),
		"sticky": BoolValue(false), "hasIndices": BoolValue(false),
	}
	for name, want := range checks {
		got, err := AccessorRead(vm, rp, vm.Atoms.Intern(name))
		if err != nil || got != want {
			t.Errorf("RegExp.prototype.%s = %+v, %v", name, got, err)
		}
		if v, ok := PrototypeRead(vm, rp, vm.Atoms.Intern(name)); !ok || v != want {
			t.Errorf("PrototypeRead(%s) = %+v, %v", name, v, ok)
		}
	}
	if _, ok := PrototypeRead(vm, rp, vm.Atoms.Intern("lastIndex")); ok {
		t.Fatal("unknown RegExp key must not be answered")
	}
	if _, ok := PrototypeRead(vm, vm.NewObject(), source); ok {
		t.Fatal("non-RegExp receiver must not be answered")
	}

	_, err := AccessorRead(vm, rp, vm.Atoms.Intern("lastIndex"))
	if msg := thrownMessage(t, vm, err); msg != ".prototype.lastIndex called on incompatible receiver a data object." {
		t.Fatalf("lastIndex message = %q", msg)
	}
}

func TestAccessorReadSymbolDescription(t *testing.T) {
	vm := newVM(t)
	want := "Symbol.prototype.description requires that 'this' be a Symbol, got a data object."
	_, err := AccessorRead(vm, vm.Realm.SymbolProto, vm.Names.Description)
	if msg := thrownMessage(t, vm, err); msg != want {
		t.Fatalf("message = %q", msg)
	}
	child := vm.Plain(vm.Realm.SymbolProto)
	_, err = AccessorRead(vm, child, vm.Names.Description)
	if msg := thrownMessage(t, vm, err); msg != want {
		t.Fatalf("inherited message = %q", msg)
	}

	// description on an unrelated object falls through to AccessorError.
	_, err = AccessorRead(vm, vm.NewObject(), vm.Names.Description)
	if msg := thrownMessage(t, vm, err); msg != ".prototype.description called on incompatible receiver a data object." {
		t.Fatalf("unrelated message = %q", msg)
	}

	// The SymbolAccessor hook can override the check.
	vm.OnSymbolAccessor = func(*VM, ID, Atom) bool { return true }
	_, err = AccessorRead(vm, vm.NewObject(), vm.Atoms.Intern("anything"))
	if msg := thrownMessage(t, vm, err); !strings.HasPrefix(msg, "Symbol.prototype.description") {
		t.Fatalf("hook message = %q", msg)
	}
}

func TestAccessorRestrictedHit(t *testing.T) {
	vm := newVM(t)
	Ensure(vm, LazyRegExp)
	restrictedMsg := "'caller', 'callee', and 'arguments' properties may not be accessed on strict mode functions."

	// RestrictedHit bypasses prototype reads that would otherwise succeed and is cleared.
	vm.RestrictedHit = true
	_, err := AccessorRead(vm, vm.Realm.Std.RegExp, vm.Atoms.Intern("source"))
	if msg := thrownMessage(t, vm, err); msg != restrictedMsg {
		t.Fatalf("message = %q", msg)
	}
	if vm.RestrictedHit {
		t.Fatal("RestrictedHit must be cleared")
	}
	if got, err := AccessorRead(vm, vm.Realm.Std.RegExp, vm.Atoms.Intern("source")); err != nil || vm.Text(got.Str) != "(?:)" {
		t.Fatal("subsequent read must succeed")
	}

	vm.RestrictedHit = true
	if msg := errorMessage(t, vm, AccessorError(vm, vm.NewObject(), vm.Atoms.Intern("caller"))); msg != restrictedMsg || vm.RestrictedHit {
		t.Fatalf("AccessorError restricted = %q", msg)
	}
}

func TestAccessorErrorOwnerResolution(t *testing.T) {
	vm := newVM(t)
	size := vm.Atoms.Intern("size")

	// Prototype with a named constructor declaring the accessor slot.
	proto := vm.Plain(vm.Realm.ObjectProto)
	ctor := vm.Ctor("Gadget", 0, noopNative, proto, UndefValue())
	vm.Heap.Get(ctor).Props.Insert(vm.Names.Name, str(vm, "Gadget"), HiddenFlags)
	Accessors(vm, proto, []string{"size"})
	child := vm.Plain(proto)
	grandchild := vm.Plain(child)

	want := "Gadget.prototype.size called on incompatible receiver a data object."
	for _, receiver := range []ID{proto, child, grandchild} {
		if msg := errorMessage(t, vm, AccessorError(vm, receiver, size)); msg != want {
			t.Errorf("receiver %d: %q", receiver, msg)
		}
		_, err := AccessorRead(vm, receiver, size)
		if msg := thrownMessage(t, vm, err); msg != want {
			t.Errorf("AccessorRead receiver %d: %q", receiver, msg)
		}
	}

	// A shadowing data property is not an accessor owner; the chain continues upward.
	vm.Heap.Get(child).Props.Insert(size, NumValue(1), DefaultFlags)
	if msg := errorMessage(t, vm, AccessorError(vm, grandchild, size)); msg != "Gadget.prototype.size called on incompatible receiver a data object." {
		t.Errorf("shadowed: %q", msg)
	}

	// Receiver description reflects the receiver, not the owner.
	arr := arrayOf(vm)
	vm.Heap.Get(arr.ObjID).Proto = &proto
	if msg := errorMessage(t, vm, AccessorError(vm, arr.ObjID, size)); msg != "Gadget.prototype.size called on incompatible receiver an array." {
		t.Errorf("array receiver: %q", msg)
	}

	// Owner whose constructor is not an object.
	noCtor := vm.Plain(vm.Realm.ObjectProto)
	Accessors(vm, noCtor, []string{"size"})
	vm.Heap.Get(noCtor).Props.Insert(vm.Names.Constructor, NumValue(1), HiddenFlags)
	if msg := errorMessage(t, vm, AccessorError(vm, noCtor, size)); msg != ".prototype.size called on incompatible receiver a data object." {
		t.Errorf("non-object ctor: %q", msg)
	}

	// Owner whose constructor lacks a string name.
	unnamed := vm.Plain(vm.Realm.ObjectProto)
	vm.Ctor("Unnamed", 0, noopNative, unnamed, UndefValue())
	Accessors(vm, unnamed, []string{"size"})
	if msg := errorMessage(t, vm, AccessorError(vm, unnamed, size)); msg != ".prototype.size called on incompatible receiver a data object." {
		t.Errorf("unnamed ctor: %q", msg)
	}

	// No owner anywhere on the chain.
	if msg := errorMessage(t, vm, AccessorError(vm, vm.NewObject(), vm.Atoms.Intern("missing"))); msg != ".prototype.missing called on incompatible receiver a data object." {
		t.Errorf("missing owner: %q", msg)
	}
	if owner := findAccessorOwner(vm, vm.NewObject(), size); owner != nil {
		t.Error("expected no owner")
	}
	if resolveOwnerCtorName(vm, nil) != "" {
		t.Error("nil owner must resolve to empty name")
	}
}

// ---------------------------------------------------------------------------
// Module hooks and runtime support
// ---------------------------------------------------------------------------

func TestDefaultModuleHooksComplete(t *testing.T) {
	hooks := DefaultModuleHooks()
	rv := reflect.ValueOf(hooks)
	for i := 0; i < rv.NumField(); i++ {
		if rv.Field(i).IsNil() {
			t.Errorf("hook %s is nil", rv.Type().Field(i).Name)
		}
	}
	vm := newVM(t)
	if hooks.ObjectTagOf(vm, NumValue(1)) != "Object" {
		t.Error("primitive tag must be Object")
	}
	if _, ok := hooks.RegExpPrototypeProp(vm, vm.Atoms.Intern("nope")); ok {
		t.Error("unknown RegExp prop must be unanswered")
	}
	if msg := errorMessage(t, vm, hooks.ObjectThisSymbolError(vm, NumValue(1), "toString")); msg != "Symbol.prototype.toString requires that 'this' be a Symbol, got a number." {
		t.Errorf("this-symbol message = %q", msg)
	}
}

func TestModuleHooksOverride(t *testing.T) {
	vm := newVM(t)
	vm.Hooks.DateDisplay = func(float64) string { return "custom date" }
	vm.Hooks.RegExpPrototypeProp = func(*VM, Atom) (Value, bool) { return NumValue(9), true }
	Ensure(vm, LazyRegExp)
	if got := mustString(t, vm, kindObj(vm, ObjDate)); got != "custom date" {
		t.Fatalf("date hook = %q", got)
	}
	if got, err := AccessorRead(vm, vm.Realm.Std.RegExp, vm.Atoms.Intern("anything")); err != nil || got.Num != 9 {
		t.Fatalf("regexp hook = %+v %v", got, err)
	}
}

func TestRuntimeSupport(t *testing.T) {
	vm := newVM(t)

	// TypeOf covers every value kind.
	typeCases := map[string]Value{
		"undefined": UndefValue(), "object": NullValue(), "boolean": BoolValue(true),
		"number": NumValue(0), "string": str(vm, ""), "symbol": SymbolValue(0),
		"bigint": BigIntValue("0"), "function": kindObj(vm, ObjClosure),
	}
	for want, v := range typeCases {
		if got := vm.TypeOf(v); got != want {
			t.Errorf("TypeOf = %q, want %q", got, want)
		}
	}
	if vm.TypeOf(UninitValue()) != "undefined" || vm.TypeOf(Value{Kind: ValueKind(99)}) != "undefined" {
		t.Error("TypeOf fallbacks")
	}
	if vm.TypeOf(ObjValue(vm.NewObject())) != "object" {
		t.Error("TypeOf object")
	}

	// StringOf / NumberOf fallbacks and hook overrides.
	if s, _ := vm.StringOf(Value{Kind: ValueKind(99)}); vm.Text(s) != "[object Object]" {
		t.Error("StringOf fallback")
	}
	if n, _ := vm.NumberOf(Value{Kind: ValueKind(99)}); !math.IsNaN(n) {
		t.Error("NumberOf fallback")
	}
	if n, _ := vm.NumberOf(BoolValue(false)); n != 0 {
		t.Error("NumberOf(false)")
	}
	vm.OnStringOf = func(vm *VM, _ Value) (StrID, error) { return vm.Atoms.InternStr("hooked"), nil }
	vm.OnNumberOf = func(*VM, Value) (float64, error) { return 77, nil }
	if got := mustString(t, vm, NumValue(1)); got != "hooked" {
		t.Errorf("StringOf hook = %q", got)
	}
	if n, _ := BuiltinNumber(vm, NumValue(1)); n != 77 {
		t.Errorf("NumberOf hook = %v", n)
	}

	// GetCalling, AsObj and interner edges.
	if _, ok := NumValue(1).AsObj(); ok {
		t.Error("AsObj on number")
	}
	if vm.Atoms.Text(Atom(1<<30)) != "" {
		t.Error("out-of-range atom text")
	}
	var zero Strings
	if _, ok := zero.Lookup("x"); ok {
		t.Error("zero Strings lookup")
	}
	if zero.Intern("x") != 0 {
		t.Error("zero Strings intern")
	}
	var props Props
	if _, ok := props.Get(1); ok {
		t.Error("empty props get")
	}
	if _, ok := props.GetEntry(1); ok {
		t.Error("empty props entry")
	}
	if _, ok := vm.Heap.Get(vm.Realm.ObjectProto).Props.GetEntry(Atom(1 << 30)); ok {
		t.Error("missing entry")
	}

	// Errors created before Setup have no prototype.
	scratch := NewScratchVM()
	if e := scratch.TypeError("early"); scratch.Heap.Get(e.ObjID).Proto != nil {
		t.Error("pre-setup error must have no prototype")
	}
	if ExternalText("ok\xff") != "ok�" {
		t.Error("ExternalText")
	}
}

func TestPropsInsertOverwrites(t *testing.T) {
	vm := newVM(t)
	target := vm.NewObject()
	vm.Constant(target, "k", NumValue(1))
	vm.DefineHidden(target, vm.Atoms.Intern("k"), NumValue(2))
	props := vm.Heap.Get(target).Props
	entry, ok := props.GetEntry(vm.Atoms.Intern("k"))
	if !ok || len(props.entries) != 1 || entry.Value.Num != 2 || entry.Flags != HiddenFlags {
		t.Fatalf("overwrite = %+v (ok=%v)", entry, ok)
	}
	if _, ok := props.GetEntry(vm.Atoms.Intern("missing")); ok {
		t.Error("expected missing key lookup on non-empty Props to return false")
	}
}

func TestRangeErrorAndDefaultTagNonObject(t *testing.T) {
	// Verify RangeError prototype wiring, BuiltinString formatting, and default non-object tag.
	vm := newVM(t)
	errVal := vm.RangeError("Invalid string length")
	if errVal.Kind != KindObj {
		t.Fatalf("RangeError kind = %v, want KindObj", errVal.Kind)
	}
	obj := vm.Heap.Get(errVal.ObjID)
	if obj.Kind != ObjError {
		t.Fatalf("RangeError obj kind = %v, want ObjError", obj.Kind)
	}
	if obj.Proto == nil || *obj.Proto != vm.Realm.RangeErrorProto {
		t.Fatalf("RangeError proto = %v, want %v", obj.Proto, vm.Realm.RangeErrorProto)
	}
	got, err := BuiltinString(vm, errVal)
	if err != nil {
		t.Fatalf("BuiltinString(RangeError) err = %v", err)
	}
	if got != "RangeError: Invalid string length" {
		t.Fatalf("BuiltinString(RangeError) = %q, want %q", got, "RangeError: Invalid string length")
	}
	if tag := DefaultModuleHooks().ObjectTagOf(vm, NumValue(42)); tag != "Object" {
		t.Fatalf("ObjectTagOf(42) = %q, want %q", tag, "Object")
	}
}
