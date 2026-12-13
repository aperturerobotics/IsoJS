package fuel

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
)

// fakeVM records every VM interaction in order so tests can verify both fuel
// totals and exact checkpoint ordering.
type fakeVM struct {
	events  []string
	counted bool

	restartable func(hints []Hint, values []Value, coerce bool) ([]Value, bool, error)
	primitiveOf func(v Value, hint Hint) (Value, error)
	stringOf    func(v Value) (string, error)
	numberOf    func(v Value) (float64, error)

	openFuelVal int32
	iterErr     error
	nextErr     error
	iterItems   []Value
	iterStepErr map[int]error
	iterIndex   int

	// Arguments observed by iterator-related calls.
	openFuelSource Value
	getIterSource  Value
	nextSource     Value
	nextIter       any
	stepIters      []any
	stepNexts      []any
}

func newFakeVM(counted bool) *fakeVM {
	return &fakeVM{
		counted: counted,
		primitiveOf: func(v Value, hint Hint) (Value, error) {
			if v.Kind == KindObject {
				if s, ok := v.Obj.(string); ok {
					return StringValue(s), nil
				}
				if n, ok := v.Obj.(float64); ok {
					return NumberValue(n), nil
				}
				return NumberValue(0), nil
			}
			return v, nil
		},
		stringOf: func(v Value) (string, error) {
			if v.Kind == KindString {
				return "str:" + v.Str, nil
			}
			return fmt.Sprintf("str:%g", v.Num), nil
		},
		numberOf: func(v Value) (float64, error) {
			if v.Kind == KindNumber {
				return v.Num + 10, nil
			}
			return float64(len(v.Str)), nil
		},
	}
}

func (f *fakeVM) Fuel(amount int32) {
	f.events = append(f.events, fmt.Sprintf("fuel:%d", amount))
}

func (f *fakeVM) FuelStep() {
	f.events = append(f.events, "step")
}

func (f *fakeVM) IsConvertibleObj(v Value) bool {
	return v.Kind == KindObject
}

func (f *fakeVM) IsMeterCounted() bool {
	return f.counted
}

func (f *fakeVM) RestartableList(hints []Hint, values []Value, coerce bool) ([]Value, bool, error) {
	if f.restartable != nil {
		f.events = append(f.events, "restartable")
		return f.restartable(hints, values, coerce)
	}
	return nil, false, nil
}

func (f *fakeVM) PrimitiveOf(v Value, hint Hint) (Value, error) {
	f.events = append(f.events, fmt.Sprintf("prim:%d", hint))
	return f.primitiveOf(v, hint)
}

func (f *fakeVM) StringOf(v Value) (string, error) {
	f.events = append(f.events, "str")
	return f.stringOf(v)
}

func (f *fakeVM) NumberOf(v Value) (float64, error) {
	f.events = append(f.events, "num")
	return f.numberOf(v)
}

func (f *fakeVM) BytecodeBuiltin() {
	f.events = append(f.events, "bytecode_builtin")
}

func (f *fakeVM) OpenFuel(source Value, kind IterKind) int32 {
	f.events = append(f.events, fmt.Sprintf("open_fuel:%d", kind))
	f.openFuelSource = source
	return f.openFuelVal
}

func (f *fakeVM) GetIterator(source Value) (any, error) {
	f.events = append(f.events, "get_iter")
	f.getIterSource = source
	if f.iterErr != nil {
		return nil, f.iterErr
	}
	return "iter-handle", nil
}

func (f *fakeVM) RecordNextOf(source Value, iter any) (any, error) {
	f.events = append(f.events, "record_next")
	f.nextSource = source
	f.nextIter = iter
	if f.nextErr != nil {
		return nil, f.nextErr
	}
	return "next-handle", nil
}

func (f *fakeVM) IterStepWith(iter any, next any) (Value, bool, error) {
	// Record the step and yield the next configured item or injected error.
	f.events = append(f.events, fmt.Sprintf("iter_step:%d", f.iterIndex))
	f.stepIters = append(f.stepIters, iter)
	f.stepNexts = append(f.stepNexts, next)
	if err, ok := f.iterStepErr[f.iterIndex]; ok {
		return Value{}, false, err
	}
	if f.iterIndex >= len(f.iterItems) {
		return Value{}, false, nil
	}
	val := f.iterItems[f.iterIndex]
	f.iterIndex++
	return val, true, nil
}

