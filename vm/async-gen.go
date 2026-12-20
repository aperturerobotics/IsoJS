package vm

// async-gen.go runs async generators and async iteration as psychoscript's
// promise.rs and ops.rs do. A next, return or throw request queues with its
// promise; the body runs only from a request or a settled await, always as
// the base frame of its own Run, so a yield, await or completion leaves Run.
// A yield answers the oldest request and continues at once with the next
// queued one, or pauses in AsyncYield; a completion answers the oldest
// request and drains the rest. Every await, including the one before each
// yield and each return, suspends the body through ReactionAwaitGen.

// asyncFromSync is the payload of an ObjAsyncFromSync: the sync iterator a
// for await or async yield* adapts, and the next method its record read.
type asyncFromSync struct {
	sync Id
	next Value
}

// setupAsyncIteration installs %AsyncIteratorPrototype%[Symbol.asyncIterator]
// and the AsyncGenerator prototype's methods, and links the async generator
// function prototype to it, as psychoscript's setup_async_iteration does.
func (v *Vm) setupAsyncIteration() {
	// [Symbol.asyncIterator]() returns its receiver.
	r := &v.Realm
	self := v.nativeRes("[Symbol.asyncIterator]", 0, func(_ *Vm, this Value, _ []Value, _ Id) Res {
		return Ok(this)
	})
	v.defineOwn(r.AsyncIterProto, SymAsyncIterator, self, PropHidden)

	// The generator prototype and its function prototype name each other.
	agp, agfp := r.AsyncGeneratorProto, r.AsyncGeneratorFunctionProto
	v.ReserveProps(agp, 4)
	v.Heap.Get(agp).Props.PushNew(v.Names.Constructor, ObjValue(agfp), 0)
	v.Heap.Get(agfp).Props.PushNew(v.Names.Prototype, ObjValue(agp), 0)
	for _, m := range []struct {
		name string
		kind uint8
	}{{"next", ReqNext}, {"return", ReqReturn}, {"throw", ReqThrow}} {
		kind := m.kind
		fn := v.nativeRes(m.name, 1, func(vm *Vm, this Value, args []Value, _ Id) Res {
			return vm.asyncGenRequest(this, kind, Arg(args, 0))
		})
		v.defineOwn(agp, v.Atoms.Intern(m.name), fn, PropHidden)
		if kind == ReqNext {
			r.AsyncGenNext = fn.Obj()
		}
	}
}

// nativeRes allocates a native function that returns a Res directly.
func (v *Vm) nativeRes(name string, length int, fn func(*Vm, Value, []Value, Id) Res) Value {
	obj := NewObj(v.Realm.FunctionProto, ObjNative)
	obj.SetNative(&NativeData{Fn: fn, Name: name, Length: length})
	return ObjValue(v.Alloc(obj))
}

// asyncGen returns the state of async generator g, or nil.
func (v *Vm) asyncGen(g Id) *AsyncGenState {
	if int(g) >= v.Heap.Len() {
		return nil
	}
	return v.Heap.Get(g).AsyncGen()
}

// asyncGenRequest is AsyncGenerator.prototype.next, return and throw: it
// queues the request with a new promise and runs the body now if it waits
// for one. A request arriving while the body runs is answered when the body
// reaches it. Only a fatal failure returns an error.
func (v *Vm) asyncGenRequest(this Value, kind uint8, val Value) Res {
	// Reject a receiver that is not an async generator.
	p := v.NewPromise()
	var a *AsyncGenState
	if this.Kind == KindObj && v.IsAsyncGenerator(this.Obj()) {
		a = v.asyncGen(this.Obj())
	}
	if a == nil {
		v.RejectPromise(p, v.TypeError("AsyncGenerator.prototype."+requestName(kind)+" called on incompatible receiver."))
		return Ok(ObjValue(p))
	}
	g := this.Obj()

	// A finished generator answers next at once, and an unstarted or
	// finished one rejects a throw and finishes.
	phase := a.Phase
	if kind == ReqNext && phase == AsyncCompleted {
		v.ResolvePromise(p, v.makeIterResult(UndefValue(), true))
		return Ok(ObjValue(p))
	}
	if kind == ReqThrow && (phase == AsyncStart || phase == AsyncCompleted) {
		a.Phase = AsyncCompleted
		a.State.Status = GenDone
		a.State.Saved = nil
		v.RejectPromise(p, val)
		return Ok(ObjValue(p))
	}

	// Queue the request; a return on an unstarted or finished generator
	// settles once its value does.
	a.Queue = append(a.Queue, AsyncGenRequest{Kind: kind, Value: val, Promise: p})
	if kind == ReqReturn && (phase == AsyncStart || phase == AsyncCompleted) {
		a.Phase = AsyncAwaitingReturn
		a.State.Status = GenDone
		a.State.Saved = nil
		v.awaitReturn(g)
		return Ok(ObjValue(p))
	}
	if phase != AsyncStart && phase != AsyncYield {
		return Ok(ObjValue(p))
	}

	// Run the body for the request.
	a.Phase = AsyncExecuting
	if r := v.RunAsyncGenerator(g, kind, Ok(val), false); r.IsErr {
		return r
	}
	return Ok(ObjValue(p))
}

