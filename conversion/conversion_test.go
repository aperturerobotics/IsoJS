package conversion

import (
	"testing"

	"github.com/aperturerobotics/isojs/vm"
)

func TestToPrimitiveHintOrder(t *testing.T) {
	// Attach both valueOf and toString to an object and verify hint ordering.
	m := vm.NewDefault()
	id := m.NewPlain()
	m.Define(id, m.Atoms.Intern("valueOf"), m.NativeFunction("valueOf", 0, func(_ *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.NumVal(7), nil
	}, vm.Undef()))
	m.Define(id, m.Atoms.Intern("toString"), m.NativeFunction("toString", 0, func(_ *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		return m.StrVal("seven"), nil
	}, vm.Undef()))
	obj := vm.ObjVal(id)

	if !ConvertsByCall(m, obj, vm.HintNumber) {
		t.Fatal("expected ConvertsByCall to be true")
	}

	// Number/default hint tries valueOf first; string hint tries toString first.
	fr := &vm.Frame{Base: len(m.Stack)}
	m.Stack = append(m.Stack, vm.Undef())
	stepNum, err := Convert(m, fr, obj, vm.HintNumber)
	if err != nil || stepNum.Result.Num != 7 {
		t.Fatalf("HintNumber = %v, %v", stepNum, err)
	}
	stepStr, err := Convert(m, fr, obj, vm.HintString)
	if err != nil || m.Text(stepStr.Result.Str()) != "seven" {
		t.Fatalf("HintString = %v, %v", stepStr, err)
	}
}

func TestToPrimitiveFallbackAndFailure(t *testing.T) {
	// When valueOf returns a non-primitive object, ToPrimitive must fall back to toString.
	m := vm.NewDefault()
	id := m.NewPlain()
	m.Define(id, m.Atoms.Intern("valueOf"), m.NativeFunction("valueOf", 0, func(_ *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		return this, nil
	}, vm.Undef()))
	m.Define(id, m.Atoms.Intern("toString"), m.NativeFunction("toString", 0, func(_ *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		return m.StrVal("fallback"), nil
	}, vm.Undef()))

	got, err := ToPrimitive(m, vm.ObjVal(id), vm.HintNumber)
	if err != nil || m.Text(got.Str()) != "fallback" {
		t.Fatalf("fallback = %v, %v", got, err)
	}

	// An object whose methods both return objects must throw TypeError.
	badID := m.NewPlain()
	m.Define(badID, m.Atoms.Intern("valueOf"), m.NativeFunction("valueOf", 0, func(_ *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		return this, nil
	}, vm.Undef()))
	if _, err := ToPrimitive(m, vm.ObjVal(badID), vm.HintNumber); err == nil {
		t.Fatal("expected TypeError when no primitive is returned")
	}
}

func TestReplayerRewindsMeter(t *testing.T) {
	// Verify Replayer replays recorded answers and restores the saved meter.
	m := vm.NewDefault()
	m.Host.Meter = Meter{Fuel: 100, Handover: 10}

	calls := 0
	id := m.NewPlain()
	m.Define(id, m.Atoms.Intern("valueOf"), m.NativeFunction("valueOf", 0, func(_ *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		calls++
		return vm.NumVal(42), nil
	}, vm.Undef()))

	var rep Replayer
	v1, err := rep.Next(m, vm.ObjVal(id), vm.HintNumber)
	if err != nil || v1.Num != 42 || calls != 1 {
		t.Fatalf("first pass = %v, %v, calls=%d", v1, err, calls)
	}

	// Snapshot a known meter at replay start, simulate fuel spent during replay,
	// then verify the meter is rewound after the last cached answer.
	m.Host.Meter.Fuel = 100
	rep.BeginReplay(m)
	m.Host.Meter.Fuel = 50
	v2, err := rep.Next(m, vm.ObjVal(id), vm.HintNumber)
	if err != nil || v2.Num != 42 || calls != 1 {
		t.Fatalf("replay pass = %v, %v, calls=%d", v2, err, calls)
	}
	if m.Host.Meter.Fuel != 100 {
		t.Fatalf("meter not rewound: got %v, want 100", m.Host.Meter.Fuel)
	}
}

func TestArithCode(t *testing.T) {
	// Every defined operator maps to its own ordinal; out-of-range codes map to 0.
	cases := []struct {
		a    Arith
		want uint32
	}{
		{ArithAdd, 0}, {ArithSub, 1}, {ArithMul, 2}, {ArithDiv, 3}, {ArithMod, 4},
		{ArithLt, 5}, {ArithLe, 6}, {ArithGt, 7}, {ArithGe, 8},
		{ArithStrictEq, 9}, {ArithStrictNe, 10},
		{ArithStrictNe + 1, 0}, {Arith(200), 0}, {Arith(255), 0},
	}
	for _, c := range cases {
		if got := ArithCode(c.a); got != c.want {
			t.Errorf("ArithCode(%d) = %d, want %d", c.a, got, c.want)
		}
	}
}

