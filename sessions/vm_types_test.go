package sessions

import (
	"bytes"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/aperturerobotics/isojs/compiler"
)

func vtPtrU64(v uint64) *uint64 { return &v }
func vtPtrInt(v int) *int       { return &v }

func vtNativeFn(vm *VM) Value {
	p := vm.FunctionProto
	id := vm.Alloc(Obj{Proto: &p, Kind: ObjNative, Native: &NativeData{FnIndex: -1}})
	return ValueObj(id)
}

func vtBytesObj(vm *VM, elem BytesElemKind, buf []byte) Value {
	p := vm.ObjectProto
	id := vm.Alloc(Obj{Proto: &p, Kind: ObjBytes, Bytes: &BytesData{Elem: elem, Len: len(buf), Buf: buf}})
	return ValueObj(id)
}

func TestErrorTypesMessages(t *testing.T) {
	// Verify Error() messages for Diagnostic, SnapshotError, and SuspendError.
	var err error = &Diagnostic{Kind: DiagnosticTimeout, Message: "timed out"}
	if err.Error() != "timed out" {
		t.Fatalf("Diagnostic.Error() = %q", err.Error())
	}
	err = &SnapshotError{Message: "bad snapshot"}
	if err.Error() != "bad snapshot" {
		t.Fatalf("SnapshotError.Error() = %q", err.Error())
	}
	err = &SuspendError{Refusal: RefusalSuspendGuard, Message: "guarded"}
	if err.Error() != "guarded" {
		t.Fatalf("SuspendError.Error() = %q", err.Error())
	}
}

func TestSnapshotAccessorsNilReceiver(t *testing.T) {
	// Verify BuildID and BytecodeHash handle nil and populated Snapshot receivers.
	var s *Snapshot
	if s.BuildID() != "" || s.BytecodeHash() != 0 {
		t.Fatal("nil snapshot accessors should return zero values")
	}
	s = &Snapshot{buildID: "b1", bytecodeHash: 42}
	if s.BuildID() != "b1" || s.BytecodeHash() != 42 {
		t.Fatalf("got %q/%d", s.BuildID(), s.BytecodeHash())
	}
}

func TestCaptureRefusals(t *testing.T) {
	// Verify Capture returns the expected refusal code for non-capturable VM states.
	tests := []struct {
		name    string
		setup   func(vm *VM) *VM
		refusal Refusal
	}{
		{"nil vm", func(*VM) *VM { return nil }, RefusalSessionFailed},
		{"fatal", func(vm *VM) *VM { vm.Fatal = &Diagnostic{Message: "boom"}; return vm }, RefusalSessionFailed},
		{"live", func(vm *VM) *VM { vm.Live = &LiveRoots{}; return vm }, RefusalNotSnapshotable},
		{"sync", func(vm *VM) *VM { vm.Host.SyncDepth = 1; return vm }, RefusalHostCallInFlight},
		{"guard", func(vm *VM) *VM { vm.Host.SuspendGuards = 1; return vm }, RefusalSuspendGuard},
		{"streaming", func(vm *VM) *VM { vm.Host.StreamingResponses = 1; return vm }, RefusalStreamingResponse},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			snap, err := Capture(tc.setup(NewVM(Limits{})), "b", 1)
			if snap != nil {
				t.Fatal("expected nil snapshot")
			}
			se, ok := err.(*SuspendError)
			if !ok || se.Refusal != tc.refusal || se.Error() == "" {
				t.Fatalf("got err %#v", err)
			}
		})
	}
	// Fatal message propagates.
	vm := NewVM(Limits{})
	vm.Fatal = &Diagnostic{Message: "boom"}
	if _, err := Capture(vm, "b", 1); err == nil || err.Error() != "boom" {
		t.Fatalf("expected fatal message, got %v", err)
	}
}

func TestCaptureSuccess(t *testing.T) {
	// Without session exports.
	vm := NewVM(Limits{})
	snap, err := Capture(vm, "build", 7)
	if err != nil || snap.BuildID() != "build" || snap.BytecodeHash() != 7 || snap.exports.Kind != KindUndef {
		t.Fatalf("snap=%+v err=%v", snap, err)
	}

	// With exports, globals, and modules.
	vm = NewVM(Limits{})
	exp := ValueNum(3)
	vm.Session = &SessionState{Exports: &exp}
	vm.GlobalMap[vm.Atoms.Intern("g")] = ValueBool(true)
	mod := &CompiledModule{Name: "m"}
	vm.LoadedModules = append(vm.LoadedModules, mod)
	snap, err = Capture(vm, "build", 8)
	if err != nil {
		t.Fatal(err)
	}
	if snap.exports != exp || snap.globals["g"] != ValueBool(true) || len(snap.modules) != 1 || snap.modules[0] != mod {
		t.Fatalf("unexpected snapshot contents: %+v", snap)
	}
	// Module slice is a copy.
	vm.LoadedModules[0] = nil
	if snap.modules[0] != mod {
		t.Fatal("snapshot modules should not alias VM modules")
	}
	// Session present without exports.
	vm2 := NewVM(Limits{})
	vm2.Session = &SessionState{}
	if snap, err := Capture(vm2, "", 0); err != nil || snap.exports.Kind != KindUndef {
		t.Fatalf("snap=%+v err=%v", snap, err)
	}
}

