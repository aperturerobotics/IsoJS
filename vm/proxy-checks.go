package vm

import "slices"

// This file holds what a Proxy's traps may not claim: each check compares a
// trap's answer with the target, as the standard's Proxy internal methods do,
// so that a property the target fixed reads the same through every Proxy of
// it. It also holds the operations on an object as a whole.

// RevokeProxy revokes Proxy id, whose every operation then throws. It lets go
// of the target and the handler. stand takes the target's place and does
// nothing: only typeof and new still ask about it, whether it is callable and a
// constructor, so it must be both exactly when the target was.
func (v *Vm) RevokeProxy(id, stand Id) {
	// An operation under way keeps the data it read, so the Proxy gets its own.
	v.Heap.Get(id).Payload = &ProxyData{Target: stand, Handler: NoID}
}

// Revoked reports whether val is a revoked Proxy, or a Proxy of one.
func (v *Vm) Revoked(val Value) bool {
	for val.Kind == KindObj {
		pd := v.Heap.Get(val.Obj()).Proxy()
		if pd == nil {
			return false
		}
		if pd.Handler == NoID {
			return true
		}
		val = ObjValue(pd.Target)
	}
	return false
}

// revoked is the message for operation op on a revoked Proxy.
func revoked(op string) string {
	return "Cannot perform '" + op + "' on a proxy that has been revoked"
}

// broken is the TypeError of trap answering against its target.
func (v *Vm) broken(trap string, key Atom, why string) error {
	return v.ThrowTypeError("'" + trap + "' on proxy: " + why + " for property '" + v.keyText(key) + "'")
}

// loose reports that key of the ordinary object target is absent or
// configurable, which settles most checks without building its slot. False
// settles nothing.
func (v *Vm) loose(target Id, key Atom) bool {
	obj := v.Heap.Get(target)
	if obj.Kind != ObjOrdinary || obj.Flags&(FlagFrozen|FlagSealed) != 0 {
		return false
	}
	i := obj.Props.Find(key)
	return i < 0 || obj.Props.List[i].Flags&PropConfigurable != 0
}

// checkGet checks value got from pd's get trap for key: a fixed property of the
// target reads as its value, and one without a getter as undefined.
func (v *Vm) checkGet(pd *ProxyData, key Atom, got Value) error {
	// A property that is absent or configurable may read as anything.
	if v.loose(pd.Target, key) {
		return nil
	}
	s, ok, err := v.SlotFor(pd.Target, key)
	if err != nil || !ok || s.Configurable {
		return err
	}
	if s.Accessor && s.Get.Kind == KindUndef && got.Kind != KindUndef || !s.Accessor && !s.Writable && !v.SameValue(got, s.Value) {
		return v.broken("get", key, "trap returned another value than the target's")
	}
	return nil
}

// checkSet checks that pd's set trap could take val for key: the target has no
// fixed property of another value, or without a setter.
func (v *Vm) checkSet(pd *ProxyData, key Atom, val Value) error {
	// A property that is absent or configurable may take anything.
	if v.loose(pd.Target, key) {
		return nil
	}
	s, ok, err := v.SlotFor(pd.Target, key)
	if err != nil || !ok || s.Configurable {
		return err
	}
	if s.Accessor && s.Set.Kind == KindUndef || !s.Accessor && !s.Writable && !v.SameValue(val, s.Value) {
		return v.broken("set", key, "trap returned truish though the target is read-only")
	}
	return nil
}

// checkGone checks that trap could say the target has no property key: the
// property is configurable and the target can lose it.
func (v *Vm) checkGone(pd *ProxyData, trap string, key Atom) error {
	// A property the target lacks may be missing.
	s, ok, err := v.SlotFor(pd.Target, key)
	if err != nil || !ok {
		return err
	}
	if !s.Configurable {
		return v.broken(trap, key, "trap hid a property the target cannot lose")
	}
	ext, err := v.ExtensibleFor(pd.Target)
	if err == nil && !ext {
		err = v.broken(trap, key, "trap hid a property of a target that is not extensible")
	}
	return err
}

