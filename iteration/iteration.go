// Package iteration implements the bytecode iteration state machine for
// sync/async iterators, spread/rest collection, iterator closing, generator
// delegation, and program-getter result reading.
package iteration

import (
	pstr "github.com/aperturerobotics/isojs/strings"
	rt "github.com/aperturerobotics/isojs/vmrt"
)

// Native sub-op codes for iteration frames.
const (
	// OpOpen opens the iterator for a value.
	OpOpen uint16 = 0
	// OpNext steps the iterator and reads its next result.
	OpNext uint16 = 1
	// OpStep performs one step of a running iteration.
	OpStep uint16 = 2
	// OpRest collects the remaining items into an array.
	OpRest uint16 = 3
	// OpSpread spreads the iterator into a list.
	OpSpread uint16 = 4
	// OpClose closes the iterator.
	OpClose uint16 = 5
	// OpCall calls the iterator's next method.
	OpCall uint16 = 6
	// OpResume resumes a delegated generator.
	OpResume uint16 = 7
	// OpAdapt adapts a sync iterator for async iteration.
	OpAdapt uint16 = 8
	// OpAsyncOpen opens an async iterator.
	OpAsyncOpen uint16 = 9
	// OpResult reads an iterator result object.
	OpResult uint16 = 10
	// OpMethod looks up the iterator method of a value.
	OpMethod uint16 = 11
)

// Adapt execution modes for async-from-sync iteration.
const (
	// ByUncounted marks a loop that does not count its iterations.
	ByUncounted = 0
	// ByCounted marks a loop that counts its iterations.
	ByCounted = 1
	// ByResume marks a delegation resumed through a generator.
	ByResume = 2
	// ByClose marks a close driven by an abrupt exit.
	ByClose = 3
	byParts = 4
)

// Shared frame slot indices.
const (
	slotIt     = 0
	slotNextFn = 1
	slotTarget = 2
	slotExtra  = 3
	slotOut    = 4
	slotFlag   = 5
)

// Flag values while a stepping getter runs inside a frame.
const (
	flagReadingResult = 2
	flagReadingNext   = 3
	flagReadingMethod = 4
	flagReadingIter   = 5
)

// RESULT frame slot indices and modes.
const (
	resObj  = 0
	resFor  = 1
	resAt   = 2
	resDone = 3

	forItem     = 0
	forParts    = 1
	forDelegate = 2
)

// CALL frame slot indices.
const (
	callArg    = 0
	callHasArg = 1
)

// RESUME frame slot indices.
const (
	resumeGen  = 0
	resumeMode = 1
	resumeSent = 2
)

// ADAPT frame slot indices.
const (
	adaptPromise = 0
	adaptSync    = 1
	adaptKind    = 2
	adaptArg     = 3
	adaptHasArg  = 4
	adaptHow     = 5
)

// METHOD frame slot indices.
const (
	mIt      = 0
	mKey     = 1
	mArg     = 2
	mHasArg  = 3
	mKind    = 4
	mClose   = 5
	mMissing = 6
	mCalled  = 7
)

// StepsByCall reports whether iterator it with cached next method must be
// stepped via a VM call rather than directly by built-in fast paths.
func StepsByCall(vm *rt.VM, it, next rt.Slot) bool {
	// Built-in iterators with nullish next and generators step without a call.
	id, ok := it.Obj()
	if !ok || int(id) >= len(vm.Heap) {
		return false
	}
	switch vm.Heap[id].Kind {
	case rt.KindArrayIter, rt.KindMapIter, rt.KindStrIter, rt.KindListIter:
		return !next.Get().IsNullish()
	case rt.KindGenerator:
		return false
	default:
		return true
	}
}

// ItemOf decodes the result returned by a RESULT frame running in forItem mode:
// (value, true) when a value was yielded, or (Undef, false) when done.
func ItemOf(r rt.Slot) (rt.Value, bool) {
	v := r.Get()
	if v.Tag == rt.ValUninit {
		return rt.Undef(), false
	}
	return v, true
}

// PartsOf decodes the [value, done] pair returned by a RESULT frame in forParts mode.
func PartsOf(vm *rt.VM, r rt.Slot) (rt.Value, bool) {
	id, ok := r.Obj()
	if !ok || int(id) >= len(vm.Heap) || len(vm.Heap[id].Items) < 2 {
		return rt.Undef(), true
	}
	items := vm.Heap[id].Items
	return items[0], vm.Truthy(items[1])
}