// completeStep answers the oldest request of g with an iterator result of
// outcome, or rejects it; a request without a promise keeps the outcome in
// Answer for stepDirect.
func (v *Vm) completeStep(g Id, outcome Res, done bool) {
	// Take the oldest request, if any remain, shifting the rest down so
	// the next request reuses the queue's storage; a for await keeps one
	// request queued at a time, so the shift is usually empty.
	a := v.asyncGen(g)
	if a == nil || len(a.Queue) == 0 {
		return
	}
	front := a.Queue[0]
	n := copy(a.Queue, a.Queue[1:])
	a.Queue[n] = AsyncGenRequest{}
	a.Queue = a.Queue[:n]

	// Keep the answer to a request without a promise, or settle its promise.
	if front.Promise == NoID {
		a.Answer = AsyncAnswer{Outcome: outcome, Done: done, Set: true}
		return
	}
	if outcome.IsErr {
		v.RejectPromise(front.Promise, outcome.Err)
		return
	}
	v.ResolvePromise(front.Promise, v.makeIterResult(outcome.Value, done))
}

// stepDirect makes the next request with val of the OpDelegateCall in frame
// f, whose OpAwait and OpDelegateResult follow, on the async generator it
// when the record's next is the intrinsic one. A generator waiting for a
// request runs the body under the native call's depth limit, as next would,
// but queues the request without a promise. A body that answers at once
// leaves its value in Answer, and the frame then waits on a job with that
// value, resuming past the result read or at its exit once done: the job
// the await of next's settled promise would queue, without the promise or
// its result object. Any other answer, a later one or a throw, takes the
// promise next would have made. It reports false, doing nothing, when the
// request must go through next.
func (v *Vm) stepDirect(f *Frame, it, val Value) (execStatus, bool) {
	// Take a generator waiting for a request, from an await and a result read.
	code := f.Func.Code
	if it.Kind != KindObj || f.PC+1 >= len(code) || code[f.PC].Code != OpAwait || code[f.PC+1].Code != OpDelegateResult || v.nativeDepth >= MaxNativeDepth {
		return execContinue, false
	}
	g := it.Obj()
	a := v.asyncGen(g)
	if a == nil || len(a.Queue) != 0 || (a.Phase != AsyncStart && a.Phase != AsyncYield) {
		return execContinue, false
	}

	// Run the body for the request as the native next does.
	a.Queue = append(a.Queue, AsyncGenRequest{Kind: ReqNext, Value: val, Promise: NoID})
	a.Phase = AsyncExecuting
	v.nativeDepth++
	v.Host.Meter.Counted = false
	r := v.RunAsyncGenerator(g, ReqNext, Ok(val), false)
	v.nativeDepth--
	v.Host.Meter.Bytecode = false
	if r.IsErr {
		return v.throwOp(r.Err), true
	}

	// Wait on the value the body answered with at once.
	ans := a.Answer
	a.Answer = AsyncAnswer{}
	if ans.Set && !ans.Outcome.IsErr {
		if ans.Done {
			f.PC = int(code[f.PC+1].A)
		} else {
			f.PC = delegateContinue(code, f.PC+2)
		}
		return v.awaitOn(f, ans.Outcome.Value, NoID), true
	}

	// A throw rejects the promise next would have made; a request still
	// queued, the oldest, takes it to settle later.
	p := v.NewPromise()
	if ans.Set {
		v.RejectPromise(p, ans.Outcome.Err)
	} else {
		a.Queue[0].Promise = p
	}
	v.push(ObjValue(p))
	return execContinue, true
}

