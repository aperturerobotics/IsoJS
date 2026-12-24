package vm

import (
	"fmt"
	"strconv"
)

// This file is the whole of Proxy, which a session installs with
// DefineGlobalThis. The property operations hand an ObjProxy to the functions
// below: the handler's get, set, has, deleteProperty, ownKeys,
// getOwnPropertyDescriptor, apply or construct trap answers when it has one,
// and otherwise the operation goes on to the target. Every other operation,
// such as defining, freezing or reading the prototype, always goes to the
// target, whatever traps the handler has.

// ProxyData is an ObjProxy's payload.
type ProxyData struct {
	// Target is the object an operation without a trap goes on to.
	Target Id
	// Handler is the object that holds the traps.
	Handler Id
}

// Proxy returns o's proxy data, or nil when o is not a Proxy.
func (o *Obj) Proxy() *ProxyData {
	p, _ := o.Payload.(*ProxyData)
	return p
}

// NewProxy allocates a Proxy of target under handler. It has no prototype of
// its own, so no inline cache of a prototype's property can answer for it.
func (v *Vm) NewProxy(target, handler Id) Value {
	obj := NewObj(NoID, ObjProxy)
	obj.Payload = &ProxyData{Target: target, Handler: handler}
	return ObjValue(v.Alloc(obj))
}

// Unproxied returns the target at the end of val's chain of proxies, or val
// when it is not a Proxy.
func (v *Vm) Unproxied(val Value) Value {
	for val.Kind == KindObj {
		pd := v.Heap.Get(val.Obj()).Proxy()
		if pd == nil {
			break
		}
		val = ObjValue(pd.Target)
	}
	return val
}

// proxyTrap calls pd's trap name with the target and args, and reports false,
// calling nothing, when the handler has none.
func (v *Vm) proxyTrap(pd *ProxyData, name Atom, args ...Value) (Res, bool) {
	// Read the trap; an undefined or null one is absent.
	handler := ObjValue(pd.Handler)
	trap := v.getProp(pd.Handler, name, handler)
	if trap.IsErr {
		return trap, true
	}
	if trap.Value.IsNullish() {
		return Res{}, false
	}

	// The trap may keep its arguments, so they go in a slice of its own.
	var all [4]Value
	all[0] = ObjValue(pd.Target)
	n := 1 + copy(all[1:], args)
	return v.Call(trap.Value, handler, v.nativeArgs(all[:n])), true
}

// refusal is the TypeError of a trap that answered false where the program
// is owed a throw.
func (v *Vm) refusal(trap string, key Atom) Res {
	return ErrRes(v.TypeError(fmt.Sprintf("'%s' on proxy: trap returned falsish for property '%s'", trap, v.keyText(key))))
}

// proxyGet reads key of a Proxy for receiver.
func (v *Vm) proxyGet(pd *ProxyData, key Atom, receiver Value) Res {
	if r, ok := v.proxyTrap(pd, v.Names.Get, v.KeyValue(key), receiver); ok {
		return r
	}
	return v.getProp(pd.Target, key, receiver)
}

// GetFor reads key of object id with receiver as a getter's this, as
// Reflect.get does.
func (v *Vm) GetFor(id Id, key Atom, receiver Value) (Value, error) {
	r := v.getProp(id, key, receiver)
	if r.IsErr {
		return UndefValue(), v.Throw(r.Err)
	}
	return r.Value, nil
}

// proxySet assigns key of Proxy id as an assignment expression does.
func (v *Vm) proxySet(id Id, key Atom, val Value) Res {
	// A trap that answers false refuses the write.
	pd := v.Heap.Get(id).Proxy()
	if r, ok := v.proxyTrap(pd, v.Names.Set, v.KeyValue(key), val, ObjValue(id)); ok {
		if !r.IsErr && !v.truthy(r.Value) {
			return v.refusal("set", key)
		}
		if r.IsErr {
			return r
		}
		return Ok(val)
	}

	// A setter of the target runs with the Proxy as this. A plain write must
	// not close a cycle through the target.
	target := pd.Target
	if v.Heap.Get(target).Kind != ObjProxy {
		if p := v.chainAccessor(target, key); p != nil {
			return v.accessorWrite(p, ObjValue(id), key, val)
		}
	}
	if e := v.checkAssignment(target, key, val); e != nil {
		return ErrRes(*e)
	}
	return v.setProp(target, key, val)
}