func TestLimitsValidate(t *testing.T) {
	tests := []struct {
		name    string
		limits  Limits
		wantErr string
	}{
		{"empty", Limits{}, ""},
		{"all valid", Limits{TimeoutMs: vtPtrU64(1), SliceMs: vtPtrU64(1), MaxHeapBytes: vtPtrU64(1), MaxSourceBytes: vtPtrInt(1)}, ""},
		{"timeout zero", Limits{TimeoutMs: vtPtrU64(0)}, "timeout_ms must be greater than zero"},
		{"slice zero", Limits{SliceMs: vtPtrU64(0)}, "slice_ms must be greater than zero"},
		{"heap zero", Limits{MaxHeapBytes: vtPtrU64(0)}, "max_heap_bytes must be greater than zero"},
		{"source zero", Limits{MaxSourceBytes: vtPtrInt(0)}, "max_source_bytes must be greater than zero"},
		{"source negative", Limits{MaxSourceBytes: vtPtrInt(-5)}, "max_source_bytes must be greater than zero"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.limits.Validate()
			switch {
			case tc.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			case tc.wantErr != "" && (err == nil || err.Error() != tc.wantErr):
				t.Fatalf("got %v, want %q", err, tc.wantErr)
			}
		})
	}
	if (Limits{}).SourceLimit() != compiler.DefaultMaxSourceBytes || (Limits{MaxSourceBytes: vtPtrInt(9)}).SourceLimit() != 9 {
		t.Fatal("SourceLimit mismatch")
	}
}

func TestValueToDataAllKinds(t *testing.T) {
	vm := NewVM(Limits{})
	for _, v := range []Value{ValueUndef(), ValueUninit(), ValueNull(), ValueSym(1), ValueBig(0), ValueObj(ObjID(1 << 30))} {
		if d := ValueToData(vm, v); d != nil {
			t.Fatalf("ValueToData(kind %d) = %#v, want nil", v.Kind, d)
		}
	}
	if d := ValueToData(vm, Value{Kind: ValueKind(200)}); d != nil {
		t.Fatalf("unknown kind should map to nil, got %#v", d)
	}
	if d := ValueToData(vm, ValueBool(true)); d != true {
		t.Fatalf("bool: %#v", d)
	}
	if d := ValueToData(vm, ValueNum(1.5)); d != 1.5 {
		t.Fatalf("num: %#v", d)
	}
	if d := ValueToData(vm, vm.StringOfStr("hi")); d != "hi" {
		t.Fatalf("str: %#v", d)
	}
	if d := ValueToData(vm, vm.StringOfStr("a\xffb")); d != "a�b" {
		t.Fatalf("invalid utf8 str: %#v", d)
	}

	// Arrays, including uninit holes.
	arr := vm.NewArray([]Value{ValueNum(1), ValueUninit(), vm.StringOfStr("x")})
	if d := ValueToData(vm, arr); !reflect.DeepEqual(d, []Data{1.0, nil, "x"}) {
		t.Fatalf("array: %#v", d)
	}

	// Bytes are copied; nil BytesData yields nil slice.
	buf := []byte{1, 2, 3}
	bv := vtBytesObj(vm, ElemUint8, buf)
	got, ok := ValueToData(vm, bv).([]byte)
	if !ok || !bytes.Equal(got, buf) {
		t.Fatalf("bytes: %#v", got)
	}
	got[0] = 99
	if buf[0] != 1 {
		t.Fatal("ValueToData bytes must copy")
	}
	p := vm.ObjectProto
	nilBytes := ValueObj(vm.Alloc(Obj{Proto: &p, Kind: ObjBytes}))
	if d, ok := ValueToData(vm, nilBytes).([]byte); !ok || d != nil {
		t.Fatalf("nil bytes: %#v", d)
	}

	// Objects include only enumerable, non-symbol keys.
	oid := vm.NewObject()
	vm.Heap.Objs[oid].Props = []Prop{
		{Key: vm.Atoms.Intern("a"), Flags: PropEnumerable, Val: ValueNum(1)},
		{Key: vm.Atoms.Intern("hidden"), Flags: PropWritable, Val: ValueNum(2)},
		{Key: Atom(3), Flags: PropEnumerable, Val: ValueNum(3)},
		{Key: vm.Atoms.Intern("nested"), Flags: PropEnumerable, Val: vm.NewArray([]Value{ValueBool(false)})},
	}
	want := map[string]Data{"a": 1.0, "nested": []Data{false}}
	if d := ValueToData(vm, ValueObj(oid)); !reflect.DeepEqual(d, want) {
		t.Fatalf("object: %#v", d)
	}
	// Functions are ordinary-ish objects and map to an (empty) map.
	if d, ok := ValueToData(vm, vtNativeFn(vm)).(map[string]Data); !ok || len(d) != 0 {
		t.Fatalf("function: %#v", d)
	}
}

