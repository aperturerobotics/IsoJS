package collections

import (
	"github.com/aperturerobotics/isojs/vm"
)

// Setup registers Map, Set, WeakMap, WeakSet, WeakRef, FinalizationRegistry, Promise, generators, and built-in iterator methods on m.
func Setup(m *vm.VM) {
	// Register collection, promise, and iterator built-ins on m.
	setupMap(m)
	setupSet(m)
	setupWeak(m)
	setupWeakRef(m)
	setupPromise(m)
	setupIterators(m)
}

func setupMap(m *vm.VM) {
	// Register Map constructor, size getter, and prototype methods.
	mp := m.Realm.MapProto
	ctor := m.Ctor("Map", 0, mapCtor, mp, vm.Undef())
	m.BorrowArgs(m.Method(ctor.Obj(), "groupBy", 2, mapGroupBy))
	m.DefineGetter(mp, m.Atoms.Intern("size"), m.NativeFunction("get size", 0, mapSize(false), vm.Undef()))

	// Bind Map.prototype methods and Symbol.iterator alias to entries.
	m.SetFast(m.BorrowArgs(m.Method(mp, "get", 1, mapGet)), mapGetFast)
	m.SetFast(m.BorrowArgs(m.Method(mp, "has", 1, mapHas(false))), mapHasFast(false))
	m.SetFast(m.BorrowArgs(m.Method(mp, "set", 2, mapSet)), mapSetFast)
	m.BorrowArgs(m.Method(mp, "getOrInsert", 2, mapGetOrInsert))
	m.BorrowArgs(m.Method(mp, "getOrInsertComputed", 2, mapGetOrInsertComputed))
	m.SetFast(m.BorrowArgs(m.Method(mp, "delete", 1, mapDelete(false))), mapDeleteFast(false))
	m.BorrowArgs(m.Method(mp, "clear", 0, mapClear(false)))

	// Register iteration and traversal methods on Map.prototype.
	m.BorrowArgs(m.Method(mp, "keys", 0, mapKeys))
	m.BorrowArgs(m.Method(mp, "values", 0, mapValues(false)))
	entries := m.BorrowArgs(m.Method(mp, "entries", 0, mapEntries(false)))
	m.BorrowArgs(m.Method(mp, "forEach", 1, mapForEach(false)))
	m.DefineHidden(mp, vm.SymIterator, entries)
}

func setupSet(m *vm.VM) {
	// Register Set constructor, size getter, and prototype methods.
	sp := m.Realm.SetProto
	m.Ctor("Set", 0, setCtor, sp, vm.Undef())
	m.DefineGetter(sp, m.Atoms.Intern("size"), m.NativeFunction("get size", 0, mapSize(true), vm.Undef()))

	// Bind Set.prototype methods; keys and Symbol.iterator alias values.
	m.SetFast(m.BorrowArgs(m.Method(sp, "has", 1, mapHas(true))), mapHasFast(true))
	m.SetFast(m.BorrowArgs(m.Method(sp, "add", 1, setAdd)), setAddFast)
	m.SetFast(m.BorrowArgs(m.Method(sp, "delete", 1, mapDelete(true))), mapDeleteFast(true))
	m.BorrowArgs(m.Method(sp, "clear", 0, mapClear(true)))

	// Register iteration and traversal methods on Set.prototype.
	values := m.BorrowArgs(m.Method(sp, "values", 0, mapValues(true)))
	m.BorrowArgs(m.Method(sp, "entries", 0, mapEntries(true)))
	m.DefineHidden(sp, m.Atoms.Intern("keys"), values)
	m.DefineHidden(sp, vm.SymIterator, values)
	m.BorrowArgs(m.Method(sp, "forEach", 1, mapForEach(true)))
	setupSetMethods(m)
}