// SetFor assigns key of object id with receiver as a setter's this, as
// Reflect.set does. It reports whether the write was taken, and throws only
// what a trap or a setter threw.
func (v *Vm) SetFor(id Id, key Atom, val, receiver Value) (bool, error) {
	// A Proxy's trap answers, or its target takes the write.
	if pd := v.Heap.Get(id).Proxy(); pd != nil {
		r, ok := v.proxyTrap(pd, v.Names.Set, v.KeyValue(key), val, receiver)
		if !ok {
			return v.SetFor(pd.Target, key, val, receiver)
		}
		return v.answered(r)
	}

	// A setter runs with the receiver; an accessor without one refuses.
	if p := v.chainAccessor(id, key); p != nil {
		if _, ok := callableHalf(v.Heap.Setter(p)); !ok {
			return false, nil
		}
		if r := v.accessorWrite(p, receiver, key, val); r.IsErr {
			return false, v.Throw(r.Err)
		}
		return true, nil
	}

	// Any other failure is the object refusing the write, except a cycle,
	// which the program must hear of.
	if err := v.CheckAssignment(id, key, val); err != nil {
		return false, err
	}
	return !v.setProp(id, key, val).IsErr, nil
}

// answered is a trap's result r as a boolean, or the value it threw.
func (v *Vm) answered(r Res) (bool, error) {
	if r.IsErr {
		return false, v.Throw(r.Err)
	}
	return v.truthy(r.Value), nil
}

// Has reports whether object id or its chain has property key, as the in
// operator does, throwing what a Proxy's has trap throws.
func (v *Vm) Has(id Id, key Atom) (bool, error) {
	// Only an object that is itself a Proxy has a trap: no prototype is one.
	if pd := v.Heap.Get(id).Proxy(); pd != nil {
		if r, ok := v.proxyTrap(pd, v.Atoms.Intern("has"), v.KeyValue(key)); ok {
			return v.answered(r)
		}
		return v.Has(pd.Target, key)
	}
	return v.hasProperty(id, key), nil
}

// proxyDelete deletes key of a Proxy as the delete operator does.
func (v *Vm) proxyDelete(pd *ProxyData, key Atom) Res {
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("deleteProperty"), v.KeyValue(key))
	switch {
	case !ok:
		return v.deleteObjProp(pd.Target, key)
	case r.IsErr:
		return r
	case !v.truthy(r.Value):
		return v.refusal("deleteProperty", key)
	}
	return Ok(BoolValue(true))
}

// DeleteFor deletes own property key of object id, as Reflect.deleteProperty
// does: it reports whether the property is gone, and throws only what a trap
// threw.
func (v *Vm) DeleteFor(id Id, key Atom) (bool, error) {
	if pd := v.Heap.Get(id).Proxy(); pd != nil {
		if r, ok := v.proxyTrap(pd, v.Atoms.Intern("deleteProperty"), v.KeyValue(key)); ok {
			return v.answered(r)
		}
		return v.DeleteFor(pd.Target, key)
	}
	return !v.deleteObjProp(id, key).IsErr, nil
}

// ListKeys appends the own keys of object id to dst: every key with all true,
// and otherwise the enumerable string keys. It is AppendOwnKeys for a caller
// that can throw, which a Proxy's ownKeys trap may.
func (v *Vm) ListKeys(dst []Atom, id Id, all bool) ([]Atom, error) {
	// Anything but a Proxy with the trap lists its own or its target's keys.
	pd := v.Heap.Get(id).Proxy()
	if pd == nil {
		return v.appendOwnKeys(dst, id, all), nil
	}
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("ownKeys"))
	if !ok {
		return v.ListKeys(dst, pd.Target, all)
	}
	if r.IsErr {
		return nil, v.Throw(r.Err)
	}

	// The trap gives an array of strings and symbols. A listing of enumerable
	// keys leaves out those the Proxy does not describe as enumerable.
	if !v.IsArray(r.Value) {
		return nil, v.ThrowTypeError("'ownKeys' on proxy: trap result must be an array.")
	}
	for _, k := range v.Heap.Get(r.Value.Obj()).Items {
		if k.Kind != KindStr && k.Kind != KindSym {
			return nil, v.ThrowTypeError(v.DescribeValue(k) + " is not a valid property name")
		}
		key, err := v.KeyOf(k)
		if err != nil {
			return nil, err
		}
		if !all {
			if k.Kind == KindSym {
				continue
			}
			s, ok, err := v.SlotFor(id, key)
			if err != nil {
				return nil, err
			}
			if !ok || !s.Enumerable {
				continue
			}
		}
		dst = append(dst, key)
	}
	return dst, nil
}

