package snapshot

import (
	"math"
	"testing"
)

func TestValueEqualAndSlotAccessors(t *testing.T) {
	// Verify bitwise equality across all Value kinds, including NaN and signed zeros.
	if !UndefValue().Equal(UndefValue()) || UndefValue().Equal(NullValue()) {
		t.Fatal("unexpected undef/null equality")
	}
	if !BoolValue(true).Equal(BoolValue(true)) || BoolValue(true).Equal(BoolValue(false)) {
		t.Fatal("unexpected bool equality")
	}
	if !NumValue(math.NaN()).Equal(NumValue(math.NaN())) {
		t.Fatal("expected NaN values to compare equal")
	}
	negZero := math.Copysign(0, -1)
	if NumValue(0).Equal(NumValue(negZero)) {
		t.Fatal("expected +0 and -0 to differ bitwise")
	}
	if !StrValue(3).Equal(StrValue(3)) || StrValue(3).Equal(StrValue(4)) {
		t.Fatal("unexpected string ref equality")
	}
	if !ObjValue(2).Equal(ObjValue(2)) || SymValue(5).Equal(SymValue(6)) || !BigValue(1).Equal(BigValue(1)) {
		t.Fatal("unexpected ref equality")
	}

	// Verify Slot.Set and Slot.Get update stored values.
	var s Slot
	s.Set(NumValue(42))
	if !s.Get().Equal(NumValue(42)) {
		t.Fatalf("slot = %+v, want 42", s.Get())
	}
}

func TestStringsAndCallSiteHelpers(t *testing.T) {
	// Nil Strings handles Clone and Counts safely.
	var nilStrings *Strings
	if cloned := nilStrings.Clone(); cloned == nil || cloned.AtomIndex == nil {
		t.Fatal("expected non-nil empty Strings from nil Clone")
	}
	if bufs, atoms := nilStrings.Counts(); bufs != 0 || atoms != 0 {
		t.Fatalf("nil Counts = (%d, %d), want (0, 0)", bufs, atoms)
	}

	// NewStrings and RestoreFrom truncate and rebuild the atom index.
	st := NewStrings()
	st.Bufs = append(st.Bufs, SavedStr{Text: "a"}, SavedStr{Text: "b"})
	st.Intern("x")
	st.Intern("y")
	st.RestoreFrom(1, 1, []SavedStr{{Text: "c"}}, []string{"z"})
	if bufs, atoms := st.Counts(); bufs != 2 || atoms != 2 {
		t.Fatalf("Counts after RestoreFrom = (%d, %d), want (2, 2)", bufs, atoms)
	}
	if _, ok := st.Lookup("z"); !ok {
		t.Fatal("expected restored atom z to be indexed")
	}

	// CallSite.IsProgram distinguishes source 0 from loaded modules.
	if !(CallSite{Source: 0}).IsProgram() {
		t.Fatal("expected source 0 to be program")
	}
	if (CallSite{Source: 2}).IsProgram() {
		t.Fatal("expected non-zero source not to be program")
	}
}

