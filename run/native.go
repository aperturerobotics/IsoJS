package run

import (
	"errors"
	"strconv"
	"sync/atomic"
)

// Continuation PCs for native frames: returned value, caught throw, initial start, or generator finish.
const (
	// NativeReturned is the continuation PC a native frame gets when a call it
	// made returned.
	NativeReturned = 0
	// NativeThrew is the continuation PC a native frame gets when a call it made
	// threw.
	NativeThrew = 1
	// NativeStart is the continuation PC a native frame gets when it starts.
	NativeStart = 2
	// NativeFinished is the continuation PC a native frame gets when its generator
	// finished.
	NativeFinished = 3
)

// NativeOp identifies the step function a native frame runs, serialized by its numeric code in snapshots.
type NativeOp uint16

const (
	// NativeArrayEach is the NativeOp of the array each step, which a built-in
	// installs with RegisterStep.
	NativeArrayEach NativeOp = iota
	// NativeArrayReduce is the NativeOp of the array reduce step, which a built-in
	// installs with RegisterStep.
	NativeArrayReduce
	// NativeSortWith is the NativeOp of the sort with step, which a built-in
	// installs with RegisterStep.
	NativeSortWith
	// NativeArrayFromIterable is the NativeOp of the array from iterable step,
	// which a built-in installs with RegisterStep.
	NativeArrayFromIterable
	// NativeFillCollection is the NativeOp of the fill collection step, which a
	// built-in installs with RegisterStep.
	NativeFillCollection
	// NativeSettle is the NativeOp of the settle step, which a built-in installs
	// with RegisterStep.
	NativeSettle
	// NativeCallList is the NativeOp of the call list step, which this package
	// runs until a built-in installs another.
	NativeCallList
	// NativeMapForEach is the NativeOp of the map for each step, which a built-in
	// installs with RegisterStep.
	NativeMapForEach
	// NativeFlatMap is the NativeOp of the flat map step, which a built-in
	// installs with RegisterStep.
	NativeFlatMap
	// NativeArrayFromLike is the NativeOp of the array from array-like step, which
	// a built-in installs with RegisterStep.
	NativeArrayFromLike
	// NativeToLocaleString is the NativeOp of the to locale string step, which a
	// built-in installs with RegisterStep.
	NativeToLocaleString
	// NativeGroupBy is the NativeOp of the group by step, which a built-in
	// installs with RegisterStep.
	NativeGroupBy
	// NativeReplaceWith is the NativeOp of the replace with step, which a built-in
	// installs with RegisterStep.
	NativeReplaceWith
	// NativeIterConsume is the NativeOp of the iterator consume step, which a
	// built-in installs with RegisterStep.
	NativeIterConsume
	// NativeRevive is the NativeOp of the revive step, which a built-in installs
	// with RegisterStep.
	NativeRevive
	// NativeInvoke is the NativeOp of the invoke step, which a built-in installs
	// with RegisterStep.
	NativeInvoke
	// NativeArrays is a NativeOp for array built-ins, with the frame's Sub
	// choosing the member and a built-in installing the step with RegisterStep.
	NativeArrays
	// NativeIterators is a NativeOp for iterator built-ins, with the frame's Sub
	// choosing the member and a built-in installing the step with RegisterStep.
	NativeIterators
	// NativeCollections is a NativeOp for collection built-ins, with the frame's
	// Sub choosing the member and a built-in installing the step with
	// RegisterStep.
	NativeCollections
	// NativeCallbacks is a NativeOp for callback built-ins, with the frame's Sub
	// choosing the member and a built-in installing the step with RegisterStep.
	NativeCallbacks
	// NativeIteration is a NativeOp for iteration built-ins, with the frame's Sub
	// choosing the member and a built-in installing the step with RegisterStep.
	NativeIteration
	// NativeConvert is a NativeOp for conversion built-ins, with the frame's Sub
	// choosing the member and a built-in installing the step with RegisterStep.
	NativeConvert
	// NativeEntryPause parks a frame at entry or blocks on a cooperative host call; never serialized.
	NativeEntryPause
)

var serializableNativeOps = [22]NativeOp{
	NativeArrayEach,
	NativeArrayReduce,
	NativeSortWith,
	NativeArrayFromIterable,
	NativeFillCollection,
	NativeSettle,
	NativeCallList,
	NativeMapForEach,
	NativeFlatMap,
	NativeArrayFromLike,
	NativeToLocaleString,
	NativeGroupBy,
	NativeReplaceWith,
	NativeIterConsume,
	NativeRevive,
	NativeInvoke,
	NativeArrays,
	NativeIterators,
	NativeCollections,
	NativeCallbacks,
	NativeIteration,
	NativeConvert,
}

// Code returns the numeric wire code for the NativeOp.
func (op NativeOp) Code() uint16 {
	return uint16(op)
}

// NativeOpFromCode decodes a serialized NativeOp code, rejecting out-of-range and non-snapshot ops.
func NativeOpFromCode(code uint16) (NativeOp, bool) {
	if int(code) >= len(serializableNativeOps) {
		return 0, false
	}
	return serializableNativeOps[code], true
}

