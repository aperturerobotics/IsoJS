package vm

// NewPromise allocates a new pending Promise object and returns its Id.
func (v *Vm) NewPromise() Id {
	// The promise records where the program made it, for a rejection.
	id, obj := v.newObject(v.Realm.PromiseProto, ObjPromise)
	pd := v.Heap.newPromiseData()
	pd.Site, _ = v.CallSite()
	obj.SetPromise(pd)
	return id
}

// AddReaction registers reaction on promise p, or immediately enqueues a microtask if p is settled.
func (v *Vm) AddReaction(p Id, reaction Reaction) {
	if r := v.reactionSlot(p); r != nil {
		*r = reaction
	}
}

// addReaction appends a zero reaction to pending promise pd's list and
// returns it for the caller to fill. Most promises gain one reaction, so the
// first is carved from the heap's reaction slab rather than allocated on its
// own; a second moves the list out of the slab. The settle that takes the
// list clears the carved entries, so a slab block keeps no settled
// reaction's values alive. The pointer is valid until the next reaction is
// added.
func (v *Vm) addReaction(pd *PromiseData) *Reaction {
	if cap(pd.Reactions) == 0 {
		pd.Reactions = v.Heap.reactionSlab.carveFrom(1, reactionSlabLen)
	}
	pd.Reactions = append(pd.Reactions, Reaction{})
	return &pd.Reactions[len(pd.Reactions)-1]
}

// reactionSlabLen is how many reactions one reaction slab block holds once
// it has grown; a Reaction is over two hundred bytes.
const reactionSlabLen = 64

// reactionSlot registers a zero reaction on promise p and returns it for the
// caller to fill in place, which saves building a Reaction, over two hundred
// bytes, and copying it in. On a pending promise the slot is the last entry
// of its reaction list; on a settled one it is the reaction of a job queued
// with the promise's outcome. It returns nil when p is not a promise. The
// pointer is valid only until the next reaction or job is added, so the
// caller computes every field value first.
func (v *Vm) reactionSlot(p Id) *Reaction {
	// Queue the reaction on a pending promise.
	pd := v.Heap.Get(p).Promise()
	if pd == nil {
		return nil
	}
	if pd.Status == PromisePending {
		return v.addReaction(pd)
	}

	// Already settled: schedule the reaction on the microtask queue immediately.
	pd.Handled = true
	j := v.Jobs.Add()
	j.Kind = JobReaction
	if pd.Status == PromiseRejected {
		j.Outcome = ErrRes(pd.Value)
	} else {
		j.Outcome.Value = pd.Value
	}
	return &j.Reaction
}

// awaitPromise is the promise an await of val waits on, as PromiseResolve
// makes it, or NoID for a primitive, which awaitSlot answers without one.
func (v *Vm) awaitPromise(val Value) Id {
	if val.Kind != KindObj {
		return NoID
	}
	return v.PromiseResolve(val)
}

// awaitSlot is reactionSlot for an await of val on promise p from
// awaitPromise. A primitive takes no promise: one made for it would be
// fulfilled at once and reachable from nothing, so the job reactionSlot
// would queue on it is queued directly.
func (v *Vm) awaitSlot(p Id, val Value) *Reaction {
	if p == NoID {
		return v.fulfilledJob(val)
	}
	return v.reactionSlot(p)
}

// fulfilledJob queues the reaction job of a promise fulfilled with val and
// returns its reaction for the caller to fill.
func (v *Vm) fulfilledJob(val Value) *Reaction {
	j := v.Jobs.Add()
	j.Kind, j.Outcome.Value = JobReaction, val
	return &j.Reaction
}

// ResolvePromise fulfills a pending promise with val and enqueues all registered reactions.
func (v *Vm) ResolvePromise(p Id, val Value) {
	// Transition a pending promise to fulfilled and take its waiting reactions.
	pd := v.Heap.Get(p).Promise()
	if pd == nil || pd.Status != PromisePending {
		return
	}

	// ECMAScript [[Resolve]]: unwrap promise values so async functions returning
	// another Promise settle with the inner promise's eventual outcome.
	if val.Kind == KindObj && val.Obj() != p {
		if inner := v.Heap.Get(val.Obj()).Promise(); inner != nil {
			switch inner.Status {
			case PromiseFulfilled:
				v.ResolvePromise(p, inner.Value)
				return
			case PromiseRejected:
				v.RejectPromise(p, inner.Value)
				return
			case PromisePending:
				r := v.addReaction(inner)
				r.Kind, r.Derived = ReactionThen, p
				return
			}
		}
	}
	v.fulfillPromise(p, val)
}

// settleRaw settles pending promise p with outcome as it is, adopting no
// promise: psychoscript's settle.
func (v *Vm) settleRaw(p Id, outcome Res) {
	if outcome.IsErr {
		v.RejectPromise(p, outcome.Err)
		return
	}
	v.fulfillPromise(p, outcome.Value)
}

// fulfillPromise fulfills pending promise p with val as it is, without
// adopting a promise, and enqueues the registered reactions.
func (v *Vm) fulfillPromise(p Id, val Value) {
	// Transition the pending promise and take its waiting reactions.
	pd := v.Heap.Get(p).Promise()
	if pd == nil || pd.Status != PromisePending {
		return
	}
	pd.Status = PromiseFulfilled
	pd.Value = val
	reactions := pd.Reactions
	pd.Reactions = nil

	// Enqueue one microtask job per waiting reaction.
	for i := range reactions {
		j := v.Jobs.Add()
		j.Kind, j.Reaction, j.Outcome.Value = JobReaction, reactions[i], val
	}
	clear(reactions)
}

