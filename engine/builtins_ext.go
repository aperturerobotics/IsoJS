package engine

import (
	"github.com/aperturerobotics/isojs/vm"
)

func installExtendedBuiltins(v *vm.Vm, setGlobal func(string, vm.Value)) {
	installBoolProto(v)
	installWeakMap(v, setGlobal)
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