func setupPromise(m *vm.VM) {
	// Register Promise constructor and static combinator/helper methods.
	pp := m.Realm.PromiseProto
	promise := m.BorrowArgs(m.Ctor("Promise", 1, promiseCtor, pp, vm.Undef()))
	staticNames := []struct {
		name string
		argc int
		fn   vm.HostFn
	}{
		{"all", 1, promiseCombinator(vm.CombAll)},
		{"allSettled", 1, promiseCombinator(vm.CombAllSettled)},
		{"race", 1, promiseCombinator(vm.CombRace)},
		{"any", 1, promiseCombinator(vm.CombAny)},
		{"resolve", 1, promiseResolve},
		{"reject", 1, promiseReject},
		{"withResolvers", 0, promiseWithResolvers},
		{"try", 1, promiseTry},
	}

	// Mark static Promise methods as FlagNotCallback so direct callback use is rejected.
	for _, s := range staticNames {
		v := m.NativeFunction(s.name, s.argc, s.fn, vm.Undef())
		if s.name != "try" {
			m.BorrowArgs(v)
		}
		m.Obj(v.Obj()).Flags |= vm.FlagNotCallback
		m.DefineHidden(promise.Obj(), m.Atoms.Intern(s.name), v)
	}

	// Register Promise.prototype.then, catch, and finally.
	thenFn := m.BorrowArgs(m.Method(pp, "then", 2, promiseThen))
	m.Realm.PromiseThen = thenFn.Obj()
	m.BorrowArgs(m.Method(pp, "catch", 1, promiseCatch))
	m.BorrowArgs(m.Method(pp, "finally", 1, promiseFinally))
}

func setupIterators(m *vm.VM) {
	// Iterator.prototype's next and Symbol.iterator are the iterator
	// package's.
	// %GeneratorPrototype% names %GeneratorFunction.prototype% its read-only
	// constructor before its methods, and that object names it its
	// read-only prototype, as psychoscript's builtins/mod.rs and
	// setup_async_iteration wire them.
	gp, gfp := m.Realm.GeneratorProto, m.Realm.GeneratorFunctionProto
	m.Heap.Get(gp).Props.PushNew(m.Names.Constructor, vm.ObjVal(gfp), 0)
	m.Heap.Get(gfp).Props.PushNew(m.Names.Prototype, vm.ObjVal(gp), 0)
	m.BorrowArgs(m.Method(gp, "next", 1, genNext))
	m.BorrowArgs(m.Method(gp, "return", 1, genReturn))
	m.BorrowArgs(m.Method(gp, "throw", 1, genThrow))
}

func requireTable(m *vm.VM, this vm.Value, isSet bool, method string) (vm.ID, *vm.OrderedMap, error) {
	// Validate receiver matches Map or Set as expected.
	wantKind := vm.ObjMap
	label := "Map"
	if isSet {
		wantKind = vm.ObjSet
		label = "Set"
	}
	if this.Kind == vm.KindObj {
		if o := m.Obj(this.Obj()); o != nil && o.Kind == wantKind && o.Table() != nil {
			return this.Obj(), o.Table(), nil
		}
	}
	return 0, nil, m.ThrowTypeError(label + ".prototype." + method + " called on incompatible receiver " + m.DescribeValue(this) + ".")
}

// fastTable returns the table of this when it is a Map, or a Set when
// isSet, as requireTable accepts; ok is false for any other receiver, so
// the FastFn declines and the host function throws requireTable's error.
// The FastFns below then run the host bodies' own table operation:
// MapKey and the table neither call JavaScript nor throw.
func fastTable(m *vm.VM, this vm.Value, isSet bool) (*vm.OrderedMap, bool) {
	// Accept only the object kind requireTable accepts, with its table.
	want := vm.ObjMap
	if isSet {
		want = vm.ObjSet
	}
	if this.Kind != vm.KindObj {
		return nil, false
	}
	o := m.Obj(this.Obj())
	if o == nil || o.Kind != want || o.Table() == nil {
		return nil, false
	}
	return o.Table(), true
}

// mapGetFast is Map.prototype.get's FastFn; see fastTable.
func mapGetFast(m *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
	// Read the key's value, or undefined when absent.
	tbl, ok := fastTable(m, this, false)
	if !ok {
		return false
	}
	val, ok := tbl.Get(m.MapKey(vm.Arg(args, 0)))
	if !ok {
		val = vm.Undef()
	}
	*out = val
	return true
}

