package vm

import "testing"

// walkVm returns a VM whose Array.prototype holds a values function as an
// own data property behind two other keys, and that function.
func walkVm() (*Vm, Value) {
	v := NewDefault()
	values := v.NativeFunction("values", 0, func(*Vm, Value, []Value, Id) (Value, error) {
		return Undef(), nil
	}, Undef())
	v.Realm.ArrayValues = values.Obj()
	pt := &v.Heap.Get(v.Realm.ArrayProto).Props
	pt.Set(v.Atoms.Intern("walkA"), NumVal(1), PropWritable)
	pt.Set(v.Atoms.Intern("walkB"), NumVal(2), PropWritable)
	pt.Set(SymIterator, values, PropWritable)
	return v, values
}

// TestArraysWalkedSlot checks the slow protector's remembered slot position:
// it follows Symbol.iterator when a deleted key before it moves it, and it
// still sees a value written into the slot in place, as an inline cache
// writes it without reshaping the table or reaching guard. The iterators'
// next is inherited from Object.prototype, so the protector stays slow.
func TestArraysWalkedSlot(t *testing.T) {
	// Inherit next, so the protector cannot be exact.
	v, values := walkVm()
	v.Realm.IterNext = values.Obj()
	v.Heap.Get(v.Realm.ObjectProto).Props.Set(v.Names.Next, values, PropWritable)
	pt := &v.Heap.Get(v.Realm.ArrayProto).Props
	a := v.Atoms.Intern("walkA")
	at := func() int32 { return int32(pt.Find(SymIterator)) }
	if !v.arraysWalked() || v.walk != walkSlow || v.walkAt[0] != at() {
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

// TestArraysWalkedExact checks the exact protector: own data slots make it
// exact and flag both prototypes, a redefine of the same value returns it to
// exact, a redefine of another value clears it, and an assignment clears it
// even when it writes the original back, as psychoscript's guard does.
func TestArraysWalkedExact(t *testing.T) {
	// Own slots make the first read exact.
	v, values := walkVm()
	r := &v.Realm
	if !v.arraysWalked() || v.walk != walkExact {
		t.Fatalf("walked %v in state %d, want exact", v.arraysWalked(), v.walk)
	}
	if v.Heap.Get(r.ArrayProto).Flags&FlagProtector == 0 || v.Heap.Get(r.IterProto).Flags&FlagProtector == 0 {
		t.Fatal("prototypes not flagged")
	}

	// A define of the same value reads the slots again and stays exact.
	v.DefineHidden(r.ArrayProto, SymIterator, values)
	if v.walk != walkUnknown {
		t.Fatalf("state %d after a redefine, want unknown", v.walk)
	}
	if !v.arraysWalked() || v.walk != walkExact {
		t.Fatalf("walked %v in state %d after a redefine, want exact", v.arraysWalked(), v.walk)
	}

	// A define of another value clears it.
	v.DefineHidden(r.ArrayProto, SymIterator, NumVal(1))
	if v.arraysWalked() || v.walk != walkCleared {
		t.Fatalf("walked %v in state %d after another value, want cleared", v.arraysWalked(), v.walk)
	}

	// An assignment of the original clears a fresh exact protector.
	v, values = walkVm()
	if !v.arraysWalked() {
		t.Fatal("fresh protector not walked")
	}
	if err := v.SetProp(v.Realm.ArrayProto, SymIterator, values); err != nil {
		t.Fatal(err)
	}
	if v.arraysWalked() {
		t.Fatal("walked after an assignment of the slot")
	}
}
