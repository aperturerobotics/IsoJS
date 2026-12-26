package object

import (
	"slices"
	"strconv"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

// live.go installs Object, its static methods and Object.prototype's methods
// on the live VM (package vm), ported from psychoscript's builtins/object.rs
// and the Object.groupBy and Object.fromEntries of builtins/sets.rs. The rest
// of this package still targets builtins/rt.

// Install installs the Object constructor, its statics and the methods of
// Object.prototype on v, in psychoscript's order.
func Install(v *jsvm.Vm) {
	// Install the constructor and its statics.
	op := v.Realm.ObjectProto
	ctor := v.Ctor("Object", 1, liveObjectCtor, op, jsvm.UndefValue())
	v.Methods(ctor.Obj(), []jsvm.MethodSpec{
		{Name: "keys", Length: 1, Fn: liveKeys, BorrowsArgs: true},
		{Name: "values", Length: 1, Fn: liveValues, BorrowsArgs: true},
		{Name: "entries", Length: 1, Fn: liveEntries, BorrowsArgs: true},
		{Name: "hasOwn", Length: 2, Fn: liveHasOwn, BorrowsArgs: true, Fast: liveHasOwnFast},
		{Name: "is", Length: 2, Fn: liveIs, BorrowsArgs: true, Fast: liveIsFast},
		{Name: "assign", Length: 2, Fn: liveAssign, BorrowsArgs: true},
		{Name: "freeze", Length: 1, Fn: setFlags(jsvm.FlagFrozen | jsvm.FlagSealed | jsvm.FlagNonExtensible), BorrowsArgs: true},
		{Name: "seal", Length: 1, Fn: setFlags(jsvm.FlagSealed | jsvm.FlagNonExtensible), BorrowsArgs: true},
		{Name: "preventExtensions", Length: 1, Fn: setFlags(jsvm.FlagNonExtensible), BorrowsArgs: true},
		{Name: "isFrozen", Length: 1, Fn: hasFlags(jsvm.FlagFrozen), BorrowsArgs: true, Fast: liveIsFrozenFast},
		{Name: "isSealed", Length: 1, Fn: hasFlags(jsvm.FlagSealed), BorrowsArgs: true, Fast: liveIsSealedFast},
		{Name: "isExtensible", Length: 1, Fn: liveIsExtensible, BorrowsArgs: true, Fast: liveIsExtensibleFast},
		{Name: "getPrototypeOf", Length: 1, Fn: liveGetPrototypeOf, BorrowsArgs: true, Fast: liveGetPrototypeOfFast},
		{Name: "create", Length: 2, Fn: liveCreate, BorrowsArgs: true},
		{Name: "defineProperty", Length: 3, Fn: liveDefineProperty, BorrowsArgs: true},
		{Name: "defineProperties", Length: 2, Fn: liveDefineProperties, BorrowsArgs: true},
		{Name: "getOwnPropertyDescriptor", Length: 2, Fn: liveGetOwnPropertyDescriptor, BorrowsArgs: true},
		{Name: "getOwnPropertyDescriptors", Length: 1, Fn: liveGetOwnPropertyDescriptors, BorrowsArgs: true},
		{Name: "getOwnPropertySymbols", Length: 1, Fn: liveGetOwnPropertySymbols, BorrowsArgs: true},
		{Name: "getOwnPropertyNames", Length: 1, Fn: liveGetOwnPropertyNames, BorrowsArgs: true},
		{Name: "groupBy", Length: 2, Fn: liveGroupBy, BorrowsArgs: true},
		{Name: "fromEntries", Length: 1, Fn: liveFromEntries, BorrowsArgs: true},
	})

	// Record the built-in entries, whose for-of loop over a data object
	// steps without making the pairs (OpJumpIfEntries).
	if f := v.GetObj(ctor.Obj(), v.Atoms.Intern("entries")); f.Kind == jsvm.KindObj {
		v.Realm.ObjectEntries = f.Obj()
	}
	v.Methods(op, []jsvm.MethodSpec{
		{Name: "hasOwnProperty", Length: 1, Fn: liveHasOwnProperty, BorrowsArgs: true, Fast: liveHasOwnPropertyFast},
		{Name: "isPrototypeOf", Length: 1, Fn: liveIsPrototypeOf, BorrowsArgs: true},
		{Name: "propertyIsEnumerable", Length: 1, Fn: livePropertyIsEnumerable, BorrowsArgs: true},
		{Name: "toString", Length: 0, Fn: liveProtoToString, BorrowsArgs: true},
		{Name: "toLocaleString", Length: 0, Fn: liveProtoToLocaleString, BorrowsArgs: true},
		{Name: "valueOf", Length: 0, Fn: liveProtoValueOf, BorrowsArgs: true},
	})
}

// liveObjectCtor is Object(value): a new object for null or undefined, the
// object itself, and a TypeError for a primitive, which has a wrapper object
// only in standard JavaScript.
// A host namespace is refused as one too, named by the host's typeof
// "object" as psychoscript names it (builtins/object.rs 194-199).
func liveObjectCtor(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	x := jsvm.Arg(args, 0)
	t := ""
	switch x.Kind {
	case jsvm.KindUndef, jsvm.KindUninit, jsvm.KindNull:
		return jsvm.ObjValue(v.NewObject()), nil
	case jsvm.KindObj:
		if o := v.Obj(x.Obj()); o == nil || o.Kind != jsvm.ObjNamespace {
			return x, nil
		}
		t = "object"
	default:
		if v.Standard() {
			return v.Wrap(x), nil
		}
		t = v.TypeOf(x)
	}
	return jsvm.UndefValue(), v.ThrowTypeError("Object(" + t + ") wrapper objects are not supported; use the primitive value directly.")
}

// isPromise reports whether val is a promise object.
func isPromise(v *jsvm.Vm, val jsvm.Value) bool {
	return val.Kind == jsvm.KindObj && v.Heap.Get(val.Obj()).Kind == jsvm.ObjPromise
}

// enumerableSource rejects the values the enumerating statics cannot read:
// null, undefined and an un-awaited promise. label names the caller.
func enumerableSource(v *jsvm.Vm, label string, val jsvm.Value) error {
	switch {
	case val.Kind == jsvm.KindNull:
		return v.ThrowTypeError(label + " cannot convert null to an object.")
	case val.Kind == jsvm.KindUndef || val.Kind == jsvm.KindUninit:
		return v.ThrowTypeError(label + " cannot convert undefined to an object.")
	case isPromise(v, val):
		return v.Throw(v.InvalidData(label + " received an un-awaited Promise; await it before inspecting the result."))
	case v.IsNamespace(val):
		return v.Throw(v.NamespaceNotData(label, val.Obj()))
	}
	return nil
}

// ownEntries returns the enumerable own string-keyed entries of val in key
// order, running getters in turn. A key that an earlier getter deleted or made
// non-enumerable is skipped. A string's entries are its UTF-16 units, and any
// other primitive has none. The entries are appended to keys and vals, so a
// caller that passes lists on its stack builds a short result without
// allocating.
func ownEntries(v *jsvm.Vm, val jsvm.Value, keys []jsvm.Atom, vals []jsvm.Value) ([]jsvm.Atom, []jsvm.Value, error) {
	// A string reads as the array of its units.
	if val.Kind == jsvm.KindStr {
		id := val.Str()
		if text, ok := v.Atoms.ASCIIText(id); ok {
			keys, vals = slices.Grow(keys, len(text)), slices.Grow(vals, len(text))
			for i := range len(text) {
				key, found := v.Atoms.LookupIndex(i)
				if !found {
					key = v.Atoms.Intern(strconv.Itoa(i))
				}
				keys, vals = append(keys, key), append(vals, v.CharStr(uint16(text[i])))
			}
			return keys, vals, nil
		}
		units := v.Atoms.Units(id)
		keys, vals = slices.Grow(keys, len(units)), slices.Grow(vals, len(units))
		for i, u := range units {
			key, found := v.Atoms.LookupIndex(i)
			if !found {
				key = v.Atoms.Intern(strconv.Itoa(i))
			}
			keys, vals = append(keys, key), append(vals, v.CharStr(u))
		}
		return keys, vals, nil
	}
	if val.Kind != jsvm.KindObj {
		return nil, nil, nil
	}

	// An ordinary object of data properties reads in one pass over its
	// table. Any other object's keys are listed once, then each is checked
	// as it is reached, since a getter may delete or hide a later one; the
	// lists take room for every key at once.
	if keys, vals, ok := v.AppendDataEntries(keys, vals, val.Obj()); ok {
		return keys, vals, nil
	}
	var buf [16]jsvm.Atom
	own, err := v.ListKeys(buf[:0], val.Obj(), false)
	if err != nil {
		return nil, nil, err
	}
	keys, vals = slices.Grow(keys, len(own)), slices.Grow(vals, len(own))
	for _, k := range own {
		if s, ok, err := v.SlotFor(val.Obj(), k); err != nil {
			return nil, nil, err
		} else if !ok || !s.Enumerable {
			continue
		}
		x, err := v.Get(val.Obj(), k)
		if err != nil {
			return nil, nil, err
		}
		keys, vals = append(keys, k), append(vals, x)
	}
	return keys, vals, nil
}

// liveKeys is Object.keys.
func liveKeys(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// An object lists its keys without reading any value.
	x := jsvm.Arg(args, 0)
	if v.IsNamespace(x) {
		return namespaceNames(v, x.Obj())
	}
	if x.Kind == jsvm.KindObj && !isPromise(v, x) {
		var buf [16]jsvm.Atom
		keys, err := v.ListKeys(buf[:0], x.Obj(), false)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		return keyArray(v, keys), nil
	}

	// Anything else reads as an object first.
	if err := enumerableSource(v, "Object.keys(...)", x); err != nil {
		return jsvm.UndefValue(), err
	}
	keys, _, err := ownEntries(v, x, nil, nil)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	return keyArray(v, keys), nil
}

// shortList is the longest list of keys and values Object.values and
// Object.entries collect on the stack before building their result.
const shortList = 16

// keyArray returns an array of keys as strings, built in place in storage
// NewItems carves.
func keyArray(v *jsvm.Vm, keys []jsvm.Atom) jsvm.Value {
	out := v.NewItems(len(keys))
	for i, k := range keys {
		out[i] = v.AtomVal(k)
	}
	return v.NewArray(out)
}

// liveValues is Object.values.
func liveValues(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Reject null and undefined, then collect the enumerable own values,
	// whose getters run as psychoscript's entries_by_frame runs them, in
	// lists on the stack that the result copies.
	v.ProgramReads()
	x := jsvm.Arg(args, 0)
	if err := enumerableSource(v, "Object.values(...)", x); err != nil {
		return jsvm.UndefValue(), err
	}
	var kb [shortList]jsvm.Atom
	var vb [shortList]jsvm.Value
	_, vals, err := ownEntries(v, x, kb[:0], vb[:0])
	if err != nil {
		return jsvm.UndefValue(), err
	}
	return jsvm.ObjValue(v.NewArrayCopy(vals)), nil
}

// liveEntries is Object.entries.
func liveEntries(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Reject null and undefined, then pair each enumerable own key with its
	// value, the getters run as psychoscript's entries_by_frame runs them.
	v.ProgramReads()
	x := jsvm.Arg(args, 0)
	if err := enumerableSource(v, "Object.entries(...)", x); err != nil {
		return jsvm.UndefValue(), err
	}
	var kb [shortList]jsvm.Atom
	var vb [shortList]jsvm.Value
	keys, vals, err := ownEntries(v, x, kb[:0], vb[:0])
	if err != nil {
		return jsvm.UndefValue(), err
	}

	// Pair each key with its value in the result's carved storage, as
	// keyArray fills its own.
	out := v.NewItems(len(keys))
	for i, k := range keys {
		out[i] = jsvm.ObjValue(v.NewPair(v.AtomVal(k), vals[i]))
	}
	return v.NewArray(out), nil
}

// liveAssign is Object.assign: every enumerable own property of each source,
// string keys then symbols, read and then written to the target, so getters
// and setters run in key order.
func liveAssign(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// The target must be an object, and every source must be readable; the
	// getters run as psychoscript's copy_by_frame runs them.
	v.ProgramReads()
	target := jsvm.Arg(args, 0)
	if target.Kind != jsvm.KindObj || v.IsNamespace(target) {
		return jsvm.UndefValue(), v.ThrowTypeError("Object.assign expects a data object or array target, received " + v.DescribeValue(target) + ".")
	}
	var sources []jsvm.Value
	if len(args) > 1 {
		sources = args[1:]
	}
	for _, src := range sources {
		if src.Kind == jsvm.KindNull || src.Kind == jsvm.KindUndef {
			continue
		}
		if err := enumerableSource(v, "Object.assign(...)", src); err != nil {
			return jsvm.UndefValue(), err
		}
	}

	// Copy each source in turn. With a program getter on a source or a
	// setter on the target's chain, or a Proxy on either side, the copy is a
	// member write per key, checked as one; otherwise each value is checked
	// as Object.assign's.
	// A copy that runs program code takes its own sources first, since
	// that code reuses the borrowed arguments' stack.
	calling := v.AccessorsOnChain(target.Obj())
	for _, src := range sources {
		calling = calling || isProxy(v, src) || (src.Kind == jsvm.KindObj && v.HasOwnAccessor(src.Obj()))
	}
	if calling {
		sources = v.OwnArgs(sources)
	}
	for _, src := range sources {
		if err := assignFrom(v, target.Obj(), src, calling); err != nil {
			return jsvm.UndefValue(), err
		}
	}
	return target, nil
}

// assignFrom copies the enumerable own properties of src onto object t;
// calling says the copy runs program accessors.
func assignFrom(v *jsvm.Vm, t jsvm.Id, src jsvm.Value, calling bool) error {
	// A string copies its units; other primitives have nothing to copy.
	if src.Kind != jsvm.KindObj {
		keys, vals, err := ownEntries(v, src, nil, nil)
		if err != nil {
			return err
		}
		for i, k := range keys {
			if err := v.SetProp(t, k, vals[i]); err != nil {
				return err
			}
		}
		return nil
	}

	// Without accessors a promise target takes the fields as they are,
	// defined rather than set, as psychoscript's assign_sources does; any
	// other target takes a plain data source in one pass over its table.
	define := !calling && v.Heap.Get(t).Kind == jsvm.ObjPromise
	if !calling && !define {
		if done, err := v.AssignRecord(t, src.Obj(), "Object.assign result"); done {
			return err
		}
	}

	// Any other object copies string keys, then symbols, each checked as
	// reached.
	keys, err := v.ListKeys(nil, src.Obj(), true)
	if err != nil {
		return err
	}
	for _, k := range keys {
		s, ok, err := v.SlotFor(src.Obj(), k)
		if err != nil {
			return err
		}
		if !ok || !s.Enumerable {
			continue
		}
		x, err := v.Get(src.Obj(), k)
		if err != nil {
			return err
		}
		var check error
		if calling {
			check = v.CheckAssignment(t, k, x)
		} else {
			check = v.RejectCircular(t, x, "Object.assign result")
		}
		if check != nil {
			return check
		}
		if define {
			v.Define(t, k, x)
			continue
		}
		if err := v.SetProp(t, k, x); err != nil {
			return err
		}
	}
	return nil
}

// liveHasOwn is Object.hasOwn.
func liveHasOwn(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Reject null and undefined, then look the converted key up as an own property.
	o := jsvm.Arg(args, 0)
	if err := enumerableSource(v, "Object.hasOwn(...)", o); err != nil {
		return jsvm.UndefValue(), err
	}
	return ownCheck(v, jsvm.Arg(args, 1), func(k jsvm.Atom) (bool, error) {
		return liveHasOwnKey(v, o, k)
	})
}

// liveHasOwnFast answers Object.hasOwn on an object and a string or symbol
// key; see ownFast. A promise declines, so liveHasOwn throws
// enumerableSource's error for it.
func liveHasOwnFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	o := jsvm.Arg(args, 0)
	if isPromise(v, o) {
		return false
	}
	return ownFast(v, o, jsvm.Arg(args, 1), out)
}

