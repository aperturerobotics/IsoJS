package collections

import (
	"fmt"

	"github.com/aperturerobotics/isojs/vm"
)

// Setup registers Map, Set, Promise, generators, and built-in iterator methods on m.
func Setup(m *vm.VM) {
	// Register collection, promise, and iterator built-ins on m.
	setupMap(m)
	setupSet(m)
	setupPromise(m)
	setupIterators(m)
}

func setupMap(m *vm.VM) {
	// Register Map constructor, size getter, and prototype methods.
	mp := m.Realm.MapProto
	m.Ctor("Map", 0, mapCtor, mp, vm.Undef())
	m.DefineGetter(mp, m.Atoms.Intern("size"), m.NativeFunction("get size", 0, mapSize(false), vm.Undef()))

	// Bind Map.prototype methods and Symbol.iterator alias to entries.
	m.Method(mp, "get", 1, mapGet)
	m.Method(mp, "has", 1, mapHas(false))
	m.Method(mp, "set", 2, mapSet)
	m.Method(mp, "getOrInsert", 2, mapGetOrInsert)
	m.Method(mp, "getOrInsertComputed", 2, mapGetOrInsertComputed)
	m.Method(mp, "delete", 1, mapDelete(false))
	m.Method(mp, "clear", 0, mapClear(false))

	// Register iteration and traversal methods on Map.prototype.
	m.Method(mp, "keys", 0, mapKeys)
	m.Method(mp, "values", 0, mapValues(false))
	entries := m.Method(mp, "entries", 0, mapEntries(false))
	m.Method(mp, "forEach", 1, mapForEach(false))
	m.DefineHidden(mp, m.Atoms.Intern(vm.SymIteratorName), entries)
}

func setupSet(m *vm.VM) {
	// Register Set constructor, size getter, and prototype methods.
	sp := m.Realm.SetProto
	m.Ctor("Set", 0, setCtor, sp, vm.Undef())
	m.DefineGetter(sp, m.Atoms.Intern("size"), m.NativeFunction("get size", 0, mapSize(true), vm.Undef()))

	// Bind Set.prototype methods; keys and Symbol.iterator alias values.
	m.Method(sp, "has", 1, mapHas(true))
	m.Method(sp, "add", 1, setAdd)
	m.Method(sp, "delete", 1, mapDelete(true))
	m.Method(sp, "clear", 0, mapClear(true))

	// Register iteration and traversal methods on Set.prototype.
	values := m.Method(sp, "values", 0, mapValues(true))
	m.Method(sp, "entries", 0, mapEntries(true))
	m.DefineHidden(sp, m.Atoms.Intern("keys"), values)
	m.DefineHidden(sp, m.Atoms.Intern(vm.SymIteratorName), values)
	m.Method(sp, "forEach", 1, mapForEach(true))
}

func setupPromise(m *vm.VM) {
	// Register Promise constructor and static combinator/helper methods.
	pp := m.Realm.PromiseProto
	promise := m.Ctor("Promise", 1, promiseCtor, pp, vm.Undef())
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
		m.Obj(v.Obj).Flags |= vm.FlagNotCallback
		m.DefineHidden(promise.Obj, m.Atoms.Intern(s.name), v)
	}

	// Register Promise.prototype.then, catch, and finally.
	thenFn := m.Method(pp, "then", 2, promiseThen)
	m.Realm.PromiseThen = thenFn.Obj
	m.Method(pp, "catch", 1, promiseCatch)
	m.Method(pp, "finally", 1, promiseFinally)
}

