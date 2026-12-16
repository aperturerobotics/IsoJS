package vm

import "strconv"

// newArguments builds the arguments object of frame f, as psychoscript's
// Op::Arguments does: the bound parameters as the compiled prologue found
// them, then the extra arguments, under index keys. The object does not
// alias the parameters; the compiler builds it once, before they bind.
func (v *Vm) newArguments(f *Frame) Value {
	// Copy the bound parameters, then the arguments past them.
	bound := min(int(f.Argc), int(f.Func.Params))
	args := make([]Value, 0, bound+len(f.Extra))
	args = append(args, v.Stack[f.Base+2:f.Base+2+bound]...)
	args = append(args, f.Extra...)

	// Store them under index keys, with a hidden length and iterator.
	v.markContainedAll(args)
	obj := NewObj(v.Realm.ObjectProto, ObjArguments)
	for i, a := range args {
		obj.Props.PushNew(v.Atoms.Intern(strconv.Itoa(i)), a, PropDefault)
	}
	obj.Props.PushNew(v.Names.Length, NumValue(float64(len(args))), PropHidden)
	obj.Props.PushNew(SymIterator, ObjValue(v.Realm.ArgumentsValues), PropHidden)
	return ObjValue(v.Alloc(obj))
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

	// Read each index through the program's getters.
	count := int(max(ToInteger(n), 0))
	items := make([]Value, 0, min(count, 1<<16))
	for i := range count {
		r := v.getProp(this.Obj(), v.Atoms.Intern(strconv.Itoa(i)), this)
		if r.IsErr {
			return r
		}
		items = append(items, r.Value)
	}
	return Ok(v.newListIter(items))
}