// mapSetFast is Map.prototype.set's FastFn; see fastTable.
func mapSetFast(m *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
	// Store the value under the key and answer the map.
	tbl, ok := fastTable(m, this, false)
	if !ok {
		return false
	}
	k := vm.Arg(args, 0)
	tbl.Set(m.MapKey(k), k, vm.Arg(args, 1))
	*out = this
	return true
}

// setAddFast is Set.prototype.add's FastFn; see fastTable.
func setAddFast(m *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
	// Add the value as a key and answer the set.
	tbl, ok := fastTable(m, this, true)
	if !ok {
		return false
	}
	k := vm.Arg(args, 0)
	tbl.Set(m.MapKey(k), k, vm.Undef())
	*out = this
	return true
}

// mapHasFast is the FastFn of Map's or Set's has; see fastTable.
//
//go:noinline
func mapHasFast(isSet bool) vm.FastFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
		tbl, ok := fastTable(m, this, isSet)
		if ok {
			*out = vm.BoolVal(tbl.Has(m.MapKey(vm.Arg(args, 0))))
		}
		return ok
	}
}

// mapDeleteFast is the FastFn of Map's or Set's delete; see fastTable.
//
//go:noinline
func mapDeleteFast(isSet bool) vm.FastFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
		tbl, ok := fastTable(m, this, isSet)
		if ok {
			*out = vm.BoolVal(tbl.Delete(m.MapKey(vm.Arg(args, 0))))
		}
		return ok
	}
}

func mapCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Enforce 'new' invocation and allocate empty Map.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor Map requires 'new'")
	}
	tbl := &vm.OrderedMap{}
	id := m.Alloc(vm.Obj{Proto: m.Realm.MapProto, Kind: vm.ObjMap, Payload: tbl})
	src := vm.Arg(args, 0)
	if src.IsNullish() {
		return vm.ObjVal(id), nil
	}

	// Add each [key, value] entry object as the iterable yields it, spending
	// what psychoscript's fillCollection does: the method's entry, then per
	// entry its $IsObject check, its add, and the loop's back-edge.
	k0 := m.Atoms.Intern("0")
	k1 := m.Atoms.Intern("1")
	m.Fuel(vm.FnFuel)
	err := m.EachIterable(src, func(entry vm.Value) error {
		// Require an entry object, then read its key and value.
		m.Fuel(vm.NativeFuel)
		if entry.Kind != vm.KindObj {
			return m.ThrowTypeError("new Map(...) expects [key, value] pairs as entry objects.")
		}
		var k, v vm.Value
		eo := m.Obj(entry.Obj())
		if eo.Kind == vm.ObjArray {
			if len(eo.Items) > 0 {
				k = eo.Items[0]
			}
			if len(eo.Items) > 1 {
				v = eo.Items[1]
			}
		} else {
			k = m.GetObj(entry.Obj(), k0)
			v = m.GetObj(entry.Obj(), k1)
		}

		// Add the entry, then pay for the add and the back-edge.
		tbl.Set(m.MapKey(k), k, v)
		m.Fuel(vm.NativeFuel)
		m.FuelStep()
		return nil
	})
	if err != nil {
		return vm.Undef(), err
	}
	return vm.ObjVal(id), nil
}

func setCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Enforce 'new' invocation and allocate empty Set.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor Set requires 'new'")
	}
	tbl := &vm.OrderedMap{}
	id := m.Alloc(vm.Obj{Proto: m.Realm.SetProto, Kind: vm.ObjSet, Payload: tbl})
	src := vm.Arg(args, 0)
	if src.IsNullish() {
		return vm.ObjVal(id), nil
	}

	// Add each value as the iterable yields it, spending what psychoscript's
	// fillCollection does: the method's entry, then per value its add and
	// the loop's back-edge.
	m.Fuel(vm.FnFuel)
	err := m.EachIterable(src, func(item vm.Value) error {
		tbl.Set(m.MapKey(item), item, vm.Undef())
		m.Fuel(vm.NativeFuel)
		m.FuelStep()
		return nil
	})
	if err != nil {
		return vm.Undef(), err
	}
	return vm.ObjVal(id), nil
}