func TestDataToValueAllKinds(t *testing.T) {
	vm := NewVM(Limits{})
	if v := DataToValue(vm, nil); v.Kind != KindNull {
		t.Fatalf("nil: %+v", v)
	}
	if v := DataToValue(vm, true); v != ValueBool(true) {
		t.Fatalf("bool: %+v", v)
	}
	if v := DataToValue(vm, 3); v != ValueNum(3) {
		t.Fatalf("int: %+v", v)
	}
	if v := DataToValue(vm, int64(-4)); v != ValueNum(-4) {
		t.Fatalf("int64: %+v", v)
	}
	if v := DataToValue(vm, 2.5); v != ValueNum(2.5) {
		t.Fatalf("float64: %+v", v)
	}
	// Unsupported types (uint64, float32, structs, funcs) map to undefined.
	for _, d := range []Data{uint64(5), float32(1), struct{}{}, func() {}} {
		if v := DataToValue(vm, d); v.Kind != KindUndef {
			t.Fatalf("unsupported %T: %+v", d, v)
		}
	}
	sv := DataToValue(vm, "a\xffb")
	if sv.Kind != KindStr || vm.Text(StrID(sv.ID)) != "a�b" {
		t.Fatalf("string: %+v", sv)
	}

	src := []byte{7, 8}
	bv := DataToValue(vm, src)
	o := vm.Heap.Objs[bv.ID]
	if bv.Kind != KindObj || o.Kind != ObjBytes || o.Bytes.Elem != ElemUint8 || o.Bytes.Len != 2 || !bytes.Equal(o.Bytes.Buf, src) {
		t.Fatalf("bytes: %+v", o)
	}
	src[0] = 0
	if o.Bytes.Buf[0] != 7 {
		t.Fatal("DataToValue bytes must copy")
	}

	in := map[string]Data{"list": []Data{1, "s", nil}, "flag": false}
	ov := DataToValue(vm, in)
	if ov.Kind != KindObj || vm.Heap.Objs[ov.ID].Kind != ObjOrdinary {
		t.Fatalf("object: %+v", ov)
	}
	back := ValueToData(vm, ov)
	want := map[string]Data{"list": []Data{1.0, "s", nil}, "flag": false}
	if !reflect.DeepEqual(back, want) {
		t.Fatalf("round trip: %#v", back)
	}
}

func TestTypeOfAllKinds(t *testing.T) {
	vm := NewVM(Limits{})
	tests := []struct {
		v    Value
		want string
	}{
		{ValueUndef(), "undefined"},
		{ValueUninit(), "undefined"},
		{ValueNull(), "object"},
		{ValueBool(false), "boolean"},
		{ValueNum(1), "number"},
		{vm.StringOfStr("s"), "string"},
		{ValueSym(1), "symbol"},
		{ValueBig(0), "bigint"},
		{ValueObj(vm.NewObject()), "object"},
		{vtNativeFn(vm), "function"},
		{ValueObj(ObjID(1 << 30)), "object"},
		{Value{Kind: ValueKind(99)}, "undefined"},
	}
	for _, tc := range tests {
		if got := vm.TypeOf(tc.v); got != tc.want {
			t.Errorf("TypeOf(%+v) = %q, want %q", tc.v, got, tc.want)
		}
	}
	// Freed callable is no longer callable.
	fn := vtNativeFn(vm)
	vm.Heap.Objs[fn.ID].Freed = true
	if vm.TypeOf(fn) != "object" {
		t.Fatal("freed function should report object")
	}
}

func TestOpReadElem(t *testing.T) {
	vm := NewVM(Limits{})

	// Primitives and out-of-range object IDs are rejected.
	for _, target := range []Value{ValueUndef(), ValueNum(1), vm.StringOfStr("abc"), ValueObj(ObjID(1 << 30))} {
		if _, errVal := vm.OpReadElem(target, ValueNum(0)); errVal == nil {
			t.Fatalf("expected error reading element of %+v", target)
		}
	}

	arr := vm.NewArray([]Value{ValueNum(10), ValueUninit()})
	check := func(target, key Value, want Value) {
		t.Helper()
		res, errVal := vm.OpReadElem(target, key)
		if errVal != nil {
			t.Fatalf("unexpected error: %s", FormatValReadonly(vm, *errVal))
		}
		if res.Val != want {
			t.Fatalf("OpReadElem(%+v) = %+v, want %+v", key, res.Val, want)
		}
	}
	check(arr, ValueNum(0), ValueNum(10))
	check(arr, ValueNum(1), ValueUndef())   // hole
	check(arr, ValueNum(5), ValueUndef())   // out of bounds
	check(arr, ValueNum(-1), ValueUndef())  // negative -> string key path
	check(arr, ValueNum(0.5), ValueUndef()) // fractional -> string key path
	check(arr, vm.StringOfStr("length"), ValueNum(2))
	check(arr, vm.StringOfStr("0"), ValueNum(10))

	u8 := vtBytesObj(vm, ElemUint8, []byte{5, 6})
	check(u8, ValueNum(1), ValueNum(6))
	check(u8, ValueNum(2), ValueUndef())
	i32 := vtBytesObj(vm, ElemInt32, []byte{1, 0, 0, 0})
	check(i32, ValueNum(0), ValueUndef())

	// Objects: data props, getters, and missing keys.
	oid := vm.NewObject()
	getter := vtNativeFn(vm)
	vm.Heap.Objs[oid].Props = []Prop{
		{Key: vm.Atoms.Intern("0"), Flags: PropEnumerable | PropWritable, Val: ValueBool(true)},
		{Key: vm.Atoms.Intern("g"), Flags: PropAccessor, Getter: getter},
		{Key: vm.Atoms.Intern("w"), Flags: PropAccessor},
	}
	obj := ValueObj(oid)
	check(obj, ValueNum(0), ValueBool(true))
	check(obj, vm.StringOfStr("missing"), ValueUndef())
	check(obj, vm.StringOfStr("w"), ValueUndef())
	res, errVal := vm.OpReadElem(obj, vm.StringOfStr("g"))
	if errVal != nil || !res.IsGetter || res.Val != getter {
		t.Fatalf("getter read: %+v %v", res, errVal)
	}
	// Prototype chain lookup.
	vm.Heap.Objs[vm.ObjectProto].Props = append(vm.Heap.Objs[vm.ObjectProto].Props,
		Prop{Key: vm.Atoms.Intern("inherited"), Flags: PropWritable, Val: ValueNum(9)})
	check(obj, vm.StringOfStr("inherited"), ValueNum(9))
}