// RejectPromise rejects a pending promise with reason and enqueues all registered reactions.
func (v *Vm) RejectPromise(p Id, reason Value) {
	// Transition a pending promise to rejected and take its waiting reactions.
	pd := v.Heap.Get(p).Promise()
	if pd == nil || pd.Status != PromisePending {
		return
	}
	pd.Status = PromiseRejected
	pd.Value = reason
	reactions := pd.Reactions
	pd.Reactions = nil
	v.rejectedAt(p, reason, pd.Site)

	// Enqueue one rejection microtask job per waiting reaction.
	for i := range reactions {
		j := v.Jobs.Add()
		j.Kind, j.Reaction, j.Outcome = JobReaction, reactions[i], ErrRes(reason)
	}
	clear(reactions)
}

// EnqueueJob appends a microtask job to the VM's job queue.
func (v *Vm) EnqueueJob(job Job) {
	v.Jobs.Push(job)
}

// EnqueueInbox appends a settled host promise result to the VM's inbox queue.
func (v *Vm) EnqueueInbox(p Id, s Settlement) {
	v.Inbox = append(v.Inbox, InboxEntry{Promise: p, Settlement: s})
}

// allocCoroutine creates or reuses a Coroutine slot bound to promise p.
func (v *Vm) allocCoroutine(p Id) uint32 {
	if n := len(v.freeCoroutines); n > 0 {
		c := v.freeCoroutines[n-1]
		v.freeCoroutines = v.freeCoroutines[:n-1]
		v.Coroutines[c] = Coroutine{Promise: p}
		return c
	}
	c := uint32(len(v.Coroutines))
	v.Coroutines = append(v.Coroutines, Coroutine{Promise: p})
	return c
}

// settleCoroutine resolves or rejects the promise of coroutine c and recycles its slot.
func (v *Vm) settleCoroutine(c uint32, outcome Res) {
	// Settle the coroutine's promise if one is attached.
	p := v.detachCoroutine(c)
	if p != NoID {
		if outcome.IsErr {
			v.RejectPromise(p, outcome.Err)
		} else {
			v.ResolveWith(p, outcome.Value)
		}
	}
}

// settleEntry fulfills the program entry's coroutine promise with the
// completion value val as it is, a thenable too: psychoscript hands the
// program's result to its crossing (program_result), which awaits a
// thenable itself and spends that walk's fuel.
func (v *Vm) settleEntry(c uint32, val Value) {
	if p := v.detachCoroutine(c); p != NoID {
		v.fulfillPromise(p, val)
	}
}

// detachCoroutine frees coroutine c's slot and returns its promise, NoID
// for an unknown coroutine or one with none attached.
const (
	// maxSpareSaved caps the number of pooled SavedFrame records per VM.
	maxSpareSaved = 64
	// maxSavedStackCap caps the stack slice capacity retained on a pooled SavedFrame.
	maxSavedStackCap = 256
	// maxSavedHandlersCap caps the handler slice capacity retained on a pooled SavedFrame.
	maxSavedHandlersCap = 32
)

// takeSaved pops a recycled SavedFrame from spareSaved or allocates one.
func (v *Vm) takeSaved() *SavedFrame {
	if n := len(v.spareSaved); n > 0 {
		s := v.spareSaved[n-1]
		v.spareSaved[n-1] = nil
		v.spareSaved = v.spareSaved[:n-1]
		return s
	}
	return &SavedFrame{}
}

// putSaved returns a retired SavedFrame to spareSaved with references cleared.
func (v *Vm) putSaved(s *SavedFrame) {
	// Drop nil records or excess records past the pool ceiling.
	if s == nil || len(v.spareSaved) >= maxSpareSaved {
		return
	}

	// Clear frame references and nested-frame metadata.
	s.Frame = nil
	s.Parked = false
	s.Started = false
	if len(s.Above) > 0 {
		clear(s.Above)
	}
	s.Above = nil
	s.Splits = nil

	// Retain bounded stack and handler slices, then pool the record.
	if cap(s.Stack) > maxSavedStackCap {
		s.Stack = nil
	} else {
		s.Stack = s.Stack[:0]
	}
	if cap(s.Handlers) > maxSavedHandlersCap {
		s.Handlers = nil
	} else {
		s.Handlers = s.Handlers[:0]
	}
	v.spareSaved = append(v.spareSaved, s)
}

func (v *Vm) detachCoroutine(c uint32) Id {
	// Ignore an unknown coroutine, then detach its promise and recycle its frame record.
	if int(c) >= len(v.Coroutines) {
		return NoID
	}
	co := &v.Coroutines[c]
	p := co.Promise
	if co.Saved != nil {
		v.putSaved(co.Saved)
		co.Saved = nil
	}
	co.Promise = NoID
	v.freeCoroutines = append(v.freeCoroutines, c)
	return p
}