//go:noinline
func mapSize(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, callee vm.ID) (vm.Value, error) {
		// Any receiver but a table of the kind is the accessor's error.
		owner := m.Realm.MapProto
		if isSet {
			owner = m.Realm.SetProto
		}
		_, tbl, err := requireTable(m, this, isSet, "size")
		if err != nil {
			return vm.Undef(), m.AccessorIncompatible(callee, owner, "size", this)
		}
		return vm.NumVal(float64(tbl.Len())), nil
	}
}

func mapGet(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Return value for key or undefined when absent.
	_, tbl, err := requireTable(m, this, false, "get")
	if err != nil {
		return vm.Undef(), err
	}
	val, ok := tbl.Get(m.MapKey(vm.Arg(args, 0)))
	if !ok {
		return vm.Undef(), nil
	}
	return val, nil
}

// mapGroupBy is Map.groupBy: a Map from each callback result, with -0 as
// 0, to the array of items that gave it, in first-seen order.
func mapGroupBy(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Check the arguments after the reference's two method fees.
	m.Fuel(2 * vm.FnFuel)
	items, f := vm.Arg(args, 0), vm.Arg(args, 1)
	if items.IsNullish() {
		return vm.Undef(), m.ThrowTypeError("Map.groupBy expects an iterable collection.")
	}
	if err := m.RequireCallback(f, "Map.groupBy"); err != nil {
		return vm.Undef(), err
	}
	m.Fuel(2 * vm.NativeFuel)

	// Key each item as the iterator yields it, keeping each group's key and
	// items in first-seen order: a counted call, the group's fifty and a
	// back edge each, as psychoscript's GroupBy.
	type group struct {
		key   vm.Value
		items []vm.Value
	}
	var groups []*group
	index := make(map[vm.MapKey]*group)
	i := 0

	// Walk the items through one prepared runner, released on return.
	run := m.PrepareCallback(f)
	defer run.Release()
	err := m.EachIterable(items, func(x vm.Value) error {
		// Call the callback; the table stores a -0 key as +0.
		a := [2]vm.Value{x, vm.NumValue(float64(i))}
		k, err := run.Invoke(vm.Undef(), a[:])
		if err != nil {
			return err
		}
		i++

		// Append the item to its group, opening the group on first sight.
		mk := m.MapKey(k)
		g, ok := index[mk]
		if !ok {
			g = &group{key: k}
			index[mk] = g
			groups = append(groups, g)
		}
		g.items = append(g.items, x)
		m.Fuel(vm.NativeFuel)
		m.FuelStep()
		return nil
	})
	if err != nil {
		return vm.Undef(), err
	}
	m.BytecodeBuiltin()

	// Build the Map of arrays.
	tbl := &vm.OrderedMap{}
	id := m.Alloc(vm.Obj{Proto: m.Realm.MapProto, Kind: vm.ObjMap, Payload: tbl})
	for _, g := range groups {
		tbl.Set(m.MapKey(g.key), g.key, m.NewArray(g.items))
	}
	return vm.ObjVal(id), nil
}

func mapSet(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Validate the receiver and fetch the key to store.
	_, tbl, err := requireTable(m, this, false, "set")
	if err != nil {
		return vm.Undef(), err
	}
	k := vm.Arg(args, 0)
	tbl.Set(m.MapKey(k), k, vm.Arg(args, 1))
	return this, nil
}

func mapGetOrInsert(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Return existing entry if present; otherwise insert default value.
	_, tbl, err := requireTable(m, this, false, "getOrInsert")
	if err != nil {
		return vm.Undef(), err
	}
	k := vm.Arg(args, 0)
	mk := m.MapKey(k)
	if v, ok := tbl.Get(mk); ok {
		return v, nil
	}
	def := vm.Arg(args, 1)
	tbl.Set(mk, k, def)
	return def, nil
}