// InputKind discriminates what a native frame continues with.
type InputKind uint8

const (
	// InputKindStart means the frame is starting.
	InputKindStart InputKind = iota
	// InputKindReturned means a call the frame made returned the value in Slot.
	InputKindReturned
	// InputKindThrew means a call the frame made threw the value in Threw.
	InputKindThrew
	// InputKindFinished means the frame's generator finished with the value in
	// Slot.
	InputKindFinished
)

// Input carries the continuation event delivered to a native frame step.
type Input struct {
	// Kind says which of the other fields the event uses.
	Kind InputKind
	// Slot is the returned or finished value.
	Slot Slot
	// Threw is the thrown value.
	Threw Value
}

// InputStart returns the input for a frame that is starting.
func InputStart() Input { return Input{Kind: InputKindStart} }

// InputReturned returns the input for a call that returned s.
func InputReturned(s Slot) Input { return Input{Kind: InputKindReturned, Slot: s} }

// InputThrew returns the input for a call that threw v.
func InputThrew(v Value) Input { return Input{Kind: InputKindThrew, Threw: v} }

// InputFinished returns the input for a generator that finished with s.
func InputFinished(s Slot) Input { return Input{Kind: InputKindFinished, Slot: s} }

// StepKind discriminates what a native step asks of the VM dispatch loop.
type StepKind uint8

const (
	// StepKindCall asks the dispatch loop to make the call whose callee, this and
	// Argc arguments were pushed.
	StepKindCall StepKind = iota
	// StepKindPushed reports that a frame was pushed for the dispatch loop to run.
	StepKindPushed
	// StepKindPause pauses the run.
	StepKindPause
	// StepKindDoneEmpty finishes the frame with no value of its own.
	StepKindDoneEmpty
	// StepKindCallUncounted asks for a call like StepKindCall, which this package
	// builds with StepCallUncounted.
	StepKindCallUncounted
	// StepKindCallSettling asks for a call like StepKindCall, which this package
	// builds with StepCallSettling.
	StepKindCallSettling
	// StepKindDone finishes the frame with the value in Val.
	StepKindDone
)

// StepCall returns a step that makes a call with argc arguments.
func StepCall(argc int) Step { return Step{Kind: StepKindCall, Argc: argc} }

// StepPushed returns a step reporting that a frame was pushed.
func StepPushed() Step { return Step{Kind: StepKindPushed} }

// StepPause returns a step that pauses the run.
func StepPause() Step { return Step{Kind: StepKindPause} }

// StepDoneEmpty returns a step that finishes the frame with no value of its own.
func StepDoneEmpty() Step { return Step{Kind: StepKindDoneEmpty} }

// StepCallUncounted returns a call step of kind StepKindCallUncounted with argc
// arguments.
func StepCallUncounted(argc int) Step { return Step{Kind: StepKindCallUncounted, Argc: argc} }

// StepCallSettling returns a call step of kind StepKindCallSettling with argc
// arguments.
func StepCallSettling(argc int) Step { return Step{Kind: StepKindCallSettling, Argc: argc} }

// StepDone returns a step that finishes the frame with v.
func StepDone(v Value) Step { return Step{Kind: StepKindDone, Val: v} }

// Proto returns the synthetic FuncProto shared by all native frames (4 OpNop slots for continuation PCs).
func Proto() FuncProto {
	return FuncProto{
		Code:      []Op{OpNop, OpNop, OpNop, OpNop},
		Meta:      EmptyProtoMeta(),
		SourceTag: ProgramSourceTag,
	}
}

// StepFunc is the step of one NativeOp: sub selects a family member, fr addresses the frame's slots.
type StepFunc func(vm *VM, sub uint16, fr Frame, input Input) (Step, error)

// nativeSteps holds the step of each serializable NativeOp, installed by the built-ins that own them. A nil
// pointer means no built-in installed one, and NativeCallList then runs this package's own step.
var nativeSteps [len(serializableNativeOps)]atomic.Pointer[StepFunc]

// callListOp is the step NativeCallList runs until a built-in installs another.
func callListOp(vm *VM, _ uint16, fr Frame, input Input) (Step, error) {
	return callListStep(vm, fr, input)
}

// stepFor returns the step installed for op, or nil when there is none; op must be below len(nativeSteps).
func stepFor(op NativeOp) StepFunc {
	if p := nativeSteps[op].Load(); p != nil {
		return *p
	}
	if op == NativeCallList {
		return callListOp
	}
	return nil
}

// RegisterStep installs the step function a built-in runs for op. NativeEntryPause cannot be registered.
func RegisterStep(op NativeOp, fn StepFunc) {
	if int(op) >= len(nativeSteps) {
		panic("native op " + strconv.FormatUint(uint64(op), 10) + " has no registrable step")
	}
	nativeSteps[op].Store(&fn)
}