// liveHasOwnPropertyFast answers Object.prototype.hasOwnProperty on an
// object receiver and a string or symbol key; see ownFast.
func liveHasOwnPropertyFast(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	return ownFast(v, this, jsvm.Arg(args, 0), out)
}

// ownFast writes whether object o has the own property key to out, as
// ownCheck and liveHasOwnKey would. It declines a primitive o, a namespace,
// which both host functions reject, a Proxy, whose trap may run, and any key that is not a string or
// symbol, since only those keys convert without calling JavaScript or
// throwing; the host function answers the rest.
func ownFast(v *jsvm.Vm, o, key jsvm.Value, out *jsvm.Value) bool {
	// Check the kinds before converting, so a decline changes nothing.
	if o.Kind != jsvm.KindObj || v.IsNamespace(o) || isProxy(v, o) || key.Kind != jsvm.KindStr && key.Kind != jsvm.KindSym {
		return false
	}
	k, err := v.KeyOf(key)
	if err != nil {
		return false
	}
	*out = jsvm.BoolValue(v.HasOwn(o.Obj(), k))
	return true
}

// ownCheck converts key to a property key as psychoscript's own_check: the
// key is its one list of conversions, with the string hint, then check
// answers for the key.
func ownCheck(v *jsvm.Vm, key jsvm.Value, check func(jsvm.Atom) (bool, error)) (jsvm.Value, error) {
	return v.WithPrimitive(jsvm.HintString, key, false, func(p jsvm.Value) (jsvm.Value, error) {
		// Convert the key, then answer.
		k, err := v.KeyOf(p)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		ok, err := check(k)
		return jsvm.BoolValue(ok), err
	})
}