func mapGetOrInsertComputed(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Validate receiver and callback, returning existing entry without calling callback.
	_, tbl, err := requireTable(m, this, false, "getOrInsertComputed")
	if err != nil {
		return vm.Undef(), err
	}
	cb := vm.Arg(args, 1)
	if !m.SupportedCallback(cb) {
		return vm.Undef(), m.ThrowTypeError("Map.getOrInsertComputed expects a function callback.")
	}
	k := vm.Arg(args, 0)
	mk := m.MapKey(k)
	if v, ok := tbl.Get(mk); ok {
		return v, nil
	}

	// Compute value via callback and store in map.
	val, err := m.Invoke(cb, vm.Undef(), []vm.Value{k})
	if err != nil {
		return vm.Undef(), err
	}
	tbl.Set(mk, k, val)
	return val, nil
}

func setAdd(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Validate the receiver and fetch the value to add.
	_, tbl, err := requireTable(m, this, true, "add")
	if err != nil {
		return vm.Undef(), err
	}
	k := vm.Arg(args, 0)
	tbl.Set(m.MapKey(k), k, vm.Undef())
	return this, nil
}

//go:noinline
func mapHas(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		_, tbl, err := requireTable(m, this, isSet, "has")
		if err != nil {
			return vm.Undef(), err
		}
		return vm.BoolVal(tbl.Has(m.MapKey(vm.Arg(args, 0)))), nil
	}
}

//go:noinline
func mapDelete(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		_, tbl, err := requireTable(m, this, isSet, "delete")
		if err != nil {
			return vm.Undef(), err
		}
		return vm.BoolVal(tbl.Delete(m.MapKey(vm.Arg(args, 0)))), nil
	}
}

//go:noinline
func mapClear(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		_, tbl, err := requireTable(m, this, isSet, "clear")
		if err != nil {
			return vm.Undef(), err
		}
		tbl.Clear()
		return vm.Undef(), nil
	}
}

//go:noinline
func mapForEach(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		// Validate receiver and callback before stepping through live entries.
		_, tbl, err := requireTable(m, this, isSet, "forEach")
		if err != nil {
			return vm.Undef(), err
		}
		cb := vm.Arg(args, 0)
		if !m.SupportedCallback(cb) {
			label := "Map"
			if isSet {
				label = "Set"
			}
			return vm.Undef(), m.ThrowTypeError(label + ".forEach expects a function callback.")
		}
		thisArg := vm.Arg(args, 1)
		run := m.PrepareCallback(cb)
		defer run.Release()
		var argv [3]vm.Value

		// Advance cursor so entries added during iteration are also visited.
		pos := 0
		for {
			k, v, ok := tbl.NextEntry(&pos)
			if !ok {
				return vm.Undef(), nil
			}
			if isSet {
				v = k
			}
			argv[0], argv[1], argv[2] = v, k, this
			if _, err := run.Invoke(thisArg, argv[:]); err != nil {
				return vm.Undef(), err
			}
		}
	}
}

func makeMapIter(m *vm.VM, this vm.Value, isSet bool, name string, kind vm.IterKind) (vm.Value, error) {
	id, _, err := requireTable(m, this, isSet, name)
	if err != nil {
		return vm.Undef(), err
	}
	iterID := m.Alloc(vm.Obj{
		Proto:   m.Realm.IterProto,
		Kind:    vm.ObjMapIter,
		Payload: &vm.MapIterData{Target: id, Pos: 0, Kind: kind},
	})
	return vm.ObjVal(iterID), nil
}

func mapKeys(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	return makeMapIter(m, this, false, "keys", vm.IterKeys)
}

//go:noinline
func mapValues(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		return makeMapIter(m, this, isSet, "values", vm.IterValues)
	}
}

//go:noinline
func mapEntries(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		return makeMapIter(m, this, isSet, "entries", vm.IterEntries)
	}
}

// genNext is %GeneratorPrototype%.next: it resumes the generator with the
// argument as the value of its paused yield.
func genNext(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return genResume(m, this, 0, vm.Arg(args, 0))
}

