package engine

import (
	"github.com/aperturerobotics/isojs/vm"
)

func installExtendedBuiltins(v *vm.Vm, setGlobal func(string, vm.Value)) {
	installFunctionProto(v)
	installBoolProto(v)
	installWeakMap(v, setGlobal)
}

func installFunctionProto(v *vm.Vm) {
	fp := v.Realm.FunctionProto
	v.DefineHidden(fp, v.Atoms.Intern("call"), v.NewNativeFunc("call", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if !vmInst.IsCallable(this) {
			return vm.ErrRes(vmInst.TypeError("Function.prototype.call called on non-function"))
		}
		var recv vm.Value = vm.UndefValue()
		var callArgs []vm.Value
		if len(args) > 0 {
			recv = args[0]
			callArgs = args[1:]
		}
		return vmInst.Call(this, recv, callArgs)
	}))
	v.DefineHidden(fp, v.Atoms.Intern("apply"), v.NewNativeFunc("apply", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if !vmInst.IsCallable(this) {
			return vm.ErrRes(vmInst.TypeError("Function.prototype.apply called on non-function"))
		}
		var recv vm.Value = vm.UndefValue()
		var callArgs []vm.Value
		if len(args) > 0 {
			recv = args[0]
		}
		if len(args) > 1 && args[1].Kind == vm.KindObj {
			callArgs = vmInst.Heap.Get(args[1].Obj).Items
		}
		return vmInst.Call(this, recv, callArgs)
	}))
	v.DefineHidden(fp, v.Atoms.Intern("bind"), v.NewNativeFunc("bind", func(vmInst *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
		if !vmInst.IsCallable(this) {
			return vm.ErrRes(vmInst.TypeError("Function.prototype.bind called on non-function"))
		}
		boundThis := vm.UndefValue()
		var boundArgs []vm.Value
		if len(args) > 0 {
			boundThis = args[0]
			if len(args) > 1 {
				boundArgs = append([]vm.Value(nil), args[1:]...)
			}
		}
		obj := vm.NewObj(vmInst.Realm.FunctionProto, vm.ObjBound)
		obj.Bound = &vm.BoundData{
			Target: this,
			This:   boundThis,
			Args:   boundArgs,
		}
		return vm.Ok(vm.ObjValue(vmInst.Alloc(obj)))
	}))
}

func installBoolProto(v *vm.Vm) {
	bp := v.Realm.BooleanProto
	v.DefineHidden(bp, v.Atoms.Intern("toString"), v.NewNativeFunc("toString", func(vmInst *vm.Vm, this vm.Value, _ []vm.Value) vm.Res {
		if this.Bool {
			return vm.Ok(vmInst.StrVal("true"))
		}
		return vm.Ok(vmInst.StrVal("false"))
	}))
}

func installWeakMap(v *vm.Vm, setGlobal func(string, vm.Value)) {
	wmProto := v.NewObject()
	wmCtor := v.NewNativeFunc("WeakMap", func(vmInst *vm.Vm, _ vm.Value, _ []vm.Value) vm.Res {
		id := vmInst.Alloc(vm.NewObj(wmProto, vm.ObjOrdinary))
		data := make(map[vm.Id]vm.Value)
		vmInst.DefineHidden(id, vmInst.Atoms.Intern("get"), vmInst.NewNativeFunc("get", func(_ *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) == 0 || args[0].Kind != vm.KindObj {
				return vm.Ok(vm.UndefValue())
			}
			if val, ok := data[args[0].Obj]; ok {
				return vm.Ok(val)
			}
			return vm.Ok(vm.UndefValue())
		}))
		vmInst.DefineHidden(id, vmInst.Atoms.Intern("has"), vmInst.NewNativeFunc("has", func(_ *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) == 0 || args[0].Kind != vm.KindObj {
				return vm.Ok(vm.BoolValue(false))
			}
			_, ok := data[args[0].Obj]
			return vm.Ok(vm.BoolValue(ok))
		}))
		vmInst.DefineHidden(id, vmInst.Atoms.Intern("set"), vmInst.NewNativeFunc("set", func(vm2 *vm.Vm, this vm.Value, args []vm.Value) vm.Res {
			if len(args) < 2 || args[0].Kind != vm.KindObj {
				return vm.ErrRes(vm2.TypeError("Invalid value used as weak map key"))
			}
			data[args[0].Obj] = args[1]
			return vm.Ok(this)
		}))
		vmInst.DefineHidden(id, vmInst.Atoms.Intern("delete"), vmInst.NewNativeFunc("delete", func(_ *vm.Vm, _ vm.Value, args []vm.Value) vm.Res {
			if len(args) == 0 || args[0].Kind != vm.KindObj {
				return vm.Ok(vm.BoolValue(false))
			}
			_, ok := data[args[0].Obj]
			delete(data, args[0].Obj)
			return vm.Ok(vm.BoolValue(ok))
		}))
		return vm.Ok(vm.ObjValue(id))
	})
	v.Heap.Get(wmCtor.Obj).Flags |= vm.FlagConstructor
	v.DefineHidden(wmCtor.Obj, v.Names.Prototype, vm.ObjValue(wmProto))
	v.DefineHidden(wmProto, v.Names.Constructor, wmCtor)
	setGlobal("WeakMap", wmCtor)
}