func TestOpWriteElem(t *testing.T) {
	vm := NewVM(Limits{})

	for _, target := range []Value{ValueNull(), ValueBool(true), vm.StringOfStr("abc"), ValueObj(ObjID(1 << 30))} {
		if _, errVal := vm.OpWriteElem(target, ValueNum(0), ValueNum(1)); errVal == nil {
			t.Fatalf("expected error writing element of %+v", target)
		}
	}

	mustWrite := func(target, key, val Value) *Value {
		t.Helper()
		setter, errVal := vm.OpWriteElem(target, key, val)
		if errVal != nil {
			t.Fatalf("unexpected error: %s", FormatValReadonly(vm, *errVal))
		}
		return setter
	}

	// Arrays: in-range overwrite, growth with holes, frozen/sealed/non-extensible.
	arr := vm.NewArray([]Value{ValueNum(1)})
	mustWrite(arr, ValueNum(0), ValueNum(2))
	mustWrite(arr, ValueNum(3), ValueNum(4))
	items := vm.Heap.Objs[arr.ID].Items
	if len(items) != 4 || items[0] != ValueNum(2) || items[1].Kind != KindUninit || items[3] != ValueNum(4) {
		t.Fatalf("array items: %+v", items)
	}
	// Negative / non-index keys become named properties.
	mustWrite(arr, ValueNum(-1), ValueNum(7))
	mustWrite(arr, vm.StringOfStr("foo"), ValueNum(8))
	if p := vm.Heap.Objs[arr.ID].PropFind(vm.Atoms.Intern("-1")); p == nil || p.Val != ValueNum(7) {
		t.Fatal("negative key should be stored as named property")
	}
	if p := vm.Heap.Objs[arr.ID].PropFind(vm.Atoms.Intern("foo")); p == nil || p.Val != ValueNum(8) {
		t.Fatal("string key should be stored as named property")
	}

	frozen := vm.NewArray([]Value{ValueNum(1)})
	vm.Heap.Objs[frozen.ID].Flags |= FlagFrozen
	if _, errVal := vm.OpWriteElem(frozen, ValueNum(0), ValueNum(2)); errVal == nil {
		t.Fatal("expected frozen array error")
	}
	for _, flag := range []uint16{FlagSealed, FlagNonExtensible} {
		a := vm.NewArray([]Value{ValueNum(1)})
		vm.Heap.Objs[a.ID].Flags |= flag
		mustWrite(a, ValueNum(0), ValueNum(5)) // in-range ok
		if _, errVal := vm.OpWriteElem(a, ValueNum(1), ValueNum(2)); errVal == nil {
			t.Fatalf("expected non-extensible error for flag %d", flag)
		}
	}

	// Uint8 bytes: in range numeric, non-numeric => 0, out of range ignored; other elem kinds ignored.
	u8 := vtBytesObj(vm, ElemUint8, []byte{0, 0})
	mustWrite(u8, ValueNum(0), ValueNum(258))
	mustWrite(u8, ValueNum(1), vm.StringOfStr("x"))
	mustWrite(u8, ValueNum(9), ValueNum(1))
	if b := vm.Heap.Objs[u8.ID].Bytes.Buf; b[0] != 2 || b[1] != 0 || len(b) != 2 {
		t.Fatalf("u8 buf: %v", b)
	}
	f64 := vtBytesObj(vm, ElemFloat64, make([]byte, 8))
	mustWrite(f64, ValueNum(0), ValueNum(1))
	if !bytes.Equal(vm.Heap.Objs[f64.ID].Bytes.Buf, make([]byte, 8)) {
		t.Fatal("float64 view should not be written via OpWriteElem")
	}

	// Objects: data, setter, getter-only, read-only, frozen, non-extensible.
	oid := vm.NewObject()
	setter := vtNativeFn(vm)
	vm.Heap.Objs[oid].Props = []Prop{
		{Key: vm.Atoms.Intern("data"), Flags: PropWritable, Val: ValueNum(0)},
		{Key: vm.Atoms.Intern("s"), Flags: PropAccessor, Setter: setter},
		{Key: vm.Atoms.Intern("g"), Flags: PropAccessor, Getter: vtNativeFn(vm)},
		{Key: vm.Atoms.Intern("ro"), Val: ValueNum(1)},
	}
	obj := ValueObj(oid)
	mustWrite(obj, vm.StringOfStr("data"), ValueNum(5))
	if vm.Heap.Objs[oid].PropFind(vm.Atoms.Intern("data")).Val != ValueNum(5) {
		t.Fatal("data property not updated")
	}
	if s := mustWrite(obj, vm.StringOfStr("s"), ValueNum(1)); s == nil || *s != setter {
		t.Fatalf("expected setter, got %v", s)
	}
	for _, k := range []string{"g", "ro"} {
		if _, errVal := vm.OpWriteElem(obj, vm.StringOfStr(k), ValueNum(1)); errVal == nil {
			t.Fatalf("expected error writing %q", k)
		}
	}
	mustWrite(obj, ValueNum(2), ValueNum(3)) // new numeric key on ordinary object
	if p := vm.Heap.Objs[oid].PropFind(vm.Atoms.Intern("2")); p == nil || p.Val != ValueNum(3) {
		t.Fatal("numeric key on object should become property")
	}
	vm.Heap.Objs[oid].Flags |= FlagFrozen
	if _, errVal := vm.OpWriteElem(obj, vm.StringOfStr("data"), ValueNum(1)); errVal == nil {
		t.Fatal("expected frozen object error")
	}
	ne := ValueObj(vm.NewObject())
	vm.Heap.Objs[ne.ID].Flags |= FlagNonExtensible
	if _, errVal := vm.OpWriteElem(ne, vm.StringOfStr("new"), ValueNum(1)); errVal == nil {
		t.Fatal("expected non-extensible error")
	}
}