// SlotFor is OwnSlot for a caller that can throw, which a Proxy's
// getOwnPropertyDescriptor trap may.
func (v *Vm) SlotFor(id Id, key Atom) (OwnSlot, bool, error) {
	// Anything but a Proxy with the trap has its own or its target's slot.
	pd := v.Heap.Get(id).Proxy()
	if pd == nil {
		s, ok := v.ownSlot(id, key)
		return s, ok, nil
	}
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("getOwnPropertyDescriptor"), v.KeyValue(key))
	if !ok {
		return v.SlotFor(pd.Target, key)
	}
	if r.IsErr {
		return OwnSlot{}, false, v.Throw(r.Err)
	}

	// The trap gives a descriptor, or undefined for no such property.
	if r.Value.Kind == KindUndef {
		return OwnSlot{}, false, nil
	}
	d, err := v.ToDescriptor(r.Value)
	if err != nil {
		return OwnSlot{}, false, err
	}
	return OwnSlot{
		Value: d.Value, Get: d.Get, Set: d.Set, Accessor: d.IsAccessor(),
		Writable: d.Writable, Enumerable: d.Enumerable, Configurable: d.Configurable,
	}, true, nil
}

// isProxy reports whether val is a Proxy.
func (v *Vm) isProxy(val Value) bool {
	return val.Kind == KindObj && v.Heap.Get(val.Obj()).Kind == ObjProxy
}

// proxyForIn lists the keys a for-in loop over src visits: the enumerable
// ones the ownKeys trap of the first Proxy to have it gives, and otherwise
// forInKeys of src or, for a Proxy, of its target.
func (v *Vm) proxyForIn(src Value) ([]Value, error) {
	// Look for the trap down the chain of proxies.
	for v.isProxy(src) {
		pd := v.Heap.Get(src.Obj()).Proxy()
		trap, err := v.Get(pd.Handler, v.Atoms.Intern("ownKeys"))
		if err != nil {
			return nil, err
		}
		if !trap.IsNullish() {
			break
		}
		src = ObjValue(pd.Target)
	}
	if !v.isProxy(src) {
		return v.forInKeys(src), nil
	}

	// The trap's keys become values.
	atoms, err := v.ListKeys(nil, src.Obj(), false)
	if err != nil {
		return nil, err
	}
	keys := make([]Value, len(atoms))
	for i, a := range atoms {
		keys[i] = v.AtomVal(a)
	}
	return keys, nil
}

// ProxyRecord copies Proxy id, read through its traps, into a new array when
// its target is one, and otherwise into a new object of its enumerable string
// keys on the target's prototype. JSON.stringify writes the copy.
func (v *Vm) ProxyRecord(id Id) (Value, error) {
	// An array is its length and the elements below it.
	target := v.Unproxied(ObjValue(id))
	if v.IsArray(target) {
		length, err := v.Get(id, v.Names.Length)
		if err != nil {
			return UndefValue(), err
		}
		n := ToInteger(length.Num)
		if length.Kind != KindNum || n < 0 || n > float64(v.MaxArrayLength()) {
			return UndefValue(), v.ThrowRangeError("Invalid array length")
		}
		out := v.NewArray(nil)
		for i := range int(n) {
			el, err := v.Get(id, v.Atoms.Intern(strconv.Itoa(i)))
			if err != nil {
				return UndefValue(), err
			}
			arr := v.Heap.Get(out.Obj())
			arr.Items = AppendItems(arr.Items, el)
		}
		return out, nil
	}

	// An object is its keys, each read in turn.
	keys, err := v.ListKeys(nil, id, false)
	if err != nil {
		return UndefValue(), err
	}
	out := v.Plain(v.Heap.Get(target.Obj()).Proto)
	for _, k := range keys {
		val, err := v.Get(id, k)
		if err != nil {
			return UndefValue(), err
		}
		v.Define(out, k, val)
	}
	return ObjValue(out), nil
}