// ReadResult inspects a next() result object r. If done or value is a program
// getter, it pushes a RESULT frame and returns pushed = StepPushed.
func ReadResult(vm *rt.VM, r rt.Slot, catching *rt.Frame) (item *rt.Value, pushed *rt.Step, thrown *rt.Value) {
	// Validate result object and delegate getter reads to a RESULT frame.
	rid, ok := r.Obj()
	if !ok {
		err := vm.TypeError("Iterator next() result must be an object.")
		return nil, nil, &err
	}
	if vm.HasProgramGetter(rid, vm.Names.Done) || vm.HasProgramGetter(rid, vm.Names.Value) {
		if catching != nil {
			sp := uint32(len(vm.Stack) - catching.Base(vm))
			vm.PushHandler(rt.Handler{PC: rt.ThrewPC, SP: sp})
		}
		vm.EnterNativeWith(rt.NativeOpIteration, OpResult, rt.Undef(), rt.Undef(), []rt.Value{
			r.Get(),
			rt.NumVal(forItem),
			rt.NumVal(0),
			rt.Undef(),
		})
		vm.Entered = false
		st := rt.Step{Kind: rt.StepPushed}
		return nil, &st, nil
	}

	// Read done, finishing the iteration when it is truthy, then read the value.
	d, err := vm.GetObj(rid, vm.Names.Done)
	if err != nil {
		return nil, nil, err
	}
	if vm.Truthy(d) {
		return nil, nil, nil
	}
	v, err := vm.GetObj(rid, vm.Names.Value)
	if err != nil {
		return nil, nil, err
	}
	return &v, nil, nil
}

// ReadParts pushes a RESULT frame in forParts mode when r has a program getter
// on done or value, returning nil if r can be read synchronously.
func ReadParts(vm *rt.VM, r rt.Value, catching rt.Frame) (*rt.Step, *rt.Value) {
	// Only push a stepping frame when done or value is a callable getter.
	rid, ok := r.AsObj()
	if !ok {
		err := vm.TypeError("Iterator result must be an object.")
		return nil, &err
	}
	if !vm.HasProgramGetter(rid, vm.Names.Done) && !vm.HasProgramGetter(rid, vm.Names.Value) {
		return nil, nil
	}

	// Push a handler and enter the iteration native, which reads done and value
	// through getters.
	sp := uint32(len(vm.Stack) - catching.Base(vm))
	vm.PushHandler(rt.Handler{PC: rt.ThrewPC, SP: sp})
	vm.EnterNativeWith(rt.NativeOpIteration, OpResult, rt.Undef(), rt.Undef(), []rt.Value{
		r,
		rt.NumVal(forParts),
		rt.NumVal(0),
		rt.Undef(),
	})
	vm.Entered = false
	st := rt.Step{Kind: rt.StepPushed}
	return &st, nil
}

// Step advances an iteration native frame by one state-machine transition.
func Step(vm *rt.VM, sub uint16, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Dispatch by sub-op code to the corresponding handler.
	switch sub {
	case OpOpen:
		return openStep(vm, fr, input)
	case OpNext, OpStep, OpRest:
		return nextStep(vm, sub, fr, input)
	case OpSpread:
		return spreadStep(vm, fr, input)
	case OpClose:
		return closeStep(vm, fr, input)
	case OpCall:
		return callStep(vm, fr, input)
	case OpResume:
		return resumeStep(vm, fr, input)
	case OpAdapt:
		return adaptStep(vm, fr, input)
	case OpAsyncOpen:
		return asyncOpenStep(vm, fr, input)
	case OpResult:
		return resultStep(vm, fr, input)
	case OpMethod:
		return methodStep(vm, fr, input)
	default:
		return rt.Step{Kind: rt.StepDone, Value: rt.Undef()}, nil
	}
}

func callerIdx(vm *rt.VM) int {
	if len(vm.Frames) < 2 {
		return 0
	}
	return len(vm.Frames) - 2
}

func setCallerSlot(vm *rt.VM, fr rt.Frame, offset int, s rt.Slot) {
	// Write into the caller frame's iterator record slot (it at +0, next at +1).
	if len(vm.Frames) < 2 {
		return
	}
	c := callerIdx(vm)
	at := vm.Frames[c].Base + fr.Index(vm, slotTarget) + offset
	if at >= 0 && at < len(vm.Stack) {
		vm.Stack[at] = s
	}
}