func setupIterators(m *vm.VM) {
	// Register iterator next and Symbol.iterator (returning this) on IterProto.
	ip := m.Realm.IterProto
	m.Method(ip, "next", 0, iterNext)
	m.Method(ip, "return", 1, genReturn)
	m.Method(ip, "throw", 1, genThrow)
	m.DefineHidden(ip, m.Atoms.Intern(vm.SymIteratorName), m.NativeFunction(vm.SymIteratorName, 0, iterSelf, vm.Undef()))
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
		if o := m.Obj(this.Obj); o != nil && o.Kind == wantKind && o.Table != nil {
			return this.Obj, o.Table, nil
		}
	}
	return 0, nil, m.ThrowTypeError(fmt.Sprintf("%s.prototype.%s called on incompatible receiver", label, method))
}

func collectIterable(m *vm.VM, src vm.Value) ([]vm.Value, error) {
	// Fast path for arrays and Map/Set instances.
	if src.Kind == vm.KindStr {
		s, err := m.ToString(src)
		if err != nil {
			return nil, err
		}
		var items []vm.Value
		for _, r := range s {
			items = append(items, m.StrVal(string(r)))
		}
		return items, nil
	}
	if src.Kind != vm.KindObj {
		return nil, m.ThrowTypeError("value is not iterable")
	}
	o := m.Obj(src.Obj)
	if o == nil {
		return nil, m.ThrowTypeError("value is not iterable")
	}

	// Handle built-in array, set, map, and custom Symbol.iterator protocol.
	switch o.Kind {
	case vm.ObjArray:
		out := make([]vm.Value, len(o.Items))
		copy(out, o.Items)
		return out, nil
	case vm.ObjSet:
		var out []vm.Value
		pos := 0
		for {
			k, _, ok := o.Table.NextEntry(&pos)
			if !ok {
				return out, nil
			}
			out = append(out, k)
		}
	case vm.ObjMap:
		var out []vm.Value
		pos := 0
		for {
			k, v, ok := o.Table.NextEntry(&pos)
			if !ok {
				return out, nil
			}
			out = append(out, m.NewArray([]vm.Value{k, v}))
		}
	default:
		iterFn := m.GetObj(src.Obj, m.Atoms.Intern(vm.SymIteratorName))
		if !m.IsCallable(iterFn) {
			return nil, m.ThrowTypeError("value is not iterable")
		}
		iter, err := m.Invoke(iterFn, src, nil)
		if err != nil {
			return nil, err
		}
		return drainIterator(m, iter)
	}
}

func drainIterator(m *vm.VM, iter vm.Value) ([]vm.Value, error) {
	// Step iterator.next() until done is truthy.
	if iter.Kind != vm.KindObj {
		return nil, m.ThrowTypeError("iterator must be an object")
	}
	nextFn := m.GetObj(iter.Obj, m.Atoms.Intern("next"))
	if !m.IsCallable(nextFn) {
		return nil, m.ThrowTypeError("iterator.next is not a function")
	}
	var out []vm.Value
	doneKey := m.Atoms.Intern("done")
	valKey := m.Atoms.Intern("value")
	for {
		res, err := m.Invoke(nextFn, iter, nil)
		if err != nil {
			return nil, err
		}
		if res.Kind != vm.KindObj {
			return nil, m.ThrowTypeError("iterator result is not an object")
		}
		if m.Truthy(m.GetObj(res.Obj, doneKey)) {
			return out, nil
		}
		out = append(out, m.GetObj(res.Obj, valKey))
	}
}

func mapCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Enforce 'new' invocation and allocate empty Map.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor Map requires 'new'")
	}
	tbl := &vm.OrderedMap{}
	id := m.Alloc(vm.Obj{Proto: m.Realm.MapProto, Kind: vm.ObjMap, Table: tbl})
	src := vm.Arg(args, 0)
	if src.IsNullish() {
		return vm.ObjVal(id), nil
	}

	// Populate entries from iterable of [key, value] entry objects.
	items, err := collectIterable(m, src)
	if err != nil {
		return vm.Undef(), err
	}
	k0 := m.Atoms.Intern("0")
	k1 := m.Atoms.Intern("1")
	for _, entry := range items {
		if entry.Kind != vm.KindObj {
			return vm.Undef(), m.ThrowTypeError("new Map(...) expects [key, value] pairs as entry objects.")
		}
		var k, v vm.Value
		eo := m.Obj(entry.Obj)
		if eo.Kind == vm.ObjArray {
			if len(eo.Items) > 0 {
				k = eo.Items[0]
			}
			if len(eo.Items) > 1 {
				v = eo.Items[1]
			}
		} else {
			k = m.GetObj(entry.Obj, k0)
			v = m.GetObj(entry.Obj, k1)
		}
		tbl.Set(m.MapKey(k), k, v)
	}
	return vm.ObjVal(id), nil
}

func setCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Enforce 'new' invocation and allocate empty Set.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor Set requires 'new'")
	}
	tbl := &vm.OrderedMap{}
	id := m.Alloc(vm.Obj{Proto: m.Realm.SetProto, Kind: vm.ObjSet, Table: tbl})
	src := vm.Arg(args, 0)
	if src.IsNullish() {
		return vm.ObjVal(id), nil
	}

	// Populate values from iterable.
	items, err := collectIterable(m, src)
	if err != nil {
		return vm.Undef(), err
	}
	for _, item := range items {
		tbl.Set(m.MapKey(item), item, vm.Undef())
	}
	return vm.ObjVal(id), nil
}

func mapSize(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		_, tbl, err := requireTable(m, this, isSet, "size")
		if err != nil {
			return vm.Undef(), err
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
		return vm.Undef(), m.ThrowTypeError("Map.prototype.getOrInsertComputed expects a callback function")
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

func mapHas(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		_, tbl, err := requireTable(m, this, isSet, "has")
		if err != nil {
			return vm.Undef(), err
		}
		return vm.BoolVal(tbl.Has(m.MapKey(vm.Arg(args, 0)))), nil
	}
}

func mapDelete(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		_, tbl, err := requireTable(m, this, isSet, "delete")
		if err != nil {
			return vm.Undef(), err
		}
		return vm.BoolVal(tbl.Delete(m.MapKey(vm.Arg(args, 0)))), nil
	}
}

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

func mapForEach(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		// Validate receiver and callback before stepping through live entries.
		_, tbl, err := requireTable(m, this, isSet, "forEach")
		if err != nil {
			return vm.Undef(), err
		}
		cb := vm.Arg(args, 0)
		if !m.SupportedCallback(cb) {
			return vm.Undef(), m.ThrowTypeError("forEach expects a callback function")
		}
		thisArg := vm.Arg(args, 1)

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
			if _, err := m.Invoke(cb, thisArg, []vm.Value{v, k, this}); err != nil {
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
		MapIter: &vm.MapIterData{Target: id, Pos: 0, Kind: kind},
	})
	return vm.ObjVal(iterID), nil
}

func mapKeys(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	return makeMapIter(m, this, false, "keys", vm.IterKeys)
}

func mapValues(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		return makeMapIter(m, this, isSet, "values", vm.IterValues)
	}
}

func mapEntries(isSet bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		return makeMapIter(m, this, isSet, "entries", vm.IterEntries)
	}
}

func iterSelf(_ *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	return this, nil
}

func iterNext(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Dispatch between built-in Map/Set iterators and generator objects.
	if this.Kind != vm.KindObj {
		return vm.Undef(), m.ThrowTypeError("Iterator method called on incompatible receiver")
	}
	o := m.Obj(this.Obj)
	if o == nil {
		return vm.Undef(), m.ThrowTypeError("Iterator method called on incompatible receiver")
	}
	if o.Kind == vm.ObjGenerator {
		return genResume(m, this, 0, vm.Arg(args, 0))
	}
	if o.Kind != vm.ObjMapIter || o.MapIter == nil {
		return vm.Undef(), m.ThrowTypeError("Iterator method called on incompatible receiver")
	}

	// Advance Map/Set cursor and format yielded value by iterator kind.
	target := m.Obj(o.MapIter.Target)
	if target == nil || target.Table == nil {
		return m.IterResult(vm.Undef(), true), nil
	}
	k, v, ok := target.Table.NextEntry(&o.MapIter.Pos)
	if !ok {
		return m.IterResult(vm.Undef(), true), nil
	}
	if target.Kind == vm.ObjSet {
		v = k
	}
	switch o.MapIter.Kind {
	case vm.IterKeys:
		return m.IterResult(k, false), nil
	case vm.IterValues:
		return m.IterResult(v, false), nil
	default:
		return m.IterResult(m.NewArray([]vm.Value{k, v}), false), nil
	}
}