// checkDescribed checks that pd's getOwnPropertyDescriptor trap could describe
// key as s.
func (v *Vm) checkDescribed(pd *ProxyData, key Atom, s OwnSlot) error {
	// The target would have to take s as a definition.
	const trap = "getOwnPropertyDescriptor"
	ext, err := v.ExtensibleFor(pd.Target)
	if err != nil {
		return err
	}
	cur, ok, err := v.SlotFor(pd.Target, key)
	if err != nil {
		return err
	}
	d := Descriptor{Enumerable: s.Enumerable, HasEnumerable: true, Configurable: s.Configurable, HasConfigurable: true}
	if s.Accessor {
		d.Get, d.HasGet, d.Set, d.HasSet = s.Get, true, s.Set, true
	} else {
		d.Value, d.HasValue, d.Writable, d.HasWritable = s.Value, true, s.Writable, true
	}
	if !ok && !ext || ok && !v.compatible(cur, &d) {
		return v.broken(trap, key, "trap returned a descriptor the target cannot have")
	}

	// Only a fixed property reads as one.
	movable := !ok || cur.Configurable
	narrows := !s.Accessor && !s.Writable && cur.Writable
	if !s.Configurable && (movable || narrows) {
		return v.broken(trap, key, "trap reported a property as fixed that the target has not fixed")
	}
	return nil
}

// checkKeys checks the keys pd's ownKeys trap gave: none twice, all the
// target's fixed ones, and exactly the target's when it is not extensible.
func (v *Vm) checkKeys(pd *ProxyData, keys []Atom) error {
	// Take each key once, using linear search for small key lists to avoid map allocation.
	var given map[Atom]bool
	if len(keys) <= 16 {
		for i, k := range keys {
			if slices.Contains(keys[:i], k) {
				return v.broken("ownKeys", k, "trap returned duplicate entries")
			}
		}
	} else {
		given = make(map[Atom]bool, len(keys))
		for _, k := range keys {
			if given[k] {
				return v.broken("ownKeys", k, "trap returned duplicate entries")
			}
			given[k] = true
		}
	}

	// Find the target's keys among them.
	ext, err := v.ExtensibleFor(pd.Target)
	if err != nil {
		return err
	}
	own, err := v.ListKeys(nil, pd.Target, true)
	if err != nil {
		return err
	}
	hasMissing := false
	for _, k := range own {
		s, ok, err := v.SlotFor(pd.Target, k)
		if err != nil {
			return err
		}
		present := false
		if given != nil {
			present = given[k]
		} else {
			present = slices.Contains(keys, k)
		}
		if !present {
			if ok && !s.Configurable {
				return v.broken("ownKeys", k, "trap left out a property the target cannot lose")
			}
			hasMissing = true
		}
	}
	if !ext && (hasMissing || len(keys) != len(own)) {
		return v.ThrowTypeError("'ownKeys' on proxy: trap result differs from the keys of a target that is not extensible")
	}
	return nil
}

// ProtoFor returns the prototype of object id, or NoID, asking a Proxy's
// getPrototypeOf trap.
func (v *Vm) ProtoFor(id Id) (Id, error) {
	// Any object but a Proxy holds it.
	pd := v.Heap.Get(id).Proxy()
	if pd == nil {
		return v.ProtoOf(ObjValue(id)), nil
	}
	defer v.releaseLocals(v.holdLocals())
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("getPrototypeOf"))
	switch {
	case !ok:
		return v.ProtoFor(pd.Target)
	case r.IsErr:
		return NoID, v.Throw(r.Err)
	case r.Value.Kind != KindObj && r.Value.Kind != KindNull:
		return NoID, v.ThrowTypeError("'getPrototypeOf' on proxy: trap returned neither object nor null")
	}
	proto := NoID
	if r.Value.Kind == KindObj {
		proto = r.Value.Obj()
	}

	// A target that is not extensible has a fixed prototype.
	ext, err := v.ExtensibleFor(pd.Target)
	if err != nil || ext {
		return proto, err
	}
	own, err := v.ProtoFor(pd.Target)
	if err == nil && own != proto {
		err = v.ThrowTypeError("'getPrototypeOf' on proxy: proxy target is non-extensible but the trap did not return its actual prototype")
	}
	return proto, err
}

// ExtensibleFor reports whether object id may gain properties, asking a Proxy's
// isExtensible trap.
func (v *Vm) ExtensibleFor(id Id) (bool, error) {
	// Any object but a Proxy with the trap answers by its own flag.
	pd := v.Heap.Get(id).Proxy()
	if pd == nil {
		return v.Heap.Get(id).Flags&FlagNonExtensible == 0, nil
	}
	defer v.releaseLocals(v.holdLocals())
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("isExtensible"))
	if !ok {
		return v.ExtensibleFor(pd.Target)
	}

	// The trap may only say what is true of the target.
	said, err := v.answered(r)
	if err != nil {
		return false, err
	}
	ext, err := v.ExtensibleFor(pd.Target)
	if err == nil && ext != said {
		err = v.ThrowTypeError("'isExtensible' on proxy: trap result does not reflect extensibility of proxy target")
	}
	return said, err
}