func openStep(vm *rt.VM, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Open a sync iterator: read [Symbol.iterator], call it, and read its next method.
	switch input.Kind {
	case rt.InputStart:
		if fr.Index(vm, slotFlag) == flagReadingIter {
			src := fr.Get(vm, slotOut)
			sid, ok := src.AsObj()
			if !ok {
				err := vm.TypeError("Value is not iterable.")
				return rt.Step{}, &err
			}
			got, thrown := vm.GetStepping(sid, pstr.SymIterator)
			if thrown != nil {
				return rt.Step{}, thrown
			}
			if got.Kind == rt.GotCall {
				return got.Step, nil
			}
			return openMethod(vm, fr, got.Value)
		}
		return fr.CallSlotsAs(fr.Callee(vm), fr.Slot(vm, slotOut), nil, rt.StepCallUncounted), nil

	case rt.InputReturned:
		if fr.Index(vm, slotFlag) == flagReadingIter {
			return openMethod(vm, fr, input.Slot.Get())
		}
		var it, next rt.Value
		if fr.Index(vm, slotFlag) == flagReadingMethod {
			it = fr.Get(vm, slotIt)
			next = input.Slot.Get()
		} else {
			it = input.Slot.Get()
			id, ok := it.AsObj()
			if !ok {
				err := vm.TypeError("Iterator method result must be an object.")
				return rt.Step{}, &err
			}
			got, thrown := vm.GetStepping(id, vm.Names.Next)
			if thrown != nil {
				return rt.Step{}, thrown
			}
			if got.Kind == rt.GotCall {
				fr.Set(vm, slotIt, it)
				fr.SetIndex(vm, slotFlag, flagReadingMethod)
				return got.Step, nil
			}
			next = got.Value
		}
		if !vm.IsCallable(next) {
			err := vm.TypeError("Iterator next must be a function.")
			return rt.Step{}, &err
		}
		vm.Fuel(int32(fr.Index(vm, slotExtra)))
		setCallerSlot(vm, fr, 0, rt.PackSlot(it))
		setCallerSlot(vm, fr, 1, rt.PackSlot(next))
		return rt.Step{Kind: rt.StepDoneEmpty}, nil

	case rt.InputThrew:
		return rt.Step{}, &input.Error
	default:
		return rt.Step{Kind: rt.StepDoneEmpty}, nil
	}
}

func openMethod(vm *rt.VM, fr rt.Frame, method rt.Value) (rt.Step, *rt.Value) {
	fr.SetIndex(vm, slotFlag, 0)
	if !vm.IsCallable(method) {
		err := vm.TypeError("Iterator method must be a function.")
		return rt.Step{}, &err
	}
	return fr.CallSlotsAs(rt.PackSlot(method), fr.Slot(vm, slotOut), nil, rt.StepCallUncounted), nil
}

func callNext(vm *rt.VM, fr rt.Frame, it, next rt.Slot) (rt.Step, *rt.Value) {
	// Resolve next method if not cached, then invoke it with throw interception.
	id, _ := it.Obj()
	direct := next.Get().IsNullish()
	fn := next
	if direct {
		got, thrown := vm.GetStepping(id, vm.Names.Next)
		if thrown != nil {
			return rt.Step{}, thrown
		}
		if got.Kind == rt.GotCall {
			fr.SetIndex(vm, slotFlag, flagReadingNext)
			return got.Step, nil
		}
		fn = rt.PackSlot(got.Value)
	}
	return callNextWith(vm, fr, it, fn, direct), nil
}

func callNextWith(vm *rt.VM, fr rt.Frame, it, fn rt.Slot, direct bool) rt.Step {
	// Choose counted vs uncounted call mode and register a throw handler.
	id, _ := it.Obj()
	uncounted := false
	if int(id) < len(vm.Heap) {
		switch vm.Heap[id].Kind {
		case rt.KindIterHelper:
			uncounted = true
		case rt.KindExoticIter:
			uncounted = direct
		}
	}
	sp := uint32(len(vm.Stack) - fr.Base(vm))
	vm.PushHandler(rt.Handler{PC: rt.ThrewPC, SP: sp})
	kind := rt.StepCall
	if uncounted {
		kind = rt.StepCallUncounted
	}
	return fr.CallSlotsAs(fn, it, nil, kind)
}