// saveCurrentFrame suspends the top frame and its stack/handler slice into a
// SavedFrame. An into that restoreFrame already emptied, such as
// an async function's record from its previous await, is reused with its
// stack and handler arrays; a nil into, or one still holding a frame, is not.
func (v *Vm) saveCurrentFrame(into *SavedFrame, started bool) *SavedFrame {
	// Pop the frame and pick the record to park it in.
	f := v.recycleFrame()
	saved := into
	if saved == nil || saved.Parked {
		saved = v.takeSaved()
	}

	// Copy the frame's stack segment out of the VM stack and truncate the
	// stack. appendSlots stores the slice pointer only when the array
	// grows, so a reused record pays no garbage collector write barrier.
	saved.Stack = saved.Stack[:0]
	appendSlots(&saved.Stack, v.Stack[f.Base:])
	v.Stack = v.Stack[:f.Base]

	// Detach exception handlers belonging to this frame.
	saved.Handlers = saved.Handlers[:0]
	if len(v.handlers) > int(f.HBase) {
		saved.Handlers = append(saved.Handlers, v.handlers[f.HBase:]...)
		for i := range saved.Handlers {
			saved.Handlers[i].SP -= uint32(f.Base)
		}
		v.handlers = v.handlers[:f.HBase]
	}

	// Park the frame itself in the record, storing the pointer only when the
	// record last held another frame.
	if saved.Frame != f {
		saved.Frame = f
	}
	saved.Parked = true
	saved.Started = started
	return saved
}

// restoreFrame restores a SavedFrame onto the active VM stack and frame stack.
func (v *Vm) restoreFrame(saved *SavedFrame) bool {
	// Take the frame out of the saved record and note the current stack and
	// handler tops.
	if saved == nil || !saved.Parked {
		return false
	}
	f := saved.Frame
	saved.Parked = false
	base := len(v.Stack)
	hbase := uint32(len(v.handlers))

	// Rebase the frame's base offsets onto the current stack top.
	f.Base = base
	f.HBase = hbase
	f.IsBase = true

	// Move the saved stack segment back onto the VM stack. Keep its arrays
	// so the frame's next await reuses them; the stale slots past the new
	// length need no clearing, since a Slot holds no Go pointer and the next
	// save overwrites them from the start.
	appendSlots(&v.Stack, saved.Stack)
	saved.Stack = saved.Stack[:0]
	for _, h := range saved.Handlers {
		h.SP += uint32(base)
		v.handlers = append(v.handlers, h)
	}
	saved.Handlers = saved.Handlers[:0]
	v.pushFrame(f)

	// Push the frame onto the frame stack.
	return true
}

// resumeCoroutine restores suspended coroutine c with outcome and runs it
// until its next pause or completion, reporting whether it threw and what.
// It takes the outcome by pointer and returns the thrown value bare, since
// a Res is 40 bytes and each copy of one moves it in overlapping 16 byte
// halves that the next copy's loads cannot forward from: copying the
// outcome in and the Res out of every await resumption stalled runJob.
func (v *Vm) resumeCoroutine(c uint32, outcome *Res) (thrown Value, threw bool) {
	// Look up the suspended frame and restore it onto the VM stack.
	if int(c) >= len(v.Coroutines) || v.Coroutines[c].Saved == nil {
		return Value{}, false
	}
	saved := v.Coroutines[c].Saved
	if !v.restoreFrame(saved) {
		return Value{}, false
	}

	// Deliver either the fulfilled value or throw the rejection reason into the restored frame.
	if outcome.IsErr {
		handled, _, errVal, isErr := v.handleThrow(outcome.Err)
		if !handled {
			return errVal, isErr
		}
	} else {
		v.push(outcome.Value)
	}

	// Resume execution of the restored coroutine frame; its exit is unused.
	if v.runTop() {
		return v.takeThrow(), true
	}
	return Value{}, false
}

// IsAsyncGenerator reports whether heap object g is an async generator.
func (v *Vm) IsAsyncGenerator(g Id) bool {
	return int(g) < v.Heap.Len() && v.Heap.Get(g).Kind == ObjAsyncGenerator
}