// genReturn is %GeneratorPrototype%.return: it finishes the generator as a
// return at its paused yield would, running its finally blocks.
func genReturn(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return genResume(m, this, 1, vm.Arg(args, 0))
}

// genThrow is %GeneratorPrototype%.throw: it throws the argument at the
// generator's paused yield.
func genThrow(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return genResume(m, this, 2, vm.Arg(args, 0))
}

// genResume resumes generator this with mode (0 next, 1 return, 2 throw) and
// value arg, as psychoscript's gen_resume does, and wraps the step in an
// iterator result.
func genResume(m *vm.VM, this vm.Value, mode uint8, arg vm.Value) (vm.Value, error) {
	// Throw unless the receiver is a generator object.
	if this.Kind != vm.KindObj {
		return vm.Undef(), m.ThrowTypeError("Generator method called on incompatible receiver")
	}
	if o := m.Obj(this.Obj()); o == nil || o.Kind != vm.ObjGenerator || o.Gen() == nil {
		return vm.Undef(), m.ThrowTypeError("Generator method called on incompatible receiver")
	}
	val, done, thrown := m.ResumeGenerator(this.Obj(), mode, arg)
	if thrown != nil {
		return vm.Undef(), m.Throw(*thrown)
	}
	return m.IterResult(val, done), nil
}

func promiseCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Enforce 'new' invocation and validate executor callback.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Promise constructor cannot be invoked without 'new'")
	}
	executor := vm.Arg(args, 0)
	if !m.SupportedCallback(executor) {
		if m.TypeOf(executor) == "function" {
			return vm.Undef(), m.ThrowTypeError("new Promise(...) cannot use this callable as an executor; " +
				"wrap it in an arrow function, e.g. (resolve, reject) => fn(resolve, reject).")
		}
		return vm.Undef(), m.ThrowTypeError("new Promise(...) expects an executor function (e.g. new Promise((resolve, reject) => { ... })).")
	}

	// Create promise and bound resolvers, rejecting if executor throws synchronously.
	p := m.NewPromise()
	res, rej := m.CreateResolvers(p)
	if _, err := m.InvokeSettling2(executor, vm.Undef(), res, rej); err != nil {
		m.Reject(p, m.ErrorValue(err))
	}
	return vm.ObjVal(p), nil
}

func promiseResolve(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return vm.ObjVal(m.PromiseResolve(vm.Arg(args, 0))), nil
}

func promiseReject(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	p := m.NewPromise()
	m.Reject(p, vm.Arg(args, 0))
	return vm.ObjVal(p), nil
}

func promiseWithResolvers(m *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	// Allocate a pending promise, its resolvers, and return {promise, resolve, reject}.
	p := m.NewPromise()
	res, rej := m.CreateResolvers(p)
	o := m.NewPlain()
	m.Define(o, m.Atoms.Intern("promise"), vm.ObjVal(p))
	m.Define(o, m.Atoms.Intern("resolve"), res)
	m.Define(o, m.Atoms.Intern("reject"), rej)
	return vm.ObjVal(o), nil
}

func promiseTry(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Reject returned promise when first argument is not callable.
	f := vm.Arg(args, 0)
	p := m.NewPromise()
	if !m.IsCallable(f) {
		err := m.TypeError("Promise.try expects a function, received " + m.DescribeValue(f) + ".")
		m.Reject(p, err)
		return vm.ObjVal(p), nil
	}

	// Invoke f synchronously with remaining arguments and settle p with result or error.
	var rest []vm.Value
	if len(args) > 1 {
		rest = args[1:]
	}
	val, err := m.InvokeSettling(f, vm.Undef(), rest)
	if err != nil {
		m.Reject(p, m.ErrorValue(err))
	} else {
		m.ResolveWith(p, val)
	}
	return vm.ObjVal(p), nil
}

var combinatorNames = [4]string{"all", "allSettled", "any", "race"}