func nextStep(vm *rt.VM, sub uint16, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Advance OpNext (single step), OpStep (for...of with exit jump), or OpRest (collect rest).
	switch input.Kind {
	case rt.InputStart:
		return callNext(vm, fr, fr.Slot(vm, slotIt), fr.Slot(vm, slotNextFn))

	case rt.InputReturned:
		if fr.Index(vm, slotFlag) == flagReadingNext {
			fr.SetIndex(vm, slotFlag, 0)
			return callNextWith(vm, fr, fr.Slot(vm, slotIt), input.Slot, true), nil
		}
		var yielded *rt.Value
		if fr.Index(vm, slotFlag) == flagReadingResult {
			fr.SetIndex(vm, slotFlag, 0)
			if v, ok := ItemOf(input.Slot); ok {
				yielded = &v
			}
		} else {
			item, pushed, thrown := ReadResult(vm, input.Slot, &fr)
			if thrown != nil {
				forgetIterator(vm, fr)
				return rt.Step{}, thrown
			}
			if pushed != nil {
				fr.SetIndex(vm, slotFlag, flagReadingResult)
				return *pushed, nil
			}
			yielded = item
		}

		if yielded == nil {
			forgetIterator(vm, fr)
			switch sub {
			case OpStep:
				return rt.Step{Kind: rt.StepJump, Target: fr.Index(vm, slotExtra)}, nil
			case OpRest:
				return rt.Step{Kind: rt.StepDone, Value: fr.Get(vm, slotOut)}, nil
			default:
				return rt.Step{Kind: rt.StepDone, Value: rt.Undef()}, nil
			}
		}

		if sub == OpRest {
			outID, ok := fr.Get(vm, slotOut).AsObj()
			if ok {
				vm.Heap[outID].Items = append(vm.Heap[outID].Items, *yielded)
			}
			return callNext(vm, fr, fr.Slot(vm, slotIt), fr.Slot(vm, slotNextFn))
		}
		return rt.Step{Kind: rt.StepDone, Value: *yielded}, nil

	case rt.InputThrew:
		forgetIterator(vm, fr)
		return rt.Step{}, &input.Error

	default:
		return rt.Step{Kind: rt.StepDoneEmpty}, nil
	}
}

func forgetIterator(vm *rt.VM, fr rt.Frame) {
	// Clear the caller's iterator slot so a failed or finished iterator is not closed.
	setCallerSlot(vm, fr, 0, rt.PackSlot(rt.Undef()))
	setCallerSlot(vm, fr, 1, rt.PackSlot(rt.Undef()))
}

func spreadStep(vm *rt.VM, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Open an iterable and collect all yielded values into the output array.
	switch input.Kind {
	case rt.InputStart:
		if fr.Index(vm, slotFlag) == flagReadingIter {
			src := fr.Get(vm, slotIt)
			sid, ok := src.AsObj()
			if !ok {
				err := vm.TypeError("Value is not iterable.")
				return rt.Step{}, &err
			}
			got, thrown := vm.GetStepping(sid, pstr.SymIterator)
			if thrown != nil {
				return rt.Step{}, thrown
			}
			if got.Kind == rt.GotCall {
				return got.Step, nil
			}
			return spreadOpen(vm, fr, got.Value)
		}
		return fr.CallSlotsAs(fr.Callee(vm), fr.Slot(vm, slotIt), nil, rt.StepCallUncounted), nil

	case rt.InputReturned:
		flag := fr.Index(vm, slotFlag)
		switch flag {
		case flagReadingIter:
			return spreadOpen(vm, fr, input.Slot.Get())
		case 0:
			// Opening call returned the iterator object.
			it := input.Slot.Get()
			id, ok := it.AsObj()
			if !ok {
				err := vm.TypeError("Iterator method result must be an object.")
				return rt.Step{}, &err
			}
			fr.Set(vm, slotIt, it)
			got, thrown := vm.GetStepping(id, vm.Names.Next)
			if thrown != nil {
				return rt.Step{}, thrown
			}
			if got.Kind == rt.GotCall {
				fr.SetIndex(vm, slotFlag, flagReadingMethod)
				return got.Step, nil
			}
			if !vm.IsCallable(got.Value) {
				err := vm.TypeError("Iterator next must be a function.")
				return rt.Step{}, &err
			}
			fr.Set(vm, slotNextFn, got.Value)
			fr.SetIndex(vm, slotFlag, 1)
			return callNext(vm, fr, rt.PackSlot(it), rt.PackSlot(got.Value))
		case flagReadingMethod:
			next := input.Slot.Get()
			if !vm.IsCallable(next) {
				err := vm.TypeError("Iterator next must be a function.")
				return rt.Step{}, &err
			}
			fr.Set(vm, slotNextFn, next)
			fr.SetIndex(vm, slotFlag, 1)
			return callNext(vm, fr, fr.Slot(vm, slotIt), rt.PackSlot(next))
		default:
			var yielded *rt.Value
			if flag == flagReadingResult {
				fr.SetIndex(vm, slotFlag, 1)
				if v, ok := ItemOf(input.Slot); ok {
					yielded = &v
				}
			} else {
				item, pushed, thrown := ReadResult(vm, input.Slot, &fr)
				if thrown != nil {
					return rt.Step{}, thrown
				}
				if pushed != nil {
					fr.SetIndex(vm, slotFlag, flagReadingResult)
					return *pushed, nil
				}
				yielded = item
			}
			if yielded == nil {
				return rt.Step{Kind: rt.StepDone, Value: fr.Get(vm, slotOut)}, nil
			}
			outID, ok := fr.Get(vm, slotOut).AsObj()
			if ok {
				vm.Heap[outID].Items = append(vm.Heap[outID].Items, *yielded)
			}
			return callNext(vm, fr, fr.Slot(vm, slotIt), fr.Slot(vm, slotNextFn))
		}

	case rt.InputThrew:
		return rt.Step{}, &input.Error
	default:
		return rt.Step{Kind: rt.StepDoneEmpty}, nil
	}
}

