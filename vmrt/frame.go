package vmrt

// Frame is a handle to vm.Frames[Idx]. It stays valid while frames are pushed
// above it, because it holds an index rather than a pointer.
type Frame struct {
	// Idx is the index of the frame in vm.Frames.
	Idx int
}

func (f Frame) native(vm *VM) *NativeFrame { return &vm.Frames[f.Idx] }

// Base returns the stack index of the frame's first slot.
func (f Frame) Base(vm *VM) int { return f.native(vm).Base }

// Slot returns slot i of the frame.
func (f Frame) Slot(vm *VM, i int) Slot { return vm.Stack[f.Base(vm)+i] }

// Get returns the value in slot i of the frame.
func (f Frame) Get(vm *VM, i int) Value { return f.Slot(vm, i).Get() }

// Set stores v in slot i of the frame.
func (f Frame) Set(vm *VM, i int, v Value) { vm.Stack[f.Base(vm)+i] = PackSlot(v) }

// Index reads slot i as a small integer (0 if it is not a number).
func (f Frame) Index(vm *VM, i int) int {
	if n, ok := f.Get(vm, i).AsNum(); ok {
		return int(n)
	}
	return 0
}

// SetIndex stores the small integer n in slot i.
func (f Frame) SetIndex(vm *VM, i int, n int) { f.Set(vm, i, NumVal(float64(n))) }

// Callee returns the function the frame was entered with.
func (f Frame) Callee(vm *VM) Slot { return f.native(vm).Callee }

// This returns the receiver the frame was entered with.
func (f Frame) This(vm *VM) Slot { return f.native(vm).This }

// CallSlotsAs builds a Step asking the driver to call callee with receiver
// this and args, then resume the frame with the outcome.
func (f Frame) CallSlotsAs(callee, this Slot, args []Slot, kind StepKind) Step {
	return Step{Kind: kind, Callee: callee, This: this, Args: args}
}