// RegisterForOf installs a ForOf built-in as op's step.
func RegisterForOf(op NativeOp, c ForOf) {
	RegisterStep(op, func(vm *VM, _ uint16, fr Frame, input Input) (Step, error) {
		return ForOfStep(c, vm, fr, input)
	})
}

// StepOp runs one step of the native frame of op (and family member sub) whose slots start at base.
func StepOp(vm *VM, op NativeOp, sub uint16, base int, input Input) (Step, error) {
	// A frame parked at entry pauses; any other sub blocks on a cooperative host call.
	if op == NativeEntryPause {
		if sub == 0 {
			return StepPause(), nil
		}
		if vm.Host == nil || vm.Host.BlockStep == nil {
			return Step{}, errors.New("native frame blocks on host call " + strconv.FormatUint(uint64(sub), 10) + " with no host to serve it")
		}
		return vm.Host.BlockStep(vm, sub)
	}

	// Run the step installed for op.
	if int(op) >= len(nativeSteps) {
		return Step{}, errors.New("native op " + strconv.FormatUint(uint64(op), 10) + " has no step installed")
	}
	fn := stepFor(op)
	if fn == nil {
		return Step{}, errors.New("native op " + strconv.FormatUint(uint64(op), 10) + " has no step installed")
	}
	return fn(vm, sub, NewFrame(base), input)
}

// StepFrame runs one step of the innermost native frame with input.
func StepFrame(vm *VM, input Input) (Step, error) {
	if len(vm.NativeFrames) == 0 {
		return Step{}, errors.New("no native frame to step")
	}
	top := vm.NativeFrames[len(vm.NativeFrames)-1]
	return StepOp(vm, top.Op, top.Sub, top.Base, input)
}

// FlowKind discriminates what a ForOf body requests after processing an item.
type FlowKind uint8

const (
	// FlowKindNext goes on to the next item.
	FlowKindNext FlowKind = iota
	// FlowKindStop stops the loop with the value in Val.
	FlowKindStop
	// FlowKindCall makes the call in Step.
	FlowKindCall
)

// FlowNext returns a flow that goes on to the next item.
func FlowNext() Flow { return Flow{Kind: FlowKindNext} }

// FlowStop returns a flow that stops the loop with v.
func FlowStop(v Value) Flow { return Flow{Kind: FlowKindStop, Val: v} }

// FlowCall returns a flow that makes the call s.
func FlowCall(s Step) Flow { return Flow{Kind: FlowKindCall, Step: s} }

// ForOf is a built-in that iterates a value as for...of does: Item runs for each value, Finish gives the result
// once the iterator is done. The optional hooks ForOfReturner, ForOfStopper, ForOfDoner, and ForOfAfterer refine it.
type ForOf interface {
	// Item handles one value of the iteration.
	Item(vm *VM, fr Frame, x Value) (Flow, error)
	// Finish gives the built-in's result once the iterator is done.
	Finish(vm *VM, fr Frame) (Value, error)
}

// ForOfReturner handles what a call the body made returned; without it the loop goes on.
type ForOfReturner interface {
	// Returned handles what a call the body made returned in r.
	Returned(vm *VM, fr Frame, r Slot) (Flow, error)
}

// ForOfStopper runs when the body stopped the loop and the iterator closed.
type ForOfStopper interface {
	// Stopped runs when the body stopped the loop and the iterator closed.
	Stopped(vm *VM)
}

// ForOfDoner replaces finishing with Finish once the iterator is done; its next step goes to After.
type ForOfDoner interface {
	// Done replaces finishing once the iterator is done.
	Done(vm *VM, fr Frame) (Step, error)
}

// ForOfAfterer is the step after Done called; without it the frame finishes with undefined.
type ForOfAfterer interface {
	// After takes the step after Done called.
	After(vm *VM, fr Frame, input Input) (Step, error)
}

// forOfReturned runs c's Returned hook, or goes on to the next value.
func forOfReturned(c ForOf, vm *VM, fr Frame, r Slot) (Flow, error) {
	if h, ok := c.(ForOfReturner); ok {
		return h.Returned(vm, fr, r)
	}
	return FlowNext(), nil
}

// forOfStopped runs c's Stopped hook when it has one.
func forOfStopped(c ForOf, vm *VM) {
	if h, ok := c.(ForOfStopper); ok {
		h.Stopped(vm)
	}
}

// forOfDone runs c's Done hook, or finishes with Finish.
func forOfDone(c ForOf, vm *VM, fr Frame) (Step, error) {
	if h, ok := c.(ForOfDoner); ok {
		return h.Done(vm, fr)
	}
	v, err := c.Finish(vm, fr)
	if err != nil {
		return Step{}, err
	}
	return StepDone(v), nil
}

// forOfAfter runs c's After hook, or finishes with undefined.
func forOfAfter(c ForOf, vm *VM, fr Frame, input Input) (Step, error) {
	if h, ok := c.(ForOfAfterer); ok {
		return h.After(vm, fr, input)
	}
	return StepDone(UndefValue()), nil
}

