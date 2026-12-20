package vm

// An entries record is the for-of record OpJumpIfEntries opens in place of
// calling Object.entries and opening an array record over its result. Its
// first slot holds a hidden array of the entries flattened, each key then
// its value; its second holds the position of the next key in that array
// as a KindBool value's Num. No other record keeps a boolean there: an
// array record keeps a number, any other record its next method or
// undefined. So iterNextFast, runHot and arrayRecord, which test for a
// number or undefined, leave the record to the cold paths, and only
// recordStep, enterLoopStep and OpIterClose read it.
//
// The hidden array never reaches the program. The loop's head unpacks
// each pair as it arrives, so the pairs Object.entries would have made are
// made only when the unpack cannot run without one (stepEntries).

// entriesPos is an entries record's second slot at item position i.
func entriesPos(i int) Value {
	return Value{Kind: KindBool, Num: float64(i)}
}

// openEntriesRecord opens an entries record at stack position at when the
// top three values are a method, its receiver and one argument for
// which the call would be Object.entries over a data object, and reports
// whether it did. It then pops the three and spends what the native call
// would, so the caller jumps past the call and the OpGetIter that follows
// it. It qualifies only while arrays are walked, so a pair the call would
// have made unpacks as its elements, and only below the native depth
// limit, where the call would throw. Otherwise it leaves the stack as it
// is for the call to run.
func (v *Vm) openEntriesRecord(at int) bool {
	// Only the realm's Object.entries over a data object's table.
	n := len(v.Stack)
	fn, src := v.Stack[n-3], v.Stack[n-1]
	if fn.Kind != KindObj || fn.Obj() != v.Realm.ObjectEntries || src.Kind != KindObj {
		return false
	}
	if v.nativeDepth >= MaxNativeDepth || !v.arraysWalked() {
		return false
	}
	items, ok := v.dataEntryItems(src.Obj())
	if !ok {
		return false
	}

	// Replace the call's operands with the record, then spend the call's
	// fuel with the record rooted, as callHostOp spends after its push.
	v.Stack = v.Stack[:n-3]
	v.Stack[at], v.Stack[at+1] = v.NewArray(items), entriesPos(0)
	v.Host.Meter.Counted = true
	v.nativeSpent()
	return true
}

// dataEntryItems returns the entries of object id flattened, each key then
// its value, in the order Object.entries lists them, when one pass over its
// table reads them (dataEntry); otherwise it reports false.
func (v *Vm) dataEntryItems(id Id) ([]Value, bool) {
	// Count the entries, giving up on any property that needs code or a
	// sort.
	obj := v.Heap.Get(id)
	if obj.Kind != ObjOrdinary {
		return nil, false
	}
	n := 0
	for i := range obj.Props.List {
		keep, ok := v.dataEntry(&obj.Props.List[i])
		if !ok {
			return nil, false
		}
		if keep {
			n++
		}
	}

	// Fill the last finished record's storage when it is large enough,
	// else carved storage. Neither allocates an object, so the table read
	// above is unchanged.
	items := v.entriesSpare
	if cap(items) >= 2*n {
		items, v.entriesSpare = items[:2*n], nil
	} else {
		items = v.NewItems(2 * n)
	}
	j := 0
	for i := range obj.Props.List {
		p := &obj.Props.List[i]
		if keep, _ := v.dataEntry(p); keep {
			items[j], items[j+1] = v.AtomVal(p.Key), p.Value
			j += 2
		}
	}
	return items, true
}

// entriesRecord reports whether the record at stack position at is an
// entries record.
func (v *Vm) entriesRecord(at int) bool {
	return v.Stack[at+1].Kind == KindBool && v.Stack[at].Kind == KindObj
}

// nextEntry advances the entries record at stack position at, returning
// the next key and value, or ok false at the end.
func (v *Vm) nextEntry(at int) (k, e Value, ok bool) {
	// Read the pair at the position, then move past it.
	items := v.Heap.Get(v.Stack[at].Obj()).Items
	i := int(v.Stack[at+1].Num)
	if i >= len(items) {
		return UndefValue(), UndefValue(), false
	}
	v.Stack[at+1].Num += 2
	return items[i], items[i+1], true
}

// stepEntriesPair steps the entries record at stack position at as an
// array record over Object.entries' result would, returning a fresh pair,
// or ok false at the end. The loop's first step takes it.
func (v *Vm) stepEntriesPair(at int) (Value, bool) {
	k, e, ok := v.nextEntry(at)
	if !ok {
		return UndefValue(), false
	}
	return ObjValue(v.NewPair(k, e)), true
}

// entriesLoopStep takes the for-of back edge f last fetched when its record
// is an entries record (stepEntries) or keeps a next it can run in the
// loop (nextLoopStep), and reports whether it did. It stays out of line so
// enterLoopStep's generator path compiles as before.
//
//go:noinline
func (v *Vm) entriesLoopStep(f *Frame) bool {
	op := &f.Func.Code[f.PC-1]
	at := iterSlots(f, op.A)
	if v.entriesRecord(at) {
		return v.stepEntries(f, op, at)
	}
	return v.nextLoopStep(at)
}

// stepEntries takes the for-of back edge op of frame f over the entries
// record at stack position at, as unpackMapStep takes a Map entry. While
// the body starts with OpUnpackArray and arrays are walked, it pushes the
// key and value as the unpack would push the pair's elements and enters
// the body past the unpack; otherwise it pushes a fresh pair and enters
// the body at its start. At the end it clears the record and leaves the
// loop. The caller has charged the step.
func (v *Vm) stepEntries(f *Frame, op *Op, at int) bool {
	// Leave the loop at the end.
	k, e, ok := v.nextEntry(at)
	if !ok {
		v.releaseEntries(v.Stack[at].Obj())
		v.Stack[at] = UndefValue()
		return true
	}

	// Unpack straight from the record, or hand the body the pair.
	body := &f.Func.Code[op.B]
	if body.Code == OpUnpackArray && v.arraysWalked() {
		v.pushPairElems(int(body.B), k, e)
		f.PC = int(op.B) + 1
		return true
	}
	v.push(ObjValue(v.NewPair(k, e)))
	f.PC = int(op.B)
	return true
}

// releaseEntries takes the item storage of id, the hidden array of an
// entries record its loop has finished with, for the next record to fill,
// keeping the larger of it and the storage already kept. No code holds the
// array, so emptying it changes nothing the program can see, and the
// collector counts the dead array by the items it still has.
func (v *Vm) releaseEntries(id Id) {
	obj := v.Heap.Get(id)
	if cap(obj.Items) > cap(v.entriesSpare) {
		v.entriesSpare = obj.Items[:0]
	}
	obj.Items = nil
}

// pushPairElems pushes the first n elements of the pair [k, e], last first
// and undefined past the pair, as unpackArray pushes an array's.
func (v *Vm) pushPairElems(n int, k, e Value) {
	for i := n - 1; i >= 0; i-- {
		switch i {
		case 0:
			v.push(k)
		case 1:
			v.push(e)
		default:
			v.push(UndefValue())
		}
	}
}
