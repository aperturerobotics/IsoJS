package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Frame is a native frame: its family, which frame of it, and its slots on
// the stack. Below its slots lie its callee and this.
type Frame struct {
	// Op is the frame's family of native steps.
	Op NativeOp
	// Sub tells which frame of its family this one is.
	Sub  uint16
	base int
	size int
}

// Base returns the stack index of the frame's first slot.
func (fr Frame) Base() int { return fr.base }

// Size returns the number of the frame's slots.
func (fr Frame) Size() int { return fr.size }

// Get returns slot i's value.
func (fr Frame) Get(vm *VM, i int) value.Value { return vm.Stack[fr.base+i].Get() }

// Set stores v in slot i.
func (fr Frame) Set(vm *VM, i int, v value.Value) { vm.Stack[fr.base+i] = value.Pack(v) }

// Index returns slot i as a count or index.
func (fr Frame) Index(vm *VM, i int) int {
	v := fr.Get(vm, i)
	if v.Kind != value.KindNum {
		return 0
	}
	return int(v.Num)
}

// SetIndex stores a count or index in slot i.
func (fr Frame) SetIndex(vm *VM, i, n int) { vm.Stack[fr.base+i] = value.SlotIndex(n) }

// CallSlots pushes a call of callee with this and args, returning the step
// that makes it.
func (fr Frame) CallSlots(vm *VM, callee, this value.Value, args ...value.Value) (NativeStep, error) {
	vm.push(callee)
	vm.push(this)
	for _, a := range args {
		vm.push(a)
	}
	return CallStep(len(args)), nil
}
