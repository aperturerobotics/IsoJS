package vmcore

import (
	"fmt"
	"slices"

	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// SubSettle is the one member of the NativeOpSettle family.
const SubSettle uint16 = 0

// What a settle frame's call is for, held in its kind slot.
const (
	// SettleThen calls a then handler; its result resolves the derived
	// promise, and its throw rejects it.
	SettleThen = 0
	// SettleFinally calls a finally cleanup; the original outcome is then
	// restored on the derived promise one job later, unless it throws.
	SettleFinally = 1
	// SettleThenable calls a thenable's then with a resolver pair; a throw
	// rejects through the pair, if unused.
	SettleThenable = 2
	// SettleExecutor calls a promise executor; a throw calls the reject
	// function in slot A. The frame's value is its target.
	SettleExecutor = 3
	// SettleTry calls a Promise.try callback; its result resolves the
	// target, and its throw rejects it. The frame's value is its target.
	SettleTry = 4
	// SettleThenableGet calls a thenable's program then getter first, then
	// what it gives as SettleThenable would.
	SettleThenableGet = 5
	// SettleSessionGet calls a session export's getter first, then what it
	// gives as SettleTry would.
	SettleSessionGet = 6
)

// Settle frame slots: its kind; the promise it settles (for a thenable, the
// resolve function); slot A (a thenable's or executor's reject function, a
// finally's restored outcome kind, a session call's name); slot B (a
// finally's restored value, a thenable getter's reject function); then the
// call: callee, receiver, argument count, and arguments.
const (
	settleSlotKind   = 0
	settleSlotTarget = 1
	settleSlotA      = 2
	settleSlotB      = 3
	settleSlotFn     = 4
	settleSlotThis   = 5
	settleSlotArgc   = 6
	settleSlotArgs   = 7
)

// How a finally frame records the outcome it restores, in slot A.
const (
	finallyFulfilled = 0
	finallyRejected  = 1
)

// Async generator request kinds, as AsyncRequest.Kind holds them.
const (
	// ReqNext is a next(value) request.
	ReqNext uint8 = 0
	// ReqThrow is a throw(reason) request.
	ReqThrow uint8 = 1
	// ReqReturn is a return(value) request.
	ReqReturn uint8 = 2
)

// asyncGenMethodNames are the AsyncGenerator.prototype methods, by request
// kind.
var asyncGenMethodNames = [...]string{ReqNext: "next", ReqThrow: "throw", ReqReturn: "return"}

// Lengths of the functions promises make.
const (
	resolverLength      = 1
	asyncGenMethodLen   = 1
	asyncIterSelfLength = 0
)

// Fixed messages.
const (
	chainingCycleMessage = "Chaining cycle detected for promise #<Promise>"
	allRejectedMessage   = "All promises were rejected"
	noCoroutineMessage   = "no coroutine runner is installed"
	noAsyncGenMessage    = "no async generator runner is installed"
)

// JobKind is what a Job does.
type JobKind uint8

// Job kinds.
const (
	// JobCall calls Callee with This and Args.
	JobCall JobKind = iota
	// JobReaction runs Reaction with Outcome.
	JobReaction
	// JobThenable makes Promise adopt Thenable through Then.
	JobThenable
)

// ReactionKind is what a promise reaction does once its promise settles.
type ReactionKind uint8

// Reaction kinds.
const (
	// ReactionThen calls OnFulfilled or OnRejected, settling Target with the
	// result; a handler that is not callable passes the outcome on.
	ReactionThen ReactionKind = iota
	// ReactionAwait resumes Coroutine with the outcome.
	ReactionAwait
	// ReactionResolve settles Target with the same outcome.
	ReactionResolve
	// ReactionComb records the outcome as element Index of the combinator
	// Comb.
	ReactionComb
	// ReactionFinally calls Cleanup, then restores the outcome on Target.
	ReactionFinally
	// ReactionRestore settles Target with Restored once a finally cleanup's
	// promise fulfills, or rejects it with the cleanup's reason.
	ReactionRestore
	// ReactionAwaitGen resumes the async generator Gen's body.
	ReactionAwaitGen
	// ReactionGenReturn finishes the async generator Gen with the outcome.
	ReactionGenReturn
	// ReactionFromSync resolves Target with an iterator result whose done
	// is Done; a rejection closes the sync iterator Close, if any, first.
	ReactionFromSync
	// ReactionProgram records the outcome as ProgramOutcome, once.
	ReactionProgram
	// ReactionCross resumes the host crossing, or the waiting host call,
	// Target with the outcome (see Advance).
	ReactionCross
)

// Reaction is a promise reaction: what to do once the promise settles.
// Which fields it uses depends on its Kind; the zero Kind is ReactionThen.
type Reaction struct {
	// Kind is what the reaction does once its promise settles.
	Kind ReactionKind
	// OnFulfilled is the handler a ReactionThen calls on fulfillment.
	OnFulfilled value.Value
	// OnRejected is the handler a ReactionThen calls on rejection.
	OnRejected value.Value
	// Target is the promise the reaction settles.
	Target value.Id
	// Cleanup is the cleanup function a ReactionFinally calls.
	Cleanup value.Value
	// Restored is the outcome a ReactionRestore settles Target with.
	Restored Result
	// Coroutine is the coroutine a ReactionAwait resumes.
	Coroutine uint32
	// Gen is the async generator a ReactionAwaitGen or ReactionGenReturn works on.
	Gen value.Id
	// Comb is the combinator a ReactionComb records into.
	Comb value.Id
	// Index is the element of the combinator a ReactionComb records.
	Index int
	// Done is the done flag of the iterator result a ReactionFromSync makes.
	Done bool
	// Close is the sync iterator a ReactionFromSync closes on a rejection, if any.
	Close Optional[value.Id]
}

// ThenReaction is a then(onFulfilled, onRejected) whose result settles
// derived.
func ThenReaction(onFulfilled, onRejected value.Value, derived value.Id) Reaction {
	return Reaction{Kind: ReactionThen, OnFulfilled: onFulfilled, OnRejected: onRejected, Target: derived}
}

// ResolveReaction settles target as the promise settles.
func ResolveReaction(target value.Id) Reaction {
	return Reaction{Kind: ReactionResolve, Target: target}
}

// CrossReaction resumes the host crossing or waiting host call id with the
// outcome.
func CrossReaction(id value.Id) Reaction {
	return Reaction{Kind: ReactionCross, Target: id}
}

// FinallyReaction is a finally(cleanup) whose outcome settles derived.
func FinallyReaction(cleanup value.Value, derived value.Id) Reaction {
	return Reaction{Kind: ReactionFinally, Cleanup: cleanup, Target: derived}
}

// CombReaction records the outcome as element index of a combinator.
func CombReaction(comb value.Id, index int) Reaction {
	return Reaction{Kind: ReactionComb, Comb: comb, Index: index}
}

// SnapshotNatives returns the natives promises make at run time, which a
// snapshot names like the built-ins.
func SnapshotNatives() [2]SnapshotNative {
	return [2]SnapshotNative{
		{Name: "resolver_resolve", Fn: resolverResolve},
		{Name: "resolver_reject", Fn: resolverReject},
	}
}

// ---------------------------------------------------------------------------
// Settle frames
// ---------------------------------------------------------------------------

// EnterSettle runs a settle frame (see SettleStep) that calls f with this
// and args, then settles target as kind says. As EnterNativeWith does, the
// frame's value replaces callee on the stack and is also returned.
func (vm *VM) EnterSettle(callee value.Value, kind int, target, a, b, f, this value.Value, args []value.Value) Result {
	slots := make([]value.Value, 0, settleSlotArgs+len(args))
	slots = append(slots,
		value.NumVal(float64(kind)),
		target,
		a,
		b,
		f,
		this,
		value.NumVal(float64(len(args))),
	)
	slots = append(slots, args...)
	return vm.EnterNativeWith(NativeOpSettle, SubSettle, callee, value.Undef(), slots)
}

// enterSettleJob runs a settle frame for a job, leaving the stack as it was.
func (vm *VM) enterSettleJob(kind int, target, a, b, f, this value.Value, args []value.Value) Result {
	// Run the settle frame, then put the stack back; a throw out of the frame is
	// the job's failure.
	mark := len(vm.Stack)
	r := vm.EnterSettle(value.Undef(), kind, target, a, b, f, this, args)
	vm.Stack = vm.Stack[:mark]
	if r.Threw {
		return r
	}
	return OkResult(value.Undef())
}

// settleArgs returns the arguments in a settle frame's slots.
func settleArgs(vm *VM, fr Frame) []value.Value {
	argc := fr.Index(vm, settleSlotArgc)
	args := make([]value.Value, argc)
	for i := range args {
		args[i] = fr.Get(vm, settleSlotArgs+i)
	}
	return args
}

// SettleStep is the step of a settle frame: it calls the frame's function,
// then settles the frame's target with how the call ended.
func SettleStep(vm *VM, fr Frame, in Input) (NativeStep, error) {
	// Read the frame's kind and target, then say what happened: the first input
	// makes the call, a getter's result is handled by its continuation, and a
	// call's return or throw is its outcome.
	kind := fr.Index(vm, settleSlotKind)
	target := fr.Get(vm, settleSlotTarget)
	var outcome Result
	switch in.Kind {
	case InputStart:
		var args []value.Value
		if kind != SettleSessionGet {
			args = settleArgs(vm, fr)
		}
		return fr.CallSlots(vm, fr.Get(vm, settleSlotFn), fr.Get(vm, settleSlotThis), args...)
	case InputReturned:
		switch kind {
		case SettleSessionGet:
			return vm.settleSessionGot(fr, target, in.Value)
		case SettleThenableGet:
			return vm.settleThenGot(fr, target, in.Value)
		}
		outcome = OkResult(in.Value)
	case InputThrew:
		outcome = ErrResult(in.Value)
	default:
		return DoneStep(value.Undef()), nil
	}

	// Settle the target as the kind says; the executor and try kinds then give
	// the target as the frame's value, and the others undefined.
	p, _ := target.AsObj()
	switch kind {
	case SettleThen, SettleTry:
		if outcome.Threw {
			vm.Reject(p, outcome.Value)
		} else {
			vm.ResolvePromise(p, outcome.Value)
		}
	case SettleSessionGet:
		if outcome.Threw {
			vm.Reject(p, outcome.Value)
		}
	case SettleFinally:
		if outcome.Threw {
			vm.Reject(p, outcome.Value)
			break
		}
		// The original outcome passes through one more promise, a job later,
		// as chaining then(valueThunk) onto the cleanup's promise does.
		restored := OkResult(fr.Get(vm, settleSlotB))
		if fr.Index(vm, settleSlotA) != finallyFulfilled {
			restored = ErrResult(restored.Value)
		}
		q := vm.PromiseResolve(outcome.Value)
		cleaned := vm.NewPromise()
		vm.PerformThen(q, ResolveReaction(cleaned))
		vm.PerformThen(cleaned, Reaction{Kind: ReactionRestore, Target: p, Restored: restored})
	case SettleThenable, SettleThenableGet:
		if outcome.Threw {
			if q, ok := vm.takeResolver(p); ok {
				vm.Reject(q, outcome.Value)
			}
		}
	case SettleExecutor:
		if outcome.Threw {
			if r := vm.Call(fr.Get(vm, settleSlotA), []value.Value{outcome.Value}); r.Threw {
				return NativeStep{}, throwErr(r.Value)
			}
		}
	}
	if kind == SettleExecutor || kind == SettleTry {
		return DoneStep(target), nil
	}
	return DoneStep(value.Undef()), nil
}

// settleSessionGot continues a session call once its export's getter gave
// f: f is called as a Promise.try callback, or the call is rejected.
func (vm *VM) settleSessionGot(fr Frame, target, f value.Value) (NativeStep, error) {
	// A callable export is called as a Promise.try callback; otherwise reject the
	// call, naming the function the session lacks.
	if vm.IsCallable(f) {
		fr.SetIndex(vm, settleSlotKind, SettleTry)
		return fr.CallSlots(vm, f, fr.Get(vm, settleSlotThis), settleArgs(vm, fr)...)
	}
	name := ""
	if n := fr.Get(vm, settleSlotA); n.Kind == value.KindStr {
		name = vm.Text(n.Str)
	}
	if p, ok := target.AsObj(); ok {
		vm.Reject(p, vm.TypeError(fmt.Sprintf("The session has no function %s.", name)))
	}
	return DoneStep(value.Undef()), nil
}

// settleThenGot continues a thenable job once its then getter gave then: it
// is called with the resolver pair, or the promise is fulfilled with the
// thenable itself, without adopting it again.
func (vm *VM) settleThenGot(fr Frame, res, then value.Value) (NativeStep, error) {
	if vm.IsCallable(then) {
		fr.SetIndex(vm, settleSlotKind, SettleThenable)
		return fr.CallSlots(vm, then, fr.Get(vm, settleSlotThis), res, fr.Get(vm, settleSlotB))
	}
	if r, ok := res.AsObj(); ok {
		if q, ok := vm.takeResolver(r); ok {
			vm.Fulfill(q, fr.Get(vm, settleSlotThis))
		}
	}
	return DoneStep(value.Undef()), nil
}

// ---------------------------------------------------------------------------
// Promises
// ---------------------------------------------------------------------------

// NewPromise allocates a pending promise.
func (vm *VM) NewPromise() value.Id {
	return vm.Alloc(object.NewObj(idPtr(vm.Realm.PromiseProto), &object.KindPromise{
		Data: &object.PromiseData{State: object.PromiseState{Kind: object.PromisePending}},
	}))
}

// AsPromise returns the promise v is, if it is one.
func (vm *VM) AsPromise(v value.Value) (value.Id, bool) {
	id, ok := v.AsObj()
	if !ok || int(id) >= len(vm.Heap) {
		return 0, false
	}
	_, isPromise := vm.Heap[id].Kind.(*object.KindPromise)
	return id, isPromise
}

// promiseData returns p's state, or nil when p is not a promise.
func (vm *VM) promiseData(p value.Id) *object.PromiseData {
	// The id must be in the heap and hold a promise; its state is created when it
	// has none.
	if int(p) >= len(vm.Heap) {
		return nil
	}
	k, ok := vm.Heap[p].Kind.(*object.KindPromise)
	if !ok {
		return nil
	}
	if k.Data == nil {
		k.Data = &object.PromiseData{}
	}
	return k.Data
}

// IsPending reports whether p is a pending promise.
func (vm *VM) IsPending(p value.Id) bool {
	d := vm.promiseData(p)
	return d != nil && d.State.Kind == object.PromisePending
}

// Settle fulfills p with outcome's value, or rejects it with its thrown
// value, queueing its reactions. A settled promise, or a value that is not a
// promise, is left alone. A rejection with no reaction yet is recorded in
// UnhandledRejections.
func (vm *VM) Settle(p value.Id, outcome Result) {
	// Settle a pending promise, noting an unhandled rejection, and queue a job for
	// each reaction.
	d := vm.promiseData(p)
	if d == nil || d.State.Kind != object.PromisePending {
		return
	}
	d.State = object.PromiseState{Kind: object.PromiseFulfilled, Value: outcome.Value}
	if outcome.Threw {
		d.State.Kind = object.PromiseRejected
	}
	reactions := d.Reactions
	d.Reactions = nil
	if outcome.Threw && len(reactions) == 0 {
		vm.UnhandledRejections = append(vm.UnhandledRejections, p)
	}
	for _, r := range reactions {
		if reaction, ok := r.Data.(Reaction); ok {
			vm.EnqueueJob(Job{Kind: JobReaction, Reaction: reaction, Outcome: outcome})
		}
	}
}

// Fulfill fulfills p with v.
func (vm *VM) Fulfill(p value.Id, v value.Value) { vm.Settle(p, OkResult(v)) }

// Reject rejects p with e.
func (vm *VM) Reject(p value.Id, e value.Value) { vm.Settle(p, ErrResult(e)) }

// PerformThen adds reaction to p: kept until p settles, or queued at once
// if it has. Reacting to a rejected promise handles its rejection.
func (vm *VM) PerformThen(p value.Id, reaction Reaction) {
	// Keep the reaction while the promise is pending; once settled, queue it with
	// the outcome, which handles a rejection.
	d := vm.promiseData(p)
	if d == nil {
		return
	}
	var outcome Result
	switch d.State.Kind {
	case object.PromisePending:
		d.Reactions = append(d.Reactions, object.Reaction{Data: reaction})
		return
	case object.PromiseFulfilled:
		outcome = OkResult(d.State.Value)
	default:
		outcome = ErrResult(d.State.Value)
		vm.markHandled(p)
	}
	vm.EnqueueJob(Job{Kind: JobReaction, Reaction: reaction, Outcome: outcome})
}

// markHandled drops p from UnhandledRejections.
func (vm *VM) markHandled(p value.Id) {
	vm.UnhandledRejections = slices.DeleteFunc(vm.UnhandledRejections, func(id value.Id) bool { return id == p })
}

// ResolvePromise is a promise's resolve function: a thenable is adopted
// through a job, p itself rejects p with a TypeError, and anything else
// fulfills it.
func (vm *VM) ResolvePromise(p value.Id, v value.Value) {
	if !vm.IsPending(p) {
		return
	}
	if id, ok := v.AsObj(); ok {
		if id == p {
			vm.Reject(p, vm.TypeError(chainingCycleMessage))
			return
		}
		// A namespace is never a thenable, though then names a path in it.
		if !vm.IsNamespace(id) {
			if vm.HasProgramGetter(id, vm.Names.Then) {
				vm.EnqueueJob(Job{Kind: JobThenable, Promise: p, Thenable: v, Then: value.Undef()})
				return
			}
			if then := vm.GetObj(id, vm.Names.Then); vm.IsCallable(then) {
				vm.EnqueueJob(Job{Kind: JobThenable, Promise: p, Thenable: v, Then: then})
				return
			}
		}
	}
	vm.Fulfill(p, v)
}

// PromiseResolve is Promise.resolve: a promise passes through, and anything
// else is wrapped in a new promise resolved with it.
func (vm *VM) PromiseResolve(v value.Value) value.Id {
	if p, ok := vm.AsPromise(v); ok {
		return p
	}
	p := vm.NewPromise()
	vm.ResolvePromise(p, v)
	return p
}

// AwaitValue suspends coroutine c on v: once v settles, ResumeCoroutine
// resumes c with its outcome.
func (vm *VM) AwaitValue(v value.Value, c uint32) {
	vm.PerformThen(vm.PromiseResolve(v), Reaction{Kind: ReactionAwait, Coroutine: c})
}

// CreateResolvers returns p's resolve and reject functions: one-shot, so
// only the first call of either does anything.
func (vm *VM) CreateResolvers(p value.Id) (resolve, reject value.Value) {
	// Make the shared one-shot state, then the two functions that read it.
	state := value.ObjVal(vm.Alloc(object.NewObj(idPtr(vm.Realm.ObjectProto), &object.KindResolvers{Promise: p})))
	name := vm.Strings.InternStatic("")
	resolve = value.ObjVal(vm.NewNative(resolverResolve, state, name, resolverLength))
	reject = value.ObjVal(vm.NewNative(resolverReject, state, name, resolverLength))
	return resolve, reject
}

// takeResolver marks the resolver pair callee belongs to used, returning its
// promise if this is the first use.
func (vm *VM) takeResolver(callee value.Id) (value.Id, bool) {
	// Find the shared state of the resolver pair; only the first use returns the
	// promise.
	n, ok := vm.nativeOf(value.ObjVal(callee))
	if !ok {
		return 0, false
	}
	state, ok := n.Data.AsObj()
	if !ok || int(state) >= len(vm.Heap) {
		return 0, false
	}
	k, ok := vm.Heap[state].Kind.(*object.KindResolvers)
	if !ok || k.Done {
		return 0, false
	}
	k.Done = true
	return k.Promise, true
}

// resolverResolve is a promise's resolve function.
func resolverResolve(vm *VM, _ value.Value, args []value.Value, callee value.Id) Result {
	if p, ok := vm.takeResolver(callee); ok {
		vm.ResolvePromise(p, Arg(args, 0))
	}
	return OkResult(value.Undef())
}

// resolverReject is a promise's reject function.
func resolverReject(vm *VM, _ value.Value, args []value.Value, callee value.Id) Result {
	if p, ok := vm.takeResolver(callee); ok {
		vm.Reject(p, Arg(args, 0))
	}
	return OkResult(value.Undef())
}

// ---------------------------------------------------------------------------
// Jobs
// ---------------------------------------------------------------------------

// RunJob runs one job: a call, a promise reaction, or a thenable's adoption.
func (vm *VM) RunJob(j Job) Result {
	switch j.Kind {
	case JobReaction:
		return vm.runReaction(j.Reaction, j.Outcome)
	case JobThenable:
		return vm.runThenableJob(j)
	}
	return vm.CallWithThis(j.Callee, j.This, j.Args)
}

// runThenableJob makes j.Promise adopt j.Thenable.
func (vm *VM) runThenableJob(j Job) Result {
	if j.Then.Kind == value.KindUndef {
		// A program then getter (see ResolvePromise): called in this job.
		res, rej := vm.CreateResolvers(j.Promise)
		getter := value.Undef()
		if id, ok := j.Thenable.AsObj(); ok {
			if a, found := vm.AccessorOnChain(id, vm.Names.Then); found {
				getter = a.Get
			}
		}
		return vm.enterSettleJob(SettleThenableGet, res, res, rej, getter, j.Thenable, nil)
	}
	if t, ok := j.Then.AsObj(); ok && t == vm.Realm.PromiseThen {
		if q, isPromise := vm.AsPromise(j.Thenable); isPromise {
			vm.PerformThen(q, ResolveReaction(j.Promise))
			return OkResult(value.Undef())
		}
	}
	res, rej := vm.CreateResolvers(j.Promise)
	return vm.enterSettleJob(SettleThenable, res, rej, value.Undef(), j.Then, j.Thenable, []value.Value{res, rej})
}

// runReaction runs reaction with the outcome of the promise it reacts to.
func (vm *VM) runReaction(reaction Reaction, outcome Result) Result {
	switch reaction.Kind {
	case ReactionThen:
		handler := reaction.OnFulfilled
		if outcome.Threw {
			handler = reaction.OnRejected
		}
		if vm.IsCallable(handler) {
			return vm.enterSettleJob(SettleThen, value.ObjVal(reaction.Target), value.Undef(), value.Undef(), handler, value.Undef(), []value.Value{outcome.Value})
		}
		vm.Settle(reaction.Target, outcome)
	case ReactionAwait:
		if vm.ResumeCoroutine == nil {
			return ErrResult(vm.ErrorVal("Error", noCoroutineMessage))
		}
		return vm.ResumeCoroutine(vm, reaction.Coroutine, outcome)
	case ReactionResolve:
		vm.Settle(reaction.Target, outcome)
	case ReactionComb:
		vm.combinatorStep(reaction.Comb, reaction.Index, outcome)
	case ReactionFinally:
		failed := finallyFulfilled
		if outcome.Threw {
			failed = finallyRejected
		}
		return vm.enterSettleJob(SettleFinally, value.ObjVal(reaction.Target), value.NumVal(float64(failed)), outcome.Value, reaction.Cleanup, value.Undef(), nil)
	case ReactionRestore:
		if outcome.Threw {
			vm.Reject(reaction.Target, outcome.Value)
		} else {
			vm.Settle(reaction.Target, reaction.Restored)
		}
	case ReactionAwaitGen:
		if vm.RunAsyncGenerator == nil {
			return ErrResult(vm.ErrorVal("Error", noAsyncGenMessage))
		}
		return vm.RunAsyncGenerator(vm, reaction.Gen, ReqNext, outcome, true)
	case ReactionGenReturn:
		vm.AsyncGeneratorFinish(reaction.Gen, outcome)
	case ReactionFromSync:
		if !outcome.Threw {
			vm.ResolvePromise(reaction.Target, vm.IterResult(outcome.Value, reaction.Done))
			break
		}
		if reaction.Close.Ok {
			vm.iterClose(reaction.Close.Val)
		}
		vm.Reject(reaction.Target, outcome.Value)
	case ReactionProgram:
		if !vm.ProgramOutcome.Ok {
			vm.ProgramOutcome = Some(outcome)
		}
	case ReactionCross:
		if err := Advance(vm, reaction.Target, &outcome); err != nil {
			return ErrResult(vm.ThrownValue(err))
		}
	}
	return OkResult(value.Undef())
}

// IterResult makes an iterator result object { value, done }.
func (vm *VM) IterResult(v value.Value, done bool) value.Value {
	id := vm.NewObject()
	vm.Define(id, vm.Names.Value, v)
	vm.Define(id, vm.Names.Done, value.BoolVal(done))
	return value.ObjVal(id)
}

// iterClose calls a sync iterator's return method, if it has one; what it
// gives or throws is ignored, as closing after a rejection keeps the
// rejection.
func (vm *VM) iterClose(sync value.Id) {
	r := vm.GetCalling(sync, vm.Names.Return)
	if !r.Threw && vm.IsCallable(r.Value) {
		vm.CallWithThis(r.Value, value.ObjVal(sync), nil)
	}
}

// combinatorStep records element index's outcome in a Promise.all-family
// combinator, settling its promise once the outcome is decided.
func (vm *VM) combinatorStep(comb value.Id, index int, outcome Result) {
	// Find the combinator the element belongs to.
	k, ok := vm.Heap[comb].Kind.(*object.KindCombinator)
	if !ok || k.Combinator == nil {
		return
	}
	c := k.Combinator

	// Record the element: an allSettled gets a status record; all and any may
	// decide the promise at once.
	var record value.Value
	if c.Kind == object.CombAllSettled {
		record = vm.settledRecord(outcome)
	} else {
		vm.markContained(outcome.Value)
	}
	switch {
	case c.Kind == object.CombAll && outcome.Threw:
		vm.Reject(c.Promise, outcome.Value)
		return
	case c.Kind == object.CombAny && !outcome.Threw:
		vm.ResolvePromise(c.Promise, outcome.Value)
		return
	case c.Kind == object.CombAllSettled:
		c.Values[index] = record
	default:
		c.Values[index] = outcome.Value
	}

	// Count the element in; the last one takes the values as an array.
	c.Remaining--
	if c.Remaining != 0 {
		return
	}
	values := c.Values
	c.Values = nil
	arr := value.ObjVal(vm.NewArray(values))

	// With every element in, all and allSettled resolve with the array and any
	// rejects with an AggregateError holding it.
	if c.Kind != object.CombAny {
		vm.ResolvePromise(c.Promise, arr)
		return
	}
	e := vm.ErrorVal("AggregateError", allRejectedMessage)
	vm.Heap[e.Obj].Props.PushNew(vm.Strings.InternStatic("errors"), arr, object.FlagHidden)
	vm.Reject(c.Promise, e)
}

// settledRecord makes Promise.allSettled's record of an outcome.
func (vm *VM) settledRecord(outcome Result) value.Value {
	o := vm.NewObject()
	if outcome.Threw {
		vm.Define(o, vm.Names.Status, vm.StaticStr("rejected"))
		vm.Define(o, vm.Names.Reason, outcome.Value)
	} else {
		vm.Define(o, vm.Names.Status, vm.StaticStr("fulfilled"))
		vm.Define(o, vm.Names.Value, outcome.Value)
	}
	vm.Heap[o].Contained = true
	return value.ObjVal(o)
}

// ---------------------------------------------------------------------------
// Async generators
// ---------------------------------------------------------------------------

// SetupAsyncIteration installs the async iteration prototypes' built-ins:
// %AsyncIteratorPrototype%[Symbol.asyncIterator], the AsyncGenerator
// prototype's next, return, and throw, and the async generator function and
// async function prototypes. It runs while built-ins are set up.
func (vm *VM) SetupAsyncIteration() {
	// Install the async iterator's own asyncIterator method.
	r := &vm.Realm
	self := vm.NewNative(asyncIterSelf, value.Undef(), vm.Strings.InternStatic("[Symbol.asyncIterator]"), asyncIterSelfLength)
	vm.Heap[r.AsyncIterProto].Props.Insert(object.SymAsyncIterator, value.ObjVal(self), object.FlagHidden)

	// Give the async generator prototype its constructor and its next, return, and
	// throw methods, and make the async function prototype.
	agp := r.AsyncGenProto
	agfp := vm.newOrdinary(r.FunctionProto)
	r.AsyncGenFunctionProto = agfp
	vm.Heap[agp].Props.Insert(vm.Names.Constructor, value.ObjVal(agfp), 0)
	vm.method(agp, "next", asyncGenNext)
	vm.method(agp, "return", asyncGenReturn)
	vm.method(agp, "throw", asyncGenThrow)
	r.AsyncFunctionProto = vm.newOrdinary(r.FunctionProto)

	// Each generator function's default prototype's prototype, read-only.
	if r.GeneratorFunctionProto != NoObject && r.GeneratorProto != NoObject {
		vm.Heap[r.GeneratorFunctionProto].Props.Insert(vm.Names.Prototype, value.ObjVal(r.GeneratorProto), 0)
	}
	vm.Heap[agfp].Props.Insert(vm.Names.Prototype, value.ObjVal(agp), 0)
}

// method installs a hidden built-in method on id.
func (vm *VM) method(id value.Id, name string, fn NativeFn) {
	key := vm.Strings.InternStatic(name)
	f := vm.NewNative(fn, value.Undef(), key, asyncGenMethodLen)
	vm.Heap[id].Props.Insert(key, value.ObjVal(f), object.FlagHidden)
}

// asyncGen returns g's async generator state, or nil if g is not one.
func (vm *VM) asyncGen(g value.Id) *object.AsyncGen {
	if int(g) >= len(vm.Heap) {
		return nil
	}
	k, ok := vm.Heap[g].Kind.(*object.KindAsyncGenerator)
	if !ok || k.Gen == nil {
		return nil
	}
	return k.Gen
}

// asyncGenRequest is AsyncGenerator.prototype.next, throw, and return: the
// request is queued with its promise, and the body runs now if it waits for
// one. A request that arrives while the body runs is answered when the body
// reaches it.
func (vm *VM) asyncGenRequest(this value.Value, kind uint8, v value.Value) Result {
	// Make the request's promise and find the generator it is for; a receiver that
	// is not one rejects the promise.
	p := vm.NewPromise()
	g, isObj := this.AsObj()
	a := (*object.AsyncGen)(nil)
	if isObj {
		a = vm.asyncGen(g)
	}
	if a == nil {
		vm.Reject(p, vm.TypeError(fmt.Sprintf("AsyncGenerator.prototype.%s called on incompatible receiver.", asyncGenMethodNames[kind])))
		return OkResult(value.ObjVal(p))
	}

	// Answer at once what needs no body: next after completion, and throw on a
	// generator not running.
	phase := a.Phase
	idle := phase == object.AsyncPhaseStart || phase == object.AsyncPhaseCompleted
	switch {
	case kind == ReqNext && phase == object.AsyncPhaseCompleted:
		vm.ResolvePromise(p, vm.IterResult(value.Undef(), true))
		return OkResult(value.ObjVal(p))
	case kind == ReqThrow && idle:
		a.Phase = object.AsyncPhaseCompleted
		a.State = object.GenState{Kind: object.GenDone}
		vm.Reject(p, v)
		return OkResult(value.ObjVal(p))
	}

	// Queue the request; a return on an idle generator awaits its value, and a
	// running body answers it when it reaches it.
	a.Queue = append(a.Queue, object.AsyncRequest{Kind: kind, Value: v, Promise: p})
	if kind == ReqReturn && idle {
		a.Phase = object.AsyncPhaseAwaitingReturn
		a.State = object.GenState{Kind: object.GenDone}
		vm.awaitReturn(g)
		return OkResult(value.ObjVal(p))
	}
	if phase != object.AsyncPhaseStart && phase != object.AsyncPhaseYield {
		return OkResult(value.ObjVal(p))
	}

	// Run the body for the request now; it throws or fails when no runner is
	// installed.
	a.Phase = object.AsyncPhaseExecuting
	if vm.RunAsyncGenerator == nil {
		return ErrResult(vm.ErrorVal("Error", noAsyncGenMessage))
	}
	if r := vm.RunAsyncGenerator(vm, g, kind, OkResult(v), false); r.Threw {
		return r
	}
	return OkResult(value.ObjVal(p))
}

// completeStep answers g's oldest request with an iterator result, or
// rejects it.
func (vm *VM) completeStep(g value.Id, outcome Result, done bool) {
	// Take the oldest request off the queue and answer its promise.
	a := vm.asyncGen(g)
	if a == nil || len(a.Queue) == 0 {
		return
	}
	front := a.Queue[0]
	a.Queue = a.Queue[1:]
	if outcome.Threw {
		vm.Reject(front.Promise, outcome.Value)
		return
	}
	vm.ResolvePromise(front.Promise, vm.IterResult(outcome.Value, done))
}

// AsyncGeneratorYielded answers g's oldest request with a yield of v. It
// returns the next queued request's kind and value to continue the body
// with, or ok false when none waits and g suspends at the yield.
func (vm *VM) AsyncGeneratorYielded(g value.Id, v value.Value) (kind uint8, next value.Value, ok bool) {
	// Answer the oldest request with the yield; the next queued request, if any,
	// continues the body, and otherwise the generator suspends.
	vm.completeStep(g, OkResult(v), false)
	a := vm.asyncGen(g)
	if a == nil {
		return 0, value.Undef(), false
	}
	if len(a.Queue) == 0 {
		a.Phase = object.AsyncPhaseYield
		return 0, value.Undef(), false
	}
	return a.Queue[0].Kind, a.Queue[0].Value, true
}

// AsyncGeneratorFinish ends g's body, which returned or threw as outcome
// says: the oldest request is answered with that, then the rest in order.
func (vm *VM) AsyncGeneratorFinish(g value.Id, outcome Result) {
	vm.completeStep(g, outcome, true)
	vm.drainRequests(g)
}

// drainRequests answers the requests left once g's body has ended, in
// order: a return waits for its value to settle first.
func (vm *VM) drainRequests(g value.Id) {
	for {
		a := vm.asyncGen(g)
		if a == nil {
			return
		}
		a.Phase = object.AsyncPhaseCompleted
		if len(a.Queue) == 0 {
			return
		}
		front := a.Queue[0]
		if front.Kind == ReqReturn {
			a.Phase = object.AsyncPhaseAwaitingReturn
			vm.awaitReturn(g)
			return
		}
		outcome := OkResult(value.Undef())
		if front.Kind == ReqThrow {
			outcome = ErrResult(front.Value)
		}
		vm.completeStep(g, outcome, true)
	}
}

// awaitReturn settles a return(value) on an ended or unstarted generator
// once value does.
func (vm *VM) awaitReturn(g value.Id) {
	a := vm.asyncGen(g)
	if a == nil || len(a.Queue) == 0 {
		return
	}
	p := vm.PromiseResolve(a.Queue[0].Value)
	vm.PerformThen(p, Reaction{Kind: ReactionGenReturn, Gen: g})
}

// asyncIterSelf is %AsyncIteratorPrototype%[Symbol.asyncIterator].
func asyncIterSelf(_ *VM, this value.Value, _ []value.Value, _ value.Id) Result {
	return OkResult(this)
}

// asyncGenNext is AsyncGenerator.prototype.next.
func asyncGenNext(vm *VM, this value.Value, args []value.Value, _ value.Id) Result {
	return vm.asyncGenRequest(this, ReqNext, Arg(args, 0))
}

// asyncGenReturn is AsyncGenerator.prototype.return.
func asyncGenReturn(vm *VM, this value.Value, args []value.Value, _ value.Id) Result {
	return vm.asyncGenRequest(this, ReqReturn, Arg(args, 0))
}

// asyncGenThrow is AsyncGenerator.prototype.throw.
func asyncGenThrow(vm *VM, this value.Value, args []value.Value, _ value.Id) Result {
	return vm.asyncGenRequest(this, ReqThrow, Arg(args, 0))
}
