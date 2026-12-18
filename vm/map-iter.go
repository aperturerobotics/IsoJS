package vm

// StepMapIter advances Map or Set iterator id, as psychoscript's iter_step
// does for Kind::MapIter: it returns the next live entry formatted by the
// iterator's kind, or ok false once the target has no entry at or after the
// cursor. A Set's value is its key. The cursor follows the table's entry
// order, so entries added during iteration are visited and deleted ones are
// skipped.
func (v *Vm) StepMapIter(id Id) (val Value, ok bool) {
	// Find the iterator's target table.
	obj := v.Heap.Get(id)
	if obj.Kind != ObjMapIter || obj.MapIter() == nil || obj.MapIter().Target == NoID {
		return UndefValue(), false
	}
	it := obj.MapIter()
	target := v.Heap.Get(it.Target)
	if target.Table() == nil {
		return UndefValue(), false
	}

	// Advance the cursor to the next live entry.
	k, e, ok := target.Table().NextEntry(&it.Pos)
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