// PreventFor stops object id gaining properties and reports whether it did,
// asking a Proxy's preventExtensions trap.
func (v *Vm) PreventFor(id Id) (bool, error) {
	// Any object but a Proxy with the trap takes the flag itself.
	pd := v.Heap.Get(id).Proxy()
	if pd == nil {
		v.Heap.Get(id).Flags |= FlagNonExtensible
		return true, nil
	}
	defer v.releaseLocals(v.holdLocals())
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("preventExtensions"))
	if !ok {
		return v.PreventFor(pd.Target)
	}

	// The trap may say it did only when the target was stopped.
	done, err := v.answered(r)
	if err != nil || !done {
		return false, err
	}
	ext, err := v.ExtensibleFor(pd.Target)
	if err == nil && ext {
		err = v.ThrowTypeError("'preventExtensions' on proxy: trap returned truish but the proxy target is extensible")
	}
	return true, err
}

// DefineFor applies d to own property key of object id and reports whether the
// object took it, as Reflect.defineProperty does, asking a Proxy's
// defineProperty trap.
func (v *Vm) DefineFor(id Id, key Atom, d Descriptor) (bool, error) {
	// Any object but a Proxy with the trap decides by its own property.
	defer v.releaseLocals(v.holdLocals())
	pd := v.Heap.Get(id).Proxy()
	if pd == nil {
		if !v.definable(id, key, d) {
			return false, nil
		}
		return true, v.DefineOwnProperty(id, key, d)
	}
	r, ok := v.proxyTrap(pd, v.Atoms.Intern("defineProperty"), v.KeyValue(key), v.descriptorObject(&d))
	if !ok {
		return v.DefineFor(pd.Target, key, d)
	}
	done, err := v.answered(r)
	if err != nil || !done {
		return false, err
	}

	// The target must be able to have the property, fixed only when its own
	// is.
	cur, exists, err := v.SlotFor(pd.Target, key)
	if err != nil {
		return false, err
	}
	ext, err := v.ExtensibleFor(pd.Target)
	if err != nil {
		return false, err
	}

	// A new property needs an extensible target. One the target has may
	// become neither fixed nor read-only here.
	fixes := d.HasConfigurable && !d.Configurable
	bad := !ext || fixes
	if exists {
		locks := d.HasWritable && !d.Writable
		narrows := fixes
		if !cur.Configurable {
			narrows = locks && !cur.Accessor && cur.Writable
		}
		bad = narrows || !v.compatible(cur, &d)
	}
	if bad {
		return false, v.broken("defineProperty", key, "trap returned truish though the target cannot have the property")
	}
	return true, nil
}

// descriptorObject is the object a defineProperty trap gets for d: the fields d
// names, in the specification's order.
func (v *Vm) descriptorObject(d *Descriptor) Value {
	// Only the fields d names become properties.
	id := v.NewObject()
	put := func(has bool, key Atom, x Value) {
		if has {
			v.defineOwn(id, key, x, PropDefault)
		}
	}

	// Add them in order.
	n := &v.Names
	put(d.HasValue, n.Value, d.Value)
	put(d.HasWritable, n.Writable, BoolValue(d.Writable))
	put(d.HasGet, n.Get, d.Get)
	put(d.HasSet, n.Set, d.Set)
	put(d.HasEnumerable, n.Enumerable, BoolValue(d.Enumerable))
	put(d.HasConfigurable, n.Configurable, BoolValue(d.Configurable))

	// Give the object its shape.
	v.reshape(v.Heap.Get(id))
	return ObjValue(id)
}

// hop is the check hop i of a walk up a prototype chain makes, since a trap can
// keep the chain from ending. It spends a step once the run has made a Proxy.
func (v *Vm) hop(i int) error {
	if v.proxied {
		if err := v.Step(); err != nil {
			return err
		}
	}
	return v.BudgetPoint(i, 63)
}

// Inherits reports whether proto is on the prototype chain of object id, asking
// the getPrototypeOf trap of each Proxy on it. A trap can keep the chain from
// ending, so the walk stops with the program's time and steps.
func (v *Vm) Inherits(id, proto Id) (bool, error) {
	defer v.releaseLocals(v.holdLocals())
	for i := 1; ; i++ {
		cur, err := v.ProtoFor(id)
		if err != nil || cur == NoID {
			return false, err
		}
		if cur == proto {
			return true, nil
		}
		if err := v.hop(i); err != nil {
			return false, err
		}
		id = cur
	}
}
