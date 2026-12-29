package vm

import (
	"fmt"
	"strconv"
)

// This file is the whole of Proxy, which a session installs with
// DefineGlobalThis. The property operations hand an ObjProxy to the functions
// below or in proxy-checks.go: the handler's trap answers when it has one, as
// far as the target allows, and otherwise the operation goes on to the target.

// ProxyData is an ObjProxy's payload.
type ProxyData struct {
	// Target is the object an operation without a trap goes on to.
	Target Id
	// Handler is the object that holds the traps, or NoID once the Proxy is
	// revoked.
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
	v.proxied = true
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

// proxyOnChain returns the first Proxy from object id up its prototype chain,
// or NoID. It costs one load in a run that made no Proxy.
func (v *Vm) proxyOnChain(id Id) Id {
	if !v.proxied {
		return NoID
	}
	for cur := id; cur != NoID; {
		obj := v.Heap.Get(cur)
		if obj.Kind == ObjProxy {
			return cur
		}
		cur = obj.Proto
	}
	return NoID
}

// HasProxy reports whether object id or its prototype chain has a Proxy.
func (v *Vm) HasProxy(id Id) bool { return v.proxyOnChain(id) != NoID }

// TrapsIntegrity reports whether pd is revoked or its handler has a trap that
// Object.freeze, seal or preventExtensions runs.
func (v *Vm) TrapsIntegrity(pd *ProxyData) bool {
	return pd.Handler == NoID || v.hasTrap(pd, "preventExtensions") || v.hasTrap(pd, "ownKeys") ||
		v.hasTrap(pd, "getOwnPropertyDescriptor") || v.hasTrap(pd, "defineProperty")
}

// proxyTrap calls pd's trap name with the target and args, and reports false,
// calling nothing, when the handler has none. An instruction runs it with the
// Proxy and the operands only in Go locals, so nothing collects until the
// trap returns; a caller that keeps what a trap gave across another call
// holds its own locals too.
func (v *Vm) proxyTrap(pd *ProxyData, name Atom, args ...Value) (Res, bool) {
	// Every operation on a revoked Proxy fails here.
	if pd.Handler == NoID {
		return ErrRes(v.TypeError(revoked(v.keyText(name)))), true
	}

	// Hold locals across trap lookup and call without defer overhead.
	mark := v.holdLocals()
	handler := ObjValue(pd.Handler)

	// Fast-path an ordinary handler's own data trap property before full getProp.
	var trapVal Value
	fast := false
	if hObj := v.Heap.Get(pd.Handler); hObj.Kind == ObjOrdinary {
		if p, ok := hObj.Props.Get(name); ok && !p.IsAccessor() {
			trapVal, fast = p.Value, true
		}
	}
	if !fast {
		r := v.getProp(pd.Handler, name, handler)
		if r.IsErr {
			v.releaseLocals(mark)
			return r, true
		}
		trapVal = r.Value
	}
	if trapVal.IsNullish() {
		v.releaseLocals(mark)
		return Res{}, false
	}

	// Closures copy arguments onto the operand stack and never retain the slice;
	// only non-closure traps that may retain args carve from argSlab.
	var all [4]Value
	all[0] = ObjValue(pd.Target)
	n := 1 + copy(all[1:], args)
	var r Res
	if trapVal.Kind == KindObj {
		id := trapVal.Obj()
		if obj := v.Heap.Get(id); obj.Kind == ObjClosure {
			r = v.callClosure(trapVal, id, handler, all[:n])
			v.releaseLocals(mark)
			return r, true
		}
	}
	r = v.call(trapVal, handler, v.nativeArgs(all[:n]))
	v.releaseLocals(mark)
	return r, true
}

// hasTrap reports whether pd's handler has a property named name, without
// reading it. A handler that is a Proxy may have any.
func (v *Vm) hasTrap(pd *ProxyData, name string) bool {
	return v.proxyOnChain(pd.Handler) != NoID || v.hasProperty(pd.Handler, v.Atoms.Intern(name))
}

// refusal is the TypeError of a trap that answered false where the program
// is owed a throw.
func (v *Vm) refusal(trap string, key Atom) Res {
	return ErrRes(v.TypeError(fmt.Sprintf("'%s' on proxy: trap returned falsish for property '%s'", trap, v.keyText(key))))
}

// proxyGet reads key of a Proxy for receiver.
func (v *Vm) proxyGet(pd *ProxyData, key Atom, receiver Value) Res {
	// Fast path an ordinary handler with an own data closure get trap directly
	// through runClosure3 without variadic arg packing or appendSlots.
	var r Res
	var ok bool
	if pd.Handler != NoID {
		if hObj := v.Heap.Get(pd.Handler); hObj.Kind == ObjOrdinary {
			if p, found := hObj.Props.Get(v.Names.Get); found && !p.IsAccessor() {
				trapVal := p.Value
				if trapVal.IsNullish() {
					return v.getProp(pd.Target, key, receiver)
				}
				if trapVal.Kind == KindObj {
					tid := trapVal.Obj()
					if tObj := v.Heap.Get(tid); tObj.Kind == ObjClosure {
						mark := v.holdLocals()
						r = v.runClosure3Data(trapVal, tid, tObj.Closure(), ObjValue(pd.Handler), ObjValue(pd.Target), v.KeyValue(key), receiver)
						v.releaseLocals(mark)
						ok = true
					}
				}
			}
		}
	}
	if !ok {
		r, ok = v.proxyTrap(pd, v.Names.Get, v.KeyValue(key), receiver)
		if !ok {
			return v.getProp(pd.Target, key, receiver)
		}
	}
	if !r.IsErr {
		if err := v.checkGet(pd, key, r.Value); err != nil {
			return ErrRes(v.ErrorValue(err))
		}
	}
	return r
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

// writeEnd is how a write ended on its way to the receiver.
type writeEnd uint8

const (
	// writeOpen is a write nothing took: the receiver is to hold it.
	writeOpen writeEnd = iota
	// writeDone is a write something took, or whose program code threw.
	writeDone
	// writeRefused is a write refused with a TypeError, which Reflect.set
	// answers with false.
	writeRefused
)

// chainWrite offers a write of key for receiver to object from and then its
// prototypes, as OrdinarySet walks them: a Proxy's set trap or an accessor
// takes it, and a data property ends the walk with the write open. A Proxy
// without the trap goes on to its target.
func (v *Vm) chainWrite(from Id, key Atom, val, receiver Value) (Res, writeEnd) {
	for cur := from; cur != NoID && int(cur) < v.Heap.Len(); {
		// Ask the trap; one that answers false refuses.
		obj := v.Heap.Get(cur)
		if obj.Kind == ObjProxy {
			pd := obj.Proxy()
			r, ok := v.proxyTrap(pd, v.Names.Set, v.KeyValue(key), val, receiver)
			switch {
			case !ok:
				cur = pd.Target
				continue
			case r.IsErr:
				return r, writeDone
			case !v.truthy(r.Value):
				return v.refusal("set", key), writeRefused
			}
			if err := v.checkSet(pd, key, val); err != nil {
				return ErrRes(v.ErrorValue(err)), writeDone
			}
			return Ok(val), writeDone
		}

		// The first property named key decides.
		if p, ok := obj.Props.Get(key); ok {
			if !p.IsAccessor() {
				return Res{}, writeOpen
			}
			return v.writeAccessor(p, receiver, key, val)
		}
		cur = obj.Proto
	}
	return Res{}, writeOpen
}

// setFor is object id's [[Set]] of key for receiver, which holds a plain
// write. As an assignment does in psychoscript, it lets a read-only property
// of a prototype be shadowed.
func (v *Vm) setFor(id Id, key Atom, val, receiver Value) (Res, writeEnd) {
	// A trap or a setter may take the write.
	defer v.releaseLocals(v.holdLocals())
	if r, end := v.chainWrite(id, key, val, receiver); end != writeOpen {
		return r, end
	}

	// A read-only property of the object itself refuses it, whatever the
	// receiver, and so does a receiver that can hold no property.
	target := v.Unproxied(ObjValue(id)).Obj()
	if s, ok := v.ownSlot(target, key); ok && !s.Accessor && !s.Writable {
		return ErrRes(v.readOnlyError(key)), writeRefused
	}
	if receiver.Kind != KindObj {
		return ErrRes(v.primitiveWriteError(receiver, key)), writeRefused
	}
	return v.receiverWrite(receiver, key, val)
}

// receiverWrite writes key as receiver's own data property, past any setter
// or Proxy its prototypes hold. A Proxy describes the property through its
// trap, and its target holds the write.
func (v *Vm) receiverWrite(receiver Value, key Atom, val Value) (Res, writeEnd) {
	// What the Proxy describes may refuse the write.
	if v.isProxy(receiver) {
		s, ok, err := v.SlotFor(receiver.Obj(), key)
		if err != nil {
			return ErrRes(v.ErrorValue(err)), writeDone
		}
		if ok && (s.Accessor || !s.Writable) {
			return ErrRes(v.readOnlyError(key)), writeRefused
		}

		// A defineProperty trap on the way to the target takes the write.
		for v.isProxy(receiver) {
			pd := v.Heap.Get(receiver.Obj()).Proxy()
			if pd.Handler != NoID && !v.hasTrap(pd, "defineProperty") {
				receiver = ObjValue(pd.Target)
				continue
			}
			d := Descriptor{Value: val, HasValue: true}
			if !ok {
				d = Descriptor{
					Value: val, HasValue: true, Writable: true, HasWritable: true,
					Enumerable: true, HasEnumerable: true, Configurable: true, HasConfigurable: true,
				}
			}
			taken, err := v.DefineFor(receiver.Obj(), key, d)
			if err != nil {
				return ErrRes(v.ErrorValue(err)), writeDone
			}
			if !taken {
				return v.refusal("defineProperty", key), writeRefused
			}
			return Ok(val), writeDone
		}
	}

	// So may what the object holds, or that it takes no new property.
	id := receiver.Obj()
	obj := v.Heap.Get(id)
	s, own := v.ownSlot(id, key)
	switch {
	case own && (s.Accessor || !s.Writable), v.fixedFunctionKey(obj, key):
		return ErrRes(v.readOnlyError(key)), writeRefused
	case !own && obj.Flags&FlagNonExtensible != 0 && typedView(obj) == nil:
		return ErrRes(v.notExtensibleError(key)), writeRefused
	}

	// The write itself fails only by what it converts, by an invalid length
	// or by closing a cycle. A new property under a setter or a Proxy is
	// defined, since an assignment would consult them.
	if e := v.checkAssignment(id, key, val); e != nil {
		return ErrRes(*e), writeDone
	}
	if !own && (v.chainAccessor(obj.Proto, key) != nil || v.proxyOnChain(obj.Proto) != NoID) {
		if err := v.DefineOwnProperty(id, key, Descriptor{
			Value: val, HasValue: true, Writable: true, HasWritable: true,
			Enumerable: true, HasEnumerable: true, Configurable: true, HasConfigurable: true,
		}); err != nil {
			return ErrRes(v.ErrorValue(err)), writeDone
		}
		return Ok(val), writeDone
	}
	return v.setProp(id, key, val), writeDone
}

// SetFor is Reflect.set: it assigns key of object id for receiver and reports
// whether the write was taken, throwing anything but a refusal.
func (v *Vm) SetFor(id Id, key Atom, val, receiver Value) (bool, error) {
	r, end := v.setFor(id, key, val, receiver)
	if end == writeRefused {
		return false, nil
	}
	if r.IsErr {
		return false, v.Throw(r.Err)
	}
	return true, nil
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
	// Without a Proxy on the chain nothing can throw.
	first := v.proxyOnChain(id)
	if first == NoID {
		return v.hasProperty(id, key), nil
	}

	// The objects before it answer for themselves, and then its trap, or its
	// target and that object's chain.
	for cur := id; cur != first; cur = v.Heap.Get(cur).Proto {
		if _, ok := v.ownSlot(cur, key); ok {
			return true, nil
		}
	}
	pd := v.Heap.Get(first).Proxy()
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("has"), v.KeyValue(key))
	if !ok {
		return v.Has(pd.Target, key)
	}
	has, err := v.answered(r)
	if err == nil && !has {
		err = v.checkGone(pd, "has", key)
	}
	return has, err
}

// proxyDelete deletes key of a Proxy as the delete operator does.
func (v *Vm) proxyDelete(pd *ProxyData, key Atom) Res {
	gone, ok, err := v.trapDelete(pd, key)
	switch {
	case !ok:
		return v.deleteObjProp(pd.Target, key)
	case err != nil:
		return ErrRes(v.ErrorValue(err))
	case !gone:
		return v.refusal("deleteProperty", key)
	}
	return Ok(BoolValue(true))
}

// trapDelete asks pd's deleteProperty trap to delete key and reports whether it
// did, and whether there is a trap.
func (v *Vm) trapDelete(pd *ProxyData, key Atom) (gone, ok bool, err error) {
	defer v.releaseLocals(v.holdLocals())
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("deleteProperty"), v.KeyValue(key))
	if !ok {
		return false, false, nil
	}
	gone, err = v.answered(r)
	if err == nil && gone {
		err = v.checkGone(pd, "deleteProperty", key)
	}
	return gone, true, err
}