func TestObjCloneDeepCopiesAllPayloads(t *testing.T) {
	// Exercise SetProp on a zero-value Obj with nil Props map.
	var zero Obj
	zero.SetProp(SymLast+1, PropSlot{Value: NumValue(1), Enumerable: true})
	if len(zero.PropOrder) != 1 {
		t.Fatalf("PropOrder len = %d, want 1", len(zero.PropOrder))
	}

	// Populate every cloneable payload on Obj and verify deep independence.
	protoID := ID(1)
	sb := NewSharedBytes([]byte{1, 2, 3, 4})
	orig := Obj{
		Proto:     &protoID,
		Kind:      KindPlain,
		Props:     map[Atom]PropSlot{SymLast + 1: {Value: NumValue(9)}},
		PropOrder: []Atom{SymLast + 1},
		Array:     []Value{NumValue(10)},
		Closure:   &Closure{Upvals: []uint32{1, 2}},
		Map:       &OrderedMap{Entries: []OrderedEntry{{Key: NumValue(1), Val: NumValue(2)}}, Weak: true},
		RegExp:    &RegExpData{Source: "abc", Flags: "gi"},
		Headers:   [][2]string{{"k", "v"}},
		ArrayBuf:  []byte{7, 8},
		TypedArr:  &TypedArray{Kind: TypedUint8, Buf: sb, Offset: 0, Length: 4},
		Bound:     &BoundFunc{Target: ObjValue(1), Args: []Value{BoolValue(true)}},
		Promise: &PromiseData{
			State:     PromiseRejected,
			Reactions: []Reaction{{Promise: 2, Handler: UndefValue()}},
			Thrown:    &Thrown{Offset: 5, Trace: "err", Source: 1},
		},
		Generator: &GenState{Done: true},
	}

	// Mutate every cloned field to ensure no aliasing with orig.
	cp := orig.Clone()
	*cp.Proto = 99
	cp.Array[0] = NumValue(20)
	cp.Closure.Upvals[0] = 99
	cp.Map.Entries[0].Val = NumValue(99)
	cp.RegExp.Source = "xyz"
	cp.Headers[0][1] = "mut"

	cp.ArrayBuf[0] = 0
	cp.TypedArr.Offset = 2
	cp.Bound.Args[0] = BoolValue(false)
	cp.Promise.Reactions[0].Promise = 88
	cp.Promise.Thrown.Offset = 77
	cp.Generator.Done = false

	// Confirm mutations on the clone did not affect the original object.
	if *orig.Proto != 1 || orig.Array[0].Num != 10 || orig.Closure.Upvals[0] != 1 {
		t.Fatal("clone aliased proto, array, or closure upvals")
	}
	if orig.Map.Entries[0].Val.Num != 2 || orig.RegExp.Source != "abc" || orig.Headers[0][1] != "v" {
		t.Fatal("clone aliased map, regexp, or headers")
	}
	if orig.ArrayBuf[0] != 7 || orig.TypedArr.Offset != 0 || !orig.Bound.Args[0].Bool {
		t.Fatal("clone aliased arrayBuf, typedArr, or bound args")
	}
	if orig.Promise.Reactions[0].Promise != 2 || orig.Promise.Thrown.Offset != 5 || !orig.Generator.Done {
		t.Fatal("clone aliased promise or generator")
	}
}

func TestHostStringSharedBytesDataAndRunHelpers(t *testing.T) {
	// HostString.Equal covers UTF-8 and UTF-16 comparisons.
	a := NewHostString("hello")
	b := NewHostString("hello")
	c := NewHostString("world")
	u1 := NewHostStringUTF16([]uint16{0xD800, 'a'})
	u2 := NewHostStringUTF16([]uint16{0xD800, 'a'})
	u3 := NewHostStringUTF16([]uint16{0xD800, 'b'})
	if !a.Equal(b) || a.Equal(c) || a.Equal(u1) || !u1.Equal(u2) || u1.Equal(u3) {
		t.Fatal("HostString.Equal mismatch")
	}

	// SharedBytes handles nil receiver safely and converts to bytes.
	var nilSB *SharedBytes
	if nilSB.TryCapacity() != 0 || nilSB.CopyBytes() != nil {
		t.Fatal("expected zero/nil from nil SharedBytes")
	}
	sb := NewSharedBytes([]byte{1, 2, 3, 4})
	if got := (&TypedArray{Kind: TypedUint8, Buf: sb, Offset: 1, Length: 2}).ToBytes(); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Fatalf("TypedArray.ToBytes = %v, want [2 3]", got)
	}
	if got := (&TypedArray{Kind: TypedUint8, Buf: sb, Offset: 10, Length: 2}).ToBytes(); got != nil {
		t.Fatalf("out-of-bounds ToBytes = %v, want nil", got)
	}
	if got := (&TypedArray{Kind: TypedUint8, Buf: sb, Offset: 2, Length: 10}).ToBytes(); len(got) != 2 {
		t.Fatalf("clamped ToBytes len = %d, want 2", len(got))
	}
	if got := (*TypedArray)(nil).ToBytes(); got != nil {
		t.Fatalf("nil TypedArray.ToBytes = %v, want nil", got)
	}

	// Data round-trips through HostValue and JSON for all scalar and container kinds.
	d := DataFromJSON(map[string]any{
		"nil":  nil,
		"bool": true,
		"num":  3.5,
		"str":  "ok",
		"arr":  []any{1.0, "x"},
		"def":  struct{}{},
	})
	if d.ToHost().Kind != HostValNull {
		t.Fatalf("container Data.ToHost = %+v, want HostValNull", d.ToHost())
	}
	if (Data{Kind: DataNull}).ToHost().Kind != HostValNull ||
		!(Data{Kind: DataBool, Bool: true}).ToHost().Bool ||
		(Data{Kind: DataNumber, Num: 3.5}).ToHost().Num != 3.5 {
		t.Fatal("scalar Data.ToHost mismatch")
	}
	if DataFromHost(HostUndefined()).Kind != DataNull {
		t.Fatal("expected HostUndefined -> DataNull")
	}
	if j := (Data{Kind: DataBool, Bool: true}).ToJSON(); j != true {
		t.Fatalf("DataBool.ToJSON = %v", j)
	}
	if j := (Data{Kind: DataNumber, Num: math.NaN()}).ToJSON(); j != nil {
		t.Fatalf("NaN DataNumber.ToJSON = %v, want nil", j)
	}
	if j := (Data{Kind: DataNumber, Num: 2.5}).ToJSON(); j != 2.5 {
		t.Fatalf("DataNumber.ToJSON = %v, want 2.5", j)
	}
	if j := (Data{Kind: DataString, Str: u1}).ToJSON(); j == "" {
		t.Fatal("expected lossy string from UTF-16 Data.ToJSON")
	}

	// Run metadata helpers handle nil receivers safely.
	var nilRun *Run
	nilRun.UpdateMetadata(func(*Data) { t.Fatal("unexpected callback on nil Run") })
	nilRun.SetMetadata(Data{Kind: DataBool, Bool: true})
	if nilRun.Metadata().Kind != DataNull {
		t.Fatal("expected DataNull from nil Run.Metadata")
	}

	// NewVM handles nil host and nil atoms cleanly.
	vm := NewVM(nil, Limits{}, nil)
	if vm.Host == nil || vm.Atoms == nil {
		t.Fatal("expected NewVM to initialize default host and atoms")
	}
	vm.Host = nil
	vm.Setup()
}