// asyncGeneratorYielded answers the oldest request of g with yielded value
// val and returns the next queued request to continue with, or reports none
// and pauses the generator in AsyncYield.
func (v *Vm) asyncGeneratorYielded(g Id, val Value) (AsyncGenRequest, bool) {
	// Answer the oldest request, then look for a queued one.
	v.completeStep(g, Ok(val), false)
	a := v.asyncGen(g)
	if a == nil {
		return AsyncGenRequest{}, false
	}
	if len(a.Queue) > 0 {
		return a.Queue[0], true
	}
	a.Phase = AsyncYield
	return AsyncGenRequest{}, false
}

// asyncGeneratorFinish answers the oldest request of g with the body's
// completion, then the remaining requests in order.
func (v *Vm) asyncGeneratorFinish(g Id, outcome Res) {
	v.completeStep(g, outcome, true)
	v.drainRequests(g)
}

// drainRequests is AsyncGeneratorDrainQueue: once the body has ended, it
// answers the queued requests in order; a return waits for its value.
func (v *Vm) drainRequests(g Id) {
	for {
		a := v.asyncGen(g)
		if a == nil {
			return
		}
		a.Phase = AsyncCompleted
		if len(a.Queue) == 0 {
			return
		}
		front := a.Queue[0]
		switch front.Kind {
		case ReqReturn:
			a.Phase = AsyncAwaitingReturn
			v.awaitReturn(g)
			return
		case ReqThrow:
			v.completeStep(g, ErrRes(front.Value), true)
		default:
			v.completeStep(g, Ok(UndefValue()), true)
		}
	}
}

// awaitReturn is AsyncGeneratorAwaitReturn: the oldest request, a
// return(value) on an ended or unstarted generator, settles once value does.
func (v *Vm) awaitReturn(g Id) {
	a := v.asyncGen(g)
	if a == nil || len(a.Queue) == 0 {
		return
	}
	val := a.Queue[0].Value
	if r := v.awaitSlot(v.awaitPromise(val), val); r != nil {
		r.Kind, r.GenID = ReactionGenReturn, g
	}
}

// openAsyncIter opens src for a for await or an async yield*: its
// [Symbol.asyncIterator](), or its sync iterator wrapped in an
// async-from-sync adapter. It returns the record's iterator and next.
func (v *Vm) openAsyncIter(src Value, ctx uint8) (it, next Value, errVal *Value) {
	// Call [Symbol.asyncIterator] when the value has one.
	if src.Kind == KindObj {
		mr := v.getProp(src.Obj(), SymAsyncIterator, src)
		if mr.IsErr {
			return UndefValue(), UndefValue(), valueRef(mr.Err)
		}
		if m := mr.Value; m.Kind != KindUndef && m.Kind != KindNull {
			if !v.IsCallable(m) {
				e := v.TypeError("Iterator method must be a function.")
				return UndefValue(), UndefValue(), &e
			}
			r := v.Call(m, src, nil)
			if r.IsErr {
				return UndefValue(), UndefValue(), valueRef(r.Err)
			}
			// A method that is no closure costs what psychoscript's
			// open_async_native spends for the reference's call of it.
			if v.Heap.Get(m.Obj()).Kind != ObjClosure {
				v.spend(NativeFuel)
			}
			if r.Value.Kind != KindObj {
				e := v.TypeError("Iterator method result must be an object.")
				return UndefValue(), UndefValue(), &e
			}
			nr := v.getProp(r.Value.Obj(), v.Names.Next, r.Value)
			if nr.IsErr {
				return UndefValue(), UndefValue(), valueRef(nr.Err)
			}
			return r.Value, nr.Value, nil
		}
	}

	// Adapt the sync iterator.
	sync, syncNext, errVal := v.openIterAs(src, ctx, false)
	if errVal != nil {
		return UndefValue(), UndefValue(), errVal
	}
	if sync.Kind != KindObj {
		e := v.TypeError("Iterator method result must be an object.")
		return UndefValue(), UndefValue(), &e
	}
	obj := NewObj(v.Realm.AsyncFromSyncProto, ObjAsyncFromSync)
	obj.SetData(&asyncFromSync{sync: sync.Obj(), next: syncNext})
	return ObjValue(v.Alloc(obj)), UndefValue(), nil
}