func TestHostCtxTypeHelpersEdgeCases(t *testing.T) {
	vm := NewVM(Limits{})
	c := NewHostCtx(vm, nil)

	arr := ValOf(vm.NewArray(nil))
	if !c.IsArray(arr) || c.IsArray(ValOf(ValueObj(vm.NewObject()))) || c.IsArray(Num(1)) || c.IsArray(ValOf(ValueObj(ObjID(1<<30)))) {
		t.Fatal("IsArray mismatch")
	}

	// Text: non-strings, ASCII, non-ASCII, and invalid UTF-8.
	if s, ok := c.Text(Num(1)); ok || s != "" {
		t.Fatal("Text on number should fail")
	}
	if s, ok := c.Text(Undefined()); ok || s != "" {
		t.Fatal("Text on undefined should fail")
	}
	if s, ok := c.Text(c.String("plain")); !ok || s != "plain" {
		t.Fatalf("ascii text: %q %v", s, ok)
	}
	if s, ok := c.Text(c.String("héllo")); !ok || s != "héllo" {
		t.Fatalf("non-ascii text: %q %v", s, ok)
	}
	if s, ok := c.Text(c.String("")); !ok || s != "" {
		t.Fatalf("empty text: %q %v", s, ok)
	}
	if s, ok := c.Text(c.String("x\xff")); !ok || s != "x�" {
		t.Fatalf("invalid utf8 text: %q %v", s, ok)
	}
	// Out-of-range string ID falls back to empty text.
	if s, ok := c.Text(ValOf(ValueStr(StrID(1 << 30)))); !ok || s != "" {
		t.Fatalf("out-of-range string: %q %v", s, ok)
	}

	called := false
	if c.WithStr(Bool(true), func(string) { called = true }) || called {
		t.Fatal("WithStr should not call f for non-strings")
	}
	var got string
	if !c.WithStr(c.String("abc"), func(s string) { got = s }) || got != "abc" {
		t.Fatalf("WithStr got %q", got)
	}

	// Bytes: non-object, out-of-range, non-bytes object, nil BytesData, valid.
	if b, ok := c.Bytes(Num(1)); ok || b != nil {
		t.Fatal("Bytes on number should fail")
	}
	if _, ok := c.Bytes(ValOf(ValueObj(ObjID(1 << 30)))); ok {
		t.Fatal("Bytes on out-of-range id should fail")
	}
	if _, ok := c.Bytes(arr); ok {
		t.Fatal("Bytes on array should fail")
	}
	p := vm.ObjectProto
	if _, ok := c.Bytes(ValOf(ValueObj(vm.Alloc(Obj{Proto: &p, Kind: ObjBytes})))); ok {
		t.Fatal("Bytes with nil BytesData should fail")
	}
	bv := vtBytesObj(vm, ElemArrayBuffer, []byte{1, 2})
	if b, ok := c.BytesMut(ValOf(bv)); !ok || !bytes.Equal(b, []byte{1, 2}) {
		t.Fatalf("BytesMut: %v %v", b, ok)
	}

	// String interning: same text yields same value.
	if c.String("k").v != c.String("k").v {
		t.Fatal("String should intern")
	}

	// Keys: non-object, out-of-range, symbol and non-enumerable keys skipped, array indices first.
	if c.Keys(Num(1)) != nil || c.Keys(c.String("s")) != nil {
		t.Fatal("Keys on primitives should be nil")
	}
	if k := c.Keys(ValOf(ValueObj(ObjID(1 << 30)))); len(k) != 0 {
		t.Fatalf("Keys on out-of-range id: %v", k)
	}
	if k := c.Keys(ValOf(ValueObj(vm.NewObject()))); len(k) != 0 {
		t.Fatalf("Keys on empty object: %v", k)
	}
	a2 := vm.NewArray([]Value{ValueNum(1), ValueUninit(), ValueNum(3)})
	vm.Heap.Objs[a2.ID].Props = []Prop{
		{Key: vm.Atoms.Intern("e"), Flags: PropEnumerable},
		{Key: vm.Atoms.Intern("ne"), Flags: PropWritable},
		{Key: Atom(2), Flags: PropEnumerable},
	}
	var names []string
	for _, k := range c.Keys(ValOf(a2)) {
		s, _ := c.Text(k)
		names = append(names, s)
	}
	if !reflect.DeepEqual(names, []string{"0", "2", "e"}) {
		t.Fatalf("Keys = %v", names)
	}
}

func TestChargeHeap(t *testing.T) {
	vm := NewVM(Limits{})
	vm.ChargeHeap(1 << 40) // no meter: no-op
	if vm.Fatal != nil {
		t.Fatal("ChargeHeap without meter should not set fatal")
	}

	vm.HeapMeter = &HeapMeter{Limit: 0}
	vm.ChargeHeap(1 << 20) // zero limit means unlimited
	if vm.Fatal != nil || vm.HeapMeter.Charged != 1<<20 {
		t.Fatalf("zero limit: fatal=%v charged=%d", vm.Fatal, vm.HeapMeter.Charged)
	}

	vm.HeapMeter = &HeapMeter{Limit: 100}
	vm.ChargeHeap(100)
	if vm.Fatal != nil {
		t.Fatal("charging up to the limit should not be fatal")
	}
	vm.ChargeHeap(1)
	if vm.Fatal == nil || vm.Fatal.Kind != DiagnosticMemoryLimit {
		t.Fatalf("expected memory limit fatal, got %+v", vm.Fatal)
	}
	first := vm.Fatal
	vm.ChargeHeap(1)
	if vm.Fatal != first {
		t.Fatal("existing fatal should not be replaced")
	}

	// Pre-existing different fatal is preserved.
	vm2 := NewVM(Limits{MaxHeapBytes: vtPtrU64(1 << 30)})
	prior := &Diagnostic{Kind: DiagnosticTimeout, Message: "t"}
	vm2.Fatal = prior
	vm2.HeapMeter.Limit = 1
	vm2.ChargeHeap(10)
	if vm2.Fatal != prior {
		t.Fatal("ChargeHeap overwrote an existing fatal")
	}
}