// EntryGet reads entry[0] or entry[1] for a ForOf body, invoking program getters with throw handling.
// It uses three frame slots starting at 'at': [entry, getterStage, savedKey].
func EntryGet(vm *VM, fr Frame, x Value, at int, index int) (EntryGetResult, error) {
	// Store the entry and read property "0" or "1" with stepping getter support.
	fr.Set(vm, at, x)
	keyName := "1"
	if index == 0 {
		keyName = "0"
	}
	key := vm.Atoms.InternStatic(keyName)
	got, err := vm.GetSteppingValue(x, key)
	if err != nil {
		return EntryGetResult{}, err
	}

	// Return a plain value at once, or stage a getter call under a throw handler.
	if got.Kind == GotValue {
		return EntryGetResult{Val: got.Value}, nil
	}
	fr.SetIndex(vm, at+1, index+1)
	sp := uint32(len(vm.Stack) - 2 - fr.base)
	vm.Handlers = append(vm.Handlers, Handler{
		PC: uint32(NativeThrew),
		SP: sp,
	})
	fl := FlowCall(got.Step)
	return EntryGetResult{Flow: &fl, Pending: true}, nil
}

// EntryGetter reports which entry getter (0 or 1) just returned, clearing the stage slot.
func EntryGetter(vm *VM, fr Frame, at int) (int, bool) {
	// Read and reset the getter stage slot; 0 means no getter was active.
	stage := fr.Index(vm, at+1)
	fr.SetIndex(vm, at+1, 0)
	if stage == 0 {
		return 0, false
	}
	return stage - 1, true
}

// KeptEntry returns the entry value stored by EntryGet at slot 'at'.
func KeptEntry(vm *VM, fr Frame, at int) Value {
	return fr.Get(vm, at)
}

// ReadEntry reads both elements (0 then 1) of an entry using EntryGet.
func ReadEntry(vm *VM, fr Frame, x Value, at int) (EntryReadResult, error) {
	// Read element 0 first; continue synchronously to element 1 unless a getter paused.
	res, err := EntryGet(vm, fr, x, at, 0)
	if err != nil {
		return EntryReadResult{}, err
	}
	if res.Pending {
		return EntryReadResult{Flow: res.Flow, Pending: true}, nil
	}
	return readEntryValue(vm, fr, res.Val, at)
}

// EntryRead continues ReadEntry after a program getter returned r.
func EntryRead(vm *VM, fr Frame, r Value, at int) (EntryReadResult, error) {
	idx, ok := EntryGetter(vm, fr, at)
	if ok && idx == 0 {
		return readEntryValue(vm, fr, r, at)
	}
	return EntryReadResult{Key: fr.Get(vm, at+2), Val: r}, nil
}

func readEntryValue(vm *VM, fr Frame, k Value, at int) (EntryReadResult, error) {
	// Save the key in slot at+2 and read property "1" of the kept entry.
	x := fr.Get(vm, at)
	fr.Set(vm, at+2, k)
	res, err := EntryGet(vm, fr, x, at, 1)
	if err != nil {
		return EntryReadResult{}, err
	}
	if res.Pending {
		return EntryReadResult{Flow: res.Flow, Pending: true}, nil
	}
	return EntryReadResult{Key: k, Val: res.Val}, nil
}

// ForOf frame slot layout: the first ForOfSlots slots belong to the loop state machine.
const (
	loopSource = 0
	loopIt     = 1
	loopNext   = 2
	loopPhase  = 3
	loopStash  = 4
	// ForOfSlots is the number of slots the loop state machine owns.
	ForOfSlots = 5
)

// ForOf loop state machine phases.
const (
	phaseOpening         = 0
	phaseStepping        = 1
	phaseBody            = 2
	phaseClosing         = 3
	phaseClosingThrow    = 4
	phaseStep            = 5
	phaseStartLoop       = 6
	phaseAfter           = 7
	phaseReadMethod      = 8
	phaseReadOpened      = 9
	phaseReadResult      = 10
	phaseReadNext        = 11
	phaseReadReturn      = 12
	phaseReadReturnThrow = 13
)

// EnterForOf pushes a ForOf native frame over source with own slots following the loop's slots.
func EnterForOf(vm *VM, op NativeOp, callee ID, this Value, source Value, own []Value) (Value, error) {
	return EnterForOfSub(vm, op, 0, callee, this, source, own)
}

// EnterForOfSub pushes a ForOf native frame with a family sub-op over source.
func EnterForOfSub(vm *VM, op NativeOp, sub uint16, callee ID, this Value, source Value, own []Value) (Value, error) {
	// Pack the 5 loop header slots followed by the built-in's own slots.
	slots := make([]Value, ForOfSlots+len(own))
	slots[loopSource] = source
	slots[loopIt] = UndefValue()
	slots[loopNext] = UndefValue()
	slots[loopPhase] = NumValue(float64(phaseStartLoop))
	slots[loopStash] = UndefValue()
	copy(slots[ForOfSlots:], own)
	return vm.EnterNativeSub(op, sub, callee, this, slots)
}