func spreadOpen(vm *rt.VM, fr rt.Frame, method rt.Value) (rt.Step, *rt.Value) {
	fr.SetIndex(vm, slotFlag, 0)
	if !vm.IsCallable(method) {
		err := vm.TypeError("Iterator method must be a function.")
		return rt.Step{}, &err
	}
	return fr.CallSlotsAs(rt.PackSlot(method), fr.Slot(vm, slotIt), nil, rt.StepCallUncounted), nil
}

func closeStep(vm *rt.VM, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Close an iterator by calling its return() method; quiet mode suppresses errors.
	quiet := fr.Index(vm, slotExtra) != 0
	switch input.Kind {
	case rt.InputStart:
		it := fr.Get(vm, slotIt)
		id, ok := it.AsObj()
		if !ok {
			return rt.Step{Kind: rt.StepDoneEmpty}, nil
		}
		got, thrown := vm.GetStepping(id, vm.Names.Return)
		if thrown != nil {
			if quiet {
				return rt.Step{Kind: rt.StepDoneEmpty}, nil
			}
			return rt.Step{}, thrown
		}
		if got.Kind == rt.GotCall {
			// A throwing getter closes as a failing return() does.
			fr.SetIndex(vm, slotFlag, flagReadingMethod)
			sp := uint32(len(vm.Stack) - fr.Base(vm))
			vm.PushHandler(rt.Handler{PC: rt.ThrewPC, SP: sp})
			return got.Step, nil
		}
		return closeCall(vm, fr, it, got.Value, quiet)

	case rt.InputReturned:
		if fr.Index(vm, slotFlag) == flagReadingMethod {
			fr.SetIndex(vm, slotFlag, 0)
			return closeCall(vm, fr, fr.Get(vm, slotIt), input.Slot.Get(), quiet)
		}
		if !quiet && !isGenerator(vm, fr.Get(vm, slotIt)) {
			if _, ok := input.Slot.Obj(); !ok {
				err := vm.TypeError("Iterator return() result must be an object.")
				return rt.Step{}, &err
			}
		}
		return rt.Step{Kind: rt.StepDoneEmpty}, nil

	case rt.InputThrew:
		if quiet {
			return rt.Step{Kind: rt.StepDoneEmpty}, nil
		}
		return rt.Step{}, &input.Error

	default:
		return rt.Step{Kind: rt.StepDoneEmpty}, nil
	}
}

func closeCall(vm *rt.VM, fr rt.Frame, it, fn rt.Value, quiet bool) (rt.Step, *rt.Value) {
	// Skip when return is nullish; reject non-callable unless quiet.
	if fn.IsNullish() {
		return rt.Step{Kind: rt.StepDoneEmpty}, nil
	}
	if !vm.IsCallable(fn) {
		if quiet {
			return rt.Step{Kind: rt.StepDoneEmpty}, nil
		}
		err := vm.TypeError("Iterator return must be a function.")
		return rt.Step{}, &err
	}
	sp := uint32(len(vm.Stack) - fr.Base(vm))
	vm.PushHandler(rt.Handler{PC: rt.ThrewPC, SP: sp})
	return fr.CallSlotsAs(rt.PackSlot(fn), rt.PackSlot(it), nil, rt.StepCallUncounted), nil
}

func isGenerator(vm *rt.VM, v rt.Value) bool {
	id, ok := v.AsObj()
	return ok && int(id) < len(vm.Heap) && vm.Heap[id].Kind == rt.KindGenerator
}

func callStep(vm *rt.VM, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Invoke a delegated iterator method with zero or one argument.
	switch input.Kind {
	case rt.InputStart:
		var args []rt.Slot
		if fr.Index(vm, callHasArg) != 0 {
			args = []rt.Slot{fr.Slot(vm, callArg)}
		}
		return fr.CallSlotsAs(fr.Callee(vm), fr.This(vm), args, rt.StepCallUncounted), nil
	case rt.InputReturned:
		return rt.Step{Kind: rt.StepDone, Value: input.Slot.Get()}, nil
	case rt.InputThrew:
		return rt.Step{}, &input.Error
	default:
		return rt.Step{Kind: rt.StepDone, Value: rt.Undef()}, nil
	}
}