func TestGCCollectFull(t *testing.T) {
	vm := NewVM(Limits{})
	kept := ValueObj(vm.NewObject())
	vm.GlobalMap[vm.Atoms.Intern("kept")] = kept
	garbage := vm.NewObject()

	vm.GCCollectFull()
	if vm.GCPending() || !vm.Heap.Objs[garbage].Freed || vm.Heap.Objs[kept.ID].Freed {
		t.Fatalf("after full GC: pending=%v garbageFreed=%v keptFreed=%v",
			vm.GCPending(), vm.Heap.Objs[garbage].Freed, vm.Heap.Objs[kept.ID].Freed)
	}
	if vm.Heap.Debt != 0 {
		t.Fatalf("debt should reset, got %d", vm.Heap.Debt)
	}

	// Collect while a cycle is already mid-flight finishes it first.
	g2 := vm.NewObject()
	vm.GCStart()
	if !vm.GCPending() {
		t.Fatal("expected pending cycle")
	}
	vm.GCCollectFull()
	if vm.GCPending() || !vm.Heap.Objs[g2].Freed {
		t.Fatal("expected mid-flight cycle to finish and collect garbage")
	}

	// Unknown phase resets to idle.
	vm.Heap.Phase = GCPhase(99)
	if !vm.GCStepOne() || vm.Heap.Phase != GCIdle {
		t.Fatal("unknown phase should reset to idle")
	}
}

func TestAtomTableTextAndIndex(t *testing.T) {
	at := NewAtomTable()
	if at.Text(Atom(0)) != "" || at.Text(Atom(1)) != "Symbol(1)" || at.Text(Atom(1<<20)) != "" {
		t.Fatal("Text mismatch")
	}
	if a := at.Intern("x"); at.Intern("x") != a || at.Text(a) != "x" || !at.Bufs[a].ASCII {
		t.Fatal("Intern should be idempotent and ASCII-tagged")
	}
	if a := at.Intern("é"); at.Bufs[a].ASCII {
		t.Fatal("non-ASCII atom tagged ASCII")
	}
	tests := []struct {
		s    string
		want uint32
		ok   bool
	}{
		{"0", 0, true},
		{"7", 7, true},
		{"4294967294", 4294967294, true},
		{"4294967295", 0, false}, // == MaxArrayLen
		{"4294967296", 0, false}, // overflow
		{"", 0, false},
		{"01", 0, false},
		{"-1", 0, false},
		{"1.5", 0, false},
		{"abc", 0, false},
	}
	for _, tc := range tests {
		idx, ok := at.Index(at.Intern(tc.s))
		if idx != tc.want || ok != tc.ok {
			t.Errorf("Index(%q) = %d,%v want %d,%v", tc.s, idx, ok, tc.want, tc.ok)
		}
	}
	if _, ok := at.Index(Atom(1 << 20)); ok {
		t.Fatal("out-of-range atom should not be an index")
	}
}

func TestBytesElemKindName(t *testing.T) {
	want := map[BytesElemKind]string{
		ElemUint8:          "Uint8Array",
		ElemInt32:          "Int32Array",
		ElemFloat64:        "Float64Array",
		ElemArrayBuffer:    "ArrayBuffer",
		ElemDataView:       "DataView",
		BytesElemKind(200): "Bytes",
	}
	for k, name := range want {
		if k.Name() != name {
			t.Errorf("%d.Name() = %q, want %q", k, k.Name(), name)
		}
	}
	if !ElemUint8.HasElements() || ElemArrayBuffer.HasElements() || ElemDataView.HasElements() {
		t.Fatal("HasElements mismatch")
	}
}

func TestCPUMeterLeave(t *testing.T) {
	var c CPUMeter
	c.Leave(true) // not active: no accumulation
	if c.Total != 0 || c.Active {
		t.Fatalf("inactive leave: %+v", c)
	}

	c.EnterAt(time.Now().Add(-time.Hour))
	c.Leave(false) // active but not accumulating
	if c.Total != 0 || c.Active {
		t.Fatalf("leave without accumulate: %+v", c)
	}

	c.EnterAt(time.Now().Add(-time.Hour))
	c.Leave(true)
	if c.Total < time.Hour || c.Active {
		t.Fatalf("leave with accumulate: %+v", c)
	}

	c.Enter()
	if !c.Active {
		t.Fatal("Enter should activate")
	}
	c.Reset()
	if c.Active || c.Total != 0 {
		t.Fatalf("Reset: %+v", c)
	}
}

func TestNumToStringSpecials(t *testing.T) {
	tests := map[float64]string{0: "0", 1.5: "1.5", -2: "-2"}
	for n, want := range tests {
		if got := NumToString(n); got != want {
			t.Errorf("NumToString(%v) = %q", n, got)
		}
	}
	if NumToString(math.NaN()) != "NaN" || NumToString(math.Inf(1)) != "Infinity" ||
		NumToString(math.Inf(-1)) != "-Infinity" || NumToString(math.Copysign(0, -1)) != "0" {
		t.Fatal("special NumToString mismatch")
	}
}