// EnterAfterLoopSub pushes a ForOf frame that begins directly at the After phase.
func EnterAfterLoopSub(vm *VM, op NativeOp, sub uint16, callee ID, this Value, own []Value) (Value, error) {
	// Initialize loop header slots in phaseAfter so ForOfStep dispatches straight to After.
	slots := make([]Value, ForOfSlots+len(own))
	slots[loopSource] = UndefValue()
	slots[loopIt] = UndefValue()
	slots[loopNext] = UndefValue()
	slots[loopPhase] = NumValue(float64(phaseAfter))
	slots[loopStash] = UndefValue()
	copy(slots[ForOfSlots:], own)
	return vm.EnterNativeSub(op, sub, callee, this, slots)
}

// EnterForOfRecord pushes a ForOf frame over an already-open iterator record.
func EnterForOfRecord(vm *VM, op NativeOp, callee ID, this Value, it Value, next Value, own []Value) (Value, error) {
	return EnterForOfRecordSub(vm, op, 0, callee, this, it, next, own)
}

// EnterForOfRecordSub pushes a ForOf frame with sub-op over an already-open iterator record.
func EnterForOfRecordSub(vm *VM, op NativeOp, sub uint16, callee ID, this Value, it Value, next Value, own []Value) (Value, error) {
	// Store the open iterator and cached next method, starting in phaseStep.
	slots := make([]Value, ForOfSlots+len(own))
	slots[loopSource] = UndefValue()
	slots[loopIt] = it
	slots[loopNext] = next
	slots[loopPhase] = NumValue(float64(phaseStep))
	slots[loopStash] = UndefValue()
	copy(slots[ForOfSlots:], own)
	return vm.EnterNativeSub(op, sub, callee, this, slots)
}

// ForOfStep drives the state machine of a ForOf native frame for one dispatch turn.
func ForOfStep(c ForOf, vm *VM, fr Frame, input Input) (Step, error) {
	// Short-circuit straight to After once the iterator has completed.
	phase := fr.Index(vm, loopPhase)
	if phase == phaseAfter {
		return forOfAfter(c, vm, fr, input)
	}

	// Track a getter call that handling the input leaves pending.
	var pendingFlow *Flow
	var pendingErr error
	hasPending := false

	// Process continuation input according to the active loop phase.
	switch input.Kind {
	case InputKindStart:
		// Fall through to opening or stepping.
	case InputKindReturned:
		step, done, newPhase, fl, flErr, flSet, err := handleForOfReturned(c, vm, fr, phase, input.Slot)
		if err != nil {
			return Step{}, err
		}
		if done {
			return step, nil
		}
		phase = newPhase
		if flSet {
			pendingFlow = fl
			pendingErr = flErr
			hasPending = true
		}
	case InputKindFinished:
		if phase == phaseStep {
			return loopDone(c, vm, fr)
		}
		return closeDone(c, vm, fr, nil)
	case InputKindThrew:
		if phase == phaseBody {
			return closeIter(c, vm, fr, UndefValue(), input.Threw, true)
		}
		if phase == phaseClosing {
			return Step{}, ThrowValue(input.Threw)
		}
		return closeDone(c, vm, fr, nil)
	}

	// Open the source iterator when entering the loop for the first time.
	if phase == phaseStartLoop {
		step, paused, err := startForOfLoop(vm, fr)
		if err != nil {
			return Step{}, err
		}
		if paused {
			return step, nil
		}
	}

	// Advance through synchronous items until a call is needed, the body stops, or the iterator finishes.
	for {
		if hasPending {
			hasPending = false
			if pendingErr != nil {
				// Only a thrown value closes the iterator; other failures end the run as they are.
				errVal, thrown := UnwrapVMError(pendingErr)
				if !thrown {
					return Step{}, pendingErr
				}
				return closeIter(c, vm, fr, UndefValue(), errVal, true)
			}
			switch pendingFlow.Kind {
			case FlowKindNext:
				vm.FuelStep()
			case FlowKindStop:
				return closeIter(c, vm, fr, pendingFlow.Val, UndefValue(), false)
			case FlowKindCall:
				fr.SetIndex(vm, loopPhase, phaseBody)
				return pendingFlow.Step, nil
			}
		}

		item, hasItem, step, paused, err := nextForOfItem(c, vm, fr)
		if err != nil {
			return Step{}, err
		}
		if paused {
			return step, nil
		}
		if !hasItem {
			return loopDone(c, vm, fr)
		}

		fr.SetIndex(vm, loopPhase, phaseBody)
		fl, flErr := c.Item(vm, fr, item)
		pendingFlow = &fl
		pendingErr = flErr
		hasPending = true
	}
}