// execCoroOp executes generator, async await, and suspension opcodes.
func (v *Vm) execCoroOp(f *Frame, op *Op, resumable bool) execStatus {
	switch op.Code {
	case OpGeneratorStart:
		// Suspend the newly created generator frame and return the generator object to the caller.
		// The generator inherits its function's prototype when that is an
		// object, and the realm's generator prototype otherwise.
		isBase := f.IsBase
		proto := v.Realm.GeneratorProto
		if f.Func.IsAsync {
			proto = v.Realm.AsyncGeneratorProto
		}
		if callee := v.Stack[f.Base]; callee.Kind == KindObj {
			if p := v.getObjProp(callee.Obj(), v.Names.Prototype); p.Kind == KindObj {
				proto = p.Obj()
			}
		}
		saved := v.saveCurrentFrame(nil, false)
		var g Id
		if f.Func.IsAsync {
			obj := NewObj(proto, ObjAsyncGenerator)
			ag := v.Heap.newAsyncGenState()
			ag.State = GenState{Status: GenSuspended, Saved: saved}
			obj.SetAsyncGen(ag)
			g = v.Alloc(obj)
		} else {
			obj := NewObj(proto, ObjGenerator)
			gs := v.Heap.newGenState()
			gs.Status, gs.Saved = GenSuspended, saved
			obj.SetGen(gs)
			g = v.Alloc(obj)
		}
		if isBase {
			return v.exitOp(Exit{Kind: ExitReturn, Value: ObjValue(g)})
		}
		v.push(ObjValue(g))
		return execContinue

	case OpYield, OpYieldDrop, OpYieldStar:
		// Suspend the active generator frame and return the yielded value. A
		// next() resumes at target A: past the return path the compiler emits
		// after a plain yield, or at a yield*'s delegation call.
		switch f.Kind.Resume.Tag {
		case ResumeLoop:
			v.yieldLoop(f)
			return execContinue
		case ResumeDelegate:
			v.yieldDelegate(f)
			return execContinue
		}
		val := v.pop()
		f.YieldPC = uint32(f.PC - 1)
		f.PC = int(op.A)
		g := f.Kind.GenID
		isBase := f.IsBase
		resume := f.Kind.Resume
		if resume.Tag != ResumeCollect && v.IsAsyncGenerator(g) {
			return v.asyncYield(f, op, val)
		}
		f = v.recycleFrame()
		v.leaveGenerator(g, f)
		// A collecting generator goes on at once, as psychoscript's runs on in
		// its frame, so its re-entry spends no yield* back-edge.
		if isBase {
			if resume.Tag == ResumeCollect {
				v.markContained(val)
				arrObj := v.Heap.Get(resume.CollectID)
				arrObj.Items = v.Heap.AppendItems(arrObj.Items, val)
				if v.enterGeneratorAt(g, resume, true, false) {
					v.push(UndefValue())
				}
				return execContinue
			}
			return v.exitOp(Exit{Kind: ExitYield, Value: val})
		}
		if resume.Tag == ResumeCollect {
			v.markContained(val)
			arrObj := v.Heap.Get(resume.CollectID)
			arrObj.Items = v.Heap.AppendItems(arrObj.Items, val)
			if v.enterGeneratorAt(g, resume, false, false) {
				v.push(UndefValue())
			}
			return execContinue
		}
		v.push(v.makeIterResult(val, false))
		return execContinue

	case OpAwait:
		// An async generator leaves its Run through awaitOn.
		val := v.pop()
		p := v.awaitPromise(val)
		if f.Kind.Tag == FrameKindGenerator {
			return v.awaitOn(f, val, p)
		}

		// An async function's frame suspends here, as awaitOn would: the
		// call to it costs the hottest await a measured half percent.
		coIdx := f.Kind.Coroutine
		if f.Kind.Tag != FrameKindAsync {
			// The promise the call made, at the call: the frames below.
			made := v.NewPromise()
			v.Heap.Get(made).Promise().Site, _ = v.callSiteBelow(len(v.Frames) - 1)
			coIdx = v.allocCoroutine(made)
			f.Kind = FrameKind{Tag: FrameKindAsync, Coroutine: coIdx}
		}
		isBase := f.IsBase
		result := v.coroutineResult(coIdx)

		// The record is usually the one passed in; storing it again would
		// pay a write barrier for nothing.
		if saved := v.saveCurrentFrame(v.Coroutines[coIdx].Saved, true); saved != v.Coroutines[coIdx].Saved {
			v.Coroutines[coIdx].Saved = saved
		}

		// awaitSlot split in place, since it is too large to inline into
		// the hottest await.
		if p == NoID {
			r := v.fulfilledJob(val)
			r.Kind, r.Coroutine = ReactionAwait, coIdx
		} else if r := v.reactionSlot(p); r != nil {
			r.Kind, r.Coroutine = ReactionAwait, coIdx
		}

		// A base frame exits with its promise; a nested call hands it to the caller and continues.
		if isBase {
			return v.exitOp(Exit{Kind: ExitReturn, Value: result})
		}
		v.push(result)
		return execContinue

	case OpEntryPause:
		if resumable {
			v.Suspended = true
			return v.exitOp(Exit{Kind: ExitSuspend})
		}
	}
	return execContinue
}

// awaitOn suspends frame f on an await of val through promise p from
// awaitPromise, or through a job queued with val itself when p is NoID. An
// async generator leaves its Run and resumes from a job; an async function's
// frame saves into its coroutine, made at its first await.
func (v *Vm) awaitOn(f *Frame, val Value, p Id) execStatus {
	// An async generator leaves its Run and resumes from a job.
	if f.Kind.Tag == FrameKindGenerator && v.IsAsyncGenerator(f.Kind.GenID) {
		g := f.Kind.GenID
		v.leaveGenerator(g, v.recycleFrame())
		if r := v.awaitSlot(p, val); r != nil {
			r.Kind, r.GenID = ReactionAwaitGen, g
		}
		return v.exitOp(Exit{Kind: ExitReturn, Value: UndefValue()})
	}

	// Suspend the current async frame waiting on the awaited value's
	// promise, which adopts a thenable as Promise.resolve does; a
	// primitive takes none.
	coIdx := f.Kind.Coroutine
	if f.Kind.Tag != FrameKindAsync {
		// The promise the call made, at the call: the frames below.
		made := v.NewPromise()
		v.Heap.Get(made).Promise().Site, _ = v.callSiteBelow(len(v.Frames) - 1)
		coIdx = v.allocCoroutine(made)
		f.Kind = FrameKind{Tag: FrameKindAsync, Coroutine: coIdx}
	}
	isBase := f.IsBase
	result := v.coroutineResult(coIdx)

	// The record is usually the one passed in; storing it again would
	// pay a write barrier for nothing.
	if saved := v.saveCurrentFrame(v.Coroutines[coIdx].Saved, true); saved != v.Coroutines[coIdx].Saved {
		v.Coroutines[coIdx].Saved = saved
	}

	// awaitSlot split in place, since it is too large to inline into
	// the hottest await.
	if p == NoID {
		r := v.fulfilledJob(val)
		r.Kind, r.Coroutine = ReactionAwait, coIdx
	} else if r := v.reactionSlot(p); r != nil {
		r.Kind, r.Coroutine = ReactionAwait, coIdx
	}

	// A base frame exits with its promise; a nested call hands it to the caller and continues.
	if isBase {
		return v.exitOp(Exit{Kind: ExitReturn, Value: result})
	}
	v.push(result)
	return execContinue
}