// liveHasOwnKey reports whether val has own property k, a string as the array
// of its units.
func liveHasOwnKey(v *jsvm.Vm, val jsvm.Value, k jsvm.Atom) (bool, error) {
	if val.Kind == jsvm.KindObj {
		_, ok, err := v.SlotFor(val.Obj(), k)
		return ok, err
	}
	_, ok := primitiveSlot(v, val, k)
	return ok, nil
}

// liveIs is Object.is (SameValue).
func liveIs(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	return jsvm.BoolValue(v.SameValue(jsvm.Arg(args, 0), jsvm.Arg(args, 1))), nil
}

// liveIsFast is Object.is's FastFn; SameValue neither calls JavaScript nor
// throws, so it answers every call.
func liveIsFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	*out = jsvm.BoolValue(v.SameValue(jsvm.Arg(args, 0), jsvm.Arg(args, 1)))
	return true
}

// setFlags returns freeze, seal or preventExtensions, which set the flags of
// the object; readers fold them into the attributes (see vm.OwnSlot). A Proxy
// goes through its traps.
//
//go:noinline
func setFlags(flags jsvm.ObjFlags) jsvm.HostFn {
	return func(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		x := jsvm.Arg(args, 0)
		if isProxy(v, x) {
			return x, restrictProxy(v, x.Obj(), flags)
		}
		if x.Kind == jsvm.KindObj {
			v.Heap.Get(x.Obj()).Flags |= flags
		}
		return x, nil
	}
}