func handleForOfReturned(
	c ForOf,
	vm *VM,
	fr Frame,
	phase int,
	r Slot,
) (Step, bool, int, *Flow, error, bool, error) {
	switch phase {
	case phaseOpening, phaseReadOpened:
		step, paused, err := finishOpenIterator(vm, fr, phase, r)
		if err != nil {
			return Step{}, false, phase, nil, nil, false, err
		}
		if paused {
			return step, true, phase, nil, nil, false, nil
		}
		return Step{}, false, phaseStep, nil, nil, false, nil

	case phaseStepping, phaseReadResult:
		val, hasVal, step, paused, err := finishStepResult(vm, fr, phase, r)
		if err != nil {
			return Step{}, false, phase, nil, nil, false, err
		}
		if paused {
			return step, true, phase, nil, nil, false, nil
		}
		if !hasVal {
			s, err := loopDone(c, vm, fr)
			return s, true, phase, nil, nil, false, err
		}
		fr.SetIndex(vm, loopPhase, phaseBody)
		fl, flErr := c.Item(vm, fr, val)
		return Step{}, false, phaseBody, &fl, flErr, true, nil

	case phaseReadMethod:
		open := fr.Index(vm, loopStash)
		step, paused, err := openWith(vm, fr, r.Get(), open)
		if err != nil {
			return Step{}, false, phase, nil, nil, false, err
		}
		if paused {
			return step, true, phase, nil, nil, false, nil
		}
		return Step{}, false, phaseStep, nil, nil, false, nil

	case phaseReadNext:
		it := fr.Slot(vm, loopIt)
		s, err := callNext(vm, fr, it, r, true)
		return s, true, phaseStepping, nil, nil, false, err

	case phaseReadReturn, phaseReadReturnThrow:
		nextPhase := phaseClosingThrow
		if phase == phaseReadReturn {
			nextPhase = phaseClosing
		}
		fr.SetIndex(vm, loopPhase, nextPhase)
		s, err := closeWith(c, vm, fr, r.Get())
		return s, true, nextPhase, nil, nil, false, err

	case phaseStep:
		fr.SetIndex(vm, loopPhase, phaseBody)
		fl, flErr := c.Item(vm, fr, r.Get())
		return Step{}, false, phaseBody, &fl, flErr, true, nil

	case phaseBody:
		fr.SetIndex(vm, loopPhase, phaseBody)
		fl, flErr := forOfReturned(c, vm, fr, r)
		return Step{}, false, phaseBody, &fl, flErr, true, nil

	case phaseClosing:
		s, err := closeDone(c, vm, fr, &r)
		return s, true, phase, nil, nil, false, err

	default:
		s, err := closeDone(c, vm, fr, nil)
		return s, true, phase, nil, nil, false, err
	}
}

func finishOpenIterator(vm *VM, fr Frame, phase int, r Slot) (Step, bool, error) {
	// Resolve the opened iterator and its 'next' method, handling program getters on 'next'.
	var it, next Value
	if phase == phaseReadOpened {
		it = fr.Get(vm, loopIt)
		next = r.Get()
	} else {
		it = r.Get()
		id, ok := it.AsObj()
		if !ok {
			return Step{}, false, ThrowValue(vm.TypeError("Iterator method result must be an object."))
		}
		got, err := vm.GetStepping(id, vm.Names.Next)
		if err != nil {
			return Step{}, false, err
		}
		if got.Kind == GotCall {
			fr.Set(vm, loopIt, it)
			fr.SetIndex(vm, loopPhase, phaseReadOpened)
			return got.Step, true, nil
		}
		next = got.Value
	}

	// Require a callable next method and charge fuel for the open count.
	if !vm.IsCallable(next) {
		return Step{}, false, ThrowValue(vm.TypeError("Iterator next must be a function."))
	}
	open := fr.Index(vm, loopStash)
	vm.Fuel(open)
	source := fr.Get(vm, loopSource)

	// Record the next read and store the iterator and its next method.
	recorded, err := vm.RecordNextRead(source, it, next)
	if err != nil {
		return Step{}, false, err
	}
	fr.Set(vm, loopIt, it)
	fr.Set(vm, loopNext, recorded)
	return Step{}, false, nil
}

func finishStepResult(vm *VM, fr Frame, phase int, r Slot) (Value, bool, Step, bool, error) {
	// Unpack an iterator result object or resume after a done/value getter returned.
	if phase == phaseReadResult {
		v := r.Get()
		if v.Kind == ValUninit {
			return UndefValue(), false, Step{}, false, nil
		}
		return v, true, Step{}, false, nil
	}
	val, hasVal, step, err := vm.ReadIterResult(r)
	if err != nil {
		return UndefValue(), false, Step{}, false, err
	}
	if step != nil {
		fr.SetIndex(vm, loopPhase, phaseReadResult)
		return UndefValue(), false, *step, true, nil
	}
	return val, hasVal, Step{}, false, nil
}

func startForOfLoop(vm *VM, fr Frame) (Step, bool, error) {
	// Look up Symbol.iterator on non-native sources, then open the iterator.
	source := fr.Get(vm, loopSource)
	open := vm.OpenFuel(source, IterForOf)
	method := UndefValue()
	if id, ok := source.AsObj(); ok && !vm.Walks(source) && !isBuiltinIterator(vm, id) {
		got, err := vm.GetStepping(id, SymIterator)
		if err != nil {
			return Step{}, false, err
		}
		if got.Kind == GotCall {
			fr.SetIndex(vm, loopStash, open)
			fr.SetIndex(vm, loopPhase, phaseReadMethod)
			return got.Step, true, nil
		}
		method = got.Value
	}
	return openWith(vm, fr, method, open)
}

