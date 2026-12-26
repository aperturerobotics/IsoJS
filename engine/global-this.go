package engine

import (
	"slices"

	"github.com/aperturerobotics/isojs/builtins/array"
	"github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/builtins/iterator"
	"github.com/aperturerobotics/isojs/vm"
)

// This file installs what SessionConfig.DefineGlobalThis adds for standard
// JavaScript bundles: globalThis, a callable Symbol, Proxy, Reflect and
// Array.prototype methods that take array-likes. psychoscript has none of it.

// defineGlobalThis installs the DefineGlobalThis surface on s.
func (s *Session) defineGlobalThis() {
	// Define the globals so far on the new global object, in one order in
	// every session; SetGlobal adds the later ones.
	v := s.vm
	v.GlobalObj = v.NewObject()
	for _, k := range sortedGlobalKeys(v.GlobalMap) {
		v.DefineHidden(v.GlobalObj, k, v.GlobalMap[k])
	}
	add := func(name string, val vm.Value) {
		s.SetGlobal(name, val)
		v.DefineHidden(v.GlobalObj, v.Atoms.Intern(name), val)
	}
	add("globalThis", vm.ObjValue(v.GlobalObj))

	// Extend the built-ins that psychoscript limits.
	v.WrapPrototypes()
	makeSymbolCallable(v)
	array.SetupGeneric(v)
	bytes.SetupIntrinsic(v)
	iterator.SetupStandard(v)

	// Add the globals it lacks.
	proxy := s.RegisterNative("Proxy", newProxy)
	v.Heap.Get(proxy.Obj()).Flags |= vm.FlagConstructor
	v.Heap.OwnNative(proxy.Obj()).Length = 2
	v.Method(proxy.Obj(), "revocable", 2, revocableProxy)
	if s.natives != nil {
		s.natives[revokeName], s.natives[standName] = revokeProxy, callRevoked
	}
	add("Proxy", proxy)
	add("Reflect", newReflect(v))
}

// newProxy is new Proxy(target, handler).
func newProxy(v *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
	target, handler := vm.Arg(args, 0), vm.Arg(args, 1)
	if target.Kind != vm.KindObj || handler.Kind != vm.KindObj {
		return vm.ErrRes(v.TypeError("Cannot create proxy with a non-object as target or handler."))
	}
	return vm.Ok(v.NewProxy(target.Obj(), handler.Obj()))
}

// The names a revocation function and the stand-in for a revoked Proxy's
// target have in the snapshot, which finds a native by name. No program sees
// them.
const (
	revokeName = "Proxy revoke"
	standName  = "Proxy revoked"
)

// revocableProxy is Proxy.revocable(target, handler).
func revocableProxy(v *vm.Vm, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Make the Proxy and the function that revokes it, which has no name.
	r := newProxy(v, vm.UndefValue(), args)
	if r.IsErr {
		return vm.UndefValue(), v.Throw(r.Err)
	}
	revoke := namedNative(v, revokeName, revokeProxy)
	v.Heap.OwnNative(revoke).Data = r.Value
	if err := v.DefineOwnProperty(revoke, v.Names.Name, vm.Descriptor{Value: v.StaticStr(""), HasValue: true}); err != nil {
		return vm.UndefValue(), err
	}

	// Give both.
	out := v.NewObject()
	v.Define(out, v.Atoms.Intern("proxy"), r.Value)
	v.Define(out, v.Atoms.Intern("revoke"), vm.ObjValue(revoke))
	return vm.ObjValue(out), nil
}

// revokeProxy revokes the Proxy that callee holds, once.
func revokeProxy(v *vm.Vm, _ vm.Value, _ []vm.Value, callee vm.Id) vm.Res {
	// Forget the Proxy, so a second call does nothing.
	proxy := v.CalleeData(callee)
	if proxy.Kind != vm.KindObj {
		return vm.Ok(vm.UndefValue())
	}
	v.Heap.OwnNative(callee).Data = vm.UndefValue()

	// Put a stand-in of the target's sort in the target's place.
	stand := vm.NoID
	if v.IsCallable(proxy) {
		stand = namedNative(v, standName, callRevoked)
		if v.IsConstructor(proxy) {
			v.Heap.Get(stand).Flags |= vm.FlagConstructor
		}
	} else {
		stand = v.Plain(vm.NoID)
	}
	v.RevokeProxy(proxy.Obj(), stand)
	return vm.Ok(vm.UndefValue())
}

// callRevoked is the stand-in for a revoked Proxy's callable target.
func callRevoked(v *vm.Vm, _ vm.Value, _ []vm.Value, _ vm.Id) vm.Res {
	return vm.ErrRes(v.TypeError("Cannot call a proxy that has been revoked"))
}

// namedNative allocates a function that runs fn, which the session registered
// under name for snapshots.
func namedNative(v *vm.Vm, name string, fn vm.NativeFn) vm.Id {
	obj := vm.NewObj(v.Realm.FunctionProto, vm.ObjNative)
	obj.SetNative(&vm.NativeData{Name: name, Fn: fn})
	return v.Alloc(obj)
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

// sortedGlobalKeys returns the keys of m in ascending atom order using a single
// pre-sized slice allocation.
func sortedGlobalKeys(m map[vm.Atom]vm.Value) []vm.Atom {
	keys := make([]vm.Atom, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