// asyncYield answers the oldest request of the async generator running in
// frame f, which paused at yield op with val, as psychoscript's Yield does
// for one: it continues at once with the next queued request, a next at the
// op's target, a return on the return path after the op and a throw at a
// yield*'s throw forwarding or here, or else suspends and leaves Run.
func (v *Vm) asyncYield(f *Frame, op *Op, val Value) execStatus {
	// Take the oldest queued request, or suspend the generator when none is
	// waiting.
	at := int(f.YieldPC)
	req, ok := v.asyncGeneratorYielded(f.Kind.GenID, val)
	if !ok {
		v.leaveGenerator(f.Kind.GenID, v.recycleFrame())
		return v.exitOp(Exit{Kind: ExitYield, Value: val})
	}
	switch req.Kind {
	case ReqNext:
		if op.Code != OpYieldDrop {
			v.push(req.Value)
		}
	case ReqReturn:
		v.push(req.Value)
		f.PC = at + 1
	default:
		if op.Code != OpYieldStar {
			return v.throwOp(req.Value)
		}
		v.push(req.Value)
		f.PC = at + 2
	}
	return execContinue
}

// enterGenerator resumes a suspended generator at its last yield.
func (v *Vm) enterGenerator(g Id, resume Resume, isBase bool) bool {
	return v.enterGeneratorAt(g, resume, isBase, true)
}

// enterGeneratorAt swaps the VM stack with the suspended generator's saved stack and pushes its frame.
func (v *Vm) enterGeneratorAt(g Id, resume Resume, isBase bool, fromYield bool) bool {
	// Extract the GenState pointer from either a sync or async generator object.
	obj := v.Heap.Get(g)
	var state *GenState
	switch obj.Kind {
	case ObjGenerator:
		state = obj.Gen()
	case ObjAsyncGenerator:
		state = &obj.AsyncGen().State
	default:
		return false
	}
	if state == nil || state.Status != GenSuspended || state.Saved == nil || !state.Saved.Parked {
		return false
	}
	return v.enterGenState(g, state, resume, isBase, fromYield)
}

// enterGenState is enterGeneratorAt for generator g whose state, suspended
// and parked, the caller has already found.
func (v *Vm) enterGenState(g Id, state *GenState, resume Resume, isBase bool, fromYield bool) bool {
	// Swap operand stacks and attach the generator's saved exception handlers.
	saved := state.Saved
	frame := saved.Frame
	saved.Parked = false
	saved.Started = true
	v.Stack, saved.Stack = saved.Stack, v.Stack
	hbase := uint32(len(v.handlers))
	if len(saved.Handlers) > 0 {
		v.handlers = append(v.handlers, saved.Handlers...)
		saved.Handlers = saved.Handlers[:0]
	}
	state.Status = GenRunning

	// Configure and push the generator frame onto the call stack; skip the
	// FrameKind struct write when re-entering the same loop resume mode.
	if frame.Kind.Tag != FrameKindGenerator || frame.Kind.GenID != g || frame.Kind.Resume != resume {
		frame.Kind = FrameKind{Tag: FrameKindGenerator, GenID: g, Resume: resume}
	}
	frame.IsBase = isBase
	frame.HBase = hbase
	frame.Base = 0
	v.pushFrame(frame)

	// The yield it paused at decides whether it takes a value, and a
	// yield* resumed from a yield spends its back edge.
	if frame.YieldPC == NoYield || int(frame.YieldPC) >= len(frame.Func.Code) {
		return false
	}
	code := frame.Func.Code[frame.YieldPC].Code
	if fromYield && code == OpYieldStar {
		v.spend(1)
	}
	return code != OpYieldDrop
}

// leaveGenerator restores the caller's stack after a generator yields or completes.
func (v *Vm) leaveGenerator(g Id, frame *Frame) {
	// Locate the generator's state record.
	obj := v.Heap.Get(g)
	var state *GenState
	switch obj.Kind {
	case ObjGenerator:
		state = obj.Gen()
	case ObjAsyncGenerator:
		state = &obj.AsyncGen().State
	default:
		return
	}
	if state == nil || state.Status != GenRunning || state.Saved == nil {
		return
	}

	// Swap back to the caller's operand stack and detach generator handlers.
	saved := state.Saved
	v.Stack, saved.Stack = saved.Stack, v.Stack
	if frame != nil {
		if len(v.handlers) > int(frame.HBase) {
			saved.Handlers = append(saved.Handlers[:0], v.handlers[frame.HBase:]...)
			v.handlers = v.handlers[:frame.HBase]
		}
		if saved.Frame != frame {
			saved.Frame = frame
		}
		saved.Parked = true
		state.Status = GenSuspended
	} else {
		state.Status = GenDone
		v.putSaved(saved)
		state.Saved = nil
	}
}

// deliverAbrupt delivers a return or throw completion into the active generator
// frame. A return resumes at the return path the compiler emits right after
// the yield, with the value pushed, so enclosing finally blocks run and may
// override it; a throw at a yield* resumes two past it, where the compiler
// forwards it to the delegated iterator.
func (v *Vm) deliverAbrupt(kind uint8, val Value) (bool, Exit, Value, bool) {
	// Resume at the yield's return path, or at a yield*'s throw forwarding.
	f := v.Frames[len(v.Frames)-1]
	atYield := f.YieldPC != NoYield && int(f.YieldPC) < len(f.Func.Code)
	if kind == ReqReturn && atYield {
		f.PC = int(f.YieldPC) + 1
		v.push(val)
		return true, Exit{}, UndefValue(), false
	}
	if kind == ReqThrow && atYield && f.Func.Code[f.YieldPC].Code == OpYieldStar {
		f.PC = int(f.YieldPC) + 2
		v.push(val)
		return true, Exit{}, UndefValue(), false
	}
	if kind == ReqReturn {
		exit, done := v.finishFrame(val)
		if done {
			return false, exit, UndefValue(), false
		}
		return true, Exit{}, UndefValue(), false
	}
	return v.handleThrow(val)
}

