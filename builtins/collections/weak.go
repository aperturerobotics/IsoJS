package collections

import (
	"github.com/aperturerobotics/isojs/vm"
)

// setupWeak registers WeakMap and WeakSet, ported from psychoscript's
// sets::setup. Only object keys are accepted, and the tables cannot be
// enumerated or sized, so a program cannot see that a collection drops each
// entry whose key nothing else reaches.
func setupWeak(m *vm.VM) {
	// WeakMap: each constructor carries its prototype as its data.
	wmp := m.Plain(m.Realm.ObjectProto)
	m.Ctor("WeakMap", 0, weakCtor(true), wmp, vm.ObjVal(wmp))
	m.BorrowArgs(m.Method(wmp, "get", 1, weakGet))
	m.BorrowArgs(m.Method(wmp, "has", 1, weakHas))
	m.BorrowArgs(m.Method(wmp, "delete", 1, weakDelete))
	m.BorrowArgs(m.Method(wmp, "set", 2, weakSet))
	m.BorrowArgs(m.Method(wmp, "getOrInsert", 2, weakGetOrInsert))
	m.BorrowArgs(m.Method(wmp, "getOrInsertComputed", 2, weakGetOrInsertComputed))

	// WeakSet.
	wsp := m.Plain(m.Realm.ObjectProto)
	m.Ctor("WeakSet", 0, weakCtor(false), wsp, vm.ObjVal(wsp))
	m.BorrowArgs(m.Method(wsp, "has", 1, weakHas))
	m.BorrowArgs(m.Method(wsp, "delete", 1, weakDelete))
	m.BorrowArgs(m.Method(wsp, "add", 1, weakAdd))
}

// holdable reports whether v can key a weak table: any object except a
// module namespace.
func holdable(m *vm.VM, v vm.Value) bool {
	return v.Kind == vm.KindObj && m.Obj(v.Obj()).Kind != vm.ObjNamespace
}

// objMapKey builds the MapKey for a verified object value directly.
func objMapKey(v vm.Value) vm.MapKey {
	return vm.MapKey{Kind: vm.KindObj, Bits: uint64(v.Obj())}
}

// weakKey is nil when v can key a weak table, and otherwise the TypeError
// naming where it was used, such as "as weak map key".
func weakKey(m *vm.VM, v vm.Value, label string) error {
	if holdable(m, v) {
		return nil
	}
	return m.ThrowTypeError("Invalid value used " + label + ": " + m.DescribeValue(v) + " cannot be held weakly.")
}

// weakCtor returns new WeakMap(iterable) when pairs is set and new
// WeakSet(iterable) otherwise; the callee's data is the prototype.
//
//go:noinline
func weakCtor(pairs bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, callee vm.ID) (vm.Value, error) {
		return newWeak(m, this, args, m.CalleeData(callee).Obj(), pairs)
	}
}

// newWeak builds a WeakMap or WeakSet with prototype proto.
func newWeak(m *vm.VM, this vm.Value, args []vm.Value, proto vm.ID, pairs bool) (vm.Value, error) {
	// Refuse a plain call, then allocate the empty table.
	name, kind := "WeakSet", vm.ObjWeakSet
	if pairs {
		name, kind = "WeakMap", vm.ObjWeakMap
	}
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor " + name + " requires 'new'.")
	}
	tbl := &vm.OrderedMap{}
	id := m.Alloc(vm.Obj{Proto: proto, Kind: kind, Payload: tbl})
	src := vm.Arg(args, 0)
	if src.IsNullish() {
		return vm.ObjVal(id), nil
	}

	// Fill it from the iterable: [key, value] entries for a WeakMap, values
	// for a WeakSet.
	var k0, k1 vm.Atom
	if pairs {
		k0, k1 = m.Atoms.Intern("0"), m.Atoms.Intern("1")
	}
	err := m.EachIterable(src, func(item vm.Value) error {
		// A WeakSet adds the value itself.
		if !pairs {
			if err := weakKey(m, item, "in weak set"); err != nil {
				return err
			}
			tbl.Set(objMapKey(item), item, vm.Undef())
			return nil
		}

		// A WeakMap reads the entry object's key and value.
		if item.Kind != vm.KindObj {
			return m.ThrowTypeError("new WeakMap(...) expects [key, value] pairs as entry objects.")
		}
		k, err := m.Get(item.Obj(), k0)
		if err != nil {
			return err
		}
		v, err := m.Get(item.Obj(), k1)
		if err != nil {
			return err
		}

		// Only a value that can be held weakly may be a key.
		if err := weakKey(m, k, "as weak map key"); err != nil {
			return err
		}
		tbl.Set(objMapKey(k), k, v)
		return nil
	})
	if err != nil {
		return vm.Undef(), err
	}
	return vm.ObjVal(id), nil
}