// restrictProxy is SetIntegrityLevel and preventExtensions for object id at the
// end of a chain of Proxies, with flags as setFlags takes them. A Proxy
// without a trap that would see the steps passes them to its target whole.
func restrictProxy(v *jsvm.Vm, id jsvm.Id, flags jsvm.ObjFlags) error {
	// Any other object takes the flags.
	pd := v.Heap.Get(id).Proxy()
	if pd == nil {
		v.Heap.Get(id).Flags |= flags
		return nil
	}
	if !v.TrapsIntegrity(pd) {
		return restrictProxy(v, pd.Target, flags)
	}

	// Stop the Proxy gaining properties.
	ok, err := v.PreventFor(id)
	if err != nil {
		return err
	}
	if !ok {
		return v.ThrowTypeError("'preventExtensions' on proxy: trap returned falsish")
	}
	if flags&jsvm.FlagSealed == 0 {
		return nil
	}

	// Fix each property it lists.
	keys, err := v.ListKeys(nil, id, true)
	if err != nil {
		return err
	}
	for _, k := range keys {
		d := jsvm.Descriptor{HasConfigurable: true}
		if flags&jsvm.FlagFrozen != 0 {
			s, ok, err := v.SlotFor(id, k)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			d.HasWritable = !s.Accessor
		}
		if err := v.DefineOwnProperty(id, k, d); err != nil {
			return err
		}
	}
	return nil
}

// hasFlags returns isFrozen or isSealed: true for a primitive, for an object
// with the flag set, and for a non-extensible object whose own properties
// all look as freeze or seal would leave them.
//
//go:noinline
func hasFlags(flag jsvm.ObjFlags) jsvm.HostFn {
	return func(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		// A primitive is frozen and sealed; an object with the flag is too.
		x := jsvm.Arg(args, 0)
		if x.Kind != jsvm.KindObj || v.Heap.Get(x.Obj()).Flags&flag != 0 {
			return jsvm.BoolValue(true), nil
		}
		if ext, err := v.ExtensibleFor(x.Obj()); err != nil || ext {
			return jsvm.BoolValue(false), err
		}

		// Otherwise every own property must already be fixed.
		keys, err := v.ListKeys(nil, x.Obj(), true)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		for _, k := range keys {
			s, ok, err := v.ExposeSlotFor(x.Obj(), k)
			if err != nil {
				return jsvm.UndefValue(), err
			}
			if !ok {
				continue
			}
			if s.Configurable || (flag == jsvm.FlagFrozen && s.Writable && !s.Accessor) {
				return jsvm.BoolValue(false), nil
			}
		}
		return jsvm.BoolValue(true), nil
	}
}

