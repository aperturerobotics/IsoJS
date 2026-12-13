package run

import "unicode/utf16"

// Fuel each iteration protocol step costs a run's step meter.
const (
	// openFuel is what opening an iterator for a loop costs.
	openFuel = 1
	// closeFuelProtocol is what closing a program iterator (calling its return()) costs.
	closeFuelProtocol = 1
	// closeFuelBuiltin is what closing a built-in iterator costs.
	closeFuelBuiltin = 0
	// stepFuel is what one native step costs.
	stepFuel = 1
)

// ---------------------------------------------------------------------------
// Native frames
// ---------------------------------------------------------------------------

// NativeCall asks the dispatch loop to call the [fn, this, args...] frame of argc arguments the caller pushed.
func (vm *VM) NativeCall(argc int) (Step, error) {
	return StepCall(argc), nil
}

// EnterNativeSub pushes a native frame [callee, this, slots...] that op's step sub runs; the frame's base is
// its first slot. It returns the uninitialized marker: the frame is pushed and its result comes when the
// dispatch loop finishes it.
func (vm *VM) EnterNativeSub(op NativeOp, sub uint16, callee ID, this Value, slots []Value) (Value, error) {
	// Push the callee, this, and slots, then record the native frame over the
	// slots.
	vm.Push(ObjValue(callee))
	vm.Push(this)
	base := len(vm.Stack)
	for _, s := range slots {
		vm.Push(s)
	}
	vm.NativeFrames = append(vm.NativeFrames, NativeFrame{Op: op, Sub: sub, Base: base})
	return UninitValue(), nil
}

// EnterNative is EnterNativeSub for op's main step.
func (vm *VM) EnterNative(op NativeOp, callee ID, this Value, slots []Value) (Value, error) {
	return vm.EnterNativeSub(op, 0, callee, this, slots)
}

// BytecodeBuiltin counts a built-in that finished the way bytecode finishes it.
func (vm *VM) BytecodeBuiltin() { vm.BytecodeCount++ }

// ---------------------------------------------------------------------------
// Fuel
// ---------------------------------------------------------------------------

// Fuel charges n steps to the run's meter.
func (vm *VM) Fuel(n int) {
	if vm.Host == nil || n <= 0 {
		return
	}
	vm.Host.Meter.Steps += uint64(n)
}

// FuelStep charges one native step.
func (vm *VM) FuelStep() { vm.Fuel(stepFuel) }

// OpenFuel is what opening an iterator over source costs for a loop of kind.
func (vm *VM) OpenFuel(_ Value, _ uint8) int { return openFuel }

// CloseFuel is what closing it costs: built-in iterators close for free.
func (vm *VM) CloseFuel(it Value) int {
	if id, ok := it.AsObj(); ok && int(id) < len(vm.Heap) {
		switch vm.Heap[id].Kind {
		case KindArrayIter, KindMapIter, KindStrIter, KindListIter, KindGenerator:
			return closeFuelBuiltin
		}
	}
	return closeFuelProtocol
}

// ---------------------------------------------------------------------------
// Iterators
// ---------------------------------------------------------------------------

// Walks reports whether source is iterated natively, without looking up Symbol.iterator: arrays and strings.
func (vm *VM) Walks(source Value) bool {
	if source.Kind == ValStr {
		return true
	}
	id, ok := source.AsObj()
	return ok && int(id) < len(vm.Heap) && vm.Heap[id].Kind == KindArray
}

// GetIterator opens source's built-in iterator: array and string iterators, or a built-in iterator itself.
func (vm *VM) GetIterator(source Value) (Value, error) {
	// Strings iterate by code point.
	if source.Kind == ValStr {
		id := vm.Alloc(&Obj{Kind: KindStrIter, IterText: vm.Text(source.Str)})
		return ObjValue(id), nil
	}

	// Arrays iterate a copy of their items; built-in iterators iterate themselves.
	if id, ok := source.AsObj(); ok && int(id) < len(vm.Heap) {
		o := vm.Heap[id]
		switch o.Kind {
		case KindArray, KindArguments:
			items := append([]Value(nil), o.ArrayItems...)
			return ObjValue(vm.Alloc(&Obj{Kind: KindArrayIter, IterItems: items})), nil
		case KindArrayIter, KindMapIter, KindStrIter, KindListIter, KindGenerator, KindIterHelper, KindExoticIter:
			return source, nil
		}
	}
	return UndefValue(), ThrowValue(vm.TypeError(vm.DescribeValue(source) + " is not iterable"))
}