//go:noinline
func promiseCombinator(kind vm.CombKind) vm.HostFn {
	return func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		// A value that is not iterable rejects with psychoscript's message.
		src := vm.Arg(args, 0)
		if !m.IsIterable(src) {
			p := m.NewPromise()
			m.Reject(p, m.TypeError("Promise."+combinatorNames[kind]+" expects a synchronous iterable, received "+m.DescribeValue(src)+"."))
			return vm.ObjVal(p), nil
		}

		// Collect the items as the reference's $vmCombine does after its own
		// call, a back-edge each; it ends as a bytecode built-in. A failure
		// rejects the promise with the error thrown.
		m.Fuel(vm.NativeFuel)
		var buf [8]vm.Value
		items := buf[:0]
		err := m.EachIterable(src, func(x vm.Value) error {
			items = append(items, x)
			m.FuelStep()
			return nil
		})
		if err == nil {
			m.BytecodeBuiltin()
			return combinePromises(m, kind, items), nil
		}
		p := m.NewPromise()
		m.Reject(p, m.ErrorValue(err))
		return vm.ObjVal(p), nil
	}
}

// combState is a combinator's progress: the promise it settles, the
// results gathered so far and how many inputs are still pending.
type combState struct {
	// kind selects the combinator semantics (all, allSettled, any, race).
	kind vm.CombKind
	// out is the derived promise settled by this combinator.
	out vm.ID
	// results collects settled input values or reasons by input index.
	results []vm.Value
	// remaining counts how many inputs have not yet settled.
	remaining int
}

// TraceRefs passes the result promise and the gathered results.
func (s *combState) TraceRefs(visit func(vm.Value)) {
	visit(vm.ObjVal(s.out))
	for _, x := range s.results {
		visit(x)
	}
}

// SettleInput settles one input of the combinator directly from ReactionComb
// without per-input closures or throwaway derived promises.
func (s *combState) SettleInput(m *vm.VM, index uint32, outcome vm.Res) {
	// Match the NativeFuel each settling handler spent before ReactionComb.
	m.Fuel(vm.NativeFuel)
	i := int(index)

	// Handle input rejection according to combinator kind.
	if outcome.IsErr {
		reason := outcome.Err
		if s.kind != vm.CombAll {
			m.ReceiveHostFailure(reason)
		}
		switch s.kind {
		case vm.CombAll, vm.CombRace:
			m.Reject(s.out, reason)
		case vm.CombAllSettled:
			o := m.NewPlain()
			m.Define(o, m.Names.Status, m.StaticStr("rejected"))
			m.Define(o, m.Names.Reason, reason)
			s.results[i] = vm.ObjVal(o)
			s.remaining--
			if s.remaining == 0 {
				m.Fulfill(s.out, m.NewArray(s.results))
			}
		case vm.CombAny:
			s.results[i] = reason
			s.remaining--
			if s.remaining == 0 {
				m.Reject(s.out, anyRejection(m, s.results))
			}
		}
		return
	}

	// Handle input fulfillment according to combinator kind.
	val := outcome.Value
	switch s.kind {
	case vm.CombAll:
		s.results[i] = val
		s.remaining--
		if s.remaining == 0 {
			m.Fulfill(s.out, m.NewArray(s.results))
		}
	case vm.CombAllSettled:
		o := m.NewPlain()
		m.Define(o, m.Names.Status, m.StaticStr("fulfilled"))
		m.Define(o, m.Names.Value, val)
		s.results[i] = vm.ObjVal(o)
		s.remaining--
		if s.remaining == 0 {
			m.Fulfill(s.out, m.NewArray(s.results))
		}
	case vm.CombAny, vm.CombRace:
		m.Fulfill(s.out, val)
	}
}

// combinePromises returns a promise that kind settles from items.
func combinePromises(m *vm.VM, kind vm.CombKind, items []vm.Value) vm.Value {
	// Handle empty input lists according to each combinator's specification.
	out := m.NewPromise()
	if len(items) == 0 {
		switch kind {
		case vm.CombAll, vm.CombAllSettled:
			m.Fulfill(out, m.NewArray(nil))
		case vm.CombAny:
			m.Reject(out, anyRejection(m, nil))
		case vm.CombRace:
			// psychoscript rejects a race that could never settle.
			m.Reject(out, m.TypeError("Promise.race([]) would never settle; provide at least one promise or value."))
		}
		return vm.ObjVal(out)
	}

	// Attach direct ReactionComb reactions sharing one host combinator state.
	var results []vm.Value
	if kind != vm.CombRace {
		results = m.NewItems(len(items))
	}
	st := &combState{kind: kind, out: out, results: results, remaining: len(items)}
	holder := m.NewHost(vm.NoID, st)
	for idx, raw := range items {
		p := m.PromiseResolve(raw)
		m.PerformThen(p, vm.Reaction{Kind: vm.ReactionComb, Comb: holder, Index: uint32(idx)})
	}
	return vm.ObjVal(out)
}