func assertEvents(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events mismatch:\n got: %v\nwant: %v", got, want)
	}
}

func TestSimpleFuelHelpers(t *testing.T) {
	// Verify constants and the exact sequence of fuel calls for each helper.
	if FN != 1 || NATIVE != 50 {
		t.Fatalf("unexpected constants: FN=%d NATIVE=%d", FN, NATIVE)
	}

	tests := []struct {
		name string
		fn   func(VM)
		want []string
	}{
		{"Method", Method, []string{"fuel:1"}},
		{"ReceiverThenLoop", ReceiverThenLoop, []string{"fuel:50", "fuel:1"}},
		{"Native", Native, []string{"fuel:50"}},
		{"Step", Step, []string{"step"}},
		{"Handoff", Handoff, []string{"fuel:50", "fuel:1"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			vm := newFakeVM(true)
			tc.fn(vm)
			assertEvents(t, vm.events, tc.want)
		})
	}
}

func TestValueConstructorsAndThrownError(t *testing.T) {
	// Verify all Value helper constructors produce the expected runtime tags.
	if UndefinedValue().Kind != KindUndefined {
		t.Fatal("expected KindUndefined")
	}
	if NullValue().Kind != KindNull {
		t.Fatal("expected KindNull")
	}
	if v := BoolValue(true); v.Kind != KindBool || !v.Bool {
		t.Fatalf("unexpected BoolValue: %+v", v)
	}
	if v := NumberValue(42); v.Kind != KindNumber || v.Num != 42 {
		t.Fatalf("unexpected NumberValue: %+v", v)
	}
	if v := StringValue("hi"); v.Kind != KindString || v.Str != "hi" {
		t.Fatalf("unexpected StringValue: %+v", v)
	}
	if v := ObjectValue("obj"); v.Kind != KindObject || v.Obj != "obj" {
		t.Fatalf("unexpected ObjectValue: %+v", v)
	}
	if v := SymbolValue("sym"); v.Kind != KindSymbol || v.Obj != "sym" {
		t.Fatalf("unexpected SymbolValue: %+v", v)
	}

	// Verify ThrownError implements error with the exact formatted message.
	err := &ThrownError{Val: StringValue("boom")}
	if err.Error() == "" {
		t.Fatal("expected non-empty error string")
	}
	if got, want := err.Error(), fmt.Sprintf("thrown value (kind=%d)", KindString); got != want {
		t.Fatalf("unexpected error string: got %q want %q", got, want)
	}
	if got, want := err.Error(), "thrown value (kind=4)"; got != want {
		t.Fatalf("unexpected error string: got %q want %q", got, want)
	}
}

