package vm

import (
	"strconv"
	"testing"
)

// closureOf allocates a closure object for proto with no captured cells.
func closureOf(v *Vm, proto *FuncProto) Value {
	obj := NewObj(v.Realm.FunctionProto, ObjClosure)
	obj.SetClosure(&ClosureData{Proto: proto, Home: NoID})
	return ObjValue(v.Alloc(obj))
}

// program builds a program whose first prototype runs code with locals local slots.
func program(code []Op, locals uint32, extra ...*FuncProto) *Program {
	protos := append([]*FuncProto{{Code: code, Locals: locals}}, extra...)
	return &Program{Protos: protos}
}

// runProgram loads p and calls its first prototype with no receiver or arguments.
func runProgram(v *Vm, p *Program) Res {
	v.Load(p)
	return v.Call(closureOf(v, p.Protos[0]), UndefValue(), nil)
}

// exec runs code as a fresh program on v.
func exec(v *Vm, code []Op, locals uint32, extra ...*FuncProto) Res {
	return runProgram(v, program(code, locals, extra...))
}

// mustOk fails the test if r threw and returns its value.
func mustOk(t *testing.T, v *Vm, r Res) Value {
	t.Helper()
	if r.IsErr {
		t.Fatalf("unexpected throw: %s", v.describeThrown(r.Err))
	}
	return r.Value
}

// mustThrow fails the test unless r threw an error object inheriting from proto.
func mustThrow(t *testing.T, v *Vm, r Res, proto Id) Value {
	t.Helper()
	if !r.IsErr {
		t.Fatalf("expected a throw, got %+v", r.Value)
	}
	if proto != NoID {
		if r.Err.Kind != KindObj || v.Heap.Get(r.Err.Obj()).Proto != proto {
			t.Fatalf("thrown value %q has the wrong prototype", v.describeThrown(r.Err))
		}
	}
	return r.Err
}

// text returns the string text of val, failing for non-strings.
func text(t *testing.T, v *Vm, val Value) string {
	t.Helper()
	if val.Kind != KindStr {
		t.Fatalf("expected a string, got kind %d", val.Kind)
	}
	return v.Text(val.Str())
}

// items returns the elements of array val.
func items(t *testing.T, v *Vm, val Value) []Value {
	t.Helper()
	if !v.IsArray(val) {
		t.Fatalf("expected an array, got %+v", val)
	}
	return v.Heap.Get(val.Obj()).Items
}

// argValues reads an arguments object's values by its length and index
// keys, failing t when val is not one.
func argValues(t *testing.T, v *Vm, val Value) []Value {
	t.Helper()
	if val.Kind != KindObj || v.Heap.Get(val.Obj()).Kind != ObjArguments {
		t.Fatalf("expected an arguments object, got %+v", val)
	}
	n, err := v.Get(val.Obj(), v.Names.Length)
	if err != nil {
		t.Fatal(err)
	}
	out := make([]Value, int(n.Num))
	for i := range out {
		if out[i], err = v.Get(val.Obj(), v.Atoms.Intern(strconv.Itoa(i))); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// nativeFn wraps a Go function as a VM native function value.
func nativeFn(v *Vm, fn NativeFn) Value {
	obj := NewObj(v.Realm.FunctionProto, ObjNative)
	obj.SetNative(&NativeData{Fn: fn})
	return ObjValue(v.Alloc(obj))
}

func u32(n int) uint32 { return uint32(n) }
