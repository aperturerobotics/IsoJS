package vm

import (
	"math"
	"testing"
)

// newTestVm builds a VM with default limits and an empty string table.
func newTestVm() *Vm {
	return New(RunHost{}, Limits{}, NewStrings())
}

// run loads a single-function program and runs it as the base frame.
func run(t *testing.T, v *Vm, code []Op, locals uint32) (Exit, Value, bool) {
	t.Helper()
	proto := &FuncProto{Code: code, Locals: locals}
	v.Load(&Program{Protos: []*FuncProto{proto}})
	obj := NewObj(v.Realm.FunctionProto, ObjClosure)
	obj.SetClosure(&ClosureData{Proto: proto, Home: NoID})
	fn := ObjValue(v.Alloc(obj))
	r := v.Call(fn, UndefValue(), nil)
	if r.IsErr {
		return Exit{}, r.Err, true
	}
	return Exit{Kind: ExitReturn, Value: r.Value}, UndefValue(), false
}

func TestNewSetsUpRealmAndNames(t *testing.T) {
	v := newTestVm()
	if v.Atoms.Text(v.Names.Length) != "length" || v.Atoms.Text(v.Names.Return) != "return" {
		t.Fatalf("names not interned")
	}
	if v.Heap.Get(v.Realm.ObjectProto).Proto != NoID {
		t.Fatalf("Object.prototype must have no prototype")
	}
	if v.Heap.Get(v.Realm.TypeErrorProto).Proto != v.Realm.ErrorProto {
		t.Fatalf("TypeError.prototype must inherit from Error.prototype")
	}
	if got := v.Text(v.CharStr('a').Str()); got != "a" {
		t.Fatalf("CharStr('a') = %q", got)
	}
}

func TestRunArithmeticProgram(t *testing.T) {
	v := newTestVm()
	exit, _, isErr := run(t, v, []Op{
		{Code: OpInt, Imm: 6},
		{Code: OpInt, Imm: 7},
		{Code: OpMul},
		{Code: OpReturn},
	}, 0)
	if isErr || exit.Kind != ExitReturn || exit.Value.Num != 42 {
		t.Fatalf("exit = %+v, isErr = %v", exit, isErr)
	}
}

func TestThrownErrorIsTypedFailure(t *testing.T) {
	v := newTestVm()
	_, thrown, isErr := run(t, v, []Op{{Code: OpUndef}, {Code: OpGetProp, A: uint32(v.Names.Length)}}, 0)
	if !isErr || thrown.Kind != KindObj {
		t.Fatalf("expected a thrown error object, got %+v", thrown)
	}
	obj := v.Heap.Get(thrown.Obj())
	if obj.Proto != v.Realm.TypeErrorProto || obj.Failure() == nil {
		t.Fatalf("expected a TypeError failure")
	}
}

func TestEqualityHelpers(t *testing.T) {
	v := newTestVm()
	negZero := NumValue(math.Copysign(0, -1))
	nan := NumValue(math.NaN())
	if !v.StrictEq(negZero, NumValue(0)) || v.SameValue(negZero, NumValue(0)) {
		t.Fatal("-0 handling is wrong")
	}
	if v.StrictEq(nan, nan) || !v.SameValue(nan, nan) || !v.SameValueZero(nan, nan) {
		t.Fatal("NaN handling is wrong")
	}
	if !v.StrictEq(v.StrVal("ab"), v.StrVal("ab")) {
		t.Fatal("strings with equal text must be strictly equal")
	}
}

func TestPropertyShapeInvalidation(t *testing.T) {
	v := newTestVm()
	id := v.NewObject()
	k := v.Atoms.Intern("k")
	v.setProp(id, k, NumValue(1))
	shape := v.Heap.Get(id).Props.Shape
	if shape == 0 || v.getObjProp(id, k).Num != 1 {
		t.Fatal("adding a property must set a shape and be readable")
	}
	if r := v.deleteObjProp(id, k); r.IsErr || v.Heap.Get(id).Props.Shape == shape {
		t.Fatal("deleting a property must change the shape")
	}
}

func TestCheckTimeReportsFatal(t *testing.T) {
	v := newTestVm()
	if r := v.CheckTime(); r.IsErr {
		t.Fatal("fresh VM must not be over time")
	}
	v.OutOfMemory()
	if r := v.CheckTime(); !r.IsErr || v.Fatal == nil {
		t.Fatal("a fatal error must fail CheckTime")
	}
}
