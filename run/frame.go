package run

// Frame addresses a native frame's stack slots starting at base.
type Frame struct {
	base int
}

// NewFrame constructs a Frame rooted at stack index base.
func NewFrame(base int) Frame {
	return Frame{base: base}
}

// Base returns the starting stack index of the frame's slots.
func (f Frame) Base() int {
	return f.base
}

// Get unpacks the Value stored in frame slot k.
func (f Frame) Get(vm *VM, k int) Value {
	return vm.Stack[f.base+k].Get()
}

// Set packs v into frame slot k.
func (f Frame) Set(vm *VM, k int, v Value) {
	vm.Stack[f.base+k] = PackSlot(v)
}

// Slot returns the raw Slot at frame index k.
func (f Frame) Slot(vm *VM, k int) Slot {
	return vm.Stack[f.base+k]
}

// SetSlot writes a raw Slot at frame index k.
func (f Frame) SetSlot(vm *VM, k int, s Slot) {
	vm.Stack[f.base+k] = s
}

// Index reads a non-negative integer index stored in frame slot k.
func (f Frame) Index(vm *VM, k int) int {
	return int(vm.Stack[f.base+k].Float())
}

// SetIndex writes a non-negative integer index into frame slot k.
func (f Frame) SetIndex(vm *VM, k int, i int) {
	vm.Stack[f.base+k] = IndexSlot(i)
}

// Callee returns the callee slot immediately below the frame's receiver slot.
func (f Frame) Callee(vm *VM) Slot {
	return vm.Stack[f.base-2]
}

// ThisSlot returns the receiver slot immediately below the frame's first slot.
func (f Frame) ThisSlot(vm *VM) Slot {
	return vm.Stack[f.base-1]
}

// CallSlots pushes [fn, this, args...] and requests a counted call from the dispatch loop.
func (f Frame) CallSlots(vm *VM, fn, this Slot, args ...Slot) (Step, error) {
	vm.Stack = append(vm.Stack, fn, this)
	vm.Stack = append(vm.Stack, args...)
	return vm.NativeCall(len(args))
}

// CallSlotsAs pushes [fn, this, args...] and returns a call Step produced by mode.
func (f Frame) CallSlotsAs(vm *VM, fn, this Slot, mode func(int) Step, args ...Slot) (Step, error) {
	vm.Stack = append(vm.Stack, fn, this)
	vm.Stack = append(vm.Stack, args...)
	return mode(len(args)), nil
}

// Catching registers a throw handler on this frame and invokes CallSlots.
func (f Frame) Catching(vm *VM, fn, this Slot, args ...Slot) (Step, error) {
	sp := uint32(len(vm.Stack) - f.base)
	vm.Handlers = append(vm.Handlers, Handler{
		PC: uint32(NativeThrew),
		SP: sp,
	})
	return f.CallSlots(vm, fn, this, args...)
}

// CatchingList registers a throw handler and pushes a variable-length call with the given Step mode.
func (f Frame) CatchingList(vm *VM, fn, this Slot, args []Slot, mode func(int) Step) Step {
	// Record stack depth relative to frame base so unwinding restores this frame's slots.
	sp := uint32(len(vm.Stack) - f.base)
	vm.Handlers = append(vm.Handlers, Handler{
		PC: uint32(NativeThrew),
		SP: sp,
	})
	vm.Stack = append(vm.Stack, fn, this)
	vm.Stack = append(vm.Stack, args...)
	return mode(len(args))
}
