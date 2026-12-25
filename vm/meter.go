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

// Step is FuelStep for a loop that may run long without calling the program,
// such as one over an array-like's absent elements: it checks the clock when
// that is due, and returns the error that ends the run.
func (v *Vm) Step() error {
	v.budget--
	if v.budget <= 0 {
		if r := v.budgetOut(true); r.IsErr {
			return v.Throw(r.Err)
		}
	}
	return nil
}

// FuelSteps spends n back-edges at once, as n FuelStep calls would where no
// program code runs between them, as psychoscript's fuel_steps does: a walk
// over a sparse array's holes costs its steps without visiting each one.
func (v *Vm) FuelSteps(n int) {
	// Settle the budget, then count the steps against the cap.
	if n <= 0 {
		return
	}
	v.settleBudget()
	if c := v.Limits.MaxSteps; c != nil {
		v.Host.Meter.Steps = satAdd(v.Host.Meter.Steps, uint64(n))
		if v.Host.Meter.Steps > *c {
			v.stepExceeded(*c)
			v.Host.Meter.Fuel = 1
		}
	}

	// Count them toward the handover, handing over once when it comes due.
	left := int64(v.Host.Meter.Handover)
	if int64(n) < left {
		v.Host.Meter.Handover -= int32(n)
	} else {
		past := (int64(n) - left) % int64(HandoverFuel)
		v.Host.Meter.Handover = HandoverFuel - int32(past)
		v.handover()
	}
	v.rebudget()
}

// BytecodeBuiltin marks the running built-in as one psychoscript writes in its
// bytecode prelude, which spent its own fuel: the counted call that ran it
// spends no NativeFuel. Its reads are the prelude's program reads, so the
// getter memo is off for the rest of the call.
func (v *Vm) BytecodeBuiltin() {
	v.Host.Meter.Bytecode = true
	v.ProgramReads()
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
	o := v.Heap.Get(f.Obj())
	if o.Kind != ObjNative || o.Native().Host == nil {
		return false
	}
	return reflect.ValueOf(o.Native().Host).Pointer() == reflect.ValueOf(fn).Pointer()
}