func resumeStep(vm *rt.VM, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Resume a delegated generator with its requested mode and sent value.
	if input.Kind == rt.InputThrew {
		return rt.Step{}, &input.Error
	}
	genID, ok := fr.Get(vm, resumeGen).AsObj()
	if !ok || vm.Heap[genID].GenNextFn == nil {
		return rt.Step{Kind: rt.StepDone, Value: rt.Undef()}, nil
	}

	// Run the generator's step function and wrap its result as an iterator result
	// object.
	val, done, thrown := vm.Heap[genID].GenNextFn(vm, fr.Index(vm, resumeMode), fr.Get(vm, resumeSent))
	if thrown != nil {
		return rt.Step{}, thrown
	}
	resID := vm.NewObject()
	vm.Define(resID, vm.Names.Value, val)
	vm.Define(resID, vm.Names.Done, rt.BoolVal(done))
	return rt.Step{Kind: rt.StepDone, Value: rt.ObjVal(resID)}, nil
}

func adaptStep(vm *rt.VM, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Step an async-from-sync iterator and settle its step promise.
	promID, _ := fr.Get(vm, adaptPromise).AsObj()
	switch input.Kind {
	case rt.InputStart:
		how := fr.Index(vm, adaptHow)
		var args []rt.Slot
		if fr.Index(vm, adaptHasArg) != 0 {
			args = []rt.Slot{fr.Slot(vm, adaptArg)}
		}
		if how == ByResume {
			return resumeStep(vm, fr, input)
		}
		sp := uint32(len(vm.Stack) - fr.Base(vm))
		vm.PushHandler(rt.Handler{PC: rt.ThrewPC, SP: sp})
		kind := rt.StepCallUncounted
		if how == ByCounted {
			kind = rt.StepCall
		}
		return fr.CallSlotsAs(fr.Callee(vm), fr.Slot(vm, adaptSync), args, kind), nil

	case rt.InputReturned:
		how := fr.Index(vm, adaptHow)
		if how == ByClose {
			// Closing after a missing throw rejects the step promise with a TypeError.
			msg := "The delegated iterator does not provide a throw() method."
			if _, ok := input.Slot.Obj(); !ok {
				msg = "Iterator return() result must be an object."
			}
			err := vm.TypeError(msg)
			settlePromise(vm, promID, 2, err)
			return rt.Step{Kind: rt.StepDone, Value: rt.ObjVal(promID)}, nil
		}
		if how == byParts {
			val, done := PartsOf(vm, input.Slot)
			res := makeIterResult(vm, val, done)
			settlePromise(vm, promID, 1, res)
			return rt.Step{Kind: rt.StepDone, Value: rt.ObjVal(promID)}, nil
		}
		pushed, thrown := ReadParts(vm, input.Slot.Get(), fr)
		if thrown != nil {
			settlePromise(vm, promID, 2, *thrown)
			return rt.Step{Kind: rt.StepDone, Value: rt.ObjVal(promID)}, nil
		}
		if pushed != nil {
			fr.SetIndex(vm, adaptHow, byParts)
			return *pushed, nil
		}
		rid, _ := input.Slot.Obj()
		val, _ := vm.GetObj(rid, vm.Names.Value)
		done, _ := vm.GetObj(rid, vm.Names.Done)
		settlePromise(vm, promID, 1, makeIterResult(vm, val, vm.Truthy(done)))
		return rt.Step{Kind: rt.StepDone, Value: rt.ObjVal(promID)}, nil

	case rt.InputThrew:
		settlePromise(vm, promID, 2, input.Error)
		return rt.Step{Kind: rt.StepDone, Value: rt.ObjVal(promID)}, nil

	default:
		return rt.Step{Kind: rt.StepDone, Value: rt.ObjVal(promID)}, nil
	}
}

func settlePromise(vm *rt.VM, id rt.ID, state rt.PromiseState, val rt.Value) {
	if int(id) < len(vm.Heap) && vm.Heap[id].Kind == rt.KindPromise {
		vm.Heap[id].PromiseSt = state
		vm.Heap[id].PromiseResult = val
	}
}

func makeIterResult(vm *rt.VM, val rt.Value, done bool) rt.Value {
	id := vm.NewObject()
	vm.Define(id, vm.Names.Value, val)
	vm.Define(id, vm.Names.Done, rt.BoolVal(done))
	return rt.ObjVal(id)
}

