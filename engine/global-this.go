package engine

import (
	"maps"
	"slices"

	"github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/vm"
)

// This file installs what SessionConfig.DefineGlobalThis adds for standard
// JavaScript bundles: globalThis, a callable Symbol, Proxy, Reflect and an
// Array.prototype.slice that takes typed arrays. psychoscript has none of it.

// defineGlobalThis installs the DefineGlobalThis surface on s.
func (s *Session) defineGlobalThis() {
	// Define the globals so far on the new global object, in one order in
	// every session; SetGlobal adds the later ones.
	v := s.vm
	v.GlobalObj = v.NewObject()
	for _, k := range slices.Sorted(maps.Keys(v.GlobalMap)) {
		v.Define(v.GlobalObj, k, v.GlobalMap[k])
	}
	s.SetGlobal("globalThis", vm.ObjValue(v.GlobalObj))

	// Extend the built-ins that psychoscript limits.
	makeSymbolCallable(v)
	makeSliceGeneric(v)
	bytes.SetupIntrinsic(v)

	// Add the globals it lacks.
	proxy := s.RegisterNative("Proxy", newProxy)
	v.Heap.Get(proxy.Obj()).Flags |= vm.FlagConstructor
	s.SetGlobal("Proxy", proxy)
	s.SetGlobal("Reflect", newReflect(v))
}

// newProxy is new Proxy(target, handler).
func newProxy(v *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
	target, handler := vm.Arg(args, 0), vm.Arg(args, 1)
	if target.Kind != vm.KindObj || handler.Kind != vm.KindObj {
		return vm.ErrRes(v.TypeError("Cannot create proxy with a non-object as target or handler."))
	}
	return vm.Ok(v.NewProxy(target.Obj(), handler.Obj()))
}

// makeSymbolCallable gives Symbol its call, which psychoscript refuses, and
// its registry methods for and keyFor.
func makeSymbolCallable(v *vm.Vm) {
	// Replace the refusal with a call that makes a symbol.
	sym := v.GetGlobal("Symbol")
	if sym.Kind != vm.KindObj {
		return
	}
	nd := v.Heap.OwnNative(sym.Obj())
	nd.Fn, nd.Host = nil, newSymbol
	v.Heap.Get(sym.Obj()).Flags &^= vm.FlagNotCallback

	// Add the registry methods.
	v.Method(sym.Obj(), "for", 1, func(v *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		key, err := v.ToString(vm.Arg(args, 0))
		if err != nil {
			return vm.UndefValue(), err
		}
		return vm.SymValue(uint32(v.Atoms.SymbolFor(key))), nil
	})
	v.Method(sym.Obj(), "keyFor", 1, func(v *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
		arg := vm.Arg(args, 0)
		if arg.Kind != vm.KindSym {
			return vm.UndefValue(), v.ThrowTypeError("Symbol.keyFor requires a Symbol argument.")
		}
		if key, ok := v.Atoms.KeyForSymbol(vm.Atom(arg.Sym())); ok {
			return v.StrVal(key), nil
		}
		return vm.UndefValue(), nil
	})
}

// newSymbol is Symbol(description).
func newSymbol(v *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	desc := ""
	if arg := vm.Arg(args, 0); arg.Kind != vm.KindUndef {
		text, err := v.ToString(arg)
		if err != nil {
			return vm.UndefValue(), err
		}
		desc = text
	}
	return vm.SymValue(uint32(v.Atoms.NewSymbol(desc))), nil
}

// makeSliceGeneric makes Array.prototype.slice copy a typed array's elements
// into an array, as protobuf-es-lite and starpc call it. It uses Method and
// not RegisterNative, whose name would shadow the built-in slice natives when
// a snapshot is restored. The new method's data holds the built-in, which it
// replaces on the prototype, so a collection and a snapshot keep it.
func makeSliceGeneric(v *vm.Vm) {
	array := v.GetObj(v.Realm.ArrayProto, v.Atoms.Intern("slice"))
	if array.Kind != vm.KindObj {
		return
	}
	slice := v.Method(v.Realm.ArrayProto, "slice", 2, func(v *vm.Vm, this vm.Value, args []vm.Value, callee vm.Id) (vm.Value, error) {
		// Anything but a typed array goes to the built-in.
		var view *vm.BytesView
		if this.Kind == vm.KindObj {
			view = v.Heap.Get(this.Obj()).Bytes()
		}
		if view == nil || view.Elem == vm.BytesElemArrayBuffer || view.Elem == vm.BytesElemDataView {
			return v.Invoke(v.CalleeData(callee), this, args)
		}

		// Copy the elements of the relative range.
		start, err := bytes.RelIndex(v, vm.Arg(args, 0), view.Len, 0)
		if err != nil {
			return vm.UndefValue(), err
		}
		end, err := bytes.RelIndex(v, vm.Arg(args, 1), view.Len, view.Len)
		if err != nil {
			return vm.UndefValue(), err
		}
		items := v.NewItems(max(end-start, 0))
		for i := range items {
			items[i] = v.TypedGet(v, this.Obj(), start+i)
		}
		return v.NewArray(items), nil
	})
	v.Heap.OwnNative(slice.Obj()).Data = array
}
