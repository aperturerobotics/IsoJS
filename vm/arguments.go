package vm

import "strconv"

// newArguments builds the arguments object of frame f, as psychoscript's
// Op::Arguments does: the bound parameters as the compiled prologue found
// them, then the extra arguments, as its items. The object does not alias
// the parameters; the compiler builds it once, before they bind.
//
// Items is psychoscript's Kind::Arguments(items): a fixed run of slots,
// each a plain writable, enumerable, configurable element or a hole, read
// before the property table. Defining an element with other attributes
// moves it to the table and leaves a hole; a later write to the index
// fills the hole again, shadowing the moved property (see argItem).
func (v *Vm) newArguments(f *Frame) Value {
	// Copy the bound parameters, then the arguments past them.
	bound := min(int(f.Argc), int(f.Func.Params))
	args := make([]Value, 0, bound+len(f.Extra))
	args = append(args, v.Stack[f.Base+2:f.Base+2+bound]...)
	args = append(args, f.Extra...)

	// Keep them as the items, with a hidden length and iterator.
	v.markContainedAll(args)
	obj := NewObj(v.Realm.ObjectProto, ObjArguments)
	obj.Items = args
	obj.Props.List = make([]Prop, 0, 2)
	obj.Props.PushNew(v.Names.Length, NumValue(float64(len(args))), PropHidden)
	obj.Props.PushNew(SymIterator, ObjValue(v.Realm.ArgumentsValues), PropHidden)
	return ObjValue(v.Alloc(obj))
}

// argItem returns the item index key names on obj when obj is an arguments
// object and key indexes one of its item slots, present or a hole. Any
// other index of an arguments object is an ordinary property.
func (v *Vm) argItem(obj *Obj, key Atom) (int, bool) {
	if obj.Kind != ObjArguments || len(obj.Items) == 0 {
		return 0, false
	}
	idx, ok := v.Atoms.AtomIndex(key)
	return idx, ok && idx < len(obj.Items)
}

// plainElement reports whether s is a writable, enumerable, configurable
// data slot, the only one an arguments object's item holds.
func (s OwnSlot) plainElement() bool {
	switch {
	case s.Accessor, !s.Writable:
		return false
	case !s.Enumerable, !s.Configurable:
		return false
	}
	return true
}

// argumentsEntries lists the values of an arguments object's enumerable own
// string keys, items first, as psychoscript's get_iterator walks one while
// arrays are walked (ops.rs own_entries): an accessor reads as undefined
// and a shadowed item's key is listed twice.
func (v *Vm) argumentsEntries(id Id) []Value {
	keys := v.ownKeys(id, false)
	out := make([]Value, 0, len(keys))
	for _, k := range keys {
		s, ok := v.ownSlot(id, k)
		if !ok || s.Accessor {
			out = append(out, UndefValue())
			continue
		}
		out = append(out, s.Value)
	}
	return out
}

// argumentsValues is an arguments object's [Symbol.iterator]: an iterator
// over its values by length and index, read when it is called.
func argumentsValues(v *Vm, this Value, _ []Value, _ Id) Res {
	// Read the length the program sees now.
	if this.Kind != KindObj {
		return ErrRes(v.TypeError("argumentsValues called on a non-object."))
	}
	lr := v.getProp(this.Obj(), v.Names.Length, this)
	if lr.IsErr {
		return lr
	}
	n, errVal := v.toNumber(lr.Value)
	if errVal != nil {
		return ErrRes(*errVal)
	}

	// Read each index directly from non-hole arguments slots, falling back to
	// property lookup for holes or non-arguments receivers.
	count := int(max(ToInteger(n), 0))
	items := make([]Value, 0, min(count, 1<<16))
	thisID := this.Obj()
	for i := range count {
		if o := v.Heap.Get(thisID); o.Kind == ObjArguments && i < len(o.Items) && o.Items[i].Kind != KindUninit {
			items = append(items, o.Items[i])
			continue
		}
		key, ok := v.Atoms.LookupIndex(i)
		if !ok {
			key = v.Atoms.Intern(strconv.Itoa(i))
		}
		r := v.getProp(thisID, key, this)
		if r.IsErr {
			return r
		}
		items = append(items, r.Value)
	}
	return Ok(v.newListIter(items))
}

// argumentsLength returns the length property of the arguments object obj
// when key is length and newArguments' first property still holds it as
// plain data, or nil for the full read. getProp answers the same: length
// is no item index, and the list holds at most one length key.
func (v *Vm) argumentsLength(obj *Obj, key Atom) *Prop {
	if obj.Kind != ObjArguments || key != v.Names.Length || len(obj.Props.List) == 0 {
		return nil
	}
	if p := &obj.Props.List[0]; p.Key == key && isCachableData(p) {
		return p
	}
	return nil
}