func asyncOpenStep(vm *rt.VM, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Open an async iterator via [Symbol.asyncIterator] or fall back to [Symbol.iterator].
	switch input.Kind {
	case rt.InputStart:
		src := fr.Get(vm, slotOut)
		sid, ok := src.AsObj()
		if !ok {
			err := vm.TypeError("Value is not async iterable.")
			return rt.Step{}, &err
		}
		got, thrown := vm.GetStepping(sid, pstr.SymAsyncIterator)
		if thrown != nil {
			return rt.Step{}, thrown
		}
		if got.Kind == rt.GotCall {
			fr.SetIndex(vm, slotFlag, flagReadingIter)
			return got.Step, nil
		}
		if !got.Value.IsNullish() {
			return asyncOpenCall(vm, fr, got.Value, false)
		}
		syncGot, thrown := vm.GetStepping(sid, pstr.SymIterator)
		if thrown != nil {
			return rt.Step{}, thrown
		}
		if syncGot.Kind == rt.GotCall {
			fr.SetIndex(vm, slotFlag, flagReadingMethod)
			return syncGot.Step, nil
		}
		return asyncOpenCall(vm, fr, syncGot.Value, true)

	case rt.InputReturned:
		switch fr.Index(vm, slotFlag) {
		case flagReadingIter:
			fr.SetIndex(vm, slotFlag, 0)
			if !input.Slot.Get().IsNullish() {
				return asyncOpenCall(vm, fr, input.Slot.Get(), false)
			}
			sid, _ := fr.Get(vm, slotOut).AsObj()
			syncGot, thrown := vm.GetStepping(sid, pstr.SymIterator)
			if thrown != nil {
				return rt.Step{}, thrown
			}
			if syncGot.Kind == rt.GotCall {
				fr.SetIndex(vm, slotFlag, flagReadingMethod)
				return syncGot.Step, nil
			}
			return asyncOpenCall(vm, fr, syncGot.Value, true)
		case flagReadingMethod:
			fr.SetIndex(vm, slotFlag, 0)
			return asyncOpenCall(vm, fr, input.Slot.Get(), true)
		default:
			it := input.Slot.Get()
			if _, ok := it.AsObj(); !ok {
				err := vm.TypeError("Async iterator method result must be an object.")
				return rt.Step{}, &err
			}
			setCallerSlot(vm, fr, 0, rt.PackSlot(it))
			return rt.Step{Kind: rt.StepDone, Value: it}, nil
		}

	case rt.InputThrew:
		return rt.Step{}, &input.Error
	default:
		return rt.Step{Kind: rt.StepDoneEmpty}, nil
	}
}

func asyncOpenCall(vm *rt.VM, fr rt.Frame, method rt.Value, adapt bool) (rt.Step, *rt.Value) {
	if !vm.IsCallable(method) {
		err := vm.TypeError("Async iterator method must be a function.")
		return rt.Step{}, &err
	}
	if adapt {
		fr.SetIndex(vm, slotExtra, 1)
	}
	return fr.CallSlotsAs(rt.PackSlot(method), fr.Slot(vm, slotOut), nil, rt.StepCallUncounted), nil
}

func resultStep(vm *rt.VM, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Read done then value from an iterator result object, supporting program getters.
	if input.Kind == rt.InputThrew {
		return rt.Step{}, &input.Error
	}
	rid, ok := fr.Get(vm, resObj).AsObj()
	if !ok {
		err := vm.TypeError("Iterator result must be an object.")
		return rt.Step{}, &err
	}
	mode := fr.Index(vm, resFor)
	phase := fr.Index(vm, resAt)

	// On the first resume read done through the stepping getter, queuing a call
	// when it is a getter.
	if input.Kind == rt.InputStart {
		got, thrown := vm.GetStepping(rid, vm.Names.Done)
		if thrown != nil {
			return rt.Step{}, thrown
		}
		if got.Kind == rt.GotCall {
			fr.SetIndex(vm, resAt, 1)
			return got.Step, nil
		}
		return resultAfterDone(vm, fr, rid, mode, got.Value)
	}

	// On the second phase, finish with the done value the getter returned.
	if phase == 1 {
		return resultAfterDone(vm, fr, rid, mode, input.Slot.Get())
	}

	// Phase 2: value getter returned.
	val := input.Slot.Get()
	if mode == forParts {
		done := fr.Get(vm, resDone)
		return rt.Step{Kind: rt.StepDone, Value: vm.NewArray([]rt.Value{val, done})}, nil
	}
	return rt.Step{Kind: rt.StepDone, Value: val}, nil
}

