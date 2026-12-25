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
	// OpDefineMethod flags in B select: [ctor, proto, fn, name] -> [ctor, proto].
	PrivateMethod
	// PrivateAdd adds the member to an object: [obj, name, value] -> [].
	PrivateAdd
	// PrivateGet reads the member: [obj, name] -> [value].
	PrivateGet
	// PrivateSet writes the member: [obj, name, value] -> [value].
	PrivateSet
	// PrivateHas tests for the member: [name, obj] -> [bool].
	PrivateHas
)

// execPrivate runs OpPrivate.
func (v *Vm) execPrivate(op *Op) execStatus {
	switch op.Flags {
	case PrivateNew:
		id := v.Alloc(Obj{Proto: NoID, Kind: ObjWeakMap, Payload: &OrderedMap{}})
		v.defineOwn(id, v.Names.Name, StrValue(v.Atoms.AtomStr(Atom(op.A))), 0)
		v.push(ObjValue(id))
	case PrivateMethod:
		v.definePrivateMethod(uint8(op.B))
	case PrivateAdd:
		val, name, obj := v.pop(), v.pop(), v.pop()
		if errVal := v.addPrivate(obj, name, val); errVal != nil {
			return v.throwOp(*errVal)
		}
	case PrivateGet:
		name, obj := v.pop(), v.pop()
		r := v.getPrivate(obj, name)
		if r.IsErr {
			return v.throwOp(r.Err)
		}
		v.push(r.Value)
	case PrivateSet:
		val, name, obj := v.pop(), v.pop(), v.pop()
		if errVal := v.setPrivate(obj, name, val); errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(val)
	case PrivateHas:
		obj, name := v.pop(), v.pop()
		if obj.Kind != KindObj {
			return v.throwOp(v.TypeError(fmt.Sprintf("Cannot use 'in' operator to search for '%s' in %s", v.privateText(name), v.DescribeValue(obj))))
		}
		_, ok := v.Heap.Get(name.Obj()).Table().Get(v.MapKey(obj))
		v.push(BoolValue(ok))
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
func (v *Vm) definePrivateMethod(flags uint8) {
	// Pop the name and function; the home is the class or its prototype.
	name, fn := v.pop(), v.pop()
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
	t, key := v.Heap.Get(name.Obj()).Table(), v.MapKey(obj)
	if t.Has(key) {
		e := v.TypeError(fmt.Sprintf("Cannot initialize %s twice on the same object", v.privateText(name)))
		return &e
	}
	t.Set(key, obj, val)
	return nil
}

// getPrivate reads private member name of obj, calling an accessor's getter.
func (v *Vm) getPrivate(obj, name Value) Res {
	// Only an object the class initialized has the member.
	var val Value
	ok := false
	if obj.Kind == KindObj {
		val, ok = v.Heap.Get(name.Obj()).Table().Get(v.MapKey(obj))
	}
	if !ok {
		return ErrRes(v.TypeError(fmt.Sprintf("Cannot read private member %s from an object whose class did not declare it", v.privateText(name))))
	}
	if v.isPrivateField(name) {
		return Ok(val)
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
	t := v.Heap.Get(name.Obj()).Table()
	if obj.Kind != KindObj || !t.Has(v.MapKey(obj)) {
		e := v.TypeError(fmt.Sprintf("Cannot write private member %s to an object whose class did not declare it", v.privateText(name)))
		return &e
	}
	if v.isPrivateField(name) {
		t.Set(v.MapKey(obj), obj, val)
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