func TestConvertPrimitivesOnlyIsFree(t *testing.T) {
	// Converting lists with no convertible objects must spend zero fuel and leave state clean.
	vm := newFakeVM(true)
	var c Conversions
	vals := []Value{NumberValue(1), StringValue("a"), BoolValue(false)}
	if err := c.Convert(vm, []Hint{HintNumber}, vals, true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertEvents(t, vm.events, nil)

	// Empty slice is also a no-op.
	if err := c.Convert(vm, []Hint{HintNumber}, nil, false); err != nil {
		t.Fatalf("unexpected error on empty slice: %v", err)
	}
	assertEvents(t, vm.events, nil)

	// Because nothing was paid, Call charges NATIVE and Finish does not mark bytecode_builtin.
	c.Call(vm)
	if err := c.Finish(vm, nil); err != nil {
		t.Fatalf("unexpected Finish error: %v", err)
	}
	assertEvents(t, vm.events, []string{"fuel:50"})
}

func TestConvertDirectAndHintClamping(t *testing.T) {
	// Verify first conversion charges NATIVE, clamps hints to the last element,
	// and charges a back-edge step after every element including primitives.
	vm := newFakeVM(true)
	var c Conversions
	vals := []Value{ObjectValue("hello"), NumberValue(5), ObjectValue(3.0)}
	hints := []Hint{HintString, HintNumber}

	if err := c.Convert(vm, hints, vals, true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantEvents := []string{
		"fuel:50",
		"prim:2", "str", "step",
		"prim:1", "num", "step",
		"prim:1", "num", "step",
	}
	assertEvents(t, vm.events, wantEvents)

	wantVals := []Value{
		StringValue("str:hello"),
		NumberValue(15),
		NumberValue(13),
	}
	if !reflect.DeepEqual(vals, wantVals) {
		t.Fatalf("converted values mismatch:\n got: %+v\nwant: %+v", vals, wantVals)
	}

	// Second conversion list on the same Conversions charges a step instead of NATIVE.
	vm.events = nil
	more := []Value{ObjectValue(7.0)}
	if err := c.Convert(vm, nil, more, true); err != nil {
		t.Fatalf("unexpected second convert error: %v", err)
	}
	assertEvents(t, vm.events, []string{"step", "prim:0", "num", "step"})
	if more[0].Kind != KindNumber || more[0].Num != 17 {
		t.Fatalf("unexpected coerced default value: %+v", more[0])
	}

	// Paid conversions skip NATIVE in Call/Handoff and invoke BytecodeBuiltin in Finish.
	vm.events = nil
	c.Call(vm)
	c.Handoff(vm)
	if err := c.Finish(vm, nil); err != nil {
		t.Fatalf("unexpected Finish error: %v", err)
	}
	assertEvents(t, vm.events, []string{"fuel:1", "bytecode_builtin"})
}

func TestConvertUncountedMeter(t *testing.T) {
	// When the meter is not counted, Convert does not charge NATIVE or mark paid.
	vm := newFakeVM(false)
	var c Conversions
	vals := []Value{ObjectValue("abc")}
	if err := c.Convert(vm, []Hint{HintString}, vals, false); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertEvents(t, vm.events, []string{"prim:2", "step"})
	if vals[0] != StringValue("abc") {
		t.Fatalf("unexpected converted value: %+v", vals[0])
	}

	// Unpaid Handoff charges NATIVE then FN; Finish does not call BytecodeBuiltin.
	vm.events = nil
	c.Handoff(vm)
	if err := c.Finish(vm, nil); err != nil {
		t.Fatalf("unexpected Finish error: %v", err)
	}
	assertEvents(t, vm.events, []string{"fuel:50", "fuel:1"})

	// A second convertible list charges a back-edge step because the first list
	// was requested, even though NATIVE was never paid.
	vm.events = nil
	more := []Value{ObjectValue("def")}
	if err := c.Convert(vm, []Hint{HintString}, more, false); err != nil {
		t.Fatalf("unexpected second convert error: %v", err)
	}
	assertEvents(t, vm.events, []string{"step", "prim:2", "step"})

	// Still unpaid: Call charges NATIVE again.
	vm.events = nil
	c.Call(vm)
	assertEvents(t, vm.events, []string{"fuel:50"})

	// Finish propagates err unchanged and never calls BytecodeBuiltin when unpaid.
	vm.events = nil
	finishErr := errors.New("finish err")
	if err := c.Finish(vm, finishErr); err != finishErr {
		t.Fatalf("expected %v, got %v", finishErr, err)
	}
	if err := c.Finish(vm, nil); err != nil {
		t.Fatalf("unexpected Finish error: %v", err)
	}
	assertEvents(t, vm.events, nil)
}

func TestConvertRestartableList(t *testing.T) {
	// When RestartableList handles conversion, direct PrimitiveOf is skipped.
	vm := newFakeVM(true)
	var (
		gotHints  []Hint
		gotValues []Value
		gotCoerce bool
	)
	vm.restartable = func(hints []Hint, values []Value, coerce bool) ([]Value, bool, error) {
		gotHints = hints
		gotValues = append([]Value(nil), values...)
		gotCoerce = coerce
		return []Value{NumberValue(99), StringValue("ok")}, true, nil
	}
	var c Conversions
	vals := []Value{ObjectValue("x"), NumberValue(1)}
	passHints := []Hint{HintNumber, HintString}
	if err := c.Convert(vm, passHints, vals, true); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Confirm the callback received the exact arguments and its output replaced vals.
	assertEvents(t, vm.events, []string{"fuel:50", "restartable"})
	if !reflect.DeepEqual(gotHints, passHints) {
		t.Fatalf("restartable hints mismatch: got %v want %v", gotHints, passHints)
	}
	if want := []Value{ObjectValue("x"), NumberValue(1)}; !reflect.DeepEqual(gotValues, want) {
		t.Fatalf("restartable values mismatch: got %+v want %+v", gotValues, want)
	}
	if !gotCoerce {
		t.Fatal("restartable coerce mismatch: got false want true")
	}
	if vals[0] != NumberValue(99) || vals[1] != StringValue("ok") {
		t.Fatalf("unexpected restartable output: %+v", vals)
	}

	// Propagate errors from RestartableList without mutating values.
	wantErr := errors.New("restart failed")
	orig := []Value{ObjectValue("keep")}
	gotCoerce = true
	vm.restartable = func(hints []Hint, values []Value, coerce bool) ([]Value, bool, error) {
		gotHints = hints
		gotValues = append([]Value(nil), values...)
		gotCoerce = coerce
		return nil, true, wantErr
	}
	if err := c.Convert(vm, []Hint{HintString}, orig, false); !errors.Is(err, wantErr) {
		t.Fatalf("expected %v, got %v", wantErr, err)
	}
	if orig[0] != ObjectValue("keep") {
		t.Fatalf("values mutated on restartable error: %+v", orig)
	}
	if !reflect.DeepEqual(gotHints, []Hint{HintString}) || gotCoerce ||
		!reflect.DeepEqual(gotValues, []Value{ObjectValue("keep")}) {
		t.Fatalf("restartable args mismatch: hints=%v values=%+v coerce=%v", gotHints, gotValues, gotCoerce)
	}
}

func TestConvertErrorsStopImmediately(t *testing.T) {
	// Verify errors from PrimitiveOf, StringOf, and NumberOf abort without charging trailing steps.
	boom := errors.New("boom")

	t.Run("PrimitiveOf", func(t *testing.T) {
		// Fail on the second PrimitiveOf call and confirm no trailing step is charged.
		vm := newFakeVM(true)
		calls := 0
		vm.primitiveOf = func(v Value, hint Hint) (Value, error) {
			calls++
			if calls == 2 {
				return Value{}, boom
			}
			return NumberValue(1), nil
		}
		var c Conversions
		err := c.Convert(vm, []Hint{HintNumber}, []Value{ObjectValue("a"), ObjectValue("b")}, false)
		if !errors.Is(err, boom) {
			t.Fatalf("expected %v, got %v", boom, err)
		}
		assertEvents(t, vm.events, []string{"fuel:50", "prim:1", "step", "prim:1"})
	})

	t.Run("StringOf", func(t *testing.T) {
		vm := newFakeVM(true)
		vm.stringOf = func(v Value) (string, error) { return "", boom }
		var c Conversions
		err := c.Convert(vm, []Hint{HintString}, []Value{ObjectValue("a")}, true)
		if !errors.Is(err, boom) {
			t.Fatalf("expected %v, got %v", boom, err)
		}
		assertEvents(t, vm.events, []string{"fuel:50", "prim:2", "str"})
	})

	t.Run("NumberOf", func(t *testing.T) {
		vm := newFakeVM(true)
		vm.numberOf = func(v Value) (float64, error) { return 0, boom }
		var c Conversions
		err := c.Convert(vm, []Hint{HintNumber}, []Value{ObjectValue(1.0)}, true)
		if !errors.Is(err, boom) {
			t.Fatalf("expected %v, got %v", boom, err)
		}
		assertEvents(t, vm.events, []string{"fuel:50", "prim:1", "num"})
	})
}

func TestConvertedCopyOnWrite(t *testing.T) {
	// All primitives return the original slice without copying.
	vm := newFakeVM(true)
	var c Conversions
	prims := []Value{NumberValue(1), StringValue("x")}
	got, err := c.Converted(vm, []Hint{HintNumber}, prims, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if &got[0] != &prims[0] {
		t.Fatal("expected primitive slice to be returned without copying")
	}

	// Presence of an object clones the slice so the caller's slice stays untouched.
	input := []Value{ObjectValue("hello"), NumberValue(2)}
	got, err = c.Converted(vm, []Hint{HintString}, input, true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if input[0] != ObjectValue("hello") {
		t.Fatalf("caller slice was mutated: %+v", input)
	}
	if got[0] != StringValue("str:hello") || got[1] != StringValue("str:2") {
		t.Fatalf("unexpected converted copy: %+v", got)
	}

	// Conversion error returns nil slice and leaves caller slice untouched.
	wantErr := errors.New("conv err")
	vm.primitiveOf = func(v Value, hint Hint) (Value, error) { return Value{}, wantErr }
	got, err = c.Converted(vm, []Hint{HintString}, input, false)
	if !errors.Is(err, wantErr) || got != nil {
		t.Fatalf("expected (nil, %v), got (%v, %v)", wantErr, got, err)
	}
}

func TestWithPrimitivesAndWithPrimitiveList(t *testing.T) {
	// Verify WithPrimitives converts in place and finalizes with BytecodeBuiltin on success.
	vm := newFakeVM(true)
	vals := []Value{ObjectValue(5.0)}
	res, err := WithPrimitives(vm, []Hint{HintNumber}, vals, true, func(vm VM, v []Value) (Value, error) {
		return v[0], nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res != NumberValue(15) || vals[0] != NumberValue(15) {
		t.Fatalf("unexpected result=%+v vals=%+v", res, vals)
	}
	assertEvents(t, vm.events, []string{"fuel:50", "prim:1", "num", "step", "bytecode_builtin"})

	// Verify body error suppresses BytecodeBuiltin in Finish.
	vm = newFakeVM(true)
	bodyErr := errors.New("body failed")
	_, err = WithPrimitives(vm, []Hint{HintNumber}, []Value{ObjectValue(1.0)}, false, func(vm VM, v []Value) (Value, error) {
		return Value{}, bodyErr
	})
	if !errors.Is(err, bodyErr) {
		t.Fatalf("expected %v, got %v", bodyErr, err)
	}
	assertEvents(t, vm.events, []string{"fuel:50", "prim:1", "step"})

	// Verify conversion error prevents body from running.
	vm = newFakeVM(true)
	convErr := errors.New("convert failed")
	vm.primitiveOf = func(v Value, hint Hint) (Value, error) { return Value{}, convErr }
	bodyCalled := false
	_, err = WithPrimitives(vm, []Hint{HintNumber}, []Value{ObjectValue(1.0)}, false, func(vm VM, v []Value) (Value, error) {
		bodyCalled = true
		return Value{}, nil
	})
	if !errors.Is(err, convErr) || bodyCalled {
		t.Fatalf("expected convert error without body call; err=%v bodyCalled=%v", err, bodyCalled)
	}

	// Verify WithPrimitiveList preserves caller slice and calls BytecodeBuiltin on success.
	vm = newFakeVM(true)
	orig := []Value{ObjectValue("a")}
	res, err = WithPrimitiveList(vm, []Hint{HintString}, orig, true, func(vm VM, v []Value) (Value, error) {
		return v[0], nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if orig[0] != ObjectValue("a") || res != StringValue("str:a") {
		t.Fatalf("unexpected orig=%+v res=%+v", orig, res)
	}
	assertEvents(t, vm.events, []string{"fuel:50", "prim:2", "str", "step", "bytecode_builtin"})

	// Verify WithPrimitiveList error path skips body.
	vm = newFakeVM(true)
	vm.primitiveOf = func(v Value, hint Hint) (Value, error) { return Value{}, convErr }
	_, err = WithPrimitiveList(vm, []Hint{HintString}, orig, false, func(vm VM, v []Value) (Value, error) {
		t.Fatal("body should not be called on conversion error")
		return Value{}, nil
	})
	if !errors.Is(err, convErr) {
		t.Fatalf("expected %v, got %v", convErr, err)
	}

	// Verify WithPrimitiveList body error suppresses BytecodeBuiltin and is returned.
	vm = newFakeVM(true)
	_, err = WithPrimitiveList(vm, []Hint{HintNumber}, []Value{ObjectValue(1.0)}, false, func(vm VM, v []Value) (Value, error) {
		return Value{}, bodyErr
	})
	if !errors.Is(err, bodyErr) {
		t.Fatalf("expected %v, got %v", bodyErr, err)
	}
	assertEvents(t, vm.events, []string{"fuel:50", "prim:1", "step"})

	// Verify primitives-only inputs spend zero fuel and skip BytecodeBuiltin.
	vm = newFakeVM(true)
	prims := []Value{NumberValue(3), StringValue("p")}
	res, err = WithPrimitives(vm, []Hint{HintNumber}, prims, true, func(vm VM, v []Value) (Value, error) {
		if &v[0] != &prims[0] {
			t.Fatal("WithPrimitives should pass the caller slice through")
		}
		return v[1], nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res != StringValue("p") || prims[0] != NumberValue(3) || prims[1] != StringValue("p") {
		t.Fatalf("unexpected res=%+v prims=%+v", res, prims)
	}
	assertEvents(t, vm.events, nil)

	vm = newFakeVM(true)
	res, err = WithPrimitiveList(vm, []Hint{HintString}, prims, true, func(vm VM, v []Value) (Value, error) {
		if &v[0] != &prims[0] {
			t.Fatal("WithPrimitiveList should pass the caller slice through without copying")
		}
		return v[0], nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res != NumberValue(3) || prims[0] != NumberValue(3) || prims[1] != StringValue("p") {
		t.Fatalf("unexpected res=%+v prims=%+v", res, prims)
	}
	assertEvents(t, vm.events, nil)
}

func TestForOf(t *testing.T) {
	// Verify full iteration charges open fuel after GetIterator and steps after each item.
	vm := newFakeVM(true)
	vm.openFuelVal = 7
	vm.iterItems = []Value{NumberValue(10), NumberValue(20)}

	src := ObjectValue("iterable")
	got, err := ForOf(vm, src)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if vm.openFuelSource != src || vm.getIterSource != src || vm.nextSource != src {
		t.Fatalf("source mismatch: open=%+v get=%+v next=%+v want %+v",
			vm.openFuelSource, vm.getIterSource, vm.nextSource, src)
	}
	if vm.nextIter != "iter-handle" {
		t.Fatalf("RecordNextOf iter mismatch: got %v", vm.nextIter)
	}
	if want := []any{"iter-handle", "iter-handle", "iter-handle"}; !reflect.DeepEqual(vm.stepIters, want) {
		t.Fatalf("IterStepWith iter mismatch: got %v want %v", vm.stepIters, want)
	}
	if want := []any{"next-handle", "next-handle", "next-handle"}; !reflect.DeepEqual(vm.stepNexts, want) {
		t.Fatalf("IterStepWith next mismatch: got %v want %v", vm.stepNexts, want)
	}
	want := []Value{NumberValue(10), NumberValue(20)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("items mismatch: got %+v want %+v", got, want)
	}
	assertEvents(t, vm.events, []string{
		"open_fuel:0",
		"get_iter",
		"fuel:7",
		"record_next",
		"iter_step:0",
		"step",
		"iter_step:1",
		"step",
		"iter_step:2",
	})

	// Empty iterator charges open fuel but no steps and returns an empty slice.
	vm = newFakeVM(true)
	vm.openFuelVal = 3
	empty, err := ForOf(vm, ObjectValue("empty"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected empty result, got %+v", empty)
	}
	assertEvents(t, vm.events, []string{"open_fuel:0", "get_iter", "fuel:3", "record_next", "iter_step:0"})

	// Error in GetIterator returns before charging open fuel.
	vm = newFakeVM(true)
	vm.openFuelVal = 7
	vm.iterErr = errors.New("no iterator")
	if _, err := ForOf(vm, ObjectValue("bad")); !errors.Is(err, vm.iterErr) {
		t.Fatalf("expected %v, got %v", vm.iterErr, err)
	}
	assertEvents(t, vm.events, []string{"open_fuel:0", "get_iter"})

	// Error in RecordNextOf happens after open fuel is charged.
	vm = newFakeVM(true)
	vm.openFuelVal = 7
	vm.nextErr = errors.New("bad next")
	if _, err := ForOf(vm, ObjectValue("bad")); !errors.Is(err, vm.nextErr) {
		t.Fatalf("expected %v, got %v", vm.nextErr, err)
	}
	assertEvents(t, vm.events, []string{"open_fuel:0", "get_iter", "fuel:7", "record_next"})

	// Error in IterStepWith stops immediately without charging a step for the failing iteration.
	vm = newFakeVM(true)
	vm.openFuelVal = 0
	vm.iterItems = []Value{NumberValue(1), NumberValue(2)}
	stepErr := errors.New("step boom")
	vm.iterStepErr = map[int]error{1: stepErr}
	if _, err := ForOf(vm, ObjectValue("partial")); !errors.Is(err, stepErr) {
		t.Fatalf("expected %v, got %v", stepErr, err)
	}
	assertEvents(t, vm.events, []string{
		"open_fuel:0",
		"get_iter",
		"fuel:0",
		"record_next",
		"iter_step:0",
		"step",
		"iter_step:1",
	})
}