func genReturn(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return genResume(m, this, 1, vm.Arg(args, 0))
}

func genThrow(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	return genResume(m, this, 2, vm.Arg(args, 0))
}

func genResume(m *vm.VM, this vm.Value, mode uint8, arg vm.Value) (vm.Value, error) {
	// Validate generator receiver and guard against re-entrant execution.
	if this.Kind != vm.KindObj {
		return vm.Undef(), m.ThrowTypeError("Generator method called on incompatible receiver")
	}
	o := m.Obj(this.Obj)
	if o == nil || o.Kind != vm.ObjGenerator || o.HostGen == nil {
		return vm.Undef(), m.ThrowTypeError("Generator method called on incompatible receiver")
	}
	if o.HostGen.State == vm.GenExecuting {
		return vm.Undef(), m.ThrowTypeError("Generator is already running")
	}

	// Handle completed or pre-start return/throw transitions.
	if o.HostGen.State == vm.GenCompleted || (o.HostGen.State == vm.GenSuspendedStart && mode != 0) {
		o.HostGen.State = vm.GenCompleted
		if mode == 2 {
			return vm.Undef(), &vm.RuntimeError{Val: arg, Msg: "generator threw"}
		}
		if mode == 1 {
			return m.IterResult(arg, true), nil
		}
		return m.IterResult(vm.Undef(), true), nil
	}

	// Execute generator step and update state based on completion or error.
	o.HostGen.State = vm.GenExecuting
	val, done, err := o.HostGen.Step(m, mode, arg)
	if err != nil {
		o.HostGen.State = vm.GenCompleted
		return vm.Undef(), err
	}
	if done {
		o.HostGen.State = vm.GenCompleted
	} else {
		o.HostGen.State = vm.GenSuspendedYield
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
	if _, err := m.Invoke(executor, vm.Undef(), []vm.Value{res, rej}); err != nil {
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
		err := m.TypeError(fmt.Sprintf("Promise.try expects a function, received %s.", m.TypeOf(f)))
		m.Reject(p, err)
		return vm.ObjVal(p), nil
	}

	// Invoke f synchronously with remaining arguments and settle p with result or error.
	var rest []vm.Value
	if len(args) > 1 {
		rest = args[1:]
	}
	val, err := m.Invoke(f, vm.Undef(), rest)
	if err != nil {
		m.Reject(p, m.ErrorValue(err))
	} else {
		m.ResolveWith(p, val)
	}
	return vm.ObjVal(p), nil
}

var combinatorNames = [4]string{"all", "allSettled", "any", "race"}

func promiseCombinator(kind vm.CombKind) vm.HostFn {
	return func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		// Collect iterable items, returning a rejected promise on iteration failure.
		items, err := collectIterable(m, vm.Arg(args, 0))
		if err != nil {
			p := m.NewPromise()
			e := m.TypeError(fmt.Sprintf("Promise.%s expects a synchronous iterable, received %s.", combinatorNames[kind], m.TypeOf(vm.Arg(args, 0))))
			m.Reject(p, e)
			return vm.ObjVal(p), nil
		}
		return combinePromises(m, kind, items), nil
	}
}