// liveIsFrozenFast is Object.isFrozen's FastFn; see hasFlagsFast.
func liveIsFrozenFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	return hasFlagsFast(v, args, out, jsvm.FlagFrozen)
}

// liveIsSealedFast is Object.isSealed's FastFn; see hasFlagsFast.
func liveIsSealedFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	return hasFlagsFast(v, args, out, jsvm.FlagSealed)
}

// hasFlagsFast answers isFrozen or isSealed from the flags alone: a primitive
// or an object with the flag reports true, and an extensible object false. A
// Proxy, or a non extensible object without the flag, declines to the host
// function, which walks its own properties. The two FastFns pass the flag as a constant
// rather than capture it in a closure.
func hasFlagsFast(v *jsvm.Vm, args []jsvm.Value, out *jsvm.Value, flag jsvm.ObjFlags) bool {
	// A primitive is frozen and sealed.
	x := jsvm.Arg(args, 0)
	if x.Kind != jsvm.KindObj {
		*out = jsvm.BoolValue(true)
		return true
	}
	if isProxy(v, x) {
		return false
	}

	// The flag answers true, and extensibility answers false; the rest
	// needs the property walk.
	f := v.Heap.Get(x.Obj()).Flags
	if f&flag == 0 && f&jsvm.FlagNonExtensible != 0 {
		return false
	}
	*out = jsvm.BoolValue(f&flag != 0)
	return true
}

// liveIsExtensible is Object.isExtensible; a primitive is not extensible.
func liveIsExtensible(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	var out jsvm.Value
	if liveIsExtensibleFast(v, this, args, &out) {
		return out, nil
	}
	ext, err := v.ExtensibleFor(jsvm.Arg(args, 0).Obj())
	return jsvm.BoolValue(ext), err
}

// liveIsExtensibleFast is Object.isExtensible's FastFn; it reads only the
// flags, so it answers for anything but a Proxy, whose trap may throw.
func liveIsExtensibleFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	x := jsvm.Arg(args, 0)
	if isProxy(v, x) {
		return false
	}
	*out = jsvm.BoolValue(x.Kind == jsvm.KindObj && v.Heap.Get(x.Obj()).Flags&jsvm.FlagNonExtensible == 0)
	return true
}

// liveGetPrototypeOfFast is Object.getPrototypeOf's FastFn for an object
// that is not a namespace or a Proxy; those and a primitive decline to the
// host function, which may throw.
func liveGetPrototypeOfFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	x := jsvm.Arg(args, 0)
	if x.Kind != jsvm.KindObj || v.IsNamespace(x) || isProxy(v, x) {
		return false
	}
	*out = protoValue(v.Heap.Get(x.Obj()).Proto)
	return true
}

// liveGetPrototypeOf is Object.getPrototypeOf; a primitive reports its
// kind's prototype.
func liveGetPrototypeOf(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// An object answers as the FastFn has it.
	var out jsvm.Value
	if liveGetPrototypeOfFast(v, this, args, &out) {
		return out, nil
	}
	x := jsvm.Arg(args, 0)
	if isProxy(v, x) {
		p, err := v.ProtoFor(x.Obj())
		return protoValue(p), err
	}
	if p := v.ProtoOf(x); p != jsvm.NoID {
		return jsvm.ObjValue(p), nil
	}
	return jsvm.UndefValue(), v.ThrowTypeError("Object.getPrototypeOf cannot convert " + v.DescribeValue(x) + " to an object.")
}

// protoValue is prototype p as a value: null for none.
func protoValue(p jsvm.Id) jsvm.Value {
	if p == jsvm.NoID {
		return jsvm.NullValue()
	}
	return jsvm.ObjValue(p)
}

// liveCreate is Object.create.
func liveCreate(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// The prototype is an object, but not a namespace, or null.
	proto := jsvm.NoID
	switch p := jsvm.Arg(args, 0); {
	case p.Kind == jsvm.KindObj && !v.IsNamespace(p):
		proto = p.Obj()
	case p.Kind == jsvm.KindNull:
	default:
		return jsvm.UndefValue(), v.ThrowTypeError("Object prototype may only be an Object or null.")
	}

	// Optional property descriptors define the new object's properties.
	id := v.Plain(proto)
	if props := jsvm.Arg(args, 1); props.Kind != jsvm.KindUndef {
		if err := defineProperties(v, id, props); err != nil {
			return jsvm.UndefValue(), err
		}
	}
	return jsvm.ObjValue(id), nil
}

// requireTarget returns the object Object.defineProperty or defineProperties
// defines on.
func requireTarget(v *jsvm.Vm, x jsvm.Value, name string) (jsvm.Id, error) {
	if x.Kind != jsvm.KindObj || v.IsNamespace(x) {
		return jsvm.NoID, v.ThrowTypeError("Object." + name + " called on non-object")
	}
	return x.Obj(), nil
}