// generatorDone delivers a generator's final return value according to its Resume mode.
func (v *Vm) generatorDone(resume Resume, val Value) {
	switch resume.Tag {
	case ResumeResult:
		v.push(v.makeIterResult(val, true))
	case ResumeCollect:
		v.push(ObjValue(resume.CollectID))
	case ResumeLoop:
		v.endLoopRecord()
	case ResumeDelegate:
		// The delegation is done: its value goes to the exit.
		f := v.Frames[len(v.Frames)-1]
		v.push(val)
		f.PC = int(f.Func.Code[resume.Body].A)
	default:
		v.push(val)
	}
}

// makeIterResult allocates an iterator result object { value, done }.
func (v *Vm) makeIterResult(val Value, done bool) Value {
	// Allocate the object with room for exactly its two properties.
	id := v.NewObject()
	v.ReserveProps(id, 2)
	v.DefineLiteral(id, v.Names.Value, val)
	v.DefineLiteral(id, v.Names.Done, BoolValue(done))
	return ObjValue(id)
}

// ResumeGenerator advances synchronous generator g with mode (0=next, 1=return, 2=throw) and value v.
// Returns (resultValue, done, thrownErr).
func (v *Vm) ResumeGenerator(g Id, mode uint8, val Value) (Value, bool, *Value) {
	return v.resumeGenerator(g, mode, val, true)
}

// resumeGenerator is ResumeGenerator, spending a yield*'s back-edge on the
// resume only fromYield; a spread or rest collecting it runs on as
// psychoscript's collecting frame does, without one.
func (v *Vm) resumeGenerator(g Id, mode uint8, val Value, fromYield bool) (Value, bool, *Value) {
	// Inspect the generator's current lifecycle state.
	obj := v.Heap.Get(g)
	if obj.Kind != ObjGenerator || obj.Gen() == nil {
		errVal := v.TypeError("Object is not a generator.")
		return UndefValue(), true, &errVal
	}
	if obj.Gen().Status == GenRunning {
		errVal := v.TypeError("Generator is already running")
		return UndefValue(), true, &errVal
	}
	if obj.Gen().Status == GenDone || obj.Gen().Saved == nil {
		if mode == 0 {
			return UndefValue(), true, nil
		}
		if mode == 1 {
			return val, true, nil
		}
		return UndefValue(), true, valueRef(val)
	}

	// An unstarted generator receiving return or throw closes immediately without running its body.
	if !obj.Gen().Saved.Started && mode != 0 {
		obj.Gen().Status = GenDone
		obj.Gen().Saved = nil
		if mode == 1 {
			return val, true, nil
		}
		return UndefValue(), true, valueRef(val)
	}

	// Enter the generator frame and deliver the requested resumption mode.
	// The nested run keeps the native depth, but its caller, an opcode
	// handler or a native, may hold values in Go locals across it, as a
	// spread does the values it has collected, so no collection runs until
	// the resume returns, not even one a host hook the run calls declares.
	wants := v.enterGeneratorAt(g, Resume{Tag: ResumeIter}, true, fromYield)
	defer v.releaseLocals(v.holdLocals())
	var exit Exit
	var thrown Value
	var hasErr bool
	if mode == 0 {
		if wants {
			v.push(val)
		}
		exit, thrown, hasErr = v.Run()
	} else {
		kind := ReqThrow
		if mode == 1 {
			kind = ReqReturn
		}
		handled, abExit, abErr, abIsErr := v.deliverAbrupt(kind, val)
		if handled {
			exit, thrown, hasErr = v.Run()
		} else {
			exit, thrown, hasErr = abExit, abErr, abIsErr
		}
	}

	// Translate the VM exit into (value, done, error).
	if hasErr {
		return UndefValue(), true, valueRef(thrown)
	}
	switch exit.Kind {
	case ExitYield:
		return exit.Value, false, nil
	case ExitSuspend:
		return UndefValue(), false, nil
	default:
		return exit.Value, true, nil
	}
}

// CollectGenerator runs generator g to completion and returns all yielded values.
func (v *Vm) CollectGenerator(g Id) ([]Value, *Value) {
	// Only a suspended generator can run; a finished one yields nothing, and
	// running anything else would resume unrelated frames on the stack.
	if int(g) >= v.Heap.Len() {
		errVal := v.TypeError("Object is not a generator.")
		return nil, &errVal
	}
	var state *GenState
	switch obj := v.Heap.Get(g); obj.Kind {
	case ObjGenerator:
		state = obj.Gen()
	case ObjAsyncGenerator:
		state = &obj.AsyncGen().State
	}
	if state == nil {
		errVal := v.TypeError("Object is not a generator.")
		return nil, &errVal
	}
	if state.Status == GenRunning {
		errVal := v.TypeError("Generator is already running")
		return nil, &errVal
	}
	if state.Status == GenDone || state.Saved == nil || !state.Saved.Parked {
		return nil, nil
	}

	// Collect yielded values into a temporary array until the generator finishes.
	arrID := v.NewArray(nil).Obj()
	if v.enterGenerator(g, Resume{Tag: ResumeCollect, CollectID: arrID}, true) {
		v.push(UndefValue())
	}
	if v.runTop() {
		thrown := v.takeThrow()
		return nil, &thrown
	}
	items := v.Heap.Get(arrID).Items
	v.Heap.Get(arrID).Items = nil
	return items, nil
}