// weakTable is the table of this when it is a weak collection of a kind ok
// accepts, and otherwise the incompatible receiver TypeError for method.
func weakTable(m *vm.VM, this vm.Value, method string, mapOnly, setOnly bool) (*vm.OrderedMap, error) {
	// Name the receiver's own type in the message when it is a WeakMap.
	label := "WeakSet"
	if this.Kind == vm.KindObj {
		o := m.Obj(this.Obj())
		if o.Kind == vm.ObjWeakMap {
			label = "WeakMap"
		}
		if (o.Kind == vm.ObjWeakMap && !setOnly) || (o.Kind == vm.ObjWeakSet && !mapOnly) {
			return o.Table(), nil
		}
	}
	if mapOnly {
		label = "WeakMap"
	} else if setOnly {
		label = "WeakSet"
	}
	return nil, m.ThrowTypeError(label + ".prototype." + method + " called on incompatible receiver " + m.DescribeValue(this) + ".")
}

// weakGet is WeakMap.prototype.get.
func weakGet(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Find the key; a primitive is never present.
	tbl, err := weakTable(m, this, "get", true, false)
	if err != nil {
		return vm.Undef(), err
	}
	k := vm.Arg(args, 0)
	if !holdable(m, k) {
		return vm.Undef(), nil
	}
	v, _ := tbl.Get(objMapKey(k))
	return v, nil
}

// weakSet is WeakMap.prototype.set.
func weakSet(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Store the entry under an object key.
	tbl, err := weakTable(m, this, "set", true, false)
	if err != nil {
		return vm.Undef(), err
	}
	k := vm.Arg(args, 0)
	if err := weakKey(m, k, "as weak map key"); err != nil {
		return vm.Undef(), err
	}
	tbl.Set(objMapKey(k), k, vm.Arg(args, 1))
	return this, nil
}

// weakHas is WeakMap.prototype.has and WeakSet.prototype.has.
func weakHas(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Look the key up; a primitive is never present.
	tbl, err := weakTable(m, this, "has", false, false)
	if err != nil {
		return vm.Undef(), err
	}
	k := vm.Arg(args, 0)
	if !holdable(m, k) {
		return vm.BoolVal(false), nil
	}
	_, ok := tbl.Get(objMapKey(k))
	return vm.BoolVal(ok), nil
}

// weakDelete is WeakMap.prototype.delete and WeakSet.prototype.delete.
func weakDelete(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Remove the key; a primitive is never present.
	tbl, err := weakTable(m, this, "delete", false, false)
	if err != nil {
		return vm.Undef(), err
	}
	k := vm.Arg(args, 0)
	if !holdable(m, k) {
		return vm.BoolVal(false), nil
	}
	return vm.BoolVal(tbl.Delete(objMapKey(k))), nil
}

// weakAdd is WeakSet.prototype.add.
func weakAdd(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Store an object value.
	tbl, err := weakTable(m, this, "add", false, true)
	if err != nil {
		return vm.Undef(), err
	}
	k := vm.Arg(args, 0)
	if err := weakKey(m, k, "in weak set"); err != nil {
		return vm.Undef(), err
	}
	tbl.Set(objMapKey(k), k, vm.Undef())
	return this, nil
}

// weakGetOrInsert is WeakMap.prototype.getOrInsert.
func weakGetOrInsert(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Return the stored value, or store and return the default.
	tbl, err := weakTable(m, this, "getOrInsert", true, false)
	if err != nil {
		return vm.Undef(), err
	}
	k := vm.Arg(args, 0)
	if err := weakKey(m, k, "as weak map key"); err != nil {
		return vm.Undef(), err
	}
	mk := objMapKey(k)
	if v, ok := tbl.Get(mk); ok {
		return v, nil
	}
	tbl.Set(mk, k, vm.Arg(args, 1))
	return vm.Arg(args, 1), nil
}

// weakGetOrInsertComputed is WeakMap.prototype.getOrInsertComputed: the
// stored value, or the callback's result for the key, stored.
func weakGetOrInsertComputed(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Check the receiver, key and callback before calling anything.
	tbl, err := weakTable(m, this, "getOrInsertComputed", true, false)
	if err != nil {
		return vm.Undef(), err
	}
	k := vm.Arg(args, 0)
	if err := weakKey(m, k, "as weak map key"); err != nil {
		return vm.Undef(), err
	}
	cb := vm.Arg(args, 1)
	if !m.SupportedCallback(cb) {
		return vm.Undef(), m.ThrowTypeError("WeakMap.getOrInsertComputed expects a function callback.")
	}
	mk := objMapKey(k)
	if v, ok := tbl.Get(mk); ok {
		return v, nil
	}

	// Call the callback, then store what it returned.
	val, err := m.Invoke(cb, vm.Undef(), []vm.Value{k})
	if err != nil {
		return vm.Undef(), err
	}
	tbl.Set(mk, k, val)
	return val, nil
}