func TestConvertsByCallEdgeCases(t *testing.T) {
	m := vm.NewDefault()
	bareArray := func() vm.Value {
		return vm.ObjVal(m.Alloc(vm.NewObj(vm.NoID, vm.ObjArray)))
	}
	withItems := func(items ...vm.Value) vm.Value {
		v := bareArray()
		m.Obj(v.Obj()).Items = items
		return v
	}
	callable := func() vm.Value {
		id := m.Alloc(vm.NewObj(vm.NoID, vm.ObjOrdinary))
		m.Define(id, m.Atoms.Intern("valueOf"), m.NativeFunction("valueOf", 0, func(_ *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
			return vm.NumVal(1), nil
		}, vm.Undef()))
		return vm.ObjVal(id)
	}

	opaqueID := m.NewPlain()
	m.Obj(opaqueID).Flags |= vm.FlagOpaque

	// Build an array nesting deeper than maxConvertDepth around a convertible leaf.
	deep := callable()
	for i := 0; i < maxConvertDepth; i++ {
		deep = withItems(deep)
	}
	shallow := callable()
	for i := 0; i < maxConvertDepth-1; i++ {
		shallow = withItems(shallow)
	}

	cases := []struct {
		name string
		v    vm.Value
		want bool
	}{
		{"number", vm.NumVal(3), false},
		{"undefined", vm.Undef(), false},
		{"string", m.StrVal("x"), false},
		{"dangling id", vm.ObjVal(vm.ID(m.Heap.Len() + 100)), false},
		{"opaque", vm.ObjVal(opaqueID), false},
		{"bare object", vm.ObjVal(m.Alloc(vm.NewObj(vm.NoID, vm.ObjOrdinary))), false},
		{"empty bare array", bareArray(), false},
		{"bare array of primitives", withItems(vm.NumVal(1), m.StrVal("a")), false},
		{"bare array with convertible element", withItems(vm.NumVal(1), callable()), true},
		{"nested within depth limit", shallow, true},
		{"nested beyond depth limit", deep, false},
	}
	for _, c := range cases {
		if got := ConvertsByCall(m, c.v, vm.HintDefault); got != c.want {
			t.Errorf("%s: ConvertsByCall = %v, want %v", c.name, got, c.want)
		}
	}

	// Depth is checked before anything else, even for directly convertible objects.
	if convertsByCallAt(m, callable(), vm.HintNumber, maxConvertDepth) {
		t.Error("convertsByCallAt at max depth should be false")
	}
}

func TestToPrimitiveOpaquePrimitiveAndErrorPaths(t *testing.T) {
	// Verify primitive pass-through, opaque object stringification, and error propagation.
	m := vm.NewDefault()
	got, err := ToPrimitive(m, vm.NumVal(9), vm.HintNumber)
	if err != nil || got.Num != 9 {
		t.Fatalf("primitive ToPrimitive = (%v, %v), want 9", got, err)
	}

	opaqueID := m.NewPlain()
	m.Obj(opaqueID).Flags |= vm.FlagOpaque
	opaqueRes, err := ToPrimitive(m, vm.ObjVal(opaqueID), vm.HintString)
	if err != nil || m.Text(opaqueRes.Str()) != "[object Object]" {
		t.Fatalf("opaque ToPrimitive = (%v, %v), want [object Object]", opaqueRes, err)
	}

	// Verify throwing valueOf propagates through ToPrimitive, Convert, and Replayer.Next.
	boomID := m.NewPlain()
	m.Define(boomID, m.Atoms.Intern("valueOf"), m.NativeFunction("valueOf", 0, func(m *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		return vm.Undef(), m.ThrowTypeError("boom")
	}, vm.Undef()))
	if _, err := ToPrimitive(m, vm.ObjVal(boomID), vm.HintNumber); err == nil {
		t.Fatal("expected error from throwing valueOf in ToPrimitive")
	}
	if _, err := Convert(m, nil, vm.ObjVal(boomID), vm.HintNumber); err == nil {
		t.Fatal("expected error from throwing valueOf in Convert")
	}
	var rep Replayer
	if _, err := rep.Next(m, vm.ObjVal(boomID), vm.HintNumber); err == nil {
		t.Fatal("expected error from throwing valueOf in Replayer.Next")
	}
}