func TestElemOpsOnHostItems(t *testing.T) {
	// Verify OpReadElem and OpWriteElem delegate to host-item get/set hooks and propagate errors.
	vm := NewVM(Limits{})
	direct := func(fn func(vm *VM, this Value, args []Value) (Value, *Value)) Value {
		p := vm.FunctionProto
		return ValueObj(vm.Alloc(Obj{Proto: &p, Kind: ObjNative, Native: &NativeData{FnIndex: -1, Direct: fn}}))
	}
	var gotKey string
	var gotIndexed bool
	get := direct(func(vm *VM, _ Value, args []Value) (Value, *Value) {
		gotKey = vm.Text(StrID(args[0].ID))
		gotIndexed = args[1].Bool
		return ValueNum(42), nil
	})
	var setVal Value
	set := direct(func(vm *VM, _ Value, args []Value) (Value, *Value) {
		gotKey = vm.Text(StrID(args[0].ID))
		setVal = args[1]
		return ValueUndef(), nil
	})
	fail := direct(func(vm *VM, _ Value, _ []Value) (Value, *Value) {
		e := vm.TypeErrorVal("hook failed")
		return ValueUndef(), &e
	})
	p := vm.ObjectProto
	hostItems := func(get, set Value) Value {
		return ValueObj(vm.Alloc(Obj{Proto: &p, Kind: ObjHostItems, HostHooks: [3]Value{get, set, ValueUndef()}}))
	}

	hi := hostItems(get, set)
	res, errVal := vm.OpReadElem(hi, ValueNum(3))
	if errVal != nil || res.Val != ValueNum(42) || gotKey != "3" || !gotIndexed {
		t.Fatalf("indexed host read: %+v %v key=%q indexed=%v", res, errVal, gotKey, gotIndexed)
	}
	if _, errVal := vm.OpWriteElem(hi, ValueNum(4), ValueBool(true)); errVal != nil || gotKey != "4" || setVal != ValueBool(true) {
		t.Fatalf("indexed host write: %v key=%q val=%+v", errVal, gotKey, setVal)
	}

	bad := hostItems(fail, fail)
	if _, errVal := vm.OpReadElem(bad, ValueNum(0)); errVal == nil {
		t.Fatal("expected get hook error")
	}
	if _, errVal := vm.OpWriteElem(bad, ValueNum(0), ValueNum(1)); errVal == nil {
		t.Fatal("expected set hook error")
	}

	// Without callable hooks, numeric keys fall back to ordinary property semantics.
	plain := hostItems(ValueUndef(), ValueUndef())
	if _, errVal := vm.OpWriteElem(plain, ValueNum(1), ValueNum(5)); errVal != nil {
		t.Fatalf("fallback write: %v", errVal)
	}
	if res, errVal := vm.OpReadElem(plain, ValueNum(1)); errVal != nil || res.Val != ValueNum(5) {
		t.Fatalf("fallback read: %+v %v", res, errVal)
	}
}

func TestDataToValueNestedMapReallocation(t *testing.T) {
	// Build a nested map large enough to force vm.Heap.Objs slice reallocation during conversion.
	vm := NewVM(Limits{})
	nested := make(map[string]Data, 64)
	for i := 0; i < 64; i++ {
		key := string(rune('a'+(i%26))) + string(rune('0'+(i/26)))
		nested[key] = map[string]Data{
			"inner": []Data{float64(i), []byte{byte(i)}},
		}
	}

	val := DataToValue(vm, nested)
	roundTrip, ok := ValueToData(vm, val).(map[string]Data)
	if !ok {
		t.Fatalf("expected map[string]Data, got %T", ValueToData(vm, val))
	}
	if len(roundTrip) != 64 {
		t.Fatalf("expected 64 properties after Heap.Objs reallocation, got %d", len(roundTrip))
	}
}

func TestValueToDataCycleAndSharedDAG(t *testing.T) {
	// Shared DAG nodes should serialize in both branches while cycles return nil.
	vm := NewVM(Limits{})
	leaf := vm.NewObject()
	vm.OpWrite(ValueObj(leaf), vm.Atoms.Intern("v"), ValueNum(7))
	dag := vm.NewObject()
	vm.OpWrite(ValueObj(dag), vm.Atoms.Intern("a"), ValueObj(leaf))
	vm.OpWrite(ValueObj(dag), vm.Atoms.Intern("b"), ValueObj(leaf))

	got := ValueToData(vm, ValueObj(dag)).(map[string]Data)
	if got["a"].(map[string]Data)["v"] != float64(7) || got["b"].(map[string]Data)["v"] != float64(7) {
		t.Fatalf("shared DAG failed: %+v", got)
	}

	// Direct object cycle and array cycle must terminate without stack overflow.
	cycObj := vm.NewObject()
	vm.OpWrite(ValueObj(cycObj), vm.Atoms.Intern("self"), ValueObj(cycObj))
	cycMap := ValueToData(vm, ValueObj(cycObj)).(map[string]Data)
	if cycMap["self"] != nil {
		t.Fatalf("expected nil for cyclic edge, got %+v", cycMap["self"])
	}

	cycArr := vm.NewArray(nil)
	vm.Heap.Objs[cycArr.ID].Items = append(vm.Heap.Objs[cycArr.ID].Items, cycArr)
	arrData := ValueToData(vm, cycArr).([]Data)
	if len(arrData) != 1 || arrData[0] != nil {
		t.Fatalf("expected [nil] for cyclic array, got %+v", arrData)
	}
}

