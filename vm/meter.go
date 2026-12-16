package vm

import "reflect"

// Meter tracks fuel, handover fuel, and step counts for a VM run.
type Meter struct {
	// Fuel is the steps left before the next clock and checkpoint check.
	Fuel int32
	// Handover is the steps left before the next handover to the host.
	Handover int32
	// Steps is the number of steps run, counted only when a step cap is set.
	Steps uint64
	// Counted marks a native call that spends NativeFuel: one from bytecode
	// or a callback rather than a native constructor.
	Counted bool
	// Bytecode marks a built-in that spent its prelude fuel itself, so its
	// counted call spends no NativeFuel.
	Bytecode bool
}

// Fuel spends n units of fuel where a built-in's bytecode in psychoscript's
// prelude would, as builtins/fuel.rs's vm.fuel does: it counts toward the
// step cap and the handover, not toward the clock check.
func (v *Vm) Fuel(n int32) {
	v.spend(n)
}

// FuelStep spends one back-edge of a built-in's loop, which counts toward the
// clock check too, as a back-edge of the program's does.
func (v *Vm) FuelStep() {
	v.budget--
	if v.budget <= 0 {
		v.budgetOut(false)
	}
}

// BytecodeBuiltin marks the running built-in as one psychoscript writes in its
// bytecode prelude, which spent its own fuel: the counted call that ran it
// spends no NativeFuel.
func (v *Vm) BytecodeBuiltin() {
	v.Host.Meter.Bytecode = true
}

// Counted reports whether the running built-in was called from bytecode or as
// a callback, whose call spends NativeFuel, rather than from native code.
func (v *Vm) Counted() bool {
	return v.Host.Meter.Counted
}

// IsHost reports whether f is a native function whose Host is fn, so a
// built-in can tell its own sibling from a replacement the program set, as
// psychoscript's is_builtin_join compares function pointers.
func (v *Vm) IsHost(f Value, fn HostFn) bool {
	if f.Kind != KindObj {
		return false
	}
	o := v.Heap.Get(f.Obj)
	if o.Kind != ObjNative || o.Native().Host == nil {
		return false
	}
	return reflect.ValueOf(o.Native().Host).Pointer() == reflect.ValueOf(fn).Pointer()
}