// anyRejection is the AggregateError Promise.any rejects with once every
// input rejected: psychoscript's message, with the reasons in input order
// as a hidden errors array.
func anyRejection(m *vm.VM, reasons []vm.Value) vm.Value {
	e := m.ErrorValue(m.NewError(m.Realm.AggregateErrorProto, "AggregateError", "All promises were rejected"))
	m.DefineHidden(e.Obj(), m.Atoms.Intern("errors"), m.NewArray(reasons))
	return e
}

func requirePromise(m *vm.VM, this vm.Value, method string) (vm.ID, error) {
	if this.Kind == vm.KindObj {
		if o := m.Obj(this.Obj()); o != nil && o.Kind == vm.ObjPromise {
			return this.Obj(), nil
		}
	}
	return 0, m.ThrowTypeError("Promise.prototype." + method + " called on incompatible receiver " + m.DescribeValue(this) + ".")
}

func reactionHandler(m *vm.VM, f vm.Value, method string) (vm.Value, error) {
	// Admit supported callbacks, ignore non-functions, and reject unsupported callables.
	if m.SupportedCallback(f) {
		return f, nil
	}
	if m.TypeOf(f) == "function" {
		return vm.Undef(), m.ThrowTypeError(
			"Promise.prototype." + method + " cannot use this callable as a handler; " +
				"wrap it in an arrow function, e.g. (value) => fn(value).")
	}
	return vm.Undef(), nil
}

func promiseThen(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Validate promise receiver and handlers, then attach reaction to derived promise.
	p, err := requirePromise(m, this, "then")
	if err != nil {
		return vm.Undef(), err
	}
	onFul, err := reactionHandler(m, vm.Arg(args, 0), "then")
	if err != nil {
		return vm.Undef(), err
	}

	// Resolve the rejection handler and register the reaction on a derived promise.
	onRej, err := reactionHandler(m, vm.Arg(args, 1), "then")
	if err != nil {
		return vm.Undef(), err
	}
	derived := m.NewPromise()
	m.PerformThen(p, vm.Reaction{OnFul: onFul, OnRej: onRej, Derived: derived})
	return vm.ObjVal(derived), nil
}

func promiseCatch(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Attach rejection-only reaction to a derived promise.
	p, err := requirePromise(m, this, "catch")
	if err != nil {
		return vm.Undef(), err
	}
	onRej, err := reactionHandler(m, vm.Arg(args, 0), "catch")
	if err != nil {
		return vm.Undef(), err
	}
	derived := m.NewPromise()
	m.PerformThen(p, vm.Reaction{OnFul: vm.Undef(), OnRej: onRej, Derived: derived})
	return vm.ObjVal(derived), nil
}

func promiseFinally(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Attach finally cleanup reaction or pass-through resolution when non-callable.
	p, err := requirePromise(m, this, "finally")
	if err != nil {
		return vm.Undef(), err
	}
	cleanup, err := reactionHandler(m, vm.Arg(args, 0), "finally")
	if err != nil {
		return vm.Undef(), err
	}
	derived := m.NewPromise()
	if m.IsCallable(cleanup) {
		m.PerformThen(p, vm.FinallyReaction(cleanup, derived))
	} else {
		m.PerformThen(p, vm.Reaction{Kind: vm.ReactionResolve, Target: derived})
	}
	return vm.ObjVal(derived), nil
}

// _ is a type assertion.
var _ vm.PromiseCombinator = (*combState)(nil)