func resultAfterDone(vm *rt.VM, fr rt.Frame, rid rt.ID, mode int, doneVal rt.Value) (rt.Step, *rt.Value) {
	// Short-circuit value read in forItem mode when done is truthy.
	isDone := vm.Truthy(doneVal)
	if mode == forItem && isDone {
		return rt.Step{Kind: rt.StepDone, Value: rt.Uninit()}, nil
	}
	fr.Set(vm, resDone, rt.BoolVal(isDone))
	got, thrown := vm.GetStepping(rid, vm.Names.Value)
	if thrown != nil {
		return rt.Step{}, thrown
	}
	if got.Kind == rt.GotCall {
		fr.SetIndex(vm, resAt, 2)
		return got.Step, nil
	}
	if mode == forParts {
		return rt.Step{Kind: rt.StepDone, Value: vm.NewArray([]rt.Value{got.Value, rt.BoolVal(isDone)})}, nil
	}
	return rt.Step{Kind: rt.StepDone, Value: got.Value}, nil
}

func methodStep(vm *rt.VM, fr rt.Frame, input rt.Input) (rt.Step, *rt.Value) {
	// Read a delegated method (return/throw) via stepping getter and invoke it if present.
	switch input.Kind {
	case rt.InputStart:
		id, ok := fr.Get(vm, mIt).AsObj()
		if !ok {
			return rt.Step{Kind: rt.StepJump, Target: fr.Index(vm, mMissing)}, nil
		}
		key := pstr.Atom(fr.Index(vm, mKey))
		got, thrown := vm.GetStepping(id, key)
		if thrown != nil {
			return rt.Step{}, thrown
		}
		if got.Kind == rt.GotCall {
			return got.Step, nil
		}
		return methodInvoke(vm, fr, got.Value)

	case rt.InputReturned:
		if fr.Index(vm, mCalled) != 0 {
			return rt.Step{Kind: rt.StepDone, Value: input.Slot.Get()}, nil
		}
		return methodInvoke(vm, fr, input.Slot.Get())

	case rt.InputThrew:
		return rt.Step{}, &input.Error
	default:
		return rt.Step{Kind: rt.StepDoneEmpty}, nil
	}
}

func methodInvoke(vm *rt.VM, fr rt.Frame, method rt.Value) (rt.Step, *rt.Value) {
	// Jump to missing target if nullish; validate callable and invoke otherwise.
	if method.IsNullish() {
		return rt.Step{Kind: rt.StepJump, Target: fr.Index(vm, mMissing)}, nil
	}
	if !vm.IsCallable(method) {
		name := vm.Atoms.Text(pstr.Atom(fr.Index(vm, mKey)))
		err := vm.TypeError("Iterator " + name + " must be a function.")
		return rt.Step{}, &err
	}
	fr.SetIndex(vm, mCalled, 1)
	var args []rt.Slot
	if fr.Index(vm, mHasArg) != 0 {
		args = []rt.Slot{fr.Slot(vm, mArg)}
	}
	return fr.CallSlotsAs(rt.PackSlot(method), fr.Slot(vm, mIt), args, rt.StepCallUncounted), nil
}

// RunFrame drives a pushed iteration native frame to completion by executing
// native Call and nested StepPushed transitions against vm.
func RunFrame(vm *rt.VM, sub uint16, fr rt.Frame) (rt.Step, *rt.Value) {
	// Start the top frame and loop until it returns a terminal Step or throws.
	input := rt.Input{Kind: rt.InputStart}
	for {
		st, thrown := Step(vm, sub, fr, input)
		if thrown != nil {
			vm.PopFrame()
			return rt.Step{}, thrown
		}
		switch st.Kind {
		case rt.StepDone, rt.StepDoneEmpty, rt.StepJump:
			vm.PopFrame()
			return st, nil

		case rt.StepCall, rt.StepCallUncounted:
			args := make([]rt.Value, len(st.Args))
			for i, a := range st.Args {
				args[i] = a.Get()
			}
			res, err := vm.Call(st.Callee.Get(), st.This.Get(), args)
			if err != nil {
				input = rt.Input{Kind: rt.InputThrew, Error: *err}
			} else {
				input = rt.Input{Kind: rt.InputReturned, Slot: rt.PackSlot(res)}
			}

		case rt.StepPushed:
			childIdx := len(vm.Frames) - 1
			childSub := vm.Frames[childIdx].Sub
			childStep, err := RunFrame(vm, childSub, rt.Frame{Idx: childIdx})
			if err != nil {
				input = rt.Input{Kind: rt.InputThrew, Error: *err}
			} else {
				input = rt.Input{Kind: rt.InputReturned, Slot: rt.PackSlot(childStep.Value)}
			}
		}
	}
}
