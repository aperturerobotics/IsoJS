package vm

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
	// Find the iterator's target table.
	it := obj.MapIter()
	if obj.Kind != ObjMapIter || it == nil || it.Target == NoID {
		return UndefValue(), false
	}
	target := v.Heap.Get(it.Target)
	t := target.Table()
	if t == nil {
		return UndefValue(), false
	}

	// Advance the cursor to the next live entry.
	k, e, ok := t.NextEntry(&it.Pos)
	if !ok {
		return UndefValue(), false
	}
	if target.Kind == ObjSet {
		e = k
	}

	// Format the entry by the iterator's kind.
	switch it.Kind {
	case IterKeys:
		return k, true
	case IterValues:
		return e, true
	default:
		return ObjValue(v.NewPair(k, e)), true
	}
}

// drainMapIter appends to items every value left in Map or Set iterator
// obj that yields keys or values, which need no new object, and reports
// drained false, appending nothing, for any other iterator.
// It reads the target table once: no code runs between the steps, so
// nothing can change the table or the cursor before the iterator ends.
// The cursor ends past the last entry, as stepping it to its end leaves
// it. A list that would pass max values stops there with full true, the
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