func openWith(vm *VM, fr Frame, method Value, open int) (Step, bool, error) {
	// Open natively when no custom Symbol.iterator method is present; otherwise invoke method().
	source := fr.Get(vm, loopSource)
	if method.IsNullish() {
		it, err := vm.GetIterator(source)
		if err != nil {
			return Step{}, false, err
		}
		vm.Fuel(open)
		next, err := vm.RecordNextOf(source, it)
		if err != nil {
			return Step{}, false, err
		}
		fr.Set(vm, loopIt, it)
		fr.Set(vm, loopNext, next)
		fr.SetIndex(vm, loopPhase, phaseStartLoop)
		return Step{}, false, nil
	}

	// Require a callable iterator method, then call it with the source as this.
	if !vm.IsCallable(method) {
		return Step{}, false, ThrowValue(vm.TypeError("Iterator method must be a function."))
	}
	fr.SetIndex(vm, loopStash, open)
	fr.SetIndex(vm, loopPhase, phaseOpening)
	s, err := fr.CallSlotsAs(vm, PackSlot(method), PackSlot(source), StepCallUncounted)
	return s, true, err
}

func nextForOfItem(c ForOf, vm *VM, fr Frame) (Value, bool, Step, bool, error) {
	// Pull the next value from a built-in iterator, generator, or custom next() method.
	it := fr.Get(vm, loopIt)
	next := fr.Get(vm, loopNext)
	id, ok := it.AsObj()
	if !ok {
		return UndefValue(), false, Step{}, false, nil
	}
	direct := next.IsNullish()
	kind := vm.Heap[id].Kind

	// Step built-in iterators directly and resume generators through NativeResume.
	switch {
	case direct && (kind == KindArrayIter || kind == KindMapIter || kind == KindStrIter || kind == KindListIter):
		v, ok, err := vm.IterStepWith(it, next)
		return v, ok, Step{}, false, err

	case kind == KindGenerator:
		fr.SetIndex(vm, loopPhase, phaseStep)
		res, err := vm.NativeResume(id, 0, UndefValue())
		if err != nil {
			return UndefValue(), false, Step{}, false, err
		}
		if res == nil {
			return UndefValue(), false, StepPushed(), true, nil
		}
		if res.Done {
			return UndefValue(), false, Step{}, false, nil
		}
		return res.Value, true, Step{}, false, nil

	default:
		uncounted := kind == KindIterHelper || (kind == KindExoticIter && direct)
		fn := next
		if direct {
			got, err := vm.GetStepping(id, vm.Names.Next)
			if err != nil {
				return UndefValue(), false, Step{}, false, err
			}
			if got.Kind == GotCall {
				fr.SetIndex(vm, loopPhase, phaseReadNext)
				return UndefValue(), false, got.Step, true, nil
			}
			fn = got.Value
		}
		s, err := callNext(vm, fr, PackSlot(it), PackSlot(fn), uncounted)
		return UndefValue(), false, s, true, err
	}
}

func callNext(vm *VM, fr Frame, it Slot, fn Slot, uncounted bool) (Step, error) {
	fr.SetIndex(vm, loopPhase, phaseStepping)
	mode := StepCall
	if uncounted {
		mode = StepCallUncounted
	}
	return fr.CallSlotsAs(vm, fn, it, mode)
}

func loopDone(c ForOf, vm *VM, fr Frame) (Step, error) {
	fr.SetIndex(vm, loopPhase, phaseAfter)
	return forOfDone(c, vm, fr)
}

func isBuiltinIterator(vm *VM, id ID) bool {
	if int(id) >= len(vm.Heap) {
		return false
	}
	switch vm.Heap[id].Kind {
	case KindGenerator, KindArrayIter, KindMapIter, KindStrIter, KindListIter, KindArguments:
		return true
	default:
		return false
	}
}

