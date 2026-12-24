package vm

import "math"

// mapIterDone is the position of a Map or Set iterator that has reached its
// end. No entry has it, so entries added later do not revive the iterator.
const mapIterDone = math.MaxInt

// StepMapIter advances Map or Set iterator id, as psychoscript's iter_step
// does for Kind::MapIter: it returns the next live entry formatted by the
// iterator's kind, or ok false once the target has no entry at or after the
// cursor. A Set's value is its key. The cursor follows the table's entry
// order, so entries added during iteration are visited and deleted ones are
// skipped.
func (v *Vm) StepMapIter(id Id) (val Value, ok bool) {
	return v.stepMapIter(v.Heap.Get(id))
}

// stepMapIter is StepMapIter for the iterator object obj its caller has
// already read from the heap.
func (v *Vm) stepMapIter(obj *Obj) (val Value, ok bool) {
	// Advance the cursor, then format the entry by the iterator's kind.
	k, e, kind, ok := v.nextMapEntry(obj)
	if !ok {
		return UndefValue(), false
	}
	switch kind {
	case IterKeys:
		return k, true
	case IterValues:
		return e, true
	default:
		return ObjValue(v.NewPair(k, e)), true
	}
}

// nextMapEntry advances Map or Set iterator obj to the next live entry of
// its target and returns its key and value, a Set's value being its key,
// with the iterator's kind, or ok false at the end.
func (v *Vm) nextMapEntry(obj *Obj) (k, e Value, kind IterKind, ok bool) {
	// Find the iterator's target table.
	it := obj.MapIter()
	if obj.Kind != ObjMapIter || it == nil || it.Target == NoID {
		return k, e, 0, false
	}
	target := v.Heap.Get(it.Target)
	t := target.Table()
	if t == nil {
		return k, e, 0, false
	}

	// Advance the cursor to the next live entry.
	k, e, ok = t.NextEntry(&it.Pos)
	if !ok {
		it.Pos = mapIterDone
		return k, e, 0, false
	}
	if target.Kind == ObjSet {
		e = k
	}
	return k, e, it.Kind, true
}

// unpackMapStep takes the for-of back edge op of frame f over the record
// at stack position at, whose object obj is a Map or Set iterator, when
// the loop's body starts with OpUnpackArray, the iterator yields entries
// the VM steps itself and arrays are walked, and reports whether it did.
// It pushes the entry's key and value, and undefined past them, as the
// unpack would push the elements of the pair the step makes, and enters
// the body past the unpack, without making the pair; at the end it clears
// the record and leaves the loop. A fresh pair is a plain dense array on
// Array.prototype with no iterator of its own, so while arraysWalked holds
// the unpack would admit it, and nothing else can reach it. Such a body is
// never hot (hotOp), so no runHot follows.
func (v *Vm) unpackMapStep(f *Frame, op *Op, at int, obj *Obj) bool {
	// Only an entries iterator under an unpacking body, while arrays are walked.
	body := &f.Func.Code[op.B]
	if body.Code != OpUnpackArray {
		return false
	}
	if it := obj.MapIter(); it == nil || it.Kind != IterEntries || !v.arraysWalked() {
		return false
	}

	// Leave the loop at the end.
	k, e, _, ok := v.nextMapEntry(obj)
	if !ok {
		v.Stack[at] = UndefValue()
		return true
	}

	// Push the pair's elements last first, as unpackArray does.
	for i := int(body.B) - 1; i >= 0; i-- {
		switch i {
		case 0:
			v.push(k)
		case 1:
			v.push(e)
		default:
			v.push(UndefValue())
		}
	}
	f.PC = int(op.B) + 1
	return true
}

// drainMapIter appends to items every value left in Map or Set iterator
// obj that yields keys or values, which need no new object, and reports
// drained false, appending nothing, for any other iterator.
// It reads the target table once: no code runs between the steps, so
// nothing can change the table or the cursor before the iterator ends.
// The iterator ends done, as stepping it to its end leaves it. A list that would pass max values stops there with full true, the
// cursor past the entry that did not fit, as a step then a failed length
// check leaves it.
func (v *Vm) drainMapIter(obj *Obj, items []Value, max int) (out []Value, full, drained bool) {
	// Only a key or value iterator over a live table drains here.
	it := obj.MapIter()
	if obj.Kind != ObjMapIter || it == nil || it.Target == NoID {
		return items, false, false
	}
	target := v.Heap.Get(it.Target)
	t := target.Table()
	if t == nil || (it.Kind != IterKeys && it.Kind != IterValues) {
		return items, false, false
	}

	// Append each live entry's key, or its value for a Map's values; a
	// Set's value is its key.
	vals := it.Kind == IterValues && target.Kind != ObjSet
	for {
		k, e, ok := t.NextEntry(&it.Pos)
		if !ok {
			it.Pos = mapIterDone
			return items, false, true
		}
		if len(items) >= max {
			return items, true, true
		}
		if vals {
			k = e
		}
		items = append(items, k)
	}
}