// RecordNextOf returns the next method an iterator record keeps for it: none for built-in iterators, which
// step natively, else it's next property.
func (vm *VM) RecordNextOf(_ Value, it Value) (Value, error) {
	id, ok := it.AsObj()
	if !ok {
		return UndefValue(), ThrowValue(vm.TypeError("Result of the Symbol.iterator method is not an object"))
	}
	switch vm.Heap[id].Kind {
	case KindArrayIter, KindMapIter, KindStrIter, KindListIter, KindGenerator:
		return UndefValue(), nil
	}
	return vm.GetObj(id, vm.Names.Next), nil
}

// RecordNextRead records the next method already read for it.
func (vm *VM) RecordNextRead(_ Value, it Value, next Value) (Value, error) {
	if _, ok := it.AsObj(); !ok {
		return UndefValue(), ThrowValue(vm.TypeError("Result of the Symbol.iterator method is not an object"))
	}
	return next, nil
}

// IterStepWith steps a built-in iterator, reporting its next value and whether it had one.
func (vm *VM) IterStepWith(it Value, _ Value) (Value, bool, error) {
	// Report exhaustion for a non-object iterator, else load its heap object.
	id, ok := it.AsObj()
	if !ok {
		return UndefValue(), false, nil
	}
	o := vm.Heap[id]

	// Strings step a code point at a time; lists an item at a time, holes reading undefined.
	if o.Kind == KindStrIter {
		units := utf16Units(o.IterText)
		if o.IterIndex >= len(units) {
			return UndefValue(), false, nil
		}
		width := 1
		if utf16.IsSurrogate(rune(units[o.IterIndex])) && o.IterIndex+1 < len(units) {
			width = 2
		}
		v := vm.StrVal(unitsText(units[o.IterIndex : o.IterIndex+width]))
		o.IterIndex += width
		return v, true, nil
	}
	if o.IterIndex >= len(o.IterItems) {
		return UndefValue(), false, nil
	}
	v := o.IterItems[o.IterIndex]
	o.IterIndex++
	if v.Kind == ValUninit {
		v = UndefValue()
	}
	return v, true, nil
}

// ReadIterResult reads an iterator result r: its value and whether it is not done. Results must be objects.
// Getters on done and value run now, so the step is always nil.
func (vm *VM) ReadIterResult(r Slot) (Value, bool, *Step, error) {
	id, ok := r.Obj()
	if !ok {
		return UndefValue(), false, nil, ThrowValue(vm.TypeError(
			"Iterator result " + vm.QuietString(r.Get()) + " is not an object"))
	}
	if truthy(vm, vm.GetObj(id, vm.Names.Done)) {
		return UndefValue(), false, nil, nil
	}
	return vm.GetObj(id, vm.Names.Value), true, nil, nil
}

// truthy is ToBoolean.
func truthy(vm *VM, v Value) bool {
	switch v.Kind {
	case ValBool:
		return v.Bool
	case ValNum:
		return v.Num != 0 && v.Num == v.Num
	case ValStr:
		return vm.Text(v.Str) != ""
	case ValObj, ValSym:
		return true
	default:
		return false
	}
}

// NativeResume resumes generator id as next, return, or throw (mode) with val. A nil result means the
// generator's frame was pushed and the dispatch loop runs it.
func (vm *VM) NativeResume(id ID, mode int, val Value) (*IterResult, error) {
	// Reject non-generators and generators that are already running.
	o := vm.Heap[id]
	if o.Kind != KindGenerator {
		return nil, ThrowValue(vm.TypeError("next method called on incompatible receiver"))
	}
	if o.GenState == GenRunning {
		return nil, ThrowValue(vm.TypeError("Generator is already running"))
	}

	// Finished generators answer without running.
	if o.GenState == GenCompleted {
		if mode == ResumeThrow {
			return nil, ThrowValue(val)
		}
		if mode == ResumeReturn {
			return &IterResult{Value: val, Done: true}, nil
		}
		return &IterResult{Value: UndefValue(), Done: true}, nil
	}

	// Program generators need the interpreter; item generators yield their items.
	if o.Closure != nil && !trivialBody(o.Closure.Proto) {
		return nil, errNoInterpreter
	}
	switch mode {
	case ResumeReturn:
		o.GenState = GenCompleted
		return &IterResult{Value: val, Done: true}, nil
	case ResumeThrow:
		o.GenState = GenCompleted
		return nil, ThrowValue(val)
	}
	if len(o.GenItems) == 0 {
		o.GenState = GenCompleted
		return &IterResult{Value: UndefValue(), Done: true}, nil
	}
	v := o.GenItems[0]
	o.GenItems = o.GenItems[1:]
	o.GenState = GenSuspendedYield
	return &IterResult{Value: v}, nil
}

// utf16Units is text's UTF-16 code units.
func utf16Units(text string) []uint16 { return utf16.Encode([]rune(text)) }

// unitsText is the text of UTF-16 code units, lone surrogates becoming U+FFFD.
func unitsText(units []uint16) string { return string(utf16.Decode(units)) }
