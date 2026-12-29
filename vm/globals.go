package vm

// readGlobal returns the value of global slot i: the variable the slot is
// bound to, then globalThis's own property of the slot's name when the VM has
// a globalThis that holds one, and otherwise the slot, which is uninitialized
// for an unbound name. A getter may throw.
func (v *Vm) readGlobal(i int) (Value, error) {
	if b := v.Globals[i]; b.Kind == kindBinding {
		return v.Cells[b.ref], nil
	}
	if v.GlobalObj != NoID && i < len(v.GlobalNames) {
		if p := v.globalProp(i); p != nil {
			return p.Value, nil
		}
		if key := v.GlobalNames[i]; v.HasOwn(v.GlobalObj, key) {
			return v.Get(v.GlobalObj, key)
		}
	}
	return v.Globals[i], nil
}

// writeGlobal assigns val to global slot i, looking it up as readGlobal does.
// A global that is neither a program's variable nor a property of globalThis is
// a constant, as in psychoscript. A setter may throw.
func (v *Vm) writeGlobal(i int, val Value) error {
	// Write the variable's cell, which its closures share.
	key := v.GlobalNames[i]
	if b := v.Globals[i]; b.Kind == kindBinding {
		if BindingKind(b.Num) == BindingConst {
			return v.Throw(v.constError(key))
		}
		v.Cells[b.ref] = val
		return nil
	}

	// Write globalThis's property. A plain one takes any value, including one
	// that refers back to globalThis, as the variable it stands for does.
	if v.GlobalObj != NoID {
		if p := v.globalProp(i); p != nil && p.Flags&PropWritable != 0 {
			v.defineOwn(v.GlobalObj, key, val, p.Flags)
			return nil
		}
		if v.HasOwn(v.GlobalObj, key) {
			return v.SetProp(v.GlobalObj, key, val)
		}
	}

	// Refuse any other name.
	if v.Globals[i].Kind == KindUninit {
		return v.Throw(v.ReferenceError("Unknown identifier '" + v.Atoms.Text(key) + "'."))
	}
	return v.Throw(v.constError(key))
}

// constError returns the TypeError for assigning to constant name.
func (v *Vm) constError(name Atom) Value {
	return v.TypeError("Cannot assign to constant '" + v.Atoms.Text(name) + "'.")
}

// declareGlobal declares global slot i as a var or function that is a property
// of globalThis, undefined unless there is one. It takes the place of a let or
// const of the name, which a session may declare again. Without a globalThis
// the slot is already bound to the earlier var that the program shares.
func (v *Vm) declareGlobal(i int) {
	if v.GlobalObj == NoID {
		return
	}
	key := v.GlobalNames[i]
	if v.Globals[i].Kind == kindBinding {
		delete(v.GlobalMap, key)
		v.Globals[i] = UninitValue()
	}
	if !v.HasOwn(v.GlobalObj, key) {
		v.Define(v.GlobalObj, key, UndefValue())
	}
}

// bindGlobal binds global slot i and its name to the variable at stack index
// at, replacing what the name was bound to. The variable's closures share its
// cell with every program that reads the global; one that none captured gets a
// cell now, since the program is done with its local slot.
func (v *Vm) bindGlobal(i, at int, kind BindingKind) {
	cell := v.Stack[at]
	if cell.Kind != kindCell {
		idx := v.newCell()
		v.Cells[idx] = cell
		cell = cellValue(idx)
	}
	b := bindingValue(cell.ref, kind)
	v.Globals[i], v.GlobalMap[v.GlobalNames[i]] = b, b
}

// LookupGlobal returns the global name as programs read it, and whether it is
// bound: the variable a program bound it to, globalThis's own property when the
// VM has a globalThis that holds one, or the value a host defined. A program may
// have assigned to the property since the host defined it, so it comes before
// the host's value. A property whose read runs code counts as unbound.
func (v *Vm) LookupGlobal(name Atom) (Value, bool) {
	val, ok := v.GlobalMap[name]
	if ok && val.Kind == kindBinding {
		return v.Cells[val.ref], true
	}
	if v.GlobalObj != NoID {
		if p, own := v.Heap.Get(v.GlobalObj).Props.Get(name); own {
			if isCachableData(p) {
				return p.Value, true
			}
			return UndefValue(), false
		}
	}
	if !ok {
		return UndefValue(), false
	}
	return val, true
}

// IsGlobalVar reports whether a program's var or function of name is a global
// already: any is a property of globalThis when there is one, and otherwise one
// that an earlier program bound is shared.
func (v *Vm) IsGlobalVar(name Atom) bool {
	b := v.GlobalMap[name]
	return v.GlobalObj != NoID || b.Kind == kindBinding && BindingKind(b.Num) == BindingVar
}

// globalProp returns globalThis's own data property of global slot i's name,
// or nil when it has none or a read of it runs code. It remembers where each
// slot's property was, so a repeated read costs one key compare: a key is in
// a table once, so a remembered place that still holds it is right however
// the table changed since.
func (v *Vm) globalProp(i int) *Prop {
	// Try the remembered place.
	if i >= len(v.GlobalNames) {
		return nil
	}
	key, props := v.GlobalNames[i], &v.Heap.Get(v.GlobalObj).Props
	if i >= len(v.globalAt) {
		v.globalAt = append(v.globalAt, make([]int32, len(v.GlobalNames)-len(v.globalAt))...)
	}
	at := int(v.globalAt[i])

	// Look the key up when the place holds another one.
	if at >= len(props.List) || props.List[at].Key != key {
		if at = props.Find(key); at < 0 {
			return nil
		}
		v.globalAt[i] = int32(at)
	}
	if p := &props.List[at]; isCachableData(p) {
		return p
	}
	return nil
}

// globalReadLeaf answers OpGetGlobal when GlobalObj is set without entering
// execOp or readGlobal. It returns a pointer to the slot or property value when
// the read needs no getter call, or nil when execOp must run it.
//
//go:noinline
func (v *Vm) globalReadLeaf(i int) *Value {
	// Return initialized bound lexical cells immediately; leave TDZ reads to execOp.
	if b := &v.Globals[i]; b.Kind == kindBinding {
		if c := &v.Cells[b.ref]; c.Kind < KindUninit {
			return c
		}
		return nil
	}

	// Read globalThis data properties directly when GlobalObj is configured.
	if v.GlobalObj != NoID {
		if p := v.globalProp(i); p != nil {
			return &p.Value
		}
		if i < len(v.GlobalNames) && v.HasOwn(v.GlobalObj, v.GlobalNames[i]) {
			return nil
		}
	}

	// Fall back to initialized global slots; unbound names leave to execOp.
	if b := &v.Globals[i]; b.Kind < KindUninit {
		return b
	}
	return nil
}
