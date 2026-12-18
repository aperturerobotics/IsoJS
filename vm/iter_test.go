package vm

import "testing"

// TestArraysWalkedSlot checks the protector's remembered slot position: it
// follows Symbol.iterator when a deleted key before it moves it, and it
// still sees a value written into the slot in place, as an inline cache
// writes it without reshaping the table or reaching guard.
func TestArraysWalkedSlot(t *testing.T) {
	// Install a values function on Array.prototype behind two other keys.
	v := NewDefault()
	values := v.NativeFunction("values", 0, func(*Vm, Value, []Value, Id) (Value, error) {
		return Undef(), nil
	}, Undef())
	v.Realm.ArrayValues = values.Obj()
	pt := &v.Heap.Get(v.Realm.ArrayProto).Props
	a, b := v.Atoms.Intern("walkA"), v.Atoms.Intern("walkB")
	pt.Set(a, NumVal(1), PropWritable)
	pt.Set(b, NumVal(2), PropWritable)
	pt.Set(SymIterator, values, PropWritable)
	at := func() int32 { return int32(pt.Find(SymIterator)) }
	if !v.arraysWalked() || v.walkAt[0] != at() {
		t.Fatalf("walked %v at %d, want true at %d", v.arraysWalked(), v.walkAt[0], at())
	}

	// A deleted key ahead of the slot moves it; the next read finds it again.
	pt.Delete(a)
	if !v.arraysWalked() || v.walkAt[0] != at() {
		t.Fatalf("after delete walked %v at %d, want true at %d", v.arraysWalked(), v.walkAt[0], at())
	}

	// A value written in place clears the protector for good.
	pt.List[at()].Value = NumVal(3)
	if v.arraysWalked() {
		t.Fatal("walked after the slot changed in place")
	}
	pt.List[at()].Value = values
	if v.arraysWalked() {
		t.Fatal("walked again after the original came back")
	}
}