// defineProperties is ObjectDefineProperties: every descriptor is read, with
// its getters, before the first one is defined.
func defineProperties(v *jsvm.Vm, id jsvm.Id, props jsvm.Value) error {
	// Read the descriptors from props' enumerable own properties.
	var keys []jsvm.Atom
	var descs []jsvm.Descriptor
	switch props.Kind {
	case jsvm.KindUndef, jsvm.KindUninit, jsvm.KindNull:
		name := "undefined"
		if props.Kind == jsvm.KindNull {
			name = "null"
		}
		return v.ThrowTypeError("Cannot convert " + name + " to object")
	case jsvm.KindObj:
		listed, err := v.ListKeys(nil, props.Obj(), true)
		if err != nil {
			return err
		}
		for _, k := range listed {
			if s, ok, err := ownSlotOf(v, props, k); err != nil {
				return err
			} else if !ok || !s.Enumerable {
				continue
			}
			dv, err := v.Get(props.Obj(), k)
			if err != nil {
				return err
			}
			d, err := v.ToDescriptor(dv)
			if err != nil {
				return err
			}
			keys, descs = append(keys, k), append(descs, d)
		}
	case jsvm.KindStr:
		ks, vals, err := ownEntries(v, props, nil, nil)
		if err != nil {
			return err
		}
		for i, k := range ks {
			d, err := v.ToDescriptor(vals[i])
			if err != nil {
				return err
			}
			keys, descs = append(keys, k), append(descs, d)
		}
	}

	// Then define them in order.
	for i, k := range keys {
		if err := v.DefineOwnProperty(id, k, descs[i]); err != nil {
			return err
		}
	}
	return nil
}

// liveDefineProperty is Object.defineProperty.
func liveDefineProperty(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// The target must be an object. The attributes are read before the
	// key's conversion, which may run program code over the borrowed
	// arguments.
	attrs := jsvm.Arg(args, 2)
	id, err := requireTarget(v, jsvm.Arg(args, 0), "defineProperty")
	if err != nil {
		return jsvm.UndefValue(), err
	}

	// Convert the key, then the attributes to a descriptor object.
	k, err := v.KeyOf(jsvm.Arg(args, 1))
	if err != nil {
		return jsvm.UndefValue(), err
	}
	d, err := v.ToDescriptor(attrs)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	if err := v.DefineOwnProperty(id, k, d); err != nil {
		return jsvm.UndefValue(), err
	}
	return jsvm.ObjValue(id), nil
}

// liveDefineProperties is Object.defineProperties.
func liveDefineProperties(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	id, err := requireTarget(v, jsvm.Arg(args, 0), "defineProperties")
	if err != nil {
		return jsvm.UndefValue(), err
	}
	if err := defineProperties(v, id, jsvm.Arg(args, 1)); err != nil {
		return jsvm.UndefValue(), err
	}
	return jsvm.ObjValue(id), nil
}

// requireCoercible is RequireObjectCoercible for the descriptor readers,
// which also refuse a namespace of host functions as psychoscript's
// require_coercible does.
func requireCoercible(v *jsvm.Vm, x jsvm.Value, name string) error {
	switch {
	case x.Kind == jsvm.KindNull:
		return v.ThrowTypeError("Object." + name + " cannot convert null to an object.")
	case x.Kind == jsvm.KindUndef, x.Kind == jsvm.KindUninit:
		return v.ThrowTypeError("Object." + name + " cannot convert undefined to an object.")
	case v.IsNamespace(x):
		return v.ThrowTypeError("Object." + name + " cannot read " + v.NamespaceRoot(x.Obj()) + ": it is a namespace of host functions, not an object.")
	}
	return nil
}

// primitiveSlot returns own property k of a primitive after ToObject, which
// only a string has: its read-only units and length.
func primitiveSlot(v *jsvm.Vm, x jsvm.Value, k jsvm.Atom) (jsvm.OwnSlot, bool) {
	// Only a string has own properties.
	if x.Kind != jsvm.KindStr {
		return jsvm.OwnSlot{}, false
	}
	return v.StringSlot(x.Str(), k)
}

// ownPropertyKeys lists x's own keys, a string's being its indexes and length.
func ownPropertyKeys(v *jsvm.Vm, x jsvm.Value) ([]jsvm.Atom, error) {
	// An object lists its own keys.
	if x.Kind == jsvm.KindObj {
		return v.ListKeys(nil, x.Obj(), true)
	}
	if x.Kind != jsvm.KindStr {
		return nil, nil
	}

	// A string has its indexes, then length.
	keys, err := v.AppendUnitKeys(nil, x.Str())
	return append(keys, v.Names.Length), err
}

// ownSlotOf returns own property k of x, object or primitive. Only a Proxy's
// trap throws.
func ownSlotOf(v *jsvm.Vm, x jsvm.Value, k jsvm.Atom) (jsvm.OwnSlot, bool, error) {
	// An object exposes its accessors' halves.
	if x.Kind == jsvm.KindObj {
		return v.ExposeSlotFor(x.Obj(), k)
	}
	s, ok := primitiveSlot(v, x, k)
	return s, ok, nil
}

// isProxy reports whether x is a Proxy.
func isProxy(v *jsvm.Vm, x jsvm.Value) bool {
	return x.Kind == jsvm.KindObj && v.Heap.Get(x.Obj()).Kind == jsvm.ObjProxy
}

// liveGetOwnPropertyDescriptor is Object.getOwnPropertyDescriptor.
func liveGetOwnPropertyDescriptor(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Reject null and undefined, then describe the own property if present.
	x := jsvm.Arg(args, 0)
	if err := requireCoercible(v, x, "getOwnPropertyDescriptor"); err != nil {
		return jsvm.UndefValue(), err
	}
	k, err := v.KeyOf(jsvm.Arg(args, 1))
	if err != nil {
		return jsvm.UndefValue(), err
	}
	s, ok, err := ownSlotOf(v, x, k)
	if err != nil || !ok {
		return jsvm.UndefValue(), err
	}
	return v.DescriptorObject(s), nil
}