func closeIter(c ForOf, vm *VM, fr Frame, result Value, errVal Value, throwing bool) (Step, error) {
	// Skip closing on fatal VM errors; otherwise stash the outcome and close the iterator.
	if throwing && vm.Fatal != nil {
		return Step{}, ThrowValue(errVal)
	}
	stash := result
	phase := phaseClosing
	if throwing {
		stash = errVal
		phase = phaseClosingThrow
	}
	fr.Set(vm, loopStash, stash)
	fr.SetIndex(vm, loopPhase, phase)

	// Without an iterator object there is nothing to close.
	it := fr.Get(vm, loopIt)
	id, ok := it.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		return closeDone(c, vm, fr, nil)
	}

	// Close suspended generators via NativeResume; close custom iterators via their return() method.
	o := vm.Heap[id]
	switch o.Kind {
	case KindGenerator:
		if o.GenState == GenSuspendedStart || o.GenState == GenSuspendedYield {
			sp := uint32(len(vm.Stack) - fr.base)
			vm.Handlers = append(vm.Handlers, Handler{
				PC: uint32(NativeThrew),
				SP: sp,
			})
			res, err := vm.NativeResume(id, 1, UndefValue())
			if err != nil {
				if throwing {
					return closeDone(c, vm, fr, nil)
				}
				return Step{}, err
			}
			if res == nil {
				return StepPushed(), nil
			}
		}
		return closeDone(c, vm, fr, nil)

	case KindArrayIter, KindMapIter, KindStrIter, KindListIter:
		return closeDone(c, vm, fr, nil)

	default:
		got, err := vm.GetStepping(id, vm.Names.Return)
		if err != nil {
			return Step{}, err
		}
		if got.Kind == GotCall {
			reading := phaseReadReturn
			if throwing {
				reading = phaseReadReturnThrow
			}
			fr.SetIndex(vm, loopPhase, reading)
			return got.Step, nil
		}
		return closeWith(c, vm, fr, got.Value)
	}
}

func closeWith(c ForOf, vm *VM, fr Frame, fn Value) (Step, error) {
	// Invoke return() if present and callable; preserve the original error when throwing.
	throwing := fr.Index(vm, loopPhase) == phaseClosingThrow
	it := fr.Get(vm, loopIt)
	if fn.IsNullish() {
		return closeDone(c, vm, fr, nil)
	}
	if !vm.IsCallable(fn) {
		if throwing {
			return closeDone(c, vm, fr, nil)
		}
		return Step{}, ThrowValue(vm.TypeError("Iterator return must be a function."))
	}
	if throwing {
		sp := uint32(len(vm.Stack) - fr.base)
		vm.Handlers = append(vm.Handlers, Handler{
			PC: uint32(NativeThrew),
			SP: sp,
		})
	}
	return fr.CallSlotsAs(vm, PackSlot(fn), PackSlot(it), StepCallUncounted)
}

func closeDone(c ForOf, vm *VM, fr Frame, result *Slot) (Step, error) {
	// Validate return() produced an object on non-throwing closes, spend close fuel, and finish.
	throwing := fr.Index(vm, loopPhase) == phaseClosingThrow
	if !throwing && result != nil {
		if _, ok := result.Obj(); !ok {
			return Step{}, ThrowValue(vm.TypeError("Iterator return() result must be an object."))
		}
	}
	it := fr.Get(vm, loopIt)
	vm.Fuel(vm.CloseFuel(it))
	stash := fr.Get(vm, loopStash)
	if throwing {
		return Step{}, ThrowValue(stash)
	}
	forOfStopped(c, vm)
	return StepDone(stash), nil
}

// Slot indices for a CallList native frame.
const (
	listFn     = 0
	listThis   = 1
	listResult = 2
	listN      = 3
	listK      = 4
	listArity  = 5
	listArgs   = 6
)

// EnterCallList pushes a frame that calls fn once per entry in calls (each taking arity arguments),
// finishing with result after all entries have been invoked.
func EnterCallList(
	vm *VM,
	callee ID,
	fn Value,
	thisArg Value,
	arity int,
	calls []Value,
	result Value,
) (Value, error) {
	// Work out how many calls the list holds, treating an arity below 1 as 1.
	denom := arity
	if denom < 1 {
		denom = 1
	}
	n := len(calls) / denom

	// Allocate the slots and store the header fields.
	slots := make([]Value, listArgs+len(calls))
	slots[listFn] = fn
	slots[listThis] = thisArg
	slots[listResult] = result
	slots[listN] = NumValue(float64(n))
	slots[listK] = NumValue(0)
	slots[listArity] = NumValue(float64(arity))

	// Copy the flattened arguments and enter the native frame.
	copy(slots[listArgs:], calls)
	return vm.EnterNative(NativeCallList, callee, UndefValue(), slots)
}

func callListStep(vm *VM, fr Frame, input Input) (Step, error) {
	// Advance cursor on return, propagate throws, or push the next argument slice.
	k := fr.Index(vm, listK)
	switch input.Kind {
	case InputKindReturned:
		vm.FuelStep()
		k++
		fr.SetIndex(vm, listK, k)
	case InputKindThrew:
		return Step{}, ThrowValue(input.Threw)
	}

	// Finish with the result once every call has run.
	if k >= fr.Index(vm, listN) {
		vm.BytecodeBuiltin()
		return StepDone(fr.Get(vm, listResult)), nil
	}

	// Push the callee, this and the next call's arguments, then make the call.
	arity := fr.Index(vm, listArity)
	at := fr.Base() + listArgs + k*arity
	fn := fr.Slot(vm, listFn)
	thisSlot := fr.Slot(vm, listThis)
	vm.Stack = append(vm.Stack, fn, thisSlot)
	for i := 0; i < arity; i++ {
		vm.Stack = append(vm.Stack, vm.Stack[at+i])
	}
	return vm.NativeCall(arity)
}