func TestJSONEqualAndValueCodecEdgeCases(t *testing.T) {
	// Exercise structural jsonEqual across all supported JSON types and mismatches.
	negZero := math.Copysign(0, -1)
	if !jsonEqual(nil, nil) || jsonEqual(nil, true) || !jsonEqual(true, true) || jsonEqual(true, false) {
		t.Fatal("jsonEqual nil/bool mismatch")
	}
	if !jsonEqual(1.5, 1.5) || jsonEqual(0.0, negZero) || jsonEqual("a", "b") || !jsonEqual("a", "a") {
		t.Fatal("jsonEqual number/string mismatch")
	}
	if !jsonEqual([]any{1.0, "x"}, []any{1.0, "x"}) || jsonEqual([]any{1.0}, []any{1.0, 2.0}) || jsonEqual([]any{1.0}, []any{2.0}) {
		t.Fatal("jsonEqual slice mismatch")
	}
	if !jsonEqual(map[string]any{"a": 1.0}, map[string]any{"a": 1.0}) ||
		jsonEqual(map[string]any{"a": 1.0}, map[string]any{"a": 1.0, "b": 2.0}) ||
		jsonEqual(map[string]any{"a": 1.0}, map[string]any{"a": 2.0}) ||
		jsonEqual(struct{}{}, struct{}{}) {
		t.Fatal("jsonEqual map/default mismatch")
	}

	// Verify decodeNum("-0") and encodeVal(ValUninit).
	gotNegZero, err := decodeNum("-0")
	if err != nil || !math.Signbit(gotNegZero) || gotNegZero != 0 {
		t.Fatalf("decodeNum(-0) = (%v, %v)", gotNegZero, err)
	}
	if encodeVal(UninitValue()) != "i" {
		t.Fatalf("encodeVal(Uninit) = %v, want i", encodeVal(UninitValue()))
	}

	// Verify installExports stops safely when GlobalNames exceeds Globals length.
	vm := NewVM(BareRunHost(), Limits{}, FreshStrings())
	expID := vm.Heap.Alloc(NewObj(nil, KindPlain))
	k := vm.Atoms.Intern("extraGlobal")
	vm.Heap.Objs[expID].SetProp(k, PropSlot{Value: NumValue(7), Enumerable: true})
	vm.GlobalNames = []Atom{k, k}
	vm.Globals = []Value{UndefValue()}
	if diag := installExports(vm, expID); diag != nil {
		t.Fatalf("installExports failed: %v", diag)
	}
	if !vm.Globals[0].Equal(NumValue(7)) {
		t.Fatalf("vm.Globals[0] = %+v, want 7", vm.Globals[0])
	}
}