// liveGetOwnPropertyDescriptors is Object.getOwnPropertyDescriptors.
func liveGetOwnPropertyDescriptors(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Reject null and undefined, then describe every own property.
	x := jsvm.Arg(args, 0)
	if err := requireCoercible(v, x, "getOwnPropertyDescriptors"); err != nil {
		return jsvm.UndefValue(), err
	}
	keys, err := ownPropertyKeys(v, x)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	out := v.NewObject()
	for _, k := range keys {
		s, ok, err := ownSlotOf(v, x, k)
		if err != nil {
			return jsvm.UndefValue(), err
		}
		if ok {
			v.Define(out, k, v.DescriptorObject(s))
		}
	}
	return jsvm.ObjValue(out), nil
}

// liveGetOwnPropertyNames is Object.getOwnPropertyNames: the own string keys,
// enumerable or not.
func liveGetOwnPropertyNames(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// A namespace lists its names; otherwise reject null and undefined,
	// then list the string keys.
	x := jsvm.Arg(args, 0)
	if v.IsNamespace(x) {
		return namespaceNames(v, x.Obj())
	}
	if err := requireCoercible(v, x, "getOwnPropertyNames"); err != nil {
		return jsvm.UndefValue(), err
	}
	return listKeys(v, x, false)
}

// liveGetOwnPropertySymbols is Object.getOwnPropertySymbols.
func liveGetOwnPropertySymbols(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Reject null and undefined, then list the symbol keys.
	x := jsvm.Arg(args, 0)
	if err := requireCoercible(v, x, "getOwnPropertySymbols"); err != nil {
		return jsvm.UndefValue(), err
	}
	return listKeys(v, x, true)
}

// listKeys returns x's own symbol keys, or its own string keys, as an array.
func listKeys(v *jsvm.Vm, x jsvm.Value, symbols bool) (jsvm.Value, error) {
	// List every key, then keep the kind asked for.
	keys, err := ownPropertyKeys(v, x)
	if err != nil {
		return jsvm.UndefValue(), err
	}
	var out []jsvm.Value
	for _, k := range keys {
		if v.IsSymbolKey(k) == symbols {
			out = append(out, v.KeyValue(k))
		}
	}
	return v.NewArray(out), nil
}

// liveGroupBy is Object.groupBy: a null-prototype object of arrays, keyed by
// the callback's result for each item in iteration order.
func liveGroupBy(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Check the arguments after the reference's two method fees.
	v.Fuel(2 * jsvm.FnFuel)
	items, f := jsvm.Arg(args, 0), jsvm.Arg(args, 1)
	if items.Kind == jsvm.KindNull || items.Kind == jsvm.KindUndef {
		return jsvm.UndefValue(), v.ThrowTypeError("Object.groupBy expects an iterable collection.")
	}
	if err := v.RequireCallback(f, "Object.groupBy"); err != nil {
		return jsvm.UndefValue(), err
	}
	v.Fuel(2 * jsvm.NativeFuel)

	// Key each item as the iterator yields it, keeping the groups in
	// first-seen order, each found by one lookup of its key's position.
	// The fuel is psychoscript's GroupBy: a counted call through the
	// prepared runner, an object key's two fifties, the group's fifty and a
	// back edge.
	type group struct {
		key   jsvm.Atom
		items []jsvm.Value
	}
	var groups []group
	index := make(map[jsvm.Atom]int)
	i := 0

	// Walk the items through one prepared runner, released on return.
	run := v.PrepareCallback(f)
	defer run.Release()
	err := v.EachIterable(items, func(x jsvm.Value) error {
		// Call the callback and convert its key, an object key with two fifties.
		a := [2]jsvm.Value{x, jsvm.NumValue(float64(i))}
		kv, err := run.Invoke(jsvm.UndefValue(), a[:])
		if err != nil {
			return err
		}
		i++
		v.Fuel(2 * jsvm.NativeFuel)
		k, err := v.KeyOf(kv)
		if err != nil {
			return err
		}

		// Append the item, opening its group on first sight.
		g, ok := index[k]
		if !ok {
			g = len(groups)
			index[k] = g
			groups = append(groups, group{key: k})
		}
		groups[g].items = append(groups[g].items, x)
		v.Fuel(jsvm.NativeFuel)
		v.FuelStep()
		return nil
	})
	if err != nil {
		return jsvm.UndefValue(), err
	}
	v.BytecodeBuiltin()

	// Build the result object.
	out := v.Plain(jsvm.NoID)
	for _, g := range groups {
		v.Define(out, g.key, v.NewArray(g.items))
	}
	return jsvm.ObjValue(out), nil
}

// liveFromEntries is Object.fromEntries: each entry's key is read and
// converted, then its value read and defined.
func liveFromEntries(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Define each entry's key on a fresh object as the iterable yields it,
	// with psychoscript's fuel: the method fee, then fifty and a back edge
	// per entry, and a bytecode built-in at the end.
	v.Fuel(jsvm.FnFuel)
	out := v.NewObject()
	zero, one := v.Atoms.Intern("0"), v.Atoms.Intern("1")
	err := v.EachIterable(jsvm.Arg(args, 0), func(e jsvm.Value) error {
		// Require an entry object, a namespace being none, and convert its
		// key.
		v.Fuel(jsvm.NativeFuel)
		if e.Kind != jsvm.KindObj || v.IsNamespace(e) {
			return v.ThrowTypeError("Object.fromEntries expects [key, value] entry objects.")
		}
		kv, err := v.GetIndex(e.Obj(), 0, zero)
		if err != nil {
			return err
		}
		k, err := v.KeyOf(kv)
		if err != nil {
			return err
		}

		// Read its value and define the key.
		x, err := v.GetIndex(e.Obj(), 1, one)
		if err != nil {
			return err
		}
		v.Fuel(2 * jsvm.NativeFuel)
		v.Define(out, k, x)
		v.FuelStep()
		return nil
	})
	if err != nil {
		return jsvm.UndefValue(), err
	}
	v.BytecodeBuiltin()
	return jsvm.ObjValue(out), nil
}