// RunAsyncGenerator runs an async generator's body for a request (awaited=false)
// or with the outcome of an awaited promise (awaited=true).
func (v *Vm) RunAsyncGenerator(g Id, kind uint8, outcome Res, awaited bool) Res {
	// Enter the async generator frame and deliver the awaited or request value.
	wants := v.enterGeneratorAt(g, Resume{Tag: ResumeIter}, true, !awaited)
	if awaited {
		if outcome.IsErr {
			handled, _, errVal, isErr := v.handleThrow(outcome.Err)
			if !handled {
				if isErr {
					return ErrRes(errVal)
				}
				return Ok(UndefValue())
			}
		} else {
			v.push(outcome.Value)
		}
	} else {
		val := outcome.Value
		if outcome.IsErr {
			val = outcome.Err
		}
		if kind == ReqNext {
			if wants {
				v.push(val)
			}
		} else {
			handled, _, errVal, isErr := v.deliverAbrupt(kind, val)
			if !handled {
				if isErr {
					return ErrRes(errVal)
				}
				return Ok(UndefValue())
			}
		}
	}

	// Execute the async generator body until it yields, awaits, or completes.
	if v.runTop() {
		return ErrRes(v.takeThrow())
	}
	return Ok(UndefValue())
}

// Drive runs queued microtask jobs and delivers host inbox settlements until the VM
// reaches an Outcome, suspends, waits on pending host work, or hits a fatal error.
func (v *Vm) Drive() Res { return v.drive(NoID) }

// DriveUntil is Drive for a run whose outcome is promise p: it also stops
// once p settles, leaving the jobs queued past that unrun, as psychoscript's
// driver does once the program has its outcome. With nothing left to run
// while p is pending and no host work in flight, it returns with p pending.
func (v *Vm) DriveUntil(p Id) Res { return v.drive(p) }

// drive is Drive, stopping also once promise until, when not NoID, settles.
// It keeps until on driveUntil while it runs, so a collection keeps it.
func (v *Vm) drive(until Id) Res {
	// Called by the host, the loop's top and the coroutines it resumes at
	// depth zero are safe points.
	prev := v.enterSafe(0)
	v.driveUntil = append(v.driveUntil, until)
	r := v.driveLoop(until)
	v.driveUntil = v.driveUntil[:len(v.driveUntil)-1]
	v.gc.safe = prev
	return r
}

// driveLoop is the body of drive.
func (v *Vm) driveLoop(until Id) Res {
	// A promise keeps its state at one address for its life: newPromiseData
	// carves it from a slab whose slots are never reused, and only a snapshot
	// restore, into a fresh VM, sets another. So the loop looks until's state
	// up once instead of through the heap before every job.
	var untilState *PromiseData
	if until != NoID {
		untilState = v.Heap.Get(until).Promise()
	}
	for {
		// Between jobs the loop holds only until, which driveUntil roots.
		v.nextJob()
		if v.gc.wanted {
			v.safePoint()
		}

		// Stop once the program has completed, suspended, or hit a fatal error.
		if v.Outcome != nil || v.Suspended {
			return Ok(UndefValue())
		}
		if until != NoID && (untilState == nil || untilState.Status != PromisePending) {
			return Ok(UndefValue())
		}
		if v.SuspendWanted || v.Host.SuspendReq {
			v.Suspended = true
			return Ok(UndefValue())
		}
		if v.Fatal != nil {
			return ErrRes(UndefValue())
		}

		// Poll the woken host tasks, then drain any settled ones into the
		// inbox.
		if t := v.Host.Tasks; t != nil && t.Woken() {
			t.PollWoken()
		}
		if v.Host.HasReady() {
			for _, task := range v.Host.PollReady() {
				v.Inbox = append(v.Inbox, InboxEntry{Promise: task.Promise, Settlement: task.Settlement})
			}
		}

		// Run the next queued microtask job if available.
		if v.Jobs.Len() > 0 {
			job := v.Jobs.Take()
			if v.tickDue() {
				if errVal := v.tick(); errVal != nil {
					v.dropJob(job)
					return ErrRes(*errVal)
				}
			}
			v.handover()
			var thrown Value
			threw := v.runJob(job, &thrown)
			v.Jobs.Release()
			if threw && (v.Fatal != nil || v.IsInterrupted()) {
				return ErrRes(thrown)
			}
			continue
		}

		// Deliver the next settled host inbox entry if available.
		if len(v.Inbox) > 0 {
			entry := v.Inbox[0]
			v.Inbox[0] = InboxEntry{}
			v.Inbox = v.Inbox[1:]
			if len(v.Inbox) == 0 {
				v.Inbox = nil
			}
			if r := v.CheckTime(); r.IsErr {
				return r
			}
			// Nothing else could run: a new stretch starts with the awaited outcome.
			if v.Slice != nil {
				v.sliceRestart()
			}
			if v.Host.OnSettle != nil {
				v.Host.OnSettle(v, entry.Promise, entry.Settlement)
			} else if entry.Settlement.IsErr {
				v.RejectPromise(entry.Promise, entry.Settlement.Err)
			} else {
				v.ResolvePromise(entry.Promise, entry.Settlement.Value)
			}
			continue
		}

		// Launch queued host calls, once the heap meter's point passes,
		// as psychoscript's driver measures before it launches (vm.rs
		// 8355); or pause if host tasks are in flight.
		if len(v.Host.Queued) > 0 {
			if v.HeapMeter != nil {
				v.heapPoint(0)
				if v.Fatal != nil {
					return ErrRes(UndefValue())
				}
			}
			if v.Host.OnLaunch != nil {
				v.Host.OnLaunch(v)
			} else {
				v.Host.Queued = nil
			}
			continue
		}
		if v.Host.Waiting() {
			v.slicePause()
			return Ok(UndefValue())
		}

		// Nothing left to run and no outcome: report an unsettled-promise
		// deadlock, or leave it to the caller waiting on until.
		if until != NoID {
			return Ok(UndefValue())
		}
		res := ErrRes(v.NeverSettlesError())
		v.Outcome = &res
		return Ok(UndefValue())
	}
}