func combinePromises(m *vm.VM, kind vm.CombKind, items []vm.Value) vm.Value {
	// Handle empty input lists according to each combinator's specification.
	out := m.NewPromise()
	if len(items) == 0 {
		switch kind {
		case vm.CombAll, vm.CombAllSettled:
			m.Fulfill(out, m.NewArray(nil))
		case vm.CombAny:
			m.Reject(out, m.ErrorValue(m.NewError(m.Realm.ErrorProto, "AggregateError", "All promises were rejected")))
		case vm.CombRace:
			// Promise.race([]) remains forever pending.
		}
		return vm.ObjVal(out)
	}

	// Attach settlement reactions to each resolved input promise.
	results := make([]vm.Value, len(items))
	remaining := len(items)
	for idx, raw := range items {
		i := idx
		p := m.PromiseResolve(raw)
		onFul := m.NativeFunction("", 1, func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
			val := vm.Arg(args, 0)
			switch kind {
			case vm.CombAll:
				results[i] = val
				remaining--
				if remaining == 0 {
					m.Fulfill(out, m.NewArray(results))
				}
			case vm.CombAllSettled:
				o := m.NewPlain()
				m.Define(o, m.Atoms.Intern("status"), m.StaticStr("fulfilled"))
				m.Define(o, m.Atoms.Intern("value"), val)
				results[i] = vm.ObjVal(o)
				remaining--
				if remaining == 0 {
					m.Fulfill(out, m.NewArray(results))
				}
			case vm.CombAny, vm.CombRace:
				m.Fulfill(out, val)
			}
			return vm.Undef(), nil
		}, vm.Undef())
		onRej := m.NativeFunction("", 1, func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
			reason := vm.Arg(args, 0)
			switch kind {
			case vm.CombAll, vm.CombRace:
				m.Reject(out, reason)
			case vm.CombAllSettled:
				o := m.NewPlain()
				m.Define(o, m.Atoms.Intern("status"), m.StaticStr("rejected"))
				m.Define(o, m.Atoms.Intern("reason"), reason)
				results[i] = vm.ObjVal(o)
				remaining--
				if remaining == 0 {
					m.Fulfill(out, m.NewArray(results))
				}
			case vm.CombAny:
				results[i] = reason
				remaining--
				if remaining == 0 {
					errObj := m.NewError(m.Realm.ErrorProto, "AggregateError", "All promises were rejected")
					errVal := m.ErrorValue(errObj)
					m.Define(errVal.Obj, m.Atoms.Intern("errors"), m.NewArray(results))
					m.Reject(out, errVal)
				}
			}
			return vm.Undef(), nil
		}, vm.Undef())
		m.PerformThen(p, vm.Reaction{OnFul: onFul, OnRej: onRej, Derived: m.NewPromise()})
	}
	return vm.ObjVal(out)
}

func requirePromise(m *vm.VM, this vm.Value, method string) (vm.ID, error) {
	if this.Kind == vm.KindObj {
		if o := m.Obj(this.Obj); o != nil && o.Kind == vm.ObjPromise {
			return this.Obj, nil
		}
	}
	return 0, m.ThrowTypeError(fmt.Sprintf("Promise.prototype.%s called on incompatible receiver", method))
}

func reactionHandler(m *vm.VM, f vm.Value, method string) (vm.Value, error) {
	// Admit supported callbacks, ignore non-functions, and reject unsupported callables.
	if m.SupportedCallback(f) {
		return f, nil
	}
	if m.TypeOf(f) == "function" {
		return vm.Undef(), m.ThrowTypeError(fmt.Sprintf(
			"Promise.prototype.%s cannot use this callable as a handler; "+
				"wrap it in an arrow function, e.g. (value) => fn(value).", method))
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
		m.PerformThen(p, vm.Reaction{Kind: vm.ReactionFinally, Cleanup: cleanup, Derived: derived})
	} else {
		m.PerformThen(p, vm.Reaction{Kind: vm.ReactionResolve, Target: derived})
	}
	return vm.ObjVal(derived), nil
}