// incompatible is the TypeError for a method called on a receiver it does
// not accept.
func incompatible(v *jsvm.Vm, method string, this jsvm.Value) error {
	return v.ThrowTypeError(method + " called on incompatible receiver " + v.DescribeValue(this) + ".")
}

// liveHasOwnProperty is Object.prototype.hasOwnProperty: the key converts
// before the receiver is checked.
func liveHasOwnProperty(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	return ownCheck(v, jsvm.Arg(args, 0), func(k jsvm.Atom) (bool, error) {
		if err := requireCoercible(v, this, "prototype.hasOwnProperty"); err != nil {
			return false, err
		}
		return liveHasOwnKey(v, this, k)
	})
}

// liveIsPrototypeOf is Object.prototype.isPrototypeOf.
func liveIsPrototypeOf(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// A primitive or namespace receiver is incompatible; otherwise walk the
	// argument's chain.
	if this.Kind != jsvm.KindObj || v.IsNamespace(this) {
		return jsvm.UndefValue(), incompatible(v, "Object.prototype.isPrototypeOf", this)
	}
	x := jsvm.Arg(args, 0)
	if x.Kind != jsvm.KindObj {
		return jsvm.BoolValue(false), nil
	}
	if v.HasProxy(x.Obj()) {
		is, err := v.Inherits(x.Obj(), this.Obj())
		return jsvm.BoolValue(is), err
	}
	start := v.Heap.Get(x.Obj()).Proto
	if v.IsNamespace(x) {
		// psychoscript's ns_ref gives a namespace Function.prototype, which
		// only this walk sees; IsoJS keeps it unset so no read walks it.
		start = v.Realm.FunctionProto
	}
	for cur := start; cur != jsvm.NoID; cur = v.Heap.Get(cur).Proto {
		if cur == this.Obj() {
			return jsvm.BoolValue(true), nil
		}
	}
	return jsvm.BoolValue(false), nil
}

// livePropertyIsEnumerable is Object.prototype.propertyIsEnumerable.
func livePropertyIsEnumerable(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Convert the key, then report whether the own property is enumerable.
	return ownCheck(v, jsvm.Arg(args, 0), func(k jsvm.Atom) (bool, error) {
		if err := requireCoercible(v, this, "prototype.propertyIsEnumerable"); err != nil {
			return false, err
		}
		// psychoscript reads the flag without handing out accessor halves.
		if this.Kind == jsvm.KindObj {
			s, ok, err := v.SlotFor(this.Obj(), k)
			return ok && s.Enumerable, err
		}
		s, ok := primitiveSlot(v, this, k)
		return ok && s.Enumerable, nil
	})
}

// liveProtoToString is Object.prototype.toString: a string
// Symbol.toStringTag, own or inherited, names the value, and otherwise its
// class tag does.
func liveProtoToString(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Read the tag through the receiver's prototype chain.
	tag := jsvm.UndefValue()
	key := jsvm.SymToStringTag
	var err error
	switch this.Kind {
	case jsvm.KindObj:
		tag, err = v.ConvertRead(this.Obj(), key)
	case jsvm.KindUndef, jsvm.KindUninit, jsvm.KindNull:
	default:
		if p := v.ProtoOf(this); p != jsvm.NoID {
			tag, err = v.ConvertRead(p, key)
		}
	}
	if err != nil {
		return jsvm.UndefValue(), err
	}

	// A string tag wins over the class tag.
	if tag.Kind == jsvm.KindStr {
		return v.StrVal("[object " + v.Text(tag.Str()) + "]"), nil
	}
	return v.StrVal("[object " + v.ClassTag(this) + "]"), nil
}

// liveProtoToLocaleString is Object.prototype.toLocaleString, which calls
// the receiver's toString.
func liveProtoToLocaleString(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Refuse a nullish or namespace receiver, with the same message as
	// psychoscript, then call its toString, a non-callable one named by the
	// program's call as psychoscript's invoke names it.
	switch {
	case this.Kind == jsvm.KindUndef, this.Kind == jsvm.KindUninit, this.Kind == jsvm.KindNull, v.IsNamespace(this):
		return jsvm.UndefValue(), v.ThrowTypeError("Object.prototype.toLocaleString called on null or undefined.")
	}
	fn, err := v.MethodOf(this, "toString")
	if err != nil {
		return jsvm.UndefValue(), err
	}
	if !v.IsCallable(fn) {
		return jsvm.UndefValue(), v.NotAFunction()
	}
	return v.Invoke(fn, this, nil)
}

// liveProtoValueOf is Object.prototype.valueOf, which returns the receiver.
func liveProtoValueOf(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	switch this.Kind {
	case jsvm.KindUndef, jsvm.KindUninit, jsvm.KindNull:
		return jsvm.UndefValue(), v.ThrowTypeError("Object.prototype.valueOf called on null or undefined.")
	}
	return this, nil
}

// namespaceNames is the names under namespace reference id, as Object.keys
// and getOwnPropertyNames list them, or what listing them threw.
func namespaceNames(v *jsvm.Vm, id jsvm.Id) (jsvm.Value, error) {
	names, thrown := v.NamespaceNames(id)
	if thrown != nil {
		return jsvm.UndefValue(), v.Throw(*thrown)
	}
	return v.NewArray(names), nil
}