// NeverSettlesError makes the Error a program fails with when it waits on a
// promise that nothing left to run can settle.
func (v *Vm) NeverSettlesError() Value {
	return v.MakeError(
		v.Realm.ErrorProto,
		"The program is waiting on a promise that can never settle: nothing else is running, so nothing can resolve it.",
	)
}

// runJob executes a single microtask Job and reports whether it threw,
// writing the thrown value to *thrown. The job sits pinned in the queue
// while it runs, where the collector marks what it names; the body never
// writes to the job. It returns a bool rather than a Res: the 40 byte Res
// went back through memory, zeroed in overlapping stores and reloaded 16
// bytes wide, a store forwarding stall on every job.
func (v *Vm) runJob(job *Job, thrown *Value) bool {
	if job.Kind == JobThenable {
		v.runThenableJob(job)
		return false
	}

	// Dispatch promise settlement reactions.
	react := &job.Reaction
	switch react.Kind {
	case ReactionProgram:
		out := job.Outcome
		v.Outcome = &out
	case ReactionAwait:
		if t, threw := v.resumeCoroutine(react.Coroutine, &job.Outcome); threw {
			*thrown = t
			return true
		}
	case ReactionCross:
		// Cross-realm reactions are dispatched outside runJob.
	case ReactionResolve:
		// Settle the target with the outcome as it is.
		v.settleRaw(react.Target, job.Outcome)
	case ReactionComb:
		if react.Comb != NoID && int(react.Comb) < v.Heap.Len() {
			if c, ok := v.Heap.Get(react.Comb).Data().(PromiseCombinator); ok {
				c.SettleInput(v, react.Index, job.Outcome)
			}
		}
	case ReactionThen:
		handler := react.OnFul
		arg := job.Outcome.Value
		if job.Outcome.IsErr {
			handler = react.OnRej
			arg = job.Outcome.Err
		}
		if handler.Kind == KindUndef || handler.Kind == KindNull {
			v.settleRaw(react.Derived, job.Outcome)
			return false
		}
		if job.Outcome.IsErr && v.programHandler(handler) {
			v.ReceiveHostFailure(arg)
		}
		r := v.CallSettling1(handler, UndefValue(), arg)
		if r.IsErr {
			v.RejectPromise(react.Derived, r.Err)
		} else {
			// The derived promise's resolve function adopts a returned promise
			// or thenable and rejects self-resolution.
			v.ResolveWith(react.Derived, r.Value)
		}
	case ReactionFinally:
		// Run the cleanup; a returned promise or thenable is awaited before the
		// original outcome is restored onto the derived promise.
		r := v.CallSettling(react.Cleanup(), UndefValue(), nil)
		if r.IsErr {
			v.RejectPromise(react.Derived, r.Err)
			return false
		}
		// As the spec chains then(valueThunk) onto the cleanup's promise,
		// the outcome passes through one more promise, a job later.
		p := v.PromiseResolve(r.Value)
		cleaned := v.NewPromise()
		v.PerformThen(p, Reaction{Kind: ReactionResolve, Target: cleaned})
		v.PerformThen(cleaned, RestoreReaction(react.Derived, job.Outcome))
	case ReactionRestore:
		// A rejected cleanup overrides the original outcome; otherwise restore it.
		if job.Outcome.IsErr {
			v.RejectPromise(react.Derived, job.Outcome.Err)
		} else {
			v.settleRaw(react.Derived, react.Stored())
		}
	case ReactionAwaitGen:
		return threwInto(v.RunAsyncGenerator(react.GenID, ReqNext, job.Outcome, true), thrown)
	case ReactionGenReturn:
		v.asyncGeneratorFinish(react.GenID, job.Outcome)
	case ReactionFromSync:
		return threwInto(v.fromSyncSettled(*react, job.Outcome), thrown)
	case ReactionCleanup:
		return threwInto(v.runCleanup(v.Heap.Get(react.Target).Finalization()), thrown)
	}
	return false
}

// threwInto reports whether r threw, writing its thrown value to *thrown.
func threwInto(r Res, thrown *Value) bool {
	if r.IsErr {
		*thrown = r.Err
	}
	return r.IsErr
}

// delegateContinue is where a yield* goes on from once a step answers with
// a value: straight to its OpYieldStar when at is the jump there, which
// psychoscript takes without spending the jump's step.
func delegateContinue(code []Op, at int) int {
	if at >= 0 && at < len(code) && code[at].Code == OpJump {
		t := int(code[at].A)
		if t >= 0 && t < len(code) && code[t].Code == OpYieldStar {
			return t
		}
	}
	return at
}

// Coroutine is a suspended async function and the promise it settles.
type Coroutine struct {
	// Saved is the suspended frame of the async function.
	Saved *SavedFrame
	// Promise is the coroutine's result promise, or NoID.
	Promise Id
}

// valueRef returns a pointer to a copy of x. A function that returns the
// address of its own parameter or local moves that variable to the heap on
// every call; taking the copy here allocates only on the path that returns
// it, as resumeGenerator's throws and early closes do.
func valueRef(x Value) *Value { return &x }