func TestGCDeepChainClosureThisAndSweepCleanup(t *testing.T) {
	// Build a 2500-node linked object chain rooted in GlobalMap to exercise iterative marking.
	vm := NewVM(Limits{})
	head := vm.NewObject()
	cur := head
	nextKey := vm.Atoms.Intern("next")
	for i := 0; i < 2500; i++ {
		nxt := vm.NewObject()
		vm.OpWrite(ValueObj(cur), nextKey, ValueObj(nxt))
		cur = nxt
	}
	vm.GlobalMap[vm.Atoms.Intern("chain")] = ValueObj(head)

	// Root a closure whose bound This object is only reachable via Closure.This.
	receiver := vm.NewObject()
	fp := vm.FunctionProto
	closID := vm.Alloc(Obj{
		Proto:   &fp,
		Kind:    ObjClosure,
		Closure: &ClosureData{This: ValueObj(receiver)},
	})
	vm.GlobalMap[vm.Atoms.Intern("clos")] = ValueObj(closID)

	// Allocate an unreachable object with payload slices to verify sweep clears references.
	garbage := vm.NewObject()
	vm.OpWrite(ValueObj(garbage), vm.Atoms.Intern("k"), ValueNum(1))

	vm.GCCollectFull()

	if vm.Heap.Objs[cur].Freed {
		t.Fatal("tail of deep chain was unexpectedly freed")
	}
	if vm.Heap.Objs[receiver].Freed {
		t.Fatal("Closure.This receiver was unexpectedly freed")
	}
	if !vm.Heap.Objs[garbage].Freed || vm.Heap.Objs[garbage].Props != nil || vm.Heap.Objs[garbage].Proto != nil {
		t.Fatalf("swept object not cleaned up: %+v", vm.Heap.Objs[garbage])
	}
}

func TestFreedSlotGuardsAndNewBytesHeapCharge(t *testing.T) {
	vm := NewVM(Limits{})
	ctx := NewHostCtx(vm, nil)

	// Verify NewBytes charges HeapMeter for its byte buffer.
	limit := uint64(1024)
	saved := vm.EnterHeapLimit(&limit)
	before := vm.HeapMeter.Charged
	bVal := ctx.NewBytes(make([]byte, 128))
	if vm.HeapMeter.Charged-before < 128 {
		t.Fatalf("expected NewBytes to charge at least 128 bytes, delta=%d", vm.HeapMeter.Charged-before)
	}
	vm.RestoreHeapLimit(saved)

	// Sweep unrooted array and bytes objects, then verify guards treat freed slots as non-live.
	arr := ctx.Array([]Val{Num(1)})
	obj := ctx.Object()
	_ = ctx.Set(obj, "x", Num(2))
	vm.GCCollectFull()

	if ctx.IsArray(arr) {
		t.Fatal("IsArray returned true for freed array")
	}
	if _, ok := ctx.Bytes(bVal); ok {
		t.Fatal("Bytes returned true for freed bytes object")
	}
	if keys := vm.OwnKeys(ObjID(obj.v.ID)); keys != nil {
		t.Fatalf("OwnKeys returned %v for freed object", keys)
	}
	called := false
	_ = ctx.ForEachOwn(obj, func(string, Val) error {
		called = true
		return nil
	})
	if called {
		t.Fatal("ForEachOwn visited freed object")
	}

	// Out-of-range float element key (+Inf) must not overflow uint32 indexing.
	liveArr := ctx.Array([]Val{Num(10)})
	if _, errVal := vm.OpReadElem(liveArr.v, ValueNum(math.Inf(1))); errVal != nil {
		t.Fatalf("OpReadElem(+Inf) error: %v", errVal)
	}
	if _, errVal := vm.OpWriteElem(liveArr.v, ValueNum(math.Inf(1)), ValueNum(99)); errVal != nil {
		t.Fatalf("OpWriteElem(+Inf) error: %v", errVal)
	}
}

func TestOpWriteElemAmortizedGrowth(t *testing.T) {
	// Sequential out-of-bounds writes should grow slice capacity geometrically rather than exact-size.
	vm := NewVM(Limits{})
	arr := vm.NewArray(nil)
	const count = 20
	for i := 0; i < count; i++ {
		if _, errVal := vm.OpWriteElem(arr, ValueNum(float64(i)), ValueNum(float64(i*2))); errVal != nil {
			t.Fatalf("OpWriteElem(%d) error: %v", i, errVal)
		}
	}
	o := &vm.Heap.Objs[arr.ID]
	if len(o.Items) != count {
		t.Fatalf("len(Items) = %d, want %d", len(o.Items), count)
	}
	if cap(o.Items) <= len(o.Items) {
		t.Fatalf("expected amortized capacity growth (cap > len), got cap=%d len=%d", cap(o.Items), len(o.Items))
	}
	for i := 0; i < count; i++ {
		if o.Items[i].Kind != KindNum || o.Items[i].Num != float64(i*2) {
			t.Fatalf("Items[%d] = %+v, want %d", i, o.Items[i], i*2)
		}
	}

	// Sparse jump leaves intermediate slots uninitialized.
	if _, errVal := vm.OpWriteElem(arr, ValueNum(25), ValueNum(50)); errVal != nil {
		t.Fatalf("OpWriteElem(25) error: %v", errVal)
	}
	for i := count; i < 25; i++ {
		if o.Items[i].Kind != KindUninit {
			t.Fatalf("Items[%d].Kind = %v, want KindUninit", i, o.Items[i].Kind)
		}
	}
}
