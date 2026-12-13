package engine

import (
	"github.com/aperturerobotics/isojs/vm"
)

func installExtendedBuiltins(v *vm.Vm) {
	installBoolProto(v)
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
