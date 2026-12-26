package vm

import "fmt"

// private.go runs private class members. A private name is an object the
// program never sees, made each time its class is defined. Its table holds
// the member of every object that has one, weakly by object, as a WeakMap
// does, so the collector and the snapshot need nothing new and no way of
// listing or copying an object's properties can show a private member. A
// field's value is the table's entry. A method or an accessor is shared by
// every instance, so the name's own properties hold it as value, get or
// set, and an entry only says that the object has it.

// Operations of OpPrivate, held in its Flags.
const (
	// PrivateNew makes the private name whose text is atom A: [] -> [name].
	PrivateNew uint8 = iota
	// PrivateMethod gives a name its method, or the accessor half that the
	// OpDefineMethod flags in C select: [ctor, proto, fn] -> [ctor, proto].
	PrivateMethod
	// PrivateAdd adds the member to an object: [obj, value] -> [].
	PrivateAdd
	// PrivateGet reads the member: [obj] -> [value].
	PrivateGet
	// PrivateSet writes the member: [obj, value] -> [value].
	PrivateSet
	// PrivateHas tests for the member: [obj] -> [bool].
	PrivateHas
)

// Where an operation but PrivateNew finds its name, held in OpPrivate's B with
// the slot in A. The compiler sets the binding before any code that can name it
// runs.
const (
	// privateLocal is a local.
	privateLocal uint32 = iota
	// privateCell is a cell in a local.
	privateCell
	// privateUpval is an upvalue.
	privateUpval
)

// Bits of OpPrivate's C.
const (
	// PrivateThis takes the object from the frame's this and not the stack.
	PrivateThis uint32 = 1 << iota
	// PrivateDrop makes PrivateSet push nothing.
	PrivateDrop
	// PrivateKeep makes PrivateGet push the object over the value, as a
	// method call needs them.
	PrivateKeep
)

// privateName is the private name op operates on in frame f.
func (v *Vm) privateName(f *Frame, op *Op) Value {
	switch op.B {
	case privateUpval:
		return v.Cells[f.Upvals[op.A]]
	case privateCell:
		return v.Cells[v.Stack[f.Base+2+int(op.A)].ref]
	}
	return v.Stack[f.Base+2+int(op.A)]
}

// privateLeaf runs a PrivateGet or PrivateSet of a field, or a PrivateGet of a
// method, on an object that has it, and reports false, changing nothing, when
// execPrivate must run op. It hashes the object once and allocates nothing.
//
//go:noinline
func (v *Vm) privateLeaf(f *Frame, op *Op) bool {
	// Find the object under the value a write stores, or this.
	if op.Flags != PrivateGet && op.Flags != PrivateSet {
		return false
	}
	n := len(v.Stack)
	at := n - 1 - int(op.Flags-PrivateGet)
	if op.C&PrivateThis != 0 {
		at = f.Base + 1
	}
	obj := v.Stack[at]
	if obj.Kind != KindObj {
		return false
	}

	// Find its entry in the name's table.
	name := v.Heap.Get(v.privateName(f, op).Obj())
	val := name.Table().objectVal(obj.Obj())
	if val == nil {
		return false
	}
	field := len(name.Props.List) == 1

	// Write the field, leaving the value where the object was.
	if op.Flags == PrivateSet {
		if !field {
			return false
		}
		copyWords(val, &v.Stack[n-1])
		if op.C&PrivateThis == 0 {
			copyWords(&v.Stack[n-2], &v.Stack[n-1])
			n--
		}
		if op.C&PrivateDrop != 0 {
			n--
		}
		v.Stack = v.Stack[:n]
		return true
	}

	// Read the field, or the method that every object shares.
	if !field {
		p, ok := name.Props.Get(v.Names.Value)
		if !ok {
			return false
		}
		val = &p.Value
	}
	if op.C&PrivateThis == 0 {
		copyWords(&v.Stack[at], val)
	} else {
		v.Stack = append(v.Stack, *val)
	}
	if op.C&PrivateKeep != 0 {
		v.Stack = append(v.Stack, obj)
	}
	return true
}

// popPrivate returns the object op operates on: the frame's this or the top.
func (v *Vm) popPrivate(f *Frame, op *Op) Value {
	if op.C&PrivateThis != 0 {
		return v.Stack[f.Base+1]
	}
	return v.pop()
}

// execPrivate runs OpPrivate.
func (v *Vm) execPrivate(f *Frame, op *Op) execStatus {
	// Make a name, or give one its method.
	switch op.Flags {
	case PrivateNew:
		id := v.Alloc(Obj{Proto: NoID, Kind: ObjWeakMap, Payload: &OrderedMap{}})
		v.defineOwn(id, v.Names.Name, StrValue(v.Atoms.AtomStr(Atom(op.A))), 0)
		v.push(ObjValue(id))
		return execContinue
	case PrivateMethod:
		v.definePrivateMethod(v.privateName(f, op), uint8(op.C))
		return execContinue
	}

	// A derived constructor's this is uninitialized until super() binds it.
	if op.C&PrivateThis != 0 && v.Stack[f.Base+1].Kind == KindUninit {
		return v.throwOp(v.ReferenceError(thisBeforeSuper))
	}

	// Run the operation on an object.
	name := v.privateName(f, op)
	switch op.Flags {
	case PrivateAdd:
		val := v.pop()
		if errVal := v.addPrivate(v.popPrivate(f, op), name, val); errVal != nil {
			return v.throwOp(*errVal)
		}
	case PrivateGet:
		// A getter written in the program runs as a frame of this loop.
		obj := v.popPrivate(f, op)
		if g, ok := v.privateGetter(obj, name); ok && op.C&PrivateKeep == 0 {
			return v.pushGetterFrame(g, obj)
		}
		r := v.getPrivate(obj, name)
		if r.IsErr {
			return v.throwOp(r.Err)
		}
		v.push(r.Value)
		if op.C&PrivateKeep != 0 {
			v.push(obj)
		}
	case PrivateSet:
		val := v.pop()
		if errVal := v.setPrivate(v.popPrivate(f, op), name, val); errVal != nil {
			return v.throwOp(*errVal)
		}
		if op.C&PrivateDrop == 0 {
			v.push(val)
		}
	case PrivateHas:
		obj := v.pop()
		if obj.Kind != KindObj {
			return v.throwOp(v.TypeError(fmt.Sprintf("Cannot use 'in' operator to search for '%s' in %s", v.privateText(name), v.DescribeValue(obj))))
		}
		v.push(BoolValue(v.Heap.Get(name.Obj()).Table().objectVal(obj.Obj()) != nil))
	}
	return execContinue
}

