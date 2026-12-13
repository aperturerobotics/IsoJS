package sets

import (
	"github.com/aperturerobotics/isojs/builtins/object"
	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

func setupWeak(vm *runtime.VM) {
	// Register WeakMap constructor and prototype methods.
	op := vm.Realm.ObjectProto
	wmp := vm.Alloc(op, runtime.ObjPlain)
	vm.Realm.WeakMapProto = wmp
	vm.DefineCtor("WeakMap", 0, weakMapCtor, wmp, runtime.UndefValue())

	// Install the WeakMap prototype methods.
	vm.DefineMethod(wmp, "get", 1, weakGet)
	vm.DefineMethod(wmp, "has", 1, weakHas)
	vm.DefineMethod(wmp, "delete", 1, weakDelete)
	vm.DefineMethod(wmp, "set", 2, weakSet)
	vm.DefineMethod(wmp, "getOrInsert", 2, weakGetOrInsert)
	vm.DefineMethod(wmp, "getOrInsertComputed", 2, weakGetOrInsertComputed)

	// Register WeakSet constructor and prototype methods.
	wsp := vm.Alloc(op, runtime.ObjPlain)
	vm.Realm.WeakSetProto = wsp
	vm.DefineCtor("WeakSet", 0, weakSetCtor, wsp, runtime.UndefValue())
	vm.DefineMethod(wsp, "has", 1, weakHas)
	vm.DefineMethod(wsp, "delete", 1, weakDelete)
	vm.DefineMethod(wsp, "add", 1, weakAdd)
}

// holdable reports whether v can be held weakly (objects or non-registered symbols).
func holdable(v runtime.Value) bool {
	return v.IsObj() || v.Kind == runtime.KindSym
}

func requireWeakKey(vm *runtime.VM, v runtime.Value, label string) error {
	if !holdable(v) {
		return vm.TypeError("Invalid value used as " + label)
	}
	return nil
}

func weakMapCtor(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require constructor invocation with 'new' and populate from optional [k, v] pairs.
	if this.Kind != runtime.KindUninit {
		return runtime.UndefValue(), vm.TypeError("Constructor WeakMap requires 'new'")
	}
	id := vm.Alloc(vm.Realm.WeakMapProto, runtime.ObjWeakMap)
	m := runtime.NewOrderedMap()
	vm.Obj(id).MapData = m

	// Seed the WeakMap from the optional iterable of entry pairs.
	initVal := runtime.Arg(args, 0)
	if !initVal.IsNullish() {
		items, err := object.ArrayLike(vm, initVal)
		if err != nil {
			return runtime.UndefValue(), err
		}
		for _, pair := range items {
			if !pair.IsObj() {
				return runtime.UndefValue(), vm.TypeError("Iterator value is not an entry object")
			}
			k, err := vm.GetProp(pair.Obj, "0")
			if err != nil {
				return runtime.UndefValue(), err
			}
			if err := requireWeakKey(vm, k, "weak map key"); err != nil {
				return runtime.UndefValue(), err
			}
			v, err := vm.GetProp(pair.Obj, "1")
			if err != nil {
				return runtime.UndefValue(), err
			}
			m.Set(runtime.ToMapKey(k), k, v)
		}
	}
	return runtime.ObjValue(id), nil
}

func weakSetCtor(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require constructor invocation with 'new' and populate from optional iterable values.
	if this.Kind != runtime.KindUninit {
		return runtime.UndefValue(), vm.TypeError("Constructor WeakSet requires 'new'")
	}
	id := vm.Alloc(vm.Realm.WeakSetProto, runtime.ObjWeakSet)
	m := runtime.NewOrderedMap()
	vm.Obj(id).MapData = m

	// Seed the WeakSet from the optional iterable of values.
	initVal := runtime.Arg(args, 0)
	if !initVal.IsNullish() {
		items, err := object.ArrayLike(vm, initVal)
		if err != nil {
			return runtime.UndefValue(), err
		}
		for _, v := range items {
			if err := requireWeakKey(vm, v, "weak set value"); err != nil {
				return runtime.UndefValue(), err
			}
			m.Set(runtime.ToMapKey(v), v, runtime.UndefValue())
		}
	}
	return runtime.ObjValue(id), nil
}

func weakEitherTable(vm *runtime.VM, this runtime.Value, name string) (*runtime.OrderedMap, error) {
	if !this.IsObj() {
		return nil, vm.TypeError("Method " + name + " called on incompatible receiver")
	}
	o := vm.Obj(this.Obj)
	if o == nil || (o.Kind != runtime.ObjWeakMap && o.Kind != runtime.ObjWeakSet) || o.MapData == nil {
		return nil, vm.TypeError("Method " + name + " called on incompatible receiver")
	}
	return o.MapData, nil
}

func weakGet(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Look up the value held weakly for a holdable key.
	m, err := requireTable(vm, this, runtime.ObjWeakMap, "WeakMap.prototype.get")
	if err != nil {
		return runtime.UndefValue(), err
	}
	k := runtime.Arg(args, 0)
	if !holdable(k) {
		return runtime.UndefValue(), nil
	}
	if v, ok := m.Get(runtime.ToMapKey(k)); ok {
		return v, nil
	}
	return runtime.UndefValue(), nil
}

func weakSet(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Validate the key and store the value in the WeakMap.
	m, err := requireTable(vm, this, runtime.ObjWeakMap, "WeakMap.prototype.set")
	if err != nil {
		return runtime.UndefValue(), err
	}
	k := runtime.Arg(args, 0)
	if err := requireWeakKey(vm, k, "weak map key"); err != nil {
		return runtime.UndefValue(), err
	}
	m.Compact()
	m.Set(runtime.ToMapKey(k), k, runtime.Arg(args, 1))
	return this, nil
}

func weakHas(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Report whether a holdable key is present in the weak collection.
	m, err := weakEitherTable(vm, this, "has")
	if err != nil {
		return runtime.UndefValue(), err
	}
	k := runtime.Arg(args, 0)
	if !holdable(k) {
		return runtime.BoolValue(false), nil
	}
	return runtime.BoolValue(m.Has(runtime.ToMapKey(k))), nil
}

func weakDelete(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Remove a holdable key from the weak collection.
	m, err := weakEitherTable(vm, this, "delete")
	if err != nil {
		return runtime.UndefValue(), err
	}
	k := runtime.Arg(args, 0)
	if !holdable(k) {
		return runtime.BoolValue(false), nil
	}
	return runtime.BoolValue(m.Delete(runtime.ToMapKey(k))), nil
}

func weakAdd(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Validate the value and add it to the WeakSet.
	m, err := requireTable(vm, this, runtime.ObjWeakSet, "WeakSet.prototype.add")
	if err != nil {
		return runtime.UndefValue(), err
	}
	v := runtime.Arg(args, 0)
	if err := requireWeakKey(vm, v, "weak set value"); err != nil {
		return runtime.UndefValue(), err
	}
	m.Compact()
	m.Set(runtime.ToMapKey(v), v, runtime.UndefValue())
	return this, nil
}

func weakGetOrInsert(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Return existing entry or insert and return the provided default value.
	m, err := requireTable(vm, this, runtime.ObjWeakMap, "WeakMap.prototype.getOrInsert")
	if err != nil {
		return runtime.UndefValue(), err
	}
	k := runtime.Arg(args, 0)
	if err := requireWeakKey(vm, k, "weak map key"); err != nil {
		return runtime.UndefValue(), err
	}

	// Return the existing entry for the key or insert the provided default.
	mk := runtime.ToMapKey(k)
	if existing, ok := m.Get(mk); ok {
		return existing, nil
	}
	val := runtime.Arg(args, 1)
	m.Compact()
	m.Set(mk, k, val)
	return val, nil
}

func weakGetOrInsertComputed(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Return existing entry or invoke callback(key) to compute and store the value.
	m, err := requireTable(vm, this, runtime.ObjWeakMap, "WeakMap.prototype.getOrInsertComputed")
	if err != nil {
		return runtime.UndefValue(), err
	}
	k := runtime.Arg(args, 0)
	if err := requireWeakKey(vm, k, "weak map key"); err != nil {
		return runtime.UndefValue(), err
	}
	cb := runtime.Arg(args, 1)
	if !isCallable(vm, cb) {
		return runtime.UndefValue(), vm.TypeError("WeakMap.prototype.getOrInsertComputed callback must be a function")
	}

	// Return the existing entry for the key or insert the callback result.
	mk := runtime.ToMapKey(k)
	if existing, ok := m.Get(mk); ok {
		return existing, nil
	}
	computed, err := vm.Call(cb, runtime.UndefValue(), []runtime.Value{k})
	if err != nil {
		return runtime.UndefValue(), err
	}
	m.Compact()
	m.Set(mk, k, computed)
	return computed, nil
}