// DeleteFor deletes own property key of object id, as Reflect.deleteProperty
// does: it reports whether the property is gone, and throws only what a trap
// threw.
func (v *Vm) DeleteFor(id Id, key Atom) (bool, error) {
	if pd := v.Heap.Get(id).Proxy(); pd != nil {
		if gone, ok, err := v.trapDelete(pd, key); ok {
			return gone, err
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
		return v.appendOwnKeys(dst, id, all)
	}
	defer v.releaseLocals(v.holdLocals())
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("ownKeys"))
	if !ok {
		return v.ListKeys(dst, pd.Target, all)
	}
	if r.IsErr {
		return nil, v.Throw(r.Err)
	}

	// The trap gives a list of strings and symbols.
	if r.Value.Kind != KindObj {
		return nil, v.ThrowTypeError("'ownKeys' on proxy: trap result must be an object.")
	}
	n, err := v.Get(r.Value.Obj(), v.Names.Length)
	if err != nil {
		return nil, err
	}

	// Its length must fit an array.
	length, err := v.ToNumber(n)
	if err != nil {
		return nil, err
	}
	length = max(ToInteger(length), 0)
	if length > float64(v.MaxArrayLength()) {
		return nil, v.ThrowRangeError("Invalid array length")
	}

	// Read the keys, then check them against the target's.
	var keys []Atom
	for i := range int(length) {
		if err := v.Step(); err != nil {
			return nil, err
		}
		k, err := v.Get(r.Value.Obj(), v.Atoms.Intern(strconv.Itoa(i)))
		if err != nil {
			return nil, err
		}
		if k.Kind != KindStr && k.Kind != KindSym {
			return nil, v.ThrowTypeError(v.DescribeValue(k) + " is not a valid property name")
		}
		key, err := v.KeyOf(k)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	if err := v.checkKeys(pd, keys); err != nil {
		return nil, err
	}

	// A listing of enumerable keys leaves out those the Proxy does not
	// describe as enumerable.
	for _, key := range keys {
		if !all {
			if err := v.Step(); err != nil {
				return nil, err
			}
			if v.IsSymbolKey(key) {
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
	defer v.releaseLocals(v.holdLocals())
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("getOwnPropertyDescriptor"), v.KeyValue(key))
	if !ok {
		return v.SlotFor(pd.Target, key)
	}
	if r.IsErr {
		return OwnSlot{}, false, v.Throw(r.Err)
	}

	// The trap gives a descriptor, or undefined for no such property.
	if r.Value.Kind == KindUndef {
		return OwnSlot{}, false, v.checkGone(pd, "getOwnPropertyDescriptor", key)
	}
	if r.Value.Kind != KindObj {
		return OwnSlot{}, false, v.broken("getOwnPropertyDescriptor", key, "trap returned neither object nor undefined")
	}
	d, err := v.ToDescriptor(r.Value)
	if err != nil {
		return OwnSlot{}, false, err
	}
	s := OwnSlot{
		Value: d.Value, Get: d.Get, Set: d.Set, Accessor: d.IsAccessor(),
		Writable: d.Writable, Enumerable: d.Enumerable, Configurable: d.Configurable,
	}
	return s, true, v.checkDescribed(pd, key, s)
}

// isProxy reports whether val is a Proxy.
func (v *Vm) isProxy(val Value) bool {
	return val.Kind == KindObj && v.Heap.Get(val.Obj()).Kind == ObjProxy
}

// proxyForIn lists the keys a for-in loop over src visits. With a Proxy on
// src's chain, each object from src up lists its keys once, a Proxy through
// its ownKeys and getOwnPropertyDescriptor traps, and a key a nearer object
// holds hides the same key further up; otherwise it is forInKeys. A Proxy's
// getPrototypeOf trap says what is above it and can keep the chain from ending,
// so the walk stops with the program's time and steps.
func (v *Vm) proxyForIn(src Value) ([]Value, error) {
	// Without a Proxy on the chain no trap can run.
	if src.Kind != KindObj || v.proxyOnChain(src.Obj()) == NoID {
		return v.forInKeys(src)
	}

	// Walk the chain. The keys listed so far are only in this frame.
	defer v.releaseLocals(v.holdLocals())
	var keys []Value
	visited := make(map[Atom]bool)
	cur := src.Obj()
	for i := 1; cur != NoID; i++ {
		if err := v.hop(i); err != nil {
			return nil, err
		}
		atoms, err := v.ListKeys(nil, cur, true)
		if err != nil {
			return nil, err
		}
		for _, k := range atoms {
			if err := v.Step(); err != nil {
				return nil, err
			}
			if visited[k] || v.IsSymbolKey(k) {
				continue
			}
			s, ok, err := v.SlotFor(cur, k)
			if err != nil {
				return nil, err
			}
			visited[k] = visited[k] || ok
			if ok && s.Enumerable {
				keys = append(keys, v.AtomVal(k))
			}
		}
		if cur, err = v.ProtoFor(cur); err != nil {
			return nil, err
		}
	}
	return keys, nil
}

// ProxyRecord copies Proxy id, read through its traps, into a new array when
// its target is one, and otherwise into a new object of its enumerable string
// keys on the target's prototype. JSON.stringify writes the copy.
func (v *Vm) ProxyRecord(id Id) (Value, error) {
	// Only what is not revoked says whether it is an array.
	defer v.releaseLocals(v.holdLocals())
	if v.Revoked(ObjValue(id)) {
		return UndefValue(), v.ThrowTypeError(revoked("IsArray"))
	}

	// An array is its length and the elements below it.
	target := v.Unproxied(ObjValue(id))
	if v.IsArray(target) {
		length, err := v.Get(id, v.Names.Length)
		if err != nil {
			return UndefValue(), err
		}
		n, err := v.ToNumber(length)
		if err != nil {
			return UndefValue(), err
		}
		n = max(ToInteger(n), 0)
		if n > float64(v.MaxArrayLength()) {
			return UndefValue(), v.ThrowRangeError("Invalid array length")
		}
		out := v.NewArray(nil)
		for i := range int(n) {
			if err := v.Step(); err != nil {
				return UndefValue(), err
			}
			el, err := v.Get(id, v.Atoms.Intern(strconv.Itoa(i)))
			if err != nil {
				return UndefValue(), err
			}
			arr := v.Heap.Get(out.Obj())
			arr.Items = v.Heap.AppendItems(arr.Items, el)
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
		if err := v.Step(); err != nil {
			return UndefValue(), err
		}
		val, err := v.Get(id, k)
		if err != nil {
			return UndefValue(), err
		}
		v.Define(out, k, val)
	}
	return ObjValue(out), nil
}