// privateText is the text of private name, with its '#'.
func (v *Vm) privateText(name Value) string {
	return v.Text(v.dataProp(name.Obj(), v.Names.Name).Str())
}

// isPrivateField reports whether name is a field's, which has nothing but
// its text.
func (v *Vm) isPrivateField(name Value) bool {
	return len(v.Heap.Get(name.Obj()).Props.List) == 1
}

// definePrivateMethod is PrivateMethod: it gives the function its home and
// name, as defineClassMethod does, and stores it on the private name.
func (v *Vm) definePrivateMethod(name Value, flags uint8) {
	// Pop the function; the home is the class or its prototype.
	fn := v.pop()
	home := v.top()
	if flags&MethodStatic != 0 {
		home = v.Stack[len(v.Stack)-2]
	}
	v.Heap.Get(fn.Obj()).Closure().Home = home.Obj()

	// Store it under the part of the member it is.
	key, prefix := v.Names.Value, ""
	switch {
	case flags&MethodGetter != 0:
		key, prefix = v.Names.Get, "get "
	case flags&MethodSetter != 0:
		key, prefix = v.Names.Set, "set "
	}
	v.defineOwn(fn.Obj(), v.Names.Name, v.StrVal(prefix+v.privateText(name)), PropConfigurable)
	v.defineOwn(name.Obj(), key, fn, 0)
}

// addPrivate adds private member name to obj, which must be an object that
// does not have it yet. A native parent constructor can give super() a
// primitive, which the member's table cannot hold.
func (v *Vm) addPrivate(obj, name, val Value) *Value {
	// Refuse a primitive.
	if obj.Kind != KindObj {
		e := v.TypeError(fmt.Sprintf("Cannot define private member %s on %s", v.privateText(name), v.DescribeValue(obj)))
		return &e
	}

	// Add the member once.
	if !v.Heap.Get(name.Obj()).Table().addObject(obj, val) {
		e := v.TypeError(fmt.Sprintf("Cannot initialize %s twice on the same object", v.privateText(name)))
		return &e
	}
	return nil
}

// privateGetter returns the getter that reading private member name of obj
// calls, when it is one a frame can run.
func (v *Vm) privateGetter(obj, name Value) (Id, bool) {
	o := v.Heap.Get(name.Obj())
	p, ok := o.Props.Get(v.Names.Get)
	if !ok || obj.Kind != KindObj || o.Table().objectVal(obj.Obj()) == nil {
		return NoID, false
	}
	return v.plainClosure(p.Value.Obj())
}

// getPrivate reads private member name of obj, calling an accessor's getter.
func (v *Vm) getPrivate(obj, name Value) Res {
	// Only an object the class initialized has the member.
	var val *Value
	if obj.Kind == KindObj {
		val = v.Heap.Get(name.Obj()).Table().objectVal(obj.Obj())
	}
	if val == nil {
		return ErrRes(v.TypeError(fmt.Sprintf("Cannot read private member %s from an object whose class did not declare it", v.privateText(name))))
	}
	if v.isPrivateField(name) {
		return Ok(*val)
	}

	// A method is the same for every object; an accessor runs on obj.
	if p, ok := v.Heap.Get(name.Obj()).Props.Get(v.Names.Value); ok {
		return Ok(p.Value)
	}
	p, ok := v.Heap.Get(name.Obj()).Props.Get(v.Names.Get)
	if !ok {
		return ErrRes(v.TypeError(fmt.Sprintf("'%s' was defined without a getter", v.privateText(name))))
	}
	return v.Call(p.Value, obj, nil)
}

// setPrivate writes private member name of obj, calling an accessor's setter.
func (v *Vm) setPrivate(obj, name, val Value) *Value {
	// Only an object the class initialized has the member.
	var at *Value
	if obj.Kind == KindObj {
		at = v.Heap.Get(name.Obj()).Table().objectVal(obj.Obj())
	}
	if at == nil {
		e := v.TypeError(fmt.Sprintf("Cannot write private member %s to an object whose class did not declare it", v.privateText(name)))
		return &e
	}
	if v.isPrivateField(name) {
		*at = val
		return nil
	}

	// A method refuses the write and an accessor runs its setter.
	p, ok := v.Heap.Get(name.Obj()).Props.Get(v.Names.Set)
	if !ok {
		msg := "'%s' was defined without a setter"
		if v.Heap.Get(name.Obj()).Props.Find(v.Names.Value) >= 0 {
			msg = "Private method '%s' is not writable"
		}
		e := v.TypeError(fmt.Sprintf(msg, v.privateText(name)))
		return &e
	}
	if r := v.Call(p.Value, obj, []Value{val}); r.IsErr {
		return &r.Err
	}
	return nil
}