// fromSyncOf returns the adapter payload of it, or nil.
func (v *Vm) fromSyncOf(it Value) *asyncFromSync {
	// Only an ObjAsyncFromSync object carries the payload.
	if it.Kind != KindObj {
		return nil
	}
	o := v.Heap.Get(it.Obj())
	if o.Kind != ObjAsyncFromSync {
		return nil
	}
	a, _ := o.Data().(*asyncFromSync)
	return a
}

// asyncFromSyncCall returns the promise of an async-from-sync adapter's
// next, throw or return request: the sync step's value, once awaited, in an
// iterator result. A missing return answers done with the argument; a
// missing throw closes the sync iterator and rejects. A step that failed the
// run (v.Fatal set) rejects nothing: its error comes back to throw, as the
// reference's settle_from_sync and frame steps pass a fatal error on.
func (v *Vm) asyncFromSyncCall(a *asyncFromSync, kind uint8, arg Value, noArg bool) (Value, *Value) {
	// Step the sync iterator.
	made := v.NewPromise()
	sync := ObjValue(a.sync)
	var val Value
	var done bool
	var errVal *Value
	switch {
	case kind == ReqNext && a.next.Kind == KindUndef:
		val, done, _, errVal = v.delegateDirect(sync, ReqNext, arg)
	default:
		var r Value
		var missing bool
		r, missing, errVal = v.delegateCall(sync, a.next, kind, arg, noArg)
		if missing {
			if kind == ReqReturn {
				v.ResolvePromise(made, v.makeIterResult(arg, true))
				return ObjValue(made), nil
			}
			e := v.TypeError(delegateThrowMissing)
			if closeErr := v.iterClose(sync); closeErr != nil {
				e = *closeErr
			}
			errVal = &e
		}
		if errVal == nil {
			val, done, errVal = v.iterResultParts(r, kind)
		}
	}
	if errVal != nil {
		if v.Fatal != nil {
			return UndefValue(), errVal
		}
		v.RejectPromise(made, *errVal)
		return ObjValue(made), nil
	}

	// Await the value; a rejection closes the iterator unless it finished.
	closeID := NoID
	if kind != ReqReturn && !done {
		closeID = a.sync
	}
	if r := v.awaitSlot(v.awaitPromise(val), val); r != nil {
		*r = Reaction{Kind: ReactionFromSync, Made: made, Done: done, Close: closeID}
	}
	return ObjValue(made), nil
}

// delegateThrowMissing is the TypeError of a delegated iterator without the
// throw method a throw request needs, matching the compiler's message.
const delegateThrowMissing = "The delegated iterator does not provide a throw() method."

// fromSyncSettled answers adapter promise react.Made with the awaited
// outcome of a sync step, closing the sync iterator on rejection.
func (v *Vm) fromSyncSettled(react Reaction, outcome Res) Res {
	if !outcome.IsErr {
		v.ResolvePromise(react.Made, v.makeIterResult(outcome.Value, react.Done))
		return Ok(UndefValue())
	}
	if react.Close != NoID {
		v.iterClose(ObjValue(react.Close))
		if v.Fatal != nil {
			return ErrRes(outcome.Err)
		}
	}
	v.RejectPromise(react.Made, outcome.Err)
	return Ok(UndefValue())
}

// asyncClose starts closing async iterator it: the result of its return(),
// to await, or skip when it has none.
func (v *Vm) asyncClose(it Value) (r Value, skip bool, errVal *Value) {
	// Nothing to close, or an adapter's own return request.
	if it.Kind != KindObj {
		return UndefValue(), true, nil
	}
	if a := v.fromSyncOf(it); a != nil {
		p, errVal := v.asyncFromSyncCall(a, ReqReturn, UndefValue(), true)
		return p, false, errVal
	}

	// Call the iterator's return method.
	mr := v.getProp(it.Obj(), v.Names.Return, it)
	if mr.IsErr {
		return UndefValue(), false, valueRef(mr.Err)
	}
	m := mr.Value
	if m.Kind == KindUndef || m.Kind == KindNull {
		return UndefValue(), true, nil
	}
	if !v.IsCallable(m) {
		e := v.TypeError("Iterator return must be a function.")
		return UndefValue(), false, &e
	}

	// The reference calls it as bytecode calls it, a native counted.
	res := v.CallCounted(m, it, nil)
	if res.IsErr {
		return UndefValue(), false, valueRef(res.Err)
	}
	return res.Value, false, nil
}
