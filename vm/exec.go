package vm

import (
	"math"
	"slices"
	"strconv"
	"sync/atomic"
	"unsafe"
)

// CallCounted is Call as bytecode makes it, as psychoscript's call_counted
// is: a native spends NativeFuel once it returns. Conversions, iterator
// methods and set-like has calls make their calls this way.
func (v *Vm) CallCounted(f Value, this Value, args []Value) Res {
	// A native or a bound native is counted; anything else calls as Call does.
	if f.Kind == KindObj {
		switch obj := v.Heap.Get(f.Obj()); obj.Kind {
		case ObjNative:
			return v.callNativeData(obj.Native(), f.Obj(), this, args)
		case ObjBound:
			bd := obj.Bound()
			all := make([]Value, 0, len(bd.Args)+len(args))
			all = append(all, bd.Args...)
			all = append(all, args...)
			return v.CallCounted(bd.Target, bd.This, all)
		}
	}
	return v.Call(f, this, args)
}

// CallSettling is the call psychoscript's call_op_settling makes, as the
// Promise executor and Promise.try enter their function: a plain closure's
// frame unit is credited back, a promise's resolve or reject function runs
// uncounted, an async or generator closure costs its unit and any other
// native is counted. A bound function settles as its target does.
func (v *Vm) CallSettling(f Value, this Value, args []Value) Res {
	// Dispatch on the callee's kind; anything else calls as CallCounted does.
	if f.Kind == KindObj {
		switch obj := v.Heap.Get(f.Obj()); obj.Kind {
		case ObjClosure:
			if p := obj.Closure().Proto; !p.IsAsync && !p.IsGen {
				v.budget++
			}
		case ObjNative:
			if nd := obj.Native(); nd.Resolver != ResolverNone {
				return v.callNativeUncounted(nd, f.Obj(), this, args)
			}
		case ObjBound:
			bd := obj.Bound()
			all := make([]Value, 0, len(bd.Args)+len(args))
			all = append(all, bd.Args...)
			all = append(all, args...)
			return v.CallSettling(bd.Target, bd.This, all)
		}
	}
	return v.CallCounted(f, this, args)
}

// CallSettling1 is CallSettling for a single argument, pushing directly onto
// the operand stack for closure callees so the argument slice does not escape.
func (v *Vm) CallSettling1(f, this, a0 Value) Res {
	if f.Kind == KindObj {
		id := f.Obj()
		if obj := v.Heap.Get(id); obj.Kind == ObjClosure {
			if p := obj.Closure().Proto; !p.IsAsync && !p.IsGen {
				v.budget++
			}
			if v.gc.host && v.nativeDepth == 0 {
				prev := v.enterSafe(1)
				r := v.runClosure1(f, id, this, a0)
				v.gc.safe = prev
				return r
			}
			return v.runClosure1(f, id, this, a0)
		}
	}
	return v.CallSettling(f, this, []Value{a0})
}

// CallSettling2 is CallSettling for two arguments, pushing directly onto the
// operand stack for closure callees so the argument pair does not escape.
func (v *Vm) CallSettling2(f, this, a0, a1 Value) Res {
	if f.Kind == KindObj {
		id := f.Obj()
		if obj := v.Heap.Get(id); obj.Kind == ObjClosure {
			if p := obj.Closure().Proto; !p.IsAsync && !p.IsGen {
				v.budget++
			}
			if v.gc.host && v.nativeDepth == 0 {
				prev := v.enterSafe(1)
				r := v.runClosure2(f, id, this, a0, a1)
				v.gc.safe = prev
				return r
			}
			return v.runClosure2(f, id, this, a0, a1)
		}
	}
	return v.CallSettling(f, this, []Value{a0, a1})
}

// Call invokes a callable JavaScript value (closure, native function, bound
// function, or namespace) with the given receiver and argument slice. A
// native runs as one native calls another in psychoscript: uncounted, so it
// spends no NativeFuel.
func (v *Vm) Call(f Value, this Value, args []Value) Res {
	// A host's call inside HostSafe runs its callee at a safe depth.
	if v.gc.host && v.nativeDepth == 0 {
		prev := v.enterSafe(1)
		r := v.call(f, this, args)
		v.gc.safe = prev
		return r
	}
	return v.call(f, this, args)
}

// call is Call without the safe depth declaration.
func (v *Vm) call(f Value, this Value, args []Value) Res {
	// Reject non-object callees immediately.
	if f.Kind != KindObj {
		return ErrRes(v.TypeError("The called value is not a function."))
	}
	id := f.Obj()
	obj := v.Heap.Get(id)

	// Dispatch according to the callee object's kind.
	switch obj.Kind {
	case ObjClosure:
		return v.callClosure(f, id, this, args)
	case ObjNative:
		return v.callNativeUncounted(obj.Native(), id, this, args)
	case ObjBound:
		bd := obj.Bound()
		all := make([]Value, 0, len(bd.Args)+len(args))
		all = append(all, bd.Args...)
		all = append(all, args...)
		return v.call(bd.Target, bd.This, all)
	case ObjNamespace:
		if obj.Ns() != nil && obj.Ns().Root {
			msg := v.Atoms.Text(obj.Ns().Name) + " is not a function."
			return ErrRes(v.atSite(v.TypeError(msg), SiteObject))
		}
		if v.Host.OnNamespace != nil {
			return v.Host.OnNamespace(v, id, args, f)
		}
		return ErrRes(v.TypeError("The called value is not a function."))
	case ObjProxy:
		return v.callProxy(id, this, args)
	default:
		return ErrRes(v.TypeError("The called value is not a function."))
	}
}

// callProxy invokes an ObjProxy via its handler.apply trap or target.
func (v *Vm) callProxy(id Id, this Value, args []Value) Res {
	pd := v.Heap.Get(id).Proxy()
	if !v.IsCallable(ObjValue(pd.Target)) {
		return ErrRes(v.TypeError("The called value is not a function."))
	}
	if r, ok := v.proxyTrap(pd, v.Atoms.Intern("apply"), this, ObjValue(v.NewArrayCopy(args))); ok {
		return r
	}
	return v.call(ObjValue(pd.Target), this, args)
}

// CallbackRunner invokes a non-async, non-generator JS closure repeatedly from
// a native builtin without per-call heap lookup, frame zeroing, slice copying,
// or resumable run setup.
//
// A call has two steps: Args returns the slots for the arguments, which the
// caller fills, and Call runs the callee on them. A prepared callee's slots
// are its own stack window, so each argument is written once, straight where
// the callee reads it. Invoke does both steps for an argument slice.
type CallbackRunner struct {
	v      *Vm
	callee Value
	proto  *FuncProto
	upvals []uint32
	params int
	locals int
	depth  uint32
	// frame is the pinned frame Run pushes, taken from the VM's spare pool
	// so the runner stays in its caller's Go frame; Release returns it.
	frame *Frame
	fast  bool
	// arrow marks an arrow callee, which is called with lexThis rather
	// than the receiver it is given.
	arrow   bool
	lexThis Value
	// fpos and argc are the stack position and argument count Args set up
	// for the next Call.
	fpos int
	argc int
	// buf holds the arguments of a callee that is not prepared.
	buf []Value
	// Result is the last Run's result, undefined after a throw.
	Result Value
}

// PrepareCallback prepares a fast invoker for callee when it is a plain JS
// closure that does not use rest or arguments objects.
func (v *Vm) PrepareCallback(callee Value) CallbackRunner {
	if callee.Kind == KindObj && v.nativeDepth < MaxNativeDepth && v.progDepth() <= MaxDepth {
		obj := v.Heap.Get(callee.Obj())
		if obj.Kind == ObjClosure && obj.Closure() != nil {
			proto := obj.Closure().Proto
			if proto.inlineCall() && proto.NoExtra {
				params := int(proto.Params)
				locals := int(proto.Locals)
				if locals < params {
					locals = params
				}
				depth := uint32(1)
				if len(v.Frames) > 0 {
					depth = v.Frames[len(v.Frames)-1].Depth + 1
				}
				need := len(v.Stack) + 2 + locals + 16
				if cap(v.Stack) < need {
					ns := make([]Value, len(v.Stack), need*2)
					copy(ns, v.Stack)
					v.Stack = ns
				}
				f := v.takeFrame()
				*f = Frame{
					Func:    proto,
					Upvals:  obj.Closure().Upvals,
					Kind:    FrameKind{Tag: FrameKindNormal},
					Depth:   depth,
					IsBase:  true,
					Pinned:  true,
					YieldPC: NoYield,
				}
				return CallbackRunner{
					v:       v,
					callee:  callee,
					proto:   proto,
					upvals:  obj.Closure().Upvals,
					params:  params,
					locals:  locals,
					depth:   depth,
					frame:   f,
					fast:    true,
					arrow:   proto.IsArrow,
					lexThis: obj.Closure().This,
				}
			}
		}
	}
	return CallbackRunner{v: v, callee: callee}
}

// Prepared reports whether r runs its callee on a prepared frame, so Args
// are the callee's own stack window rather than a buffer the runner owns.
func (r *CallbackRunner) Prepared() bool { return r.fast }

// RefreshDepth updates a prepared runner's frame depth to match the current
// call stack and reports whether the runner can still run under the depth caps.
func (r *CallbackRunner) RefreshDepth() bool {
	// Reject unprepared runners and calls that would exceed depth caps.
	if !r.fast {
		return false
	}
	v := r.v
	if v.nativeDepth >= MaxNativeDepth || v.progDepth() > MaxDepth {
		return false
	}

	// Sync the prepared frame depth to the active caller.
	depth := uint32(1)
	if len(v.Frames) > 0 {
		depth = v.Frames[len(v.Frames)-1].Depth + 1
	}
	r.frame.Depth = depth
	return true
}

// Args returns the slots for the next call's first n arguments, for the
// caller to fill before Call. A prepared callee's slots are its stack window,
// cut to the parameters it declares, so an argument it cannot see has no slot
// and need not be computed; its remaining locals are already undefined. Any
// other callee gets a buffer of n slots the runner owns. Between Args and Call
// nothing may run on the VM; every Args must be followed by its Call.
func (r *CallbackRunner) Args(n int) []Value {
	// Collect a generic callee's arguments in the runner's own buffer.
	v := r.v
	r.argc = n
	if !r.fast {
		if cap(r.buf) < n {
			r.buf = make([]Value, n)
		}
		return r.buf[:n]
	}

	// Grow the stack to hold the callee, this and the locals window.
	fpos := len(v.Stack)
	need := fpos + 2 + r.locals
	if cap(v.Stack) >= need {
		v.Stack = v.Stack[:need]
	} else {
		for len(v.Stack) < need {
			v.Stack = append(v.Stack, Value{Kind: KindUndef})
		}
	}
	r.fpos = fpos

	// Clear the locals past the arguments and hand back the argument slots.
	win := v.Stack[fpos+2 : need]
	n = min(n, r.params)
	for i := n; i < len(win); i++ {
		win[i] = Value{Kind: KindUndef}
	}
	return win[:n:n]
}

// Call runs the callee on the arguments filled in since Args, with receiver
// this, and returns its result or a thrown value as an error, as Vm.Invoke
// does: a suspended run returns undefined.
func (r *CallbackRunner) Call(this Value) (Value, error) {
	err := r.Run(this)
	return r.Result, err
}

// ResultTo copies r.Result to dst by words. Run writes the result by words,
// so a whole Value copy of it stalls until those stores retire; see
// copyWords. A caller that keeps the result uses this instead.
func (r *CallbackRunner) ResultTo(dst *Value) {
	copyWords(dst, &r.Result)
}

// Truthy reports ToBoolean of r.Result. It reads the kind and payload in
// place, since a whole Value copy of the result Run wrote by words would
// stall; booleans and numbers, the common predicate results, skip the call.
func (r *CallbackRunner) Truthy() bool {
	switch res := &r.Result; res.Kind {
	case KindBool:
		return res.Bool
	case KindNum:
		return res.Num != 0 && !math.IsNaN(res.Num)
	}
	return r.v.truthy(r.Result)
}

// CallIter invokes the callback with (val, idx) without an intermediate slice
// return, skipping idx conversion when the callee declares fewer than 2 params.
func (r *CallbackRunner) CallIter(this, val Value, idx float64) error {
	// Fall back to the generic path when the callee has no prepared frame.
	if !r.fast {
		w := r.Args(2)
		w[0], w[1] = val, NumValue(idx)
		return r.Run(this)
	}

	// Grow the operand stack to hold the callee, receiver, and locals window.
	v := r.v
	fpos := len(v.Stack)
	need := fpos + 2 + r.locals
	if cap(v.Stack) >= need {
		v.Stack = v.Stack[:need]
	} else {
		for len(v.Stack) < need {
			v.Stack = append(v.Stack, Value{Kind: KindUndef})
		}
	}

	// Populate declared parameter slots, clear extra locals, and run.
	win := v.Stack[fpos+2 : need]
	p := min(2, r.params)
	switch p {
	case 2:
		win[1] = NumValue(idx)
		fallthrough
	case 1:
		win[0] = val
	}
	for i := p; i < len(win); i++ {
		win[i] = Value{Kind: KindUndef}
	}
	r.fpos, r.argc = fpos, 2
	return r.runFast(this)
}

// CallIterReduce invokes the callback with (acc, val, idx) without an
// intermediate slice return, skipping idx conversion when params < 3.
func (r *CallbackRunner) CallIterReduce(this, acc, val Value, idx float64) error {
	// Fall back to the generic path when the callee has no prepared frame.
	if !r.fast {
		w := r.Args(3)
		w[0], w[1], w[2] = acc, val, NumValue(idx)
		return r.Run(this)
	}

	// Grow the operand stack to hold the callee, receiver, and locals window.
	v := r.v
	fpos := len(v.Stack)
	need := fpos + 2 + r.locals
	if cap(v.Stack) >= need {
		v.Stack = v.Stack[:need]
	} else {
		for len(v.Stack) < need {
			v.Stack = append(v.Stack, Value{Kind: KindUndef})
		}
	}

	// Populate declared parameter slots, clear extra locals, and run.
	win := v.Stack[fpos+2 : need]
	p := min(3, r.params)
	switch p {
	case 3:
		win[2] = NumValue(idx)
		fallthrough
	case 2:
		win[1] = val
		fallthrough
	case 1:
		win[0] = acc
	}
	for i := p; i < len(win); i++ {
		win[i] = Value{Kind: KindUndef}
	}
	r.fpos, r.argc = fpos, 3
	return r.runFast(this)
}

// CallElem invokes an array callback with (el, idx, arr), skipping unused
// arguments past the callee's declared parameters.
func (r *CallbackRunner) CallElem(this, el Value, idx int, arr Value) error {
	// Fall back to the generic path when the callee has no prepared frame.
	if !r.fast {
		w := r.Args(3)
		w[0], w[1], w[2] = el, NumValue(float64(idx)), arr
		return r.Run(this)
	}

	// Grow the operand stack to hold the callee, receiver, and locals window.
	v := r.v
	fpos := len(v.Stack)
	need := fpos + 2 + r.locals
	if cap(v.Stack) >= need {
		v.Stack = v.Stack[:need]
	} else {
		for len(v.Stack) < need {
			v.Stack = append(v.Stack, Value{Kind: KindUndef})
		}
	}

	// Populate declared parameter slots, clear extra locals, and run.
	win := v.Stack[fpos+2 : need]
	p := min(3, r.params)
	switch p {
	case 3:
		win[2] = arr
		fallthrough
	case 2:
		win[1] = NumValue(float64(idx))
		fallthrough
	case 1:
		win[0] = el
	}
	for i := p; i < len(win); i++ {
		win[i] = Value{Kind: KindUndef}
	}
	r.fpos, r.argc = fpos, 3
	return r.runFast(this)
}

// CallReduce invokes an array reduce callback with (acc, el, idx, arr),
// skipping unused arguments past the callee's declared parameters.
func (r *CallbackRunner) CallReduce(this, acc, el Value, idx int, arr Value) error {
	// Fall back to the generic path when the callee has no prepared frame.
	if !r.fast {
		w := r.Args(4)
		w[0], w[1], w[2], w[3] = acc, el, NumValue(float64(idx)), arr
		return r.Run(this)
	}

	// Grow the operand stack to hold the callee, receiver, and locals window.
	v := r.v
	fpos := len(v.Stack)
	need := fpos + 2 + r.locals
	if cap(v.Stack) >= need {
		v.Stack = v.Stack[:need]
	} else {
		for len(v.Stack) < need {
			v.Stack = append(v.Stack, Value{Kind: KindUndef})
		}
	}

	// Populate declared parameter slots, clear extra locals, and run.
	win := v.Stack[fpos+2 : need]
	p := min(4, r.params)
	switch p {
	case 4:
		win[3] = arr
		fallthrough
	case 3:
		win[2] = NumValue(float64(idx))
		fallthrough
	case 2:
		win[1] = el
		fallthrough
	case 1:
		win[0] = acc
	}
	for i := p; i < len(win); i++ {
		win[i] = Value{Kind: KindUndef}
	}
	r.fpos, r.argc = fpos, 4
	return r.runFast(this)
}

// Run is Call leaving the result in r.Result, undefined on a throw, for a
// caller to read in place. A Value is passed in memory, so each function it
// is returned through stores and reloads it, and a callback method reading
// the result straight from the runner skips those copies on every element.
func (r *CallbackRunner) Run(this Value) error {
	// Take the generic call path when the callee has no prepared frame. A
	// native callee may keep its argument slice, so it gets a copy.
	// It is counted, as psychoscript's built-ins call their callbacks.
	v := r.v
	if !r.fast {
		res := v.CallCounted(r.callee, this, v.nativeArgs(r.buf[:r.argc]))
		if res.IsErr {
			r.Result = UndefValue()
			return v.Throw(res.Err)
		}
		r.Result = res.Value
		return nil
	}
	return r.runFast(this)
}

// runFast executes r's prepared frame over the window prepared at r.fpos.
func (r *CallbackRunner) runFast(this Value) error {
	// Charge the frame's step as pushClosureFrame does; a spent budget drops
	// the prepared window and throws.
	v := r.v
	fpos := r.fpos
	if v.tickDue() {
		if errVal := v.tick(); errVal != nil {
			v.Stack = v.Stack[:fpos]
			r.Result = UndefValue()
			return v.Throw(*errVal)
		}
	}

	// Place the callee and this, with an arrow function taking its lexical this.
	v.Stack[fpos] = r.callee
	if r.arrow {
		this = r.lexThis
	}
	v.Stack[fpos+1] = this

	// Point the prepared frame at the stack window and push it.
	f := r.frame
	f.PC = 0
	f.Base = fpos
	f.HBase = uint32(len(v.handlers))
	f.Argc = uint32(r.argc)
	pushFrameSlot(&v.Frames, f)

	// Run it as program code, as runProgram does, under the native and run
	// depth counters. The flags are saved here, not through runProgram,
	// which is past the inlining budget and cost every callback a call.
	v.nativeDepth++
	v.runDepth += 2
	flags := v.reads.readsFlags
	v.reads.readsFlags = readsFlags{}
	threw := v.runFrames(false)
	v.reads.readsFlags = flags
	v.runDepth -= 2
	v.nativeDepth--

	// Move the parked result into the runner: undefined for a suspended run
	// or a throw, else the exit value, read by words as OpReturn parked it.
	if threw {
		r.Result = UndefValue()
		return v.Throw(v.takeThrow())
	}
	copyWords(&r.Result, &v.pendingExit.Value)
	if v.pendingExit.Kind == ExitSuspend {
		r.Result = UndefValue()
	}
	v.pendingExit = Exit{}
	return nil
}

// Release returns r's prepared frame to the VM's spare pool once its caller
// is done with r, which must not run again. A runner that is never released,
// such as an iterator helper's, keeps its frame until the Go collector frees
// both.
func (r *CallbackRunner) Release() {
	if f := r.frame; f != nil {
		r.frame = nil
		f.Pinned = false
		pushFrameSlot(&r.v.spareFrames, f)
	}
}

// Invoke calls the callback with this and args. The caller may reuse args
// once Invoke returns, since they are copied into the call.
func (r *CallbackRunner) Invoke(this Value, args []Value) (Value, error) {
	copy(r.Args(len(args)), args)
	return r.Call(this)
}

// callClosure pushes a base closure frame and runs it to completion.
func (v *Vm) callClosure(callee Value, id Id, this Value, args []Value) Res {
	return v.runClosure(callee, id, this, args, NoID)
}

// runClosure pushes a base closure frame and runs it to completion. nt is the
// new target of a construct call, the only way a class constructor may run, or
// NoID for a plain call.
func (v *Vm) runClosure(callee Value, id Id, this Value, args []Value, nt Id) Res {
	// Guard against native recursion overflow.
	if v.nativeDepth >= MaxNativeDepth {
		return ErrRes(v.RangeError("Maximum call stack size exceeded"))
	}
	v.closureRuns++
	fpos := len(v.Stack)
	v.push(callee)
	v.push(this)
	appendSlots(&v.Stack, args)
	return v.runClosureStack(id, fpos, len(args), nt)
}

// runClosure1 invokes closure id with one argument pushed directly onto the
// operand stack, avoiding any Go argument slice allocation.
func (v *Vm) runClosure1(callee Value, id Id, this, a0 Value) Res {
	// Guard against native recursion overflow and push callee, receiver, and arg.
	if v.nativeDepth >= MaxNativeDepth {
		return ErrRes(v.RangeError("Maximum call stack size exceeded"))
	}
	v.closureRuns++
	fpos := len(v.Stack)
	v.push(callee)
	v.push(this)
	v.push(a0)
	return v.runClosureStack(id, fpos, 1, NoID)
}

// runClosure2 invokes closure id with two arguments pushed directly onto the
// operand stack, avoiding any Go argument slice allocation.
func (v *Vm) runClosure2(callee Value, id Id, this, a0, a1 Value) Res {
	// Guard against native recursion overflow and push callee, receiver, and args.
	if v.nativeDepth >= MaxNativeDepth {
		return ErrRes(v.RangeError("Maximum call stack size exceeded"))
	}
	v.closureRuns++
	fpos := len(v.Stack)
	v.push(callee)
	v.push(this)
	v.push(a0)
	v.push(a1)
	return v.runClosureStack(id, fpos, 2, NoID)
}

// runClosure3Data invokes an already-fetched closure with three arguments on
// v.Stack, reserving the frame window once and taking a direct fast path for
// plain nested non-resumable closures such as Proxy get traps.
func (v *Vm) runClosure3Data(callee Value, id Id, cl *ClosureData, this, a0, a1, a2 Value) Res {
	// Guard against native recursion overflow before modifying the stack.
	if v.nativeDepth >= MaxNativeDepth {
		return ErrRes(v.RangeError("Maximum call stack size exceeded"))
	}
	v.closureRuns++
	proto := cl.Proto
	fpos := len(v.Stack)

	// Fast path: nested non-resumable plain closure avoids re-fetching Heap.Get,
	// per-arg push checks, and Run/takeExit wrappers.
	plain := !proto.IsCtor && !proto.IsAsync && !proto.IsGen
	if v.runDepth > 0 && !v.ResumableRun && plain {
		if v.progDepth() > MaxDepth {
			return ErrRes(v.RangeError("Maximum call stack size exceeded"))
		}
		if v.tickDue() {
			if errVal := v.tick(); errVal != nil {
				return ErrRes(*errVal)
			}
			v.deferToBackEdge()
		}
		params := int(proto.Params)
		locals := int(proto.Locals)
		need := fpos + 2 + locals
		if cap(v.Stack) >= need {
			v.Stack = v.Stack[:need]
		} else {
			for len(v.Stack) < need {
				v.Stack = append(v.Stack, Value{Kind: KindUndef})
			}
		}
		v.Stack[fpos] = callee
		if proto.IsArrow {
			v.Stack[fpos+1] = cl.This
		} else {
			v.Stack[fpos+1] = this
		}
		win := v.Stack[fpos+2 : need]
		var extra []Value
		if 3 > params {
			if !proto.NoExtra {
				args3 := [3]Value{a0, a1, a2}
				extra = append(v.Heap.literalItems(3-params), args3[params:]...)
			}
			switch params {
			case 2:
				win[1] = a1
				fallthrough
			case 1:
				win[0] = a0
			}
			for i := params; i < locals; i++ {
				win[i] = Value{Kind: KindUndef}
			}
		} else {
			win[0], win[1], win[2] = a0, a1, a2
			for i := 3; i < locals; i++ {
				win[i] = Value{Kind: KindUndef}
			}
		}
		f := v.takeFrame()
		f.bind(proto, cl.Upvals, extra)
		f.PC = 0
		f.Base = fpos
		f.HBase = uint32(len(v.handlers))
		f.Argc = 3
		f.Kind = FrameKind{Tag: FrameKindNormal}
		f.IsBase = true
		f.YieldPC = NoYield
		f.Depth = 1
		if len(v.Frames) > 0 {
			f.Depth = v.Frames[len(v.Frames)-1].Depth + 1
		}
		pushFrameSlot(&v.Frames, f)

		v.nativeDepth++
		v.runDepth += 2
		inline := v.inlineConvert
		v.inlineConvert = false
		flags := v.reads.readsFlags
		v.reads.readsFlags = readsFlags{}
		threw := v.runFrames(false)
		v.reads.readsFlags = flags
		v.inlineConvert = inline
		v.runDepth -= 2
		v.nativeDepth--
		if threw {
			return ErrRes(v.takeThrow())
		}
		var out Value
		if v.pendingExit.Kind == ExitSuspend {
			out = UndefValue()
		} else {
			copyWords(&out, &v.pendingExit.Value)
		}
		v.pendingExit = Exit{}
		return Res{Value: out}
	}

	// Fallback for constructors, async/generator traps, or top-level resumable runs.
	if cap(v.Stack) >= fpos+5 {
		v.Stack = v.Stack[:fpos+5]
	} else {
		for len(v.Stack) < fpos+5 {
			v.Stack = append(v.Stack, Value{Kind: KindUndef})
		}
	}
	v.Stack[fpos] = callee
	v.Stack[fpos+1] = this
	v.Stack[fpos+2] = a0
	v.Stack[fpos+3] = a1
	v.Stack[fpos+4] = a2
	return v.runClosureStack(id, fpos, 3, NoID)
}

// runClosureStack pushes a closure frame over the callee, receiver, and argc
// arguments already on v.Stack and runs it until exit.
func (v *Vm) runClosureStack(id Id, fpos, argc int, nt Id) Res {
	// Push the closure frame.
	if thrown, failed := v.pushClosureFrame(id, fpos, argc, true, nt != NoID); failed {
		v.Stack = v.Stack[:fpos]
		return ErrRes(thrown)
	}
	if nt != NoID {
		v.giveTarget(nt)
	}

	// Nested non-resumable runs invoke runFrames directly and copy only the
	// exit Value word-for-word, skipping Run/runProgram/takeExit overhead.
	if v.runDepth > 0 && !v.ResumableRun {
		v.nativeDepth++
		v.runDepth += 2
		inline := v.inlineConvert
		v.inlineConvert = false
		flags := v.reads.readsFlags
		v.reads.readsFlags = readsFlags{}
		threw := v.runFrames(false)
		v.reads.readsFlags = flags
		v.inlineConvert = inline
		v.runDepth -= 2
		v.nativeDepth--
		if threw {
			return ErrRes(v.takeThrow())
		}
		var out Value
		if v.pendingExit.Kind == ExitSuspend {
			out = UndefValue()
		} else {
			copyWords(&out, &v.pendingExit.Value)
		}
		v.pendingExit = Exit{}
		return Ok(out)
	}

	// Top-level or resumable runs go through Run.
	v.nativeDepth++
	inline := v.inlineConvert
	v.inlineConvert = false
	exit, thrown, hasErr := v.Run()
	v.inlineConvert = inline
	v.nativeDepth--

	// Return the exit's value, or undefined for a suspension.
	if hasErr {
		return ErrRes(thrown)
	}
	if exit.Kind == ExitSuspend {
		return Ok(UndefValue())
	}
	return Ok(exit.Value)
}

// argSlabLen is the number of values in each block nativeArgs allocates.
// 128 values (4 KB) turn about a hundred small allocations into one while
// bounding what one kept slice pins.
const argSlabLen = 128

// nativeArgs copies a call's arguments off the operand stack into a slice the
// callee may keep. Slices are cut from a block that the VM never writes again
// once a slice is handed out, so a native that stores its args (bind, promise
// reactions, async host functions) still reads the values it was given; a kept
// slice only keeps its block alive. Each slice is capped at its length so an
// append by the callee copies instead of writing into the next call's args.
func (v *Vm) nativeArgs(src []Value) []Value {
	// Calls with more arguments than a quarter block get their own slice.
	n := len(src)
	if n > argSlabLen/4 {
		return slices.Clone(src)
	}

	// Cut the next n values from the block, which advances an integer
	// rather than storing a pointer, and copy the arguments in.
	args := v.argSlab.carveFrom(n, argSlabLen)[:n]
	copy(args, src)
	return args
}

// callNative invokes a native built-in function under the native depth limit
// as a counted call: one from bytecode or a callback, which spends NativeFuel
// once it returns, as psychoscript's native_spent does. A thrown call spends
// nothing.
func (v *Vm) callNative(fn NativeFn, callee Id, this Value, args []Value) Res {
	// Enforce native call depth around the invocation.
	if v.nativeDepth >= MaxNativeDepth {
		return ErrRes(v.RangeError("Maximum call stack size exceeded"))
	}
	v.nativeDepth++
	v.Host.Meter.Counted = true
	outer := v.openReads()
	r := fn(v, this, args, callee)
	v.closeReads(outer)
	v.nativeDepth--

	// Spend the call's fuel once it returned.
	if !r.IsErr {
		v.nativeSpent()
	}
	return r
}

// nativeSpent spends a counted native call's NativeFuel after it returned,
// unless the built-in is one psychoscript writes in its bytecode prelude and
// it called BytecodeBuiltin, having spent that bytecode's fuel itself.
func (v *Vm) nativeSpent() {
	if v.Host.Meter.Bytecode {
		v.Host.Meter.Bytecode = false
		return
	}
	v.spend(NativeFuel)
}

// EnterUncounted opens the frame callNativeUncounted opens around a native,
// so a built-in can run its own sibling's step in Go as Invoke would call it,
// without the call's arguments or result object. It reports false, opening
// nothing, when the call must run instead: at the native depth limit, whose
// RangeError the call throws, or for a host's call outside any native, which
// Call runs at a safe depth. Each true return pairs with one LeaveUncounted.
func (v *Vm) EnterUncounted() bool {
	if v.nativeDepth >= MaxNativeDepth || (v.gc.host && v.nativeDepth == 0) {
		return false
	}
	v.nativeDepth++
	v.Host.Meter.Counted = false
	return true
}

// LeaveUncounted closes the frame EnterUncounted opened, dropping any
// BytecodeBuiltin mark as an uncounted call does.
func (v *Vm) LeaveUncounted() {
	v.nativeDepth--
	v.Host.Meter.Bytecode = false
}

// callNativeUncounted runs a native as psychoscript's native code calls one,
// for Call and for new on a native constructor: it spends no NativeFuel, and
// what the built-in marked with BytecodeBuiltin is dropped.
func (v *Vm) callNativeUncounted(nd *NativeData, callee Id, this Value, args []Value) Res {
	// Enforce native call depth around the invocation.
	if v.nativeDepth >= MaxNativeDepth {
		return ErrRes(v.RangeError("Maximum call stack size exceeded"))
	}
	v.nativeDepth++
	v.Host.Meter.Counted = false
	var r Res
	if h := nd.Host; h != nil {
		val, err := h(v, this, args, callee)
		r = Ok(val)
		if err != nil {
			r = ErrRes(v.ErrorValue(err))
		}
	} else {
		r = nd.Fn(v, this, args, callee)
	}
	v.nativeDepth--

	// Drop the bytecode mark; an uncounted call spends nothing to refund.
	v.Host.Meter.Bytecode = false
	return r
}

// callNativeData runs the native function nd, its Host or its Fn, under the
// depth limit and fuel charge of callNative. A Host error becomes the thrown
// value ErrorValue makes of it.
func (v *Vm) callNativeData(nd *NativeData, callee Id, this Value, args []Value) Res {
	// A function without Host runs its Fn through callNative.
	h := nd.Host
	if h == nil {
		return v.callNative(nd.Fn, callee, this, args)
	}

	// A borrowing function's fast path runs first, as the call instruction
	// runs it, below the depth limit whose error Host's call would throw. It
	// leaves what Host's call leaves: a counted call, its fuel spent, and a
	// conversion's shared reads frame consumed, the net of openReads and
	// closeReads around a call that reads nothing.
	if f := nd.Fast; f != nil && nd.BorrowsArgs && v.nativeDepth < MaxNativeDepth {
		if f(v, this, args, &v.fastOut) {
			v.reads.share = false
			v.Host.Meter.Counted = true
			v.nativeSpent()
			return Ok(v.fastOut)
		}
	}

	// Run Host under the depth limit as a counted call.
	if v.nativeDepth >= MaxNativeDepth {
		return ErrRes(v.RangeError("Maximum call stack size exceeded"))
	}
	v.nativeDepth++
	v.Host.Meter.Counted = true
	outer := v.openReads()
	val, err := h(v, this, args, callee)
	v.closeReads(outer)
	v.nativeDepth--

	// Return the value after spending its fuel, or the thrown value ErrorValue
	// makes of the error.
	if err != nil {
		return ErrRes(v.ErrorValue(err))
	}
	v.nativeSpent()
	return Ok(val)
}

// callHostOp runs a HostFn for a call instruction under the same depth limit
// and fuel charge as callNative, pushing its result or throwing its error.
func (v *Vm) callHostOp(fn HostFn, callee Id, this Value, args []Value) execStatus {
	// Enforce native call depth and charge native fuel around the invocation.
	if v.nativeDepth >= MaxNativeDepth {
		return v.throwOp(v.RangeError("Maximum call stack size exceeded"))
	}
	v.nativeDepth++
	v.Host.Meter.Counted = true
	outer := v.openReads()
	val, err := fn(v, this, args, callee)
	v.closeReads(outer)
	v.nativeDepth--

	// Push the result, then spend its fuel with it rooted, as
	// psychoscript's bytecode call does (vm.rs 3025), so a heap measure
	// the spending runs counts it; or throw the error as callNativeData
	// does.
	if err != nil {
		return v.throwOp(v.ErrorValue(err))
	}
	v.push(val)
	v.nativeSpent()
	return execContinue
}

// progDepth reports how many program frames are running. Native frames
// inherit their caller's depth, so the top frame's Depth is the count.
func (v *Vm) progDepth() int {
	if len(v.Frames) == 0 {
		return 0
	}
	return int(v.Frames[len(v.Frames)-1].Depth)
}

// pushFrame appends a call frame to v.Frames and records its call-stack depth.
func (v *Vm) pushFrame(f *Frame) {
	// Inherit call-stack depth from the caller, incrementing for non-native frames.
	depth := uint32(0)
	if len(v.Frames) > 0 {
		depth = v.Frames[len(v.Frames)-1].Depth
	}
	if f.Kind.Tag != FrameKindNative {
		depth++
	}
	f.Depth = depth
	pushFrameSlot(&v.Frames, f)
}

// recycleFrame pops the top frame and keeps it in the spare pool for reuse.
func (v *Vm) recycleFrame() *Frame {
	n := len(v.Frames) - 1
	f := v.Frames[n]
	v.Frames = v.Frames[:n]
	return f
}

// takeFrame obtains a frame from the spare pool, or a new one, without
// clearing it: the caller sets every field but Pinned, which is false on
// every spare frame. It leaves a pointer field alone when it already holds
// the value, so a frame reused for the same function writes no pointer.
func (v *Vm) takeFrame() *Frame {
	if n := len(v.spareFrames); n > 0 {
		f := v.spareFrames[n-1]
		v.spareFrames = v.spareFrames[:n-1]
		return f
	}
	return &Frame{}
}

// bind sets f's function, captured variables and extra arguments, storing
// each pointer only when it changes. runFrames' inline call does the same
// itself, since a call there measured slower.
func (f *Frame) bind(proto *FuncProto, upvals []uint32, extra []Value) {
	if f.Func != proto {
		f.Func = proto
	}
	setUpvals(&f.Upvals, upvals)
	if f.Extra != nil || extra != nil {
		f.Extra = extra
	}
}

// pushFrameSlot appends f to the frame list *s. A pop only shortens the
// list, and frames are reused last in first out, so the slot past the end
// usually still holds f; extending the list over it then skips the pointer
// store and the garbage collector's write barrier on it, which a call pays
// on every push while a collection is marking.
func pushFrameSlot(s *[]*Frame, f *Frame) {
	n := len(*s)
	if n < cap(*s) && (*s)[:n+1][n] == f {
		*s = (*s)[:n+1]
		return
	}
	*s = append(*s, f)
}

// appendSlots appends src to *dst. Unlike append to a field, which stores the
// slice pointer back every time and so pays a garbage collector write
// barrier while the collector marks, it stores the pointer only when the
// array grows.
func appendSlots(dst *[]Value, src []Value) {
	n := len(*dst)
	if cap(*dst)-n < len(src) {
		*dst = append(*dst, src...)
		return
	}
	*dst = (*dst)[:n+len(src)]
	copy((*dst)[n:], src)
}

// setUpvals stores up in *dst unless *dst already names the same cells, so
// a frame reused for the same closure writes no pointer.
func setUpvals(dst *[]uint32, up []uint32) {
	if unsafe.SliceData(*dst) != unsafe.SliceData(up) || len(*dst) != len(up) || cap(*dst) != cap(up) {
		*dst = up
	}
}

// pushClosureFrame prepares the stack slots and pushes a call frame for closure
// id. A class constructor runs only for a construct call. It reports a thrown
// error as failed with the error value rather than a Res, which would cost
// every successful call a 72 byte result.
func (v *Vm) pushClosureFrame(id Id, fpos int, argc int, isBase, construct bool) (thrown Value, failed bool) {
	// Enforce the maximum JavaScript call-stack depth.
	if v.progDepth() > MaxDepth {
		return v.RangeError("Maximum call stack size exceeded"), true
	}
	cl := v.Heap.Get(id).Closure()
	proto := cl.Proto
	if proto.IsCtor && !construct {
		return v.classCallError(id), true
	}

	// Charge the frame's one step, as psychoscript's push_closure_frame does:
	// a closure call costs one and a native call only its NativeFuel.
	if v.tickDue() {
		if errVal := v.tick(); errVal != nil {
			return *errVal, true
		}
		v.deferToBackEdge()
	}
	params := int(proto.Params)
	locals := int(proto.Locals)
	if proto.IsArrow {
		v.Stack[fpos+1] = cl.This
	}

	// Capture extra arguments beyond declared parameters and size the local window.
	var extra []Value
	if argc > params {
		if !proto.NoExtra {
			extra = append(v.Heap.literalItems(argc-params), v.Stack[fpos+2+params:fpos+2+argc]...)
		}
		v.Stack = v.Stack[:fpos+2+params]
	} else {
		for i := argc; i < params; i++ {
			v.push(UndefValue())
		}
	}
	for i := params; i < locals; i++ {
		v.push(UndefValue())
	}

	// Take a frame at the closure's code and stack window, binding its
	// captured variables, handler base and extra arguments.
	f := v.takeFrame()
	f.bind(proto, cl.Upvals, extra)
	f.PC = 0
	f.Base = fpos
	f.HBase = uint32(len(v.handlers))
	f.Argc = uint32(argc)

	// Mark the frame kind. An async function takes its coroutine and
	// promise at its first await, so one that never awaits takes neither.
	f.Kind = FrameKind{Tag: FrameKindNormal}
	if proto.IsAsync && !proto.IsGen {
		f.Kind = FrameKind{Tag: FrameKindAsyncFresh}
	}
	f.IsBase = isBase
	f.YieldPC = NoYield

	// Push the frame.
	v.pushFrame(f)
	return Value{}, false
}

// Run executes the active frames on the VM stack until the base frame returns, yields,
// suspends, or throws an uncaught exception.
func (v *Vm) Run() (Exit, Value, bool) {
	// Run the frames under the nested run depth, then take the parked result.
	resumable, depth := v.enterRun()
	threw := v.runProgram(resumable)
	v.runDepth -= depth
	if threw {
		return Exit{}, v.takeThrow(), true
	}
	return v.takeExit(), UndefValue(), false
}

// runTop is Run without taking the result: it reports whether the run threw,
// leaving the thrown value for takeThrow, or else the exit in pendingExit.
// A caller with no use for the exit leaves it there. Every run that does not
// throw parks a new exit before returning, and an Exit holds no Go pointer,
// so a stale one is never read and keeps nothing alive. Skipping the take
// saves an async resume a 48 byte load that missed store forwarding.
func (v *Vm) runTop() bool {
	// Run the frames under the nested run depth.
	resumable, depth := v.enterRun()
	threw := v.runProgram(resumable)
	v.runDepth -= depth
	return threw
}

// enterRun adds a run's depth to the nested run counter and returns it with
// whether the run may suspend; the caller subtracts it after runFrames.
func (v *Vm) enterRun() (resumable bool, depth uint32) {
	// Only a top-level resumable run can suspend at a loop back-edge.
	resumable = v.ResumableRun && v.runDepth == 0
	v.ResumableRun = false
	depth = 2
	if resumable {
		depth = 1
	}
	v.runDepth += depth
	return resumable, depth
}

// exitRun parks an exit of kind with val for runFrames' caller and reports
// that the run did not throw.
func (v *Vm) exitRun(kind ExitKind, val Value) bool {
	v.pendingExit = Exit{Kind: kind, Value: val}
	return false
}

// takeExit returns and clears the exit runFrames parked.
func (v *Vm) takeExit() Exit {
	exit := v.pendingExit
	v.pendingExit = Exit{}
	return exit
}

// takeThrow returns and clears the thrown value runFrames parked.
func (v *Vm) takeThrow() Value {
	thrown := v.pendingThrow
	v.pendingThrow = Value{}
	return thrown
}

// ContinueFrames resumes frames left on the stack by an earlier suspension.
func (v *Vm) ContinueFrames() Res {
	// Do nothing when no frames were left suspended.
	if len(v.Frames) == 0 {
		return Ok(UndefValue())
	}
	v.ResumableRun = true
	threw := v.runTop()
	v.ResumableRun = false
	if threw {
		return ErrRes(v.takeThrow())
	}
	return Ok(UndefValue())
}

// runProgram runs the active frames as program code, with the getter memo
// off, and reports whether the run threw, as runFrames does.
func (v *Vm) runProgram(resumable bool) bool {
	// Program code reads with the getter memo off, and a conversion's
	// sharing mark stays with the native that set it. CallbackRunner.Run
	// repeats these steps inline.
	flags := v.reads.readsFlags
	v.reads.readsFlags = readsFlags{}
	threw := v.runFrames(resumable)
	v.reads.readsFlags = flags
	return threw
}

// runFrames is the main bytecode dispatch loop with an inlined hot path for
// numeric, local, jump, loop, and direct closure call instructions. It reports
// whether the run threw and parks its result on the Vm instead of returning it:
// the exit in pendingExit, or the thrown value in pendingThrow. A result that
// large returned in memory cost its callers a store forwarding stall on every
// callback; the caller takes it with takeExit or takeThrow before running
// anything else.
//
// Its body sits just under the Go compiler's big function size of 5000
// nodes. Past it only the smallest helpers inline into it, so reserve,
// copyWords and arithHot become calls on every dispatch and call heavy code
// slows by a third; a new case pays for its nodes by moving cold work, as
// unwindThrow does, into a helper.
func (v *Vm) runFrames(resumable bool) bool {
	// Nothing to run when the frame stack is empty.
	if len(v.Frames) == 0 {
		return v.exitRun(ExitReturn, UndefValue())
	}
	f := v.Frames[len(v.Frames)-1]
	code := f.Func.Code
	base := f.Base + 2

	// Dispatch instructions of the top frame until it exits, throws or suspends.
	// st is the cold path's status, declared outside the loop so a hot case
	// can jump to settle with its own; every cold case assigns it or
	// continues, so no status carries over from an earlier instruction.
	var st execStatus
	for {
		if f.PC >= len(code) {
			if exit, done := v.finishFrame(UndefValue()); done {
				v.pendingExit = exit
				return false
			}
			if len(v.Frames) == 0 {
				return v.exitRun(ExitReturn, UndefValue())
			}
			f = v.Frames[len(v.Frames)-1]
			code = f.Func.Code
			base = f.Base + 2
			continue
		}

		// Read the instruction in place: a copy put 24 bytes on the stack for
		// every dispatch. Code is never rewritten while it runs.
		op := &code[f.PC]
		f.PC++

		switch op.Code {
		case OpInt:
			v.pushNum(float64(op.Imm))
			continue
		case OpConst:
			d := v.reserve()
			*d = v.Consts[op.A]
			continue
		case OpUndef:
			*v.reserve() = Value{Kind: KindUndef}
			continue
		case OpNull:
			*v.reserve() = Value{Kind: KindNull}
			continue
		case OpTrue:
			*v.reserve() = Value{Kind: KindBool, Bool: true}
			continue
		case OpFalse:
			*v.reserve() = Value{Kind: KindBool}
			continue
		case OpPop:
			v.Stack = v.Stack[:len(v.Stack)-1]
			continue
		case OpDup:
			d := v.reserve()
			*d = v.Stack[len(v.Stack)-2]
			continue
		case OpGetLocal:
			// Copy straight into the reserved slot: append copies its
			// operand to a temporary first, since growing could move it.
			d := v.reserve()
			*d = v.Stack[base+int(op.A)]
			if op.Flags != 0 {
				v.Stack = append(v.Stack, Value{})
			}
			continue
		case OpGetLocal2:
			d := v.reserve()
			*d = v.Stack[base+int(op.A)]
			d = v.reserve()
			*d = v.Stack[base+int(op.B)]
			continue
		case OpGetLocalChk:
			if src := &v.Stack[base+int(op.A)]; src.Kind != KindUninit {
				val := *src
				*v.reserve() = val
				continue
			}
			f.PC--
		case OpSetLocal:
			v.Stack[base+int(op.A)] = v.Stack[len(v.Stack)-1]
			if op.Flags != 0 {
				v.Stack = append(v.Stack, Value{})
			}
			continue
		case OpSetLocalPop:
			n := len(v.Stack) - 1
			v.Stack[base+int(op.A)] = v.Stack[n]
			v.Stack = v.Stack[:n]
			continue
		case OpGetCell:
			idx := v.Stack[base+int(op.A)].ref
			d := v.reserve()
			*d = v.Cells[idx]
			continue
		case OpGetCellChk:
			idx := v.Stack[base+int(op.A)].ref
			val := v.Cells[idx]
			if val.Kind != KindUninit {
				v.Stack = append(v.Stack, val)
				continue
			}
			f.PC--
		case OpSetCellPop:
			n := len(v.Stack) - 1
			idx := v.Stack[base+int(op.A)].ref
			v.Cells[idx] = v.Stack[n]
			v.Stack = v.Stack[:n]
			continue
		case OpGetUpval:
			d := v.reserve()
			*d = v.Cells[f.Upvals[op.A]]
			if op.Flags != 0 {
				v.Stack = append(v.Stack, Value{})
			}
			continue
		case OpGetUpvalChk:
			val := v.Cells[f.Upvals[op.A]]
			if val.Kind != KindUninit {
				v.Stack = append(v.Stack, val)
				continue
			}
			f.PC--
		case OpSetUpvalPop:
			n := len(v.Stack) - 1
			v.Cells[f.Upvals[op.A]] = v.Stack[n]
			v.Stack = v.Stack[:n]
			continue
		case OpGetGlobal:
			// A value's kind is below KindUninit; a slot bound to a cell goes to
			// readGlobal.
			if v.GlobalObj == NoID {
				val := v.Globals[op.A]
				if val.Kind < KindUninit {
					v.Stack = append(v.Stack, val)
					continue
				}
			}
			f.PC--
		case OpAdd:
			// A number result overwrites only the left operand's Num: its kind and
			// zero payload already say number. Building a whole Value here wrote
			// it in narrow stores that the next copy's 16 byte loads could not
			// forward from, and copying the operands out spilled 64 bytes.
			n := len(v.Stack)
			a, b := &v.Stack[n-2], &v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				a.Num = a.Num + b.Num
				v.Stack = v.Stack[:n-1]
				continue
			}
			if a.Kind == KindStr {
				if str, ok := v.addStrFast(a.Str(), b); ok {
					v.Stack[n-2] = StrValue(str)
					v.Stack = v.Stack[:n-1]
					continue
				}
			}
			f.PC--
		case OpSub:
			n := len(v.Stack)
			a, b := &v.Stack[n-2], &v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				a.Num = a.Num - b.Num
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpMul:
			n := len(v.Stack)
			a, b := &v.Stack[n-2], &v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				a.Num = a.Num * b.Num
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpDiv:
			n := len(v.Stack)
			a, b := &v.Stack[n-2], &v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				a.Num = a.Num / b.Num
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpMod:
			n := len(v.Stack)
			a, b := &v.Stack[n-2], &v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				// JsRem keeps the sign of a zero result (-4 % 2 is -0).
				a.Num = JsRem(a.Num, b.Num)
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpAddI:
			n := len(v.Stack) - 1
			if v.Stack[n].Kind == KindNum {
				v.Stack[n].Num += float64(op.Imm)
				continue
			}
			f.PC--
		case OpSubI:
			n := len(v.Stack) - 1
			if v.Stack[n].Kind == KindNum {
				v.Stack[n].Num -= float64(op.Imm)
				continue
			}
			f.PC--
		case OpMulI:
			n := len(v.Stack) - 1
			if v.Stack[n].Kind == KindNum {
				v.Stack[n].Num *= float64(op.Imm)
				continue
			}
			f.PC--
		case OpDivI:
			n := len(v.Stack) - 1
			if v.Stack[n].Kind == KindNum {
				v.Stack[n].Num /= float64(op.Imm)
				continue
			}
			f.PC--
		case OpAddLocal:
			// As in OpAdd, a number result overwrites only the top's Num.
			n := len(v.Stack) - 1
			a, b := &v.Stack[base+int(op.A)], &v.Stack[n]
			if a.Kind == KindNum && b.Kind == KindNum {
				b.Num = a.Num + b.Num
				continue
			}
			if a.Kind == KindStr && b.Kind == KindStr {
				if str, ok := v.concatPair(a.Str(), b.Str()); ok {
					v.Stack[n] = StrValue(str)
					continue
				}
			}
			f.PC--
		case OpAddLocalI:
			if v.Stack[base+int(op.A)].Kind == KindNum {
				v.Stack[base+int(op.A)].Num += float64(op.Imm)
				continue
			}
			f.PC--
		case OpSubLocalI:
			if v.Stack[base+int(op.A)].Kind == KindNum {
				v.Stack[base+int(op.A)].Num -= float64(op.Imm)
				continue
			}
			f.PC--
		case OpArithI:
			n := len(v.Stack) - 1
			if v.Stack[n].Kind == KindNum {
				if !arithHot(&v.Stack[n], op.Arith, v.Stack[n].Num, float64(op.Imm)) {
					arithSet(&v.Stack[n], op.Arith, v.Stack[n].Num, float64(op.Imm))
				}
				continue
			}
			f.PC--
		case OpRemI:
			// A positive int32 dividend takes the reciprocal path; zero keeps
			// JsRem so -0 % d stays -0.
			s := &v.Stack[len(v.Stack)-1]
			if s.Kind == KindNum {
				x := s.Num
				if i := int32(x); i > 0 && float64(i) == x {
					s.Num = float64(remFast(uint32(i), uint32(op.Imm), uint64(op.A)|uint64(op.B)<<32))
				} else {
					s.Num = JsRem(x, float64(op.Imm))
				}
				continue
			}
			f.PC--
		case OpRemIStore:
			// OpRemI, then the remainder moves into local C by words.
			n := len(v.Stack) - 1
			s := &v.Stack[n]
			if s.Kind == KindNum {
				x := s.Num
				if i := int32(x); i > 0 && float64(i) == x {
					s.Num = float64(remFast(uint32(i), uint32(op.Imm), uint64(op.A)|uint64(op.B)<<32))
				} else {
					s.Num = JsRem(x, float64(op.Imm))
				}
				copyWords(&v.Stack[base+int(op.C)], s)
				v.Stack = v.Stack[:n]
				continue
			}
			f.PC--
		case OpArithLocalI:
			// A number local pushes its result; anything else takes the
			// full operator in execFusedOp. reserve may move the stack, so
			// the local is read after it.
			if v.Stack[base+int(op.A)].Kind == KindNum {
				d := v.reserve()
				x := v.Stack[base+int(op.A)].Num
				*d = Value{Kind: KindNum}
				if !arithHot(d, op.Arith, x, float64(op.Imm)) {
					arithSet(d, op.Arith, x, float64(op.Imm))
				}
				continue
			}
			f.PC--
		case OpArithLocalL:
			// Operands are read through pointers: copying a Value whose Num was
			// just written in place stalls store forwarding.
			n := len(v.Stack) - 1
			a, b := &v.Stack[base+int(op.A)], &v.Stack[n]
			if a.Kind == KindNum && b.Kind == KindNum {
				if !arithHot(&v.Stack[n], op.Arith, a.Num, b.Num) {
					arithSet(&v.Stack[n], op.Arith, a.Num, b.Num)
				}
				continue
			}
			// s += piece on a string local joins inline, as OpAdd does.
			if op.Arith == ArithAdd && a.Kind == KindStr && b.Kind == KindStr {
				if str, ok := v.concatPair(a.Str(), b.Str()); ok {
					v.Stack[n] = StrValue(str)
					continue
				}
			}
			f.PC--
		case OpArithLocalR:
			n := len(v.Stack) - 1
			a, b := &v.Stack[n], &v.Stack[base+int(op.A)]
			if a.Kind == KindNum && b.Kind == KindNum {
				if !arithHot(&v.Stack[n], op.Arith, a.Num, b.Num) {
					arithSet(&v.Stack[n], op.Arith, a.Num, b.Num)
				}
				continue
			}
			f.PC--
		case OpArithLocals:
			a, b := &v.Stack[base+int(op.A)], &v.Stack[base+int(op.B)]
			if a.Kind == KindNum && b.Kind == KindNum {
				x, y := a.Num, b.Num
				v.pushNum(0)
				if !arithHot(&v.Stack[len(v.Stack)-1], op.Arith, x, y) {
					arithSet(&v.Stack[len(v.Stack)-1], op.Arith, x, y)
				}
				continue
			}
			if op.Arith == ArithAdd && a.Kind == KindStr && b.Kind == KindStr {
				if str, ok := v.concatPair(a.Str(), b.Str()); ok {
					*v.reserve() = StrValue(str)
					continue
				}
			}
			f.PC--
		case OpArithSetLocal:
			// t op= x in statement position updates the local in place.
			n := len(v.Stack) - 1
			a, b := &v.Stack[base+int(op.A)], &v.Stack[n]
			if a.Kind == KindNum && b.Kind == KindNum {
				if !arithHot(a, op.Arith, a.Num, b.Num) {
					arithSet(a, op.Arith, a.Num, b.Num)
				}
				v.Stack = v.Stack[:n]
				continue
			}
			if op.Arith == ArithAdd && a.Kind == KindStr && b.Kind == KindStr {
				if str, ok := v.concatPair(a.Str(), b.Str()); ok {
					*a = StrValue(str)
					v.Stack = v.Stack[:n]
					continue
				}
			}
			f.PC--
		case OpIncLocal:
			if v.Stack[base+int(op.A)].Kind == KindNum {
				v.Stack[base+int(op.A)].Num++
				continue
			}
			f.PC--
		case OpDecLocal:
			if v.Stack[base+int(op.A)].Kind == KindNum {
				v.Stack[base+int(op.A)].Num--
				continue
			}
			f.PC--
		case OpLt, OpGt:
			// a > b is b < a, NaN included; the swap keeps one case for both.
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				if op.Code == OpGt {
					a, b = b, a
				}
				v.Stack[n-2] = Value{Kind: KindBool, Bool: a.Num < b.Num}
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpLe, OpGe:
			// a >= b is b <= a, NaN included.
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				if op.Code == OpGe {
					a, b = b, a
				}
				v.Stack[n-2] = Value{Kind: KindBool, Bool: a.Num <= b.Num}
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpStrictEq, OpStrictNe:
			// On numbers a !== b is !(a === b), NaN included.
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n-2] = Value{Kind: KindBool, Bool: (a.Num == b.Num) == (op.Code == OpStrictEq)}
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpJump:
			target := int(op.A)
			if target >= f.PC {
				f.PC = target
				continue
			}
			if v.budget > 1 && (!resumable || !v.SuspendWanted) {
				v.budget--
				f.PC = target
				if op.Flags&LoopHot != 0 {
					v.runHot(f, base, resumable)
				}
				continue
			}
			f.PC--
		case OpJumpIfFalse, OpJumpIfTrue, OpJumpIfFalseKeep, OpJumpIfTrueKeep:
			// A jump not taken pops the top; a taken Keep jump leaves it as
			// the && or || result. A string, symbol or BigInt, and a Keep
			// jump that goes backward, take execJumpOp.
			// The pop comes first: condJump's read of op.Code after that
			// store is a fresh load, where a read before it reuses the
			// dispatch's opcode and spills it on every instruction.
			n := len(v.Stack) - 1
			cond := &v.Stack[n]
			v.Stack = v.Stack[:n]
			if take, keep, ok := condJump(cond, op); ok {
				if !take {
					continue
				}
				if target := int(op.A); target >= f.PC {
					if keep {
						v.Stack = v.Stack[:n+1]
					}
					f.PC = target
					continue
				} else if !keep && v.budget > 1 && (!resumable || !v.SuspendWanted) {
					v.budget--
					f.PC = target
					continue
				}
			}
			v.Stack = v.Stack[:n+1]
			f.PC--
		case OpLocalStore:
			dst := base + int(op.A&0xFFFF)
			aVal := v.Stack[base+int(op.A>>16)]
			switch op.Flags {
			case 0: // LocalOpAdd
				bVal := v.Stack[base+int(op.B)]
				if aVal.Kind == KindNum && bVal.Kind == KindNum {
					v.Stack[dst] = Value{Kind: KindNum, Num: aVal.Num + bVal.Num}
					continue
				}
				if aVal.Kind == KindStr && bVal.Kind == KindStr {
					if str, ok := v.concatPair(aVal.Str(), bVal.Str()); ok {
						v.Stack[dst] = StrValue(str)
						continue
					}
				}
			case 1: // LocalOpSub
				bVal := v.Stack[base+int(op.B)]
				if aVal.Kind == KindNum && bVal.Kind == KindNum {
					v.Stack[dst] = Value{Kind: KindNum, Num: aVal.Num - bVal.Num}
					continue
				}
			case 2: // LocalOpMul
				bVal := v.Stack[base+int(op.B)]
				if aVal.Kind == KindNum && bVal.Kind == KindNum {
					v.Stack[dst] = Value{Kind: KindNum, Num: aVal.Num * bVal.Num}
					continue
				}
			case 3: // LocalOpDiv
				bVal := v.Stack[base+int(op.B)]
				if aVal.Kind == KindNum && bVal.Kind == KindNum {
					v.Stack[dst] = Value{Kind: KindNum, Num: aVal.Num / bVal.Num}
					continue
				}
			case 4: // LocalOpAddI
				if aVal.Kind == KindNum {
					v.Stack[dst] = Value{Kind: KindNum, Num: aVal.Num + float64(int32(op.B))}
					continue
				}
			case 5: // LocalOpSubI
				if aVal.Kind == KindNum {
					v.Stack[dst] = Value{Kind: KindNum, Num: aVal.Num - float64(int32(op.B))}
					continue
				}
			case 6: // LocalOpSubImm
				if aVal.Kind == KindNum {
					v.Stack[dst] = Value{Kind: KindNum, Num: float64(int32(op.B)) - aVal.Num}
					continue
				}
			case 7: // LocalOpMulI
				if aVal.Kind == KindNum {
					v.Stack[dst] = Value{Kind: KindNum, Num: aVal.Num * float64(int32(op.B))}
					continue
				}
			case 8: // LocalOpDivI
				if aVal.Kind == KindNum {
					v.Stack[dst] = Value{Kind: KindNum, Num: aVal.Num / float64(int32(op.B))}
					continue
				}
			}
			f.PC--
		case OpJumpUnlessI:
			n := len(v.Stack) - 1
			aVal := v.Stack[n]
			if aVal.Kind == KindNum {
				v.Stack = v.Stack[:n]
				if !compareNum(op.Arith, aVal.Num, float64(op.Imm)) {
					target := int(op.A)
					if target >= f.PC {
						f.PC = target
						continue
					}
					if v.budget > 1 && (!resumable || !v.SuspendWanted) {
						v.budget--
						f.PC = target
						continue
					}
					v.Stack = append(v.Stack, aVal)
					f.PC--
				} else {
					continue
				}
			} else {
				f.PC--
			}
		case OpJumpUnless:
			n := len(v.Stack)
			aVal, bVal := v.Stack[n-2], v.Stack[n-1]
			if aVal.Kind == KindNum && bVal.Kind == KindNum {
				v.Stack = v.Stack[:n-2]
				if !compareNum(op.Arith, aVal.Num, bVal.Num) {
					target := int(op.A)
					if target >= f.PC {
						f.PC = target
						continue
					}
					if v.budget > 1 && (!resumable || !v.SuspendWanted) {
						v.budget--
						f.PC = target
						continue
					}
					v.Stack = append(v.Stack, aVal, bVal)
					f.PC--
				} else {
					continue
				}
			} else {
				f.PC--
			}
		case OpJumpIfFalseLtLocal:
			a, b := v.Stack[base+int(op.A)], v.Stack[base+int(op.B)]
			if a.Kind == KindNum && b.Kind == KindNum {
				if !(a.Num < b.Num) {
					f.PC = int(op.C)
				}
				continue
			}
			f.PC--
		case OpJumpIfFalseLeLocal:
			a, b := v.Stack[base+int(op.A)], v.Stack[base+int(op.B)]
			if a.Kind == KindNum && b.Kind == KindNum {
				if !(a.Num <= b.Num) {
					f.PC = int(op.C)
				}
				continue
			}
			f.PC--
		case OpForLoopLt:
			iSlot := base + int(op.A)
			if v.Stack[iSlot].Kind == KindNum && v.Stack[base+int(op.B)].Kind == KindNum {
				next := v.Stack[iSlot].Num + 1
				v.Stack[iSlot].Num = next
				// The exit test is a back-edge too, as the reference's loop
				// jumps back to its test once more: n iterations cost n.
				if v.budget > 1 && (!resumable || !v.SuspendWanted) {
					v.budget--
					if next < v.Stack[base+int(op.B)].Num {
						f.PC = int(op.C)
						if op.Flags&LoopHot != 0 {
							v.runHot(f, base, resumable)
						}
					}
					continue
				}
				v.Stack[iSlot].Num = next - 1
				f.PC--
			} else {
				f.PC--
			}
		case OpForLoopLe:
			iSlot := base + int(op.A)
			if v.Stack[iSlot].Kind == KindNum && v.Stack[base+int(op.B)].Kind == KindNum {
				next := v.Stack[iSlot].Num + 1
				v.Stack[iSlot].Num = next
				// The exit test is a back-edge too, as the reference's loop
				// jumps back to its test once more: n iterations cost n.
				if v.budget > 1 && (!resumable || !v.SuspendWanted) {
					v.budget--
					if next <= v.Stack[base+int(op.B)].Num {
						f.PC = int(op.C)
						if op.Flags&LoopHot != 0 {
							v.runHot(f, base, resumable)
						}
					}
					continue
				}
				v.Stack[iSlot].Num = next - 1
				f.PC--
			} else {
				f.PC--
			}
		case OpCall:
			// Fast path for non-async, non-generator JS closure calls: push a frame
			// directly onto v.Frames without re-entering Go's v.Run() recursively.
			argc := int(op.A)
			fpos := len(v.Stack) - argc - 2
			callee := v.Stack[fpos]
			// f is the top frame, so its Depth is progDepth's.
			if callee.Kind == KindObj && v.budget > 1 && int(f.Depth) <= MaxDepth {
				cObj := v.Heap.Get(callee.Obj())
				if cObj.Kind != ObjClosure {
					cObj, argc = v.unwrapCall(cObj, fpos, argc)
					if cObj.Kind == ObjNative {
						// A native callee runs from here, skipping the cold
						// path's dispatch and a second lookup of cObj.
						st = v.execNativeCall(cObj, fpos, argc)
						goto settle
					}
				}

				// One payload read serves every use below: each Closure
				// call repeated the interface type check.
				if cd := cObj.Closure(); cd != nil && cd.Proto.inlineCall() {
					v.budget--
					proto := cd.Proto
					if proto.IsArrow {
						v.Stack[fpos+1] = cd.This
					}
					params := int(proto.Params)
					locals := max(int(proto.Locals), params)
					// The extra arguments go straight into the new frame, so
					// no slice stays live across the stack padding and the
					// frame take; that cut the call case's spills.
					nf := v.takeFrame()
					if argc > params {
						nf.Extra = v.dropExtraArgs(proto, fpos+2, params, argc)
					} else if nf.Extra != nil {
						nf.Extra = nil
					}
					v.padStack(fpos + 2 + locals)
					if nf.Func != proto {
						nf.Func = proto
					}
					nf.PC = 0
					nf.Base = fpos
					setUpvals(&nf.Upvals, cd.Upvals)
					nf.HBase = uint32(len(v.handlers))
					nf.Argc = uint32(argc)
					nf.Kind = FrameKind{Tag: FrameKindNormal}
					nf.Depth = f.Depth + 1
					nf.IsBase = false
					nf.YieldPC = NoYield
					pushFrameSlot(&v.Frames, nf)
					f = nf
					code = proto.Code
					base = fpos + 2
					continue
				}
			}
			f.PC--
		case OpReturn:
			// The result moves by words from the stack top to the caller's
			// slot at f.Base, or into the parked exit, so the copy forwards
			// from the narrow stores that produced it; see copyWords. A
			// frame of another kind leaves the result in place for the
			// slow step.
			if f.Kind.Tag == FrameKindNormal {
				ret := &v.Stack[len(v.Stack)-1]
				v.handlers = v.handlers[:f.HBase]
				v.Frames = v.Frames[:len(v.Frames)-1]
				if !f.Pinned {
					pushFrameSlot(&v.spareFrames, f)
				}
				if f.IsBase {
					v.pendingExit = Exit{Kind: ExitReturn}
					copyWords(&v.pendingExit.Value, ret)
					v.Stack = v.Stack[:f.Base]
					return false
				}
				copyWords(&v.Stack[f.Base], ret)
				v.Stack = v.Stack[:f.Base+1]
				f = v.Frames[len(v.Frames)-1]
				code = f.Func.Code
				base = f.Base + 2
				continue
			}
			f.PC--
		case OpIterNext:
			// Plain array iteration steps inline; see iterNextFast. A loop's
			// back edge charges a step as a backward OpJump does, and leaves
			// for execIterLoop when the budget is spent or a suspension is
			// wanted. A done step also leaves, so execIterLoop charges it.
			back := op.Flags&IterNextLoop != 0
			if back && (v.budget <= 1 || (resumable && v.SuspendWanted)) {
				f.PC--
				break
			}
			if el := v.iterNextFast(base + int(op.A)); el != nil {
				v.Stack = append(v.Stack, *el)
				if back {
					v.budget--
					f.PC = int(op.B)
					if op.Flags&IterLoopHot != 0 {
						v.runHot(f, base, resumable)
					}
				}
				continue
			}
			f.PC--
		case OpYield, OpYieldDrop, OpYieldStar:
			// A generator run by a for-of loop hands its value to the body.
			if f.Kind.Resume.Tag == ResumeLoop {
				f = v.yieldLoop(f)
				code = f.Func.Code
				base = f.Base + 2
				continue
			}
			f.PC--
		default:
			f.PC--
		}

		// Cold path: property reads, the most frequent cold ops, call their
		// handler directly; the rest go through execOp's category switch.
		op = &code[f.PC]
		f.PC++
		switch op.Code {
		case OpNewObject:
			// Literal construction neither throws nor changes frames, so
			// it skips execOp's frame and the frame reload below.
			v.pushLiteral(int(op.A))
			continue
		case OpDefineField:
			v.defineLiteralField(Atom(op.A))
			continue
		case OpNewLiteral:
			n := int(op.A)
			v.newLiteral(f.Func.Code[f.PC:f.PC+n], f.Func.literalIC(op.B))
			f.PC += n
			continue
		case OpIterNext:
			// A for-of back edge over a suspended generator runs the
			// generator's frame above this one; see loopGeneratorEdge.
			if v.loopGeneratorEdge(f, resumable) {
				f = v.Frames[len(v.Frames)-1]
				code = f.Func.Code
				base = f.Base + 2
				continue
			}
			st = v.execOp(f, op, resumable)
		case OpCall:
			// The hot switch ran closure calls inline; any other callee
			// goes straight to the call instruction, not through execOp.
			st = v.execCallInstruction(int(op.A))
		case OpAddI, OpSubI, OpMulI, OpDivI, OpAddLocal, OpAddLocalI, OpSubLocalI,
			OpIncLocal, OpDecLocal, OpArithI, OpRemI, OpRemIStore, OpArithLocalI, OpArithLocalL, OpArithLocalR, OpArithLocals, OpArithSetLocal,
			OpArithK, OpConstArithLocal, OpForLoopLt, OpForLoopLe:
			st = v.execFusedOp(f, op, resumable)
		case OpGetProp:
			// An own inline cache hit, a dense array's length or a measured
			// string's length replaces the receiver in place and skips
			// execGetProp's large frame and the frame reload below. An
			// update's read may skip updateBase here too: none of these
			// answers runs a getter, and the write after it checks the base.
			n := len(v.Stack) - 1
			if p := v.propLeaf(f, &v.Stack[n], Atom(op.A), int(op.B)); p.Kind != KindUninit {
				v.Stack[n] = p
				continue
			}
			st = v.execGetPropOp(f, op)
		case OpGetLenLocal:
			// A loop whose body calls never runs hot, so its length test or
			// a string's length reaches this case on every iteration. pushDenseLen stays a call
			// to keep runFrames under the big function size.
			if v.pushDenseLen(&v.Stack[base+int(op.A)]) {
				continue
			}
			fallthrough
		case OpGetPropLocal:
			if p := v.ownPropIC(f, &v.Stack[base+int(op.A)], Atom(op.B), int(op.C)); p != nil {
				v.Stack = append(v.Stack, p.Value)
				continue
			}
			st = v.execGetProp(f, v.Stack[base+int(op.A)], Atom(op.B), int(op.C))
		case OpSetLocalGetProp:
			// The store is repeated by execObjOp on a miss, which is harmless.
			t := &v.Stack[len(v.Stack)-1]
			v.Stack[base+int(op.A)] = *t
			if p := v.ownPropIC(f, t, Atom(op.B), int(op.C)); p != nil {
				*t = p.Value
				continue
			}
			st = v.execOp(f, op, resumable)
		case OpInc, OpDec, OpNeg, OpToNumber:
			// A number operand updates its Num in place; ToNumber of a number
			// is the number. Anything else converts in execArithOrUnary.
			if t := &v.Stack[len(v.Stack)-1]; t.Kind == KindNum {
				switch op.Code {
				case OpInc:
					t.Num++
				case OpDec:
					t.Num--
				case OpNeg:
					t.Num = -t.Num
				}
				continue
			}
			st = v.execOp(f, op, resumable)
		case OpGetElem:
			// A dense array element at a number index replaces the receiver
			// and key in place; anything else goes to execGetElem.
			n := len(v.Stack)
			if k := &v.Stack[n-1]; k.Kind == KindNum {
				if p := v.arrayElem(&v.Stack[n-2], k.Num); p != nil {
					v.Stack[n-2] = *p
					v.Stack = v.Stack[:n-1]
					continue
				}
			}
			st = v.execOp(f, op, resumable)
		case OpWriteKey, OpSetElem, OpSetElemDrop, OpIn, OpPrivate, OpGetGlobal:
			// A computed write key that needs no check, an element write or
			// an in test that needs only a dense array, or a private member
			// an object has, is answered by one call kept out of line, as the
			// big function size requires; anything else goes to execOp.
			if v.elemLeaf(f, op) {
				continue
			}
			st = v.execOp(f, op, resumable)
		case OpLocalStore:
			// The hot switch above answered the arithmetic kinds it could; a
			// fused element read x = arr[i + k] tries the dense array first.
			if op.Flags == 9 { // LocalOpGetElem
				if k := &v.Stack[base+int(op.B&0xFFFF)]; k.Kind == KindNum {
					key := k.Num + float64(int16(op.B>>16))
					if p := v.arrayElem(&v.Stack[base+int(op.A>>16)], key); p != nil {
						v.Stack[base+int(op.A&0xFFFF)] = *p
						continue
					}
				}
			}
			st = v.execLocalStore(f, op)
		case OpLoadMethod:
			// A cache hit puts the method under its receiver for the call, as
			// execLoadMethod's push and swap would.
			n := len(v.Stack) - 1
			if p := v.methodIC(f, &v.Stack[n], Atom(op.A), int(op.B)); p != nil {
				v.Stack = append(v.Stack, v.Stack[n])
				v.Stack[n] = p.Value
				continue
			}
			st = v.execLoadMethod(f, op)
		case OpLoadMethodLocal:
			// The same read on a local, which a hit leaves in place.
			l := &v.Stack[base+int(op.C)]
			if p := v.methodIC(f, l, Atom(op.A), int(op.B)); p != nil {
				v.Stack = append(v.Stack, p.Value, *l)
				continue
			}
			st = v.execOp(f, op, resumable)
		case OpSetPropThis:
			// A cached own write of a non-object value is execSetProp's whole
			// work; an uninitialized this is not an object, so
			// execSetPropThis still throws for it.
			n := len(v.Stack) - 1
			if val := &v.Stack[n]; val.Kind != KindObj {
				if p := v.ownWriteIC(f, &v.Stack[base-1], Atom(op.A), int(op.B)); p != nil {
					copyWords(&p.Value, val)
					if op.C != 0 {
						v.Stack = v.Stack[:n]
					}
					continue
				}
			}
			st = v.execSetPropThis(f, op)
		case OpSetProp:
			// The same write on the object under the value, which the result
			// replaces unless op.C drops it.
			n := len(v.Stack) - 1
			if val := &v.Stack[n]; val.Kind != KindObj {
				if p := v.ownWriteIC(f, &v.Stack[n-1], Atom(op.A), int(op.B)); p != nil {
					copyWords(&p.Value, val)
					if op.C == 0 {
						copyWords(&v.Stack[n-1], val)
						v.Stack = v.Stack[:n]
					} else {
						v.Stack = v.Stack[:n-1]
					}
					continue
				}
			}
			val := v.pop()
			st = v.execSetProp(f, v.pop(), val, op)
		case OpGetPropThis:
			// this sits just below the locals; an uninitialized this is not an
			// object, so execGetPropThis still throws for it.
			if p := v.ownPropIC(f, &v.Stack[base-1], Atom(op.A), int(op.B)); p != nil {
				v.Stack = append(v.Stack, p.Value)
				continue
			}
			st = v.execGetPropThis(f, op)
		default:
			st = v.execOp(f, op, resumable)
		}
	settle:
		switch st {
		case execContinue:
			if len(v.Frames) == 0 {
				return v.exitRun(ExitReturn, UndefValue())
			}
			f = v.Frames[len(v.Frames)-1]
			code = f.Func.Code
			base = f.Base + 2
		case execExit:
			return false
		case execThrow:
			if done, r := v.unwindThrow(); done {
				return r
			}
			if len(v.Frames) == 0 {
				return v.exitRun(ExitReturn, UndefValue())
			}
			f = v.Frames[len(v.Frames)-1]
			code = f.Func.Code
			base = f.Base + 2
		}
	}
}

// unwindThrow hands runFrames' pending throw to handleThrow. done reports
// that no handler caught it, so runFrames returns r, with the error parked
// in Vm.pendingThrow (r true) or the exit in Vm.pendingExit (r false);
// otherwise a handler's frame is current. It stays out of runFrames, which
// must stay under the compiler's big function size: past it, helpers such
// as reserve and copyWords stop inlining into every dispatch.
func (v *Vm) unwindThrow() (done, r bool) {
	// Take the throw so a handler's frame starts with none pending.
	thrown := v.pendingThrow
	v.pendingThrow = Value{}

	// A caught throw resumes in the handler's frame; an uncaught one parks
	// its error or exit for runFrames' caller.
	handled, exitVal, errVal, isErr := v.handleThrow(thrown)
	switch {
	case handled:
		return false, false
	case isErr:
		v.pendingThrow = errVal
		return true, true
	}
	v.pendingExit = exitVal
	return true, false
}

// execStatus is how an instruction handler left the dispatch loop. A handler
// returning execExit or execThrow parks its exit or thrown value in
// Vm.pendingExit or Vm.pendingThrow through exitOp or throwOp, and runFrames
// takes and clears it at once, so a nested run never sees another's payload.
// Returning one byte keeps the cold path's result in a register instead of
// spilling a 73 byte triple through the stack on every instruction.
type execStatus uint8

const (
	execContinue execStatus = iota
	execExit
	execThrow
)

// throwOp parks thrown for runFrames and reports execThrow.
func (v *Vm) throwOp(thrown Value) execStatus {
	v.pendingThrow = thrown
	return execThrow
}

// exitOp parks exit for runFrames and reports execExit.
func (v *Vm) exitOp(exit Exit) execStatus {
	v.pendingExit = exit
	return execExit
}

// execOp executes a single bytecode instruction in frame f.
func (v *Vm) execOp(f *Frame, op *Op, resumable bool) execStatus {
	switch op.Code {
	case OpNop:
		return execContinue

	// Constants and literals.
	case OpUndef:
		v.push(UndefValue())
	case OpNull:
		v.push(NullValue())
	case OpTrue:
		v.push(BoolValue(true))
	case OpFalse:
		v.push(BoolValue(false))
	case OpUninit:
		v.push(UninitValue())
	case OpInt:
		v.push(NumValue(float64(op.Imm)))
	case OpConst:
		v.push(v.Consts[op.A])

	// Stack manipulation.
	case OpPop:
		v.pop()
	case OpDup:
		v.push(v.top())
	case OpDup2:
		n := len(v.Stack)
		v.push(v.Stack[n-2])
		v.push(v.Stack[n-1])
	case OpSwap:
		n := len(v.Stack)
		v.Stack[n-1], v.Stack[n-2] = v.Stack[n-2], v.Stack[n-1]
	case OpRot3:
		n := len(v.Stack)
		a, b, c := v.Stack[n-3], v.Stack[n-2], v.Stack[n-1]
		v.Stack[n-3], v.Stack[n-2], v.Stack[n-1] = c, a, b
	case OpRot3Back:
		n := len(v.Stack)
		a, b, c := v.Stack[n-3], v.Stack[n-2], v.Stack[n-1]
		v.Stack[n-3], v.Stack[n-2], v.Stack[n-1] = b, c, a

	// Locals, globals, upvalues, and cells.
	case OpGetLocal:
		v.push(v.Stack[f.Base+2+int(op.A)])
		if op.Flags != 0 {
			v.push(Value{})
		}
	case OpSetLocal:
		v.Stack[f.Base+2+int(op.A)] = v.top()
		if op.Flags != 0 {
			v.push(Value{})
		}
	case OpGetLocal2:
		v.push(v.Stack[f.Base+2+int(op.A)])
		v.push(v.Stack[f.Base+2+int(op.B)])
	case OpGetLocalChk:
		val := v.Stack[f.Base+2+int(op.A)]
		if val.Kind == KindUninit {
			return v.throwOp(v.tdzError(Atom(op.B)))
		}
		v.push(val)
	case OpGetGlobal:
		val, err := v.readGlobal(int(op.A))
		if err != nil {
			return v.throwOp(v.ErrorValue(err))
		}
		if val.Kind == KindUninit {
			name := v.Atoms.Text(v.GlobalNames[op.A])
			return v.throwOp(v.ReferenceError("Unknown identifier '" + name + "'."))
		}
		v.push(val)
	case OpSetGlobal:
		// The value stays on the stack while a setter may run.
		if err := v.writeGlobal(int(op.A), v.top()); err != nil {
			return v.throwOp(v.ErrorValue(err))
		}
		v.pop()
	case OpDeclareGlobal:
		v.declareGlobal(int(op.A))
	case OpBindGlobal:
		if !f.Func.Abandoned {
			v.bindGlobal(int(op.A), f.Base+2+int(op.B), BindingKind(op.Flags))
		}
	case OpGetUpval:
		v.push(v.Cells[f.Upvals[op.A]])
		if op.Flags != 0 {
			v.push(Value{})
		}
	case OpSetUpval:
		v.Cells[f.Upvals[op.A]] = v.top()
	case OpGetUpvalChk:
		val := v.Cells[f.Upvals[op.A]]
		if val.Kind == KindUninit {
			return v.throwOp(v.tdzError(Atom(op.B)))
		}
		v.push(val)
	case OpNewCell:
		idx := v.newCell()
		if len(v.Stack) > f.Base+2+int(f.Func.Locals) {
			v.Cells[idx] = v.pop()
			v.push(cellValue(idx))
		} else {
			v.Stack[f.Base+2+int(op.A)] = cellValue(idx)
		}
	case OpGetCell:
		idx := v.Stack[f.Base+2+int(op.A)].ref
		v.push(v.Cells[idx])
	case OpSetCell:
		idx := v.Stack[f.Base+2+int(op.A)].ref
		v.Cells[idx] = v.top()
	case OpGetCellChk:
		idx := v.Stack[f.Base+2+int(op.A)].ref
		val := v.Cells[idx]
		if val.Kind == KindUninit {
			return v.throwOp(v.tdzError(Atom(op.B)))
		}
		v.push(val)

	// Arithmetic, comparisons, bitwise, and unary ops.
	case OpAdd, OpSub, OpMul, OpDiv, OpMod, OpPow,
		OpLt, OpLe, OpGt, OpGe, OpEq, OpNe, OpStrictEq, OpStrictNe,
		OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr,
		OpNeg, OpInc, OpDec, OpBitNot, OpNot, OpTypeof, OpTypeofGlobal,
		OpToNumber, OpToStr, OpIn, OpInstanceOf:
		return v.execArithOrUnary(op)

	// Fused local and loop ops.
	case OpAddI, OpSubI, OpMulI, OpDivI, OpAddLocal, OpAddLocalI, OpSubLocalI,
		OpIncLocal, OpDecLocal, OpArithI, OpRemI, OpRemIStore, OpArithLocalI, OpArithLocalL, OpArithLocalLJump, OpArithLocalR, OpArithLocals, OpArithSetLocal,
		OpArithK, OpConstArithLocal,
		OpForLoopLt, OpForLoopLe:
		return v.execFusedOp(f, op, resumable)

	// Control flow.
	case OpJump, OpJumpIfFalse, OpJumpIfTrue, OpJumpIfFalseKeep, OpJumpIfTrueKeep,
		OpJumpIfNotNullishKeep, OpJumpIfNotUndef, OpJumpNullish, OpJumpUnless, OpJumpUnlessI,
		OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal, OpJumpIfUnwalked, OpUnpackArray, OpJumpIfEntries:
		return v.execJumpOp(f, op, resumable)

	// Objects, arrays, properties, and strings.
	case OpNewObject, OpNewLiteral, OpNewArray, OpArrayPush, OpGetProp, OpGetPropLocal, OpGetLenLocal, OpSetLocalGetProp,
		OpLoadMethod, OpLoadMethodLocal, OpGetPropThis, OpSetProp, OpSetPropThis,
		OpDelProp, OpGetElem, OpGetElemConcat, OpSetElem, OpSetElemDrop, OpDelElem, OpDefineField,
		OpDefineElem, OpDefineMethod, OpConcat, OpTemplate:
		return v.execObjOp(f, op)

	// Functions, calls, and returns.
	case OpClosure, OpCall, OpNew, OpReturn, OpThis, OpCallee, OpRest, OpArguments:
		return v.execCallOp(f, op)

	// Exceptions.
	case OpPushCatch, OpPushFinally:
		v.handlers = append(v.handlers, Handler{PC: op.A, SP: uint32(len(v.Stack))})
	case OpPopTry:
		if len(v.handlers) > int(f.HBase) {
			v.handlers = v.handlers[:len(v.handlers)-1]
		}
	case OpThrow:
		return v.throwOp(v.pop())
	case OpThrowType:
		return v.throwOp(v.TypeError(v.Atoms.Text(Atom(op.A))))
	case OpThrowRange:
		return v.throwOp(v.RangeError(v.Atoms.Text(Atom(op.A))))
	case OpThrowReference:
		return v.throwOp(v.ReferenceError(v.Atoms.Text(Atom(op.A))))
	case OpThrowSyntax:
		return v.throwOp(v.SyntaxError(v.Atoms.Text(Atom(op.A))))
	case OpThrowUnsupported:
		return v.throwOp(v.Failure(v.Realm.SyntaxErrorProto, v.Atoms.Text(Atom(op.A)), DiagnosticUnsupportedSyntax))

	// Generators, coroutines, and suspension.
	case OpGeneratorStart, OpYield, OpYieldDrop, OpYieldStar, OpAwait, OpEntryPause:
		return v.execCoroOp(f, op, resumable)

	case OpIterNext:
		if op.Flags&IterNextLoop != 0 {
			return v.execIterLoop(f, op, resumable)
		}
		return v.execExtOp(f, op)

	default:
		return v.execExtOp(f, op)
	}
	return execContinue
}

// execIterLoop runs the back edge of a for-of loop, an OpIterNext with
// IterNextLoop. It charges the step the loop's backward OpJump charged
// before it stepped, so step limits end at the same point; a suspension
// resumes at the loop's entry OpIterNext, just before B, where that jump
// landed. Then it steps the iterator in slot A and falls through once it is
// done, or pushes the value and jumps back to the body at B. A step that
// throws clears the record, as OpIterNext does.
func (v *Vm) execIterLoop(f *Frame, op *Op, resumable bool) execStatus {
	// Meter the back edge first.
	past := f.PC
	if st := v.backEdge(f, int(op.B)-1, resumable); st != execContinue {
		return st
	}
	f.PC = past

	// An array record steps in place. A suspended generator stepped
	// through its own next runs in this loop, its yield coming back to the
	// body (yieldLoop) without a nested Run, and a Map entry steps into an
	// unpacking body (enterLoopStep).
	at := iterSlots(f, op.A)
	var val Value
	var ok bool
	var errVal *Value
	if v.arrayRecord(at) {
		val, ok = v.stepArrayRecord(at)
	} else if v.enterLoopStep(f) {
		return execContinue
	} else {
		val, ok, errVal = v.iterStep(v.Stack[at], v.Stack[at+1])
	}

	// A done or failed step clears the record so nothing closes it again.
	if errVal != nil {
		v.Stack[at] = UndefValue()
		return v.throwOp(*errVal)
	}
	if !ok {
		v.Stack[at] = UndefValue()
		return execContinue
	}
	v.push(val)
	f.PC = int(op.B)

	// A hot loop's body runs in runHot after this step too, as after an
	// array step in runFrames, so a Map, Set or other iterator's loop runs
	// its body there and leaves only for the step.
	if op.Flags&IterLoopHot != 0 {
		v.runHot(f, f.Base+2, resumable)
	}
	return execContinue
}

// enterLoopStep takes the step of the for-of back edge f last fetched
// when its record needs no call: it pushes the frame of a suspended
// generator stepped through its own next as ResumeLoop, or steps a Map or
// Set entry into a body that unpacks it (unpackMapStep), and reports
// whether it did. The generator resume is the one resumeGenerator makes
// for iterStep: a next with undefined, spending a yield*'s back edge, and
// carries the loop's body PC for its yields. Any other generator state,
// running or done, steps through recordStep, which reports it. The caller
// charges the step. It reads the op itself, so runFrames keeps no op
// pointer live across the call. The Map step sits on the branch a
// generator does not take, leaving the generator path's code as it was:
// a test ahead of it cost zp_generator one percent more instructions.
func (v *Vm) enterLoopStep(f *Frame) bool {
	// Only a parked generator whose record has no next of its own; an
	// entries record takes its step on the way out.
	op := &f.Func.Code[f.PC-1]
	at := iterSlots(f, op.A)
	rec := v.Stack[at]
	if rec.Kind != KindObj || v.Stack[at+1].Kind != KindUndef {
		return v.entriesLoopStep(f)
	}
	obj := v.Heap.Get(rec.Obj())
	if obj.Kind != ObjGenerator {
		return obj.Kind == ObjMapIter && v.unpackMapStep(f, op, at, obj)
	}
	st := obj.Gen()
	if st == nil || st.Status != GenSuspended || st.Saved == nil || !st.Saved.Parked {
		return false
	}

	// Enter it above this frame; it takes undefined at its yield.
	if v.enterGenState(rec.Obj(), st, Resume{Tag: ResumeLoop, Body: op.B}, false, true) {
		v.push(UndefValue())
	}
	return true
}

// loopGeneratorEdge takes the step runFrames left for its cold path at
// the for-of back edge f last fetched when the edge steps a suspended
// generator, entering the generator's frame above f, its yields coming
// back to the body, and charging the edge as a backward jump as the hot
// switch charges an array step, and reports whether it did. An edge whose
// budget is spent or that a suspension wants, and any other record, it
// leaves to execIterLoop.
func (v *Vm) loopGeneratorEdge(f *Frame, resumable bool) bool {
	// Only a back edge with budget to spare and no suspension wanted.
	if f.Func.Code[f.PC-1].Flags&IterNextLoop == 0 || v.budget <= 1 || (resumable && v.SuspendWanted) {
		return false
	}
	if !v.enterLoopStep(f) {
		return false
	}
	v.budget--
	return true
}

// loopOp returns the for-of back edge the top frame stopped at when it
// entered a ResumeLoop generator, the op just before its PC.
func (v *Vm) loopOp() (*Frame, *Op) {
	f := v.Frames[len(v.Frames)-1]
	return f, &f.Func.Code[f.PC-1]
}

// yieldLoop suspends generator frame f, run by a for-of loop as
// ResumeLoop, at the yield it last fetched and hands the yielded value to
// the loop's body, returning the loop's frame. A ResumeLoop frame is never
// a base frame, so the yield leaves no Run. It reads the op itself, so
// runFrames keeps no op pointer live across the call.
func (v *Vm) yieldLoop(f *Frame) *Frame {
	// Park the frame at its yield, resuming next at target A.
	val := v.pop()
	f.YieldPC = uint32(f.PC - 1)
	f.PC = int(f.Func.Code[f.YieldPC].A)
	g, body := f.Kind.GenID, f.Kind.Resume.Body
	v.leaveGenerator(g, v.recycleFrame())

	// Push the value for the body, which runs next.
	loop := v.Frames[len(v.Frames)-1]
	v.push(val)
	loop.PC = int(body)
	return loop
}

// yieldDelegate is yieldLoop for generator frame f run by a yield* as
// ResumeDelegate: the yielded value goes to the delegating frame below,
// which goes on past its OpDelegateResult to its OpYieldStar. It is kept
// apart from yieldLoop, off runFrames' hot yield, so a for-of loop's yield
// pays no test for it.
func (v *Vm) yieldDelegate(f *Frame) {
	// Park the frame at its yield, resuming next at target A.
	val := v.pop()
	f.YieldPC = uint32(f.PC - 1)
	f.PC = int(f.Func.Code[f.YieldPC].A)
	g, at := f.Kind.GenID, int(f.Kind.Resume.Body)
	v.leaveGenerator(g, v.recycleFrame())

	// Push the value for the delegation, which yields it on.
	below := v.Frames[len(v.Frames)-1]
	v.push(val)
	below.PC = delegateContinue(below.Func.Code, at+1)
}

// endLoopRecord clears the record of the loop below a ResumeLoop generator
// that returned or threw, as a done or failed step does, so nothing closes
// it again; the loop falls through or unwinds.
func (v *Vm) endLoopRecord() {
	f, op := v.loopOp()
	v.Stack[iterSlots(f, op.A)] = UndefValue()
}

// execArithOrUnary evaluates standard stack-based arithmetic, bitwise, comparison, and unary ops.
func (v *Vm) execArithOrUnary(op *Op) execStatus {
	// ! and typeof convert nothing and cannot throw, so they answer first,
	// in place on the stack.
	switch op.Code {
	case OpNot:
		t := &v.Stack[len(v.Stack)-1]
		*t = BoolValue(!v.truthy(*t))
		return execContinue
	case OpTypeof:
		t := &v.Stack[len(v.Stack)-1]
		*t = v.typeofValue(*t)
		return execContinue
	case OpTypeofGlobal:
		val, err := v.readGlobal(int(op.A))
		if err != nil {
			return v.throwOp(v.ErrorValue(err))
		}
		v.push(v.typeofValue(val))
		return execContinue
	}

	// The operand of -, ++, -- and ~ converts as ToNumeric does: an object
	// becomes its primitive first, and a BigInt stays a BigInt.
	switch op.Code {
	case OpNeg, OpInc, OpDec, OpBitNot:
		if top := v.top(); top.Kind == KindObj && !v.OpaqueOperand(top) {
			prim, thrown := v.toNumeric(v.pop())
			if thrown != nil {
				return v.throwOp(*thrown)
			}
			v.push(prim)
		}
		if v.top().Kind == KindBig {
			res, errVal := v.execBigUnary(op.Code, v.pop())
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			v.push(res)
			return execContinue
		}
	}

	// Handle unary operators first, refusing an opaque operand.
	switch op.Code {
	case OpNeg, OpBitNot, OpToNumber, OpInc, OpDec:
		msg := unaryNotData
		if op.Code == OpInc || op.Code == OpDec {
			msg = updateNotData(op.Code == OpDec)
		}
		if e := v.dataOperand(v.top(), msg); e != nil {
			return v.throwOp(*e)
		}
	}
	switch op.Code {
	case OpNeg:
		n, errVal := v.toNumber(v.pop())
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(NumValue(-n))
		return execContinue
	case OpInc:
		n, errVal := v.toNumber(v.pop())
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(NumValue(n + 1))
		return execContinue
	case OpDec:
		n, errVal := v.toNumber(v.pop())
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(NumValue(n - 1))
		return execContinue
	case OpBitNot:
		n, errVal := v.toNumber(v.pop())
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(NumValue(float64(^ToInt32(n))))
		return execContinue
	case OpToNumber:
		n, errVal := v.toNumber(v.pop())
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(NumValue(n))
		return execContinue
	case OpToStr:
		// A string is already converted, and a template part's primitive
		// converts without program code, so OpConcat formats it in place.
		if top := v.top(); top.Kind == KindStr || op.A == 1 && top.Kind != KindObj {
			return execContinue
		}
		s, errVal := v.toStringText(v.pop())
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(v.StrVal(s))
		return execContinue
	}

	// Pop right then left operand for binary operators.
	b := v.pop()
	a := v.pop()
	return v.execBinary(op.Code, a, b)
}

// opPrimitive converts one operand of a binary operator that converts its
// operands. Once the other operand is an object, psychoscript's operator runs
// ToPrimitive on both, so a primitive operand costs its unit too.
func (v *Vm) opPrimitive(val, other Value, hint Hint) (Value, *Value) {
	if val.Kind != KindObj {
		if other.Kind == KindObj {
			v.spend(1)
		}
		return val, nil
	}
	return v.operandPrimitive(val, other, hint)
}

// addValues is the + operator: objects become primitives with no hint, then
// a string on either side concatenates, a BigInt pair adds as BigInts, and
// anything else adds as numbers.
func (v *Vm) addValues(a, b Value) (Value, *Value) {
	// Opaque operands fail; objects convert first, left then right.
	if e := v.dataOperands(a, b); e != nil {
		return UndefValue(), e
	}
	a0, b0 := a, b
	var thrown *Value
	if a, thrown = v.opPrimitive(a0, b0, HintDefault); thrown != nil {
		return UndefValue(), thrown
	}
	if b, thrown = v.opPrimitive(b0, a0, HintDefault); thrown != nil {
		return UndefValue(), thrown
	}

	// A string on either side concatenates, but + refuses a symbol's text.
	if a.Kind == KindStr || b.Kind == KindStr {
		if a.Kind == KindSym || b.Kind == KindSym {
			errVal := v.TypeError("Cannot convert a symbol to a string")
			return UndefValue(), &errVal
		}
		// Two strings join through ConcatPair, as in the inline OpAdd case,
		// so a loop appending to a string grows a rope in amortized constant
		// time on every path to +; flattening both texts here made such a
		// loop quadratic once a fused local operand form fell back to it.
		if a.Kind == KindStr && b.Kind == KindStr {
			str, ok := v.concatPair(a.Str(), b.Str())
			if !ok {
				return UndefValue(), v.stringLengthError()
			}
			return StrValue(str), nil
		}
		// Text and a safe integer, as in 'k' + i or i + '', join in one
		// allocation.
		if a.Kind == KindStr && b.Kind == KindNum && isSafeInteger(b.Num) {
			id, ok := v.concatInt(a.Str(), b.Num)
			if !ok {
				return UndefValue(), v.stringLengthError()
			}
			return StrValue(id), nil
		}
		if a.Kind == KindNum && b.Kind == KindStr && isSafeInteger(a.Num) {
			id, ok := v.intConcat(a.Num, b.Str())
			if !ok {
				return UndefValue(), v.stringLengthError()
			}
			return StrValue(id), nil
		}
		sa, errA := v.toStringText(a)
		if errA != nil {
			return UndefValue(), errA
		}
		sb, errB := v.toStringText(b)
		if errB != nil {
			return UndefValue(), errB
		}
		if len(sa)+len(sb) > MaxStringLen {
			return UndefValue(), v.stringLengthError()
		}
		if n := len(sa) + len(sb); n > 0 && n <= shortTextMax {
			out := v.Atoms.shortText(n)
			copy(out[copy(out, sa):], sb)
			return v.StrVal(unsafe.String(&out[0], n)), nil
		}
		return v.StrVal(sa + sb), nil
	}

	// BigInts add as BigInts or throw on mixing; the rest add as numbers.
	if a.Kind == KindBig || b.Kind == KindBig {
		if res, errVal, handled := v.execBigBinary(OpAdd, a, b); errVal != nil || handled {
			return res, errVal
		}
	}
	na, errA := v.operandNumber(a)
	if errA != nil {
		return UndefValue(), errA
	}
	nb, errB := v.operandNumber(b)
	if errB != nil {
		return UndefValue(), errB
	}
	return NumValue(na + nb), nil
}

// addStrFast handles string + string and string + safe-integer concatenation
// for runFrames without growing runFrames past the inliner's size limit.
func (v *Vm) addStrFast(a StrID, b *Value) (StrID, bool) {
	if b.Kind == KindStr {
		return v.concatPair(a, b.Str())
	}
	if b.Kind == KindNum && isSafeInteger(b.Num) {
		return v.concatInt(a, b.Num)
	}
	return 0, false
}

// isSafeInteger reports whether x is an integer within MaxSafeInteger, which
// formats exactly through strconv.AppendInt.
func isSafeInteger(x float64) bool {
	return x == math.Trunc(x) && math.Abs(x) <= MaxSafeInteger
}

// concatInt joins string s and the decimal text of safe integer n, as in
// 'k' + i, formatting the digits straight after the text: one allocation
// instead of two. Stored text is already paired and digits are ASCII, so the
// result skips the pairMarks scan. It reports false when the result would
// exceed MaxStringLen.
func (v *Vm) concatInt(s StrID, n float64) (StrID, bool) {
	// Format the digits on the stack and refuse an oversized result.
	var buf [24]byte
	digits := strconv.AppendInt(buf[:0], int64(n), 10)
	text := v.Atoms.Get(s)
	if len(text)+len(digits) > MaxStringLen {
		return 0, false
	}

	// Copy both parts into one fresh text, preserving ASCII form when known.
	out := v.Atoms.shortText(len(text) + len(digits))
	copy(out[copy(out, text):], digits)
	if _, ascii := v.Atoms.textAndASCII(s); ascii {
		return v.ASCIIStr(unsafe.String(&out[0], len(out))), true
	}
	return v.pairedStr(unsafe.String(&out[0], len(out))), true
}

// intConcat is concatInt with the digits first, as in i + "" or i + "k". It
// is a separate copy because a shared order flag cost the text first form
// about 15 instructions a call.
func (v *Vm) intConcat(n float64, s StrID) (StrID, bool) {
	// Format the digits on the stack and refuse an oversized result.
	var buf [24]byte
	digits := strconv.AppendInt(buf[:0], int64(n), 10)
	text := v.Atoms.Get(s)
	if len(text)+len(digits) > MaxStringLen {
		return 0, false
	}

	// Copy both parts into one fresh text and take its slot.
	out := v.Atoms.shortText(len(digits) + len(text))
	copy(out[copy(out, digits):], text)
	return v.pairedStr(unsafe.String(&out[0], len(out))), true
}

// execBinary evaluates a binary opcode on operands a and b and pushes the result.
func (v *Vm) execBinary(code OpCode, a, b Value) execStatus {
	// Fast numeric path for common arithmetic and comparison operators.
	if a.Kind == KindNum && b.Kind == KindNum {
		switch code {
		case OpAdd:
			v.push(NumValue(a.Num + b.Num))
			return execContinue
		case OpSub:
			v.push(NumValue(a.Num - b.Num))
			return execContinue
		case OpMul:
			v.push(NumValue(a.Num * b.Num))
			return execContinue
		case OpDiv:
			v.push(NumValue(a.Num / b.Num))
			return execContinue
		case OpMod:
			v.push(NumValue(JsRem(a.Num, b.Num)))
			return execContinue
		case OpPow:
			v.push(NumValue(JsPow(a.Num, b.Num)))
			return execContinue
		case OpLt:
			v.push(BoolValue(a.Num < b.Num))
			return execContinue
		case OpLe:
			v.push(BoolValue(a.Num <= b.Num))
			return execContinue
		case OpGt:
			v.push(BoolValue(a.Num > b.Num))
			return execContinue
		case OpGe:
			v.push(BoolValue(a.Num >= b.Num))
			return execContinue
		case OpEq, OpStrictEq:
			v.push(BoolValue(a.Num == b.Num))
			return execContinue
		case OpNe, OpStrictNe:
			v.push(BoolValue(a.Num != b.Num))
			return execContinue
		case OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr:
			v.push(evalNumericBinary(code, a.Num, b.Num))
			return execContinue
		}
	}

	// Two BigInts stored inline, any int64, compute in int64 when the
	// operator is one int64Arith takes and the result fits; anything else
	// falls through to execBigBinary, which would reach the same result
	// through the operand conversions and two more calls.
	if a.Kind == KindBig && b.Kind == KindBig {
		if x, ok := InlineBig(a); ok {
			if y, ok := InlineBig(b); ok {
				if r, ok := int64Arith(code, x, y); ok {
					v.push(BigInt64Value(r))
					return execContinue
				}
			}
		}
	}

	// Refuse an opaque operand. + has its own conversion; other operators
	// but equality, in and instanceof convert objects to primitives with the
	// number hint. Only an object can be opaque, so a pair of primitives
	// skips the call.
	if a.Kind == KindObj || b.Kind == KindObj {
		if e := v.binaryOperands(code, a, b); e != nil {
			return v.throwOp(*e)
		}
	}
	switch code {
	case OpAdd:
		// Text and a safe integer push the joined string's id directly;
		// addValues returns its Value in memory, and the push's 16 byte load
		// of it stalls on the narrow stores that built it.
		if a.Kind == KindStr && b.Kind == KindNum && isSafeInteger(b.Num) {
			if id, ok := v.concatInt(a.Str(), b.Num); ok {
				v.push(StrValue(id))
				return execContinue
			}
		}
		if a.Kind == KindNum && b.Kind == KindStr && isSafeInteger(a.Num) {
			if id, ok := v.intConcat(a.Num, b.Str()); ok {
				v.push(StrValue(id))
				return execContinue
			}
		}
		sum, thrown := v.addValues(a, b)
		if thrown != nil {
			return v.throwOp(*thrown)
		}
		v.push(sum)
		return execContinue
	case OpStrictEq, OpStrictNe, OpEq, OpNe, OpIn, OpInstanceOf:
	default:
		a0, b0 := a, b
		var thrown *Value
		if a, thrown = v.opPrimitive(a0, b0, HintNumber); thrown != nil {
			return v.throwOp(*thrown)
		}
		if b, thrown = v.opPrimitive(b0, a0, HintNumber); thrown != nil {
			return v.throwOp(*thrown)
		}
	}

	// Hand BigInt operands to the BigInt arithmetic.
	if a.Kind == KindBig || b.Kind == KindBig {
		res, errVal, handled := v.execBigBinary(code, a, b)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		if handled {
			v.push(res)
			return execContinue
		}
	}

	// Handle equality, string concatenation, bitwise, and relational operators.
	switch code {
	case OpStrictEq:
		v.push(BoolValue(v.StrictEq(a, b)))
	case OpStrictNe:
		v.push(BoolValue(!v.StrictEq(a, b)))
	case OpEq:
		eq, thrown := v.looseEqual(a, b)
		if thrown != nil {
			return v.throwOp(*thrown)
		}
		v.push(BoolValue(eq))
	case OpNe:
		eq, thrown := v.looseEqual(a, b)
		if thrown != nil {
			return v.throwOp(*thrown)
		}
		v.push(BoolValue(!eq))
	case OpIn:
		if b.Kind != KindObj {
			return v.throwOp(v.TypeError("The 'in' operator requires a data object on the right-hand side."))
		}
		// An array index key is answered by the array alone.
		if has, ok := v.inArrayIndex(a, b.Obj()); ok {
			v.push(BoolValue(has))
			break
		}
		// The key converts as an operand does, inline when it calls no
		// program method (psychoscript's in_key_calls).
		key, thrown := v.propKey(a)
		if thrown != nil {
			return v.throwOp(*thrown)
		}
		has, err := v.Has(b.Obj(), key)
		if err != nil {
			return v.throwOp(v.ErrorValue(err))
		}
		v.push(BoolValue(has))
	case OpLt, OpLe, OpGt, OpGe:
		ok, errVal := v.relational(code, a, b)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(BoolValue(ok))
	case OpInstanceOf:
		ok, errVal := v.instanceOf(a, b)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.push(BoolValue(ok))
	default:
		na, errA := v.operandNumber(a)
		if errA != nil {
			return v.throwOp(*errA)
		}
		nb, errB := v.operandNumber(b)
		if errB != nil {
			return v.throwOp(*errB)
		}
		v.push(evalNumericBinary(code, na, nb))
	}
	return execContinue
}

// evalNumericBinary computes a numeric or bitwise binary operation on coerced float64 operands.
func evalNumericBinary(code OpCode, na, nb float64) Value {
	switch code {
	case OpSub:
		return NumValue(na - nb)
	case OpMul:
		return NumValue(na * nb)
	case OpDiv:
		return NumValue(na / nb)
	case OpMod:
		return NumValue(JsRem(na, nb))
	case OpPow:
		return NumValue(JsPow(na, nb))
	case OpLt:
		return BoolValue(na < nb)
	case OpLe:
		return BoolValue(na <= nb)
	case OpGt:
		return BoolValue(na > nb)
	case OpGe:
		return BoolValue(na >= nb)
	case OpBitAnd:
		return NumValue(float64(ToInt32(na) & ToInt32(nb)))
	case OpBitOr:
		return NumValue(float64(ToInt32(na) | ToInt32(nb)))
	case OpBitXor:
		return NumValue(float64(ToInt32(na) ^ ToInt32(nb)))
	case OpShl:
		return NumValue(float64(ToInt32(na) << (uint32(ToInt32(nb)) & 31)))
	case OpShr:
		return NumValue(float64(ToInt32(na) >> (uint32(ToInt32(nb)) & 31)))
	case OpUShr:
		return NumValue(float64(uint32(ToInt32(na)) >> (uint32(ToInt32(nb)) & 31)))
	default:
		return NumValue(math.NaN())
	}
}

// execFusedOp executes fused immediate, local-register, and counted-loop instructions.
func (v *Vm) execFusedOp(f *Frame, op *Op, resumable bool) execStatus {
	base := f.Base + 2
	switch op.Code {
	case OpAddI:
		return v.execBinary(OpAdd, v.pop(), NumValue(float64(op.Imm)))
	case OpSubI:
		return v.execBinary(OpSub, v.pop(), NumValue(float64(op.Imm)))
	case OpMulI:
		return v.execBinary(OpMul, v.pop(), NumValue(float64(op.Imm)))
	case OpDivI:
		return v.execBinary(OpDiv, v.pop(), NumValue(float64(op.Imm)))
	case OpAddLocal:
		b := v.pop()
		return v.execBinary(OpAdd, v.Stack[base+int(op.A)], b)
	case OpAddLocalI, OpSubLocalI:
		// t += k and t -= k: a number updates in place, and anything else
		// takes the full operator, so a string concatenates, an object
		// converts with the default hint and a BigInt refuses to mix.
		lv := &v.Stack[base+int(op.A)]
		if lv.Kind == KindNum {
			if op.Code == OpAddLocalI {
				lv.Num += float64(op.Imm)
			} else {
				lv.Num -= float64(op.Imm)
			}
			return execContinue
		}
		code := OpAdd
		if op.Code == OpSubLocalI {
			code = OpSub
		}
		if st := v.execBinary(code, *lv, NumValue(float64(op.Imm))); st != execContinue {
			return st
		}
		v.Stack[base+int(op.A)] = v.pop()
	case OpIncLocal:
		lv := v.Stack[base+int(op.A)]
		if e := v.dataOperand(lv, updateNotData(false)); e != nil {
			return v.throwOp(*e)
		}
		lv, thrown := v.toNumeric(lv)
		if thrown != nil {
			return v.throwOp(*thrown)
		}
		if lv.Kind == KindBig {
			res, errVal := v.execBigUnary(OpInc, lv)
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			v.Stack[base+int(op.A)] = res
			return execContinue
		}
		na, errVal := v.toNumber(lv)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.Stack[base+int(op.A)] = NumValue(na + 1)
	case OpDecLocal:
		lv := v.Stack[base+int(op.A)]
		if e := v.dataOperand(lv, updateNotData(true)); e != nil {
			return v.throwOp(*e)
		}
		lv, thrown := v.toNumeric(lv)
		if thrown != nil {
			return v.throwOp(*thrown)
		}
		if lv.Kind == KindBig {
			res, errVal := v.execBigUnary(OpDec, lv)
			if errVal != nil {
				return v.throwOp(*errVal)
			}
			v.Stack[base+int(op.A)] = res
			return execContinue
		}
		na, errVal := v.toNumber(lv)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.Stack[base+int(op.A)] = NumValue(na - 1)
	case OpArithI, OpRemI, OpRemIStore:
		// OpRemIStore then stores and pops its result.
		a := v.pop()
		if a.Kind != KindNum {
			if st := v.execArithOp(op.Arith, a, NumValue(float64(op.Imm))); st != execContinue || op.Code != OpRemIStore {
				return st
			}
		} else {
			v.push(arithNum(op.Arith, a.Num, float64(op.Imm)))
		}
		if op.Code == OpRemIStore {
			v.Stack[base+int(op.C)] = v.pop()
		}
	case OpArithLocalI:
		// Only a local that is not a number reaches here from the run
		// loops; it takes the full operator, so a string concatenates.
		a := v.Stack[base+int(op.A)]
		if a.Kind != KindNum {
			return v.execArithOp(op.Arith, a, NumValue(float64(op.Imm)))
		}
		v.push(arithNum(op.Arith, a.Num, float64(op.Imm)))
	case OpArithLocalL, OpArithLocalLJump:
		// OpArithLocalLJump reaches here only when runHot left it, and runs
		// as the comparison; the OpJumpIfFalse after it tests the result.
		b := v.pop()
		a := v.Stack[base+int(op.A)]
		if a.Kind == KindNum && b.Kind == KindNum {
			v.push(arithNum(op.Arith, a.Num, b.Num))
			return execContinue
		}
		return v.execArithOp(op.Arith, a, b)
	case OpArithK:
		// The compiler fuses only a string constant, which no number case
		// can take, so both ops run the full operator.
		a := v.pop()
		return v.execArithOp(op.Arith, a, v.Consts[op.A])
	case OpConstArithLocal:
		a, b := v.Consts[op.A], v.Stack[base+int(op.B)]
		if op.Arith == ArithAdd && a.Kind == KindStr {
			if b.Kind == KindNum && isSafeInteger(b.Num) {
				if str, ok := v.concatInt(a.Str(), b.Num); ok {
					v.push(StrValue(str))
					return execContinue
				}
			} else if b.Kind == KindStr {
				if str, ok := v.concatPair(a.Str(), b.Str()); ok {
					v.push(StrValue(str))
					return execContinue
				}
			}
		}
		return v.execArithOp(op.Arith, a, b)
	case OpArithLocalR:
		a := v.pop()
		b := v.Stack[base+int(op.A)]
		if a.Kind == KindNum && b.Kind == KindNum {
			v.push(arithNum(op.Arith, a.Num, b.Num))
			return execContinue
		}
		return v.execArithOp(op.Arith, a, b)
	case OpArithLocals:
		a := v.Stack[base+int(op.A)]
		b := v.Stack[base+int(op.B)]
		if a.Kind == KindNum && b.Kind == KindNum {
			v.push(arithNum(op.Arith, a.Num, b.Num))
			return execContinue
		}
		return v.execArithOp(op.Arith, a, b)
	case OpArithSetLocal:
		b := v.pop()
		if st := v.execArithOp(op.Arith, v.Stack[base+int(op.A)], b); st != execContinue {
			return st
		}
		v.Stack[base+int(op.A)] = v.pop()
	case OpForLoopLt, OpForLoopLe:
		return v.execForLoop(f, op, resumable)
	}
	return execContinue
}

// execArithOp maps an ArithOp to execBinary for non-numeric fallback operands.
func (v *Vm) execArithOp(ar ArithOp, a, b Value) execStatus {
	return v.execBinary(arithOpCodes[ar], a, b)
}

// arithOpCodes maps each ArithOp to the opcode with the same semantics.
var arithOpCodes = [...]OpCode{
	ArithAdd:      OpAdd,
	ArithSub:      OpSub,
	ArithMul:      OpMul,
	ArithDiv:      OpDiv,
	ArithMod:      OpMod,
	ArithLt:       OpLt,
	ArithLe:       OpLe,
	ArithGt:       OpGt,
	ArithGe:       OpGe,
	ArithStrictEq: OpStrictEq,
	ArithStrictNe: OpStrictNe,
	ArithBitAnd:   OpBitAnd,
	ArithBitOr:    OpBitOr,
	ArithBitXor:   OpBitXor,
	ArithShl:      OpShl,
	ArithShr:      OpShr,
	ArithUShr:     OpUShr,
}

// execForLoop increments local A, compares against local B, and jumps back to C if the loop continues.
func (v *Vm) execForLoop(f *Frame, op *Op, resumable bool) execStatus {
	// Charge fuel on the loop back-edge and honor suspend requests.
	if v.tickDue() {
		if errVal := v.tick(); errVal != nil {
			return v.throwOp(*errVal)
		}
		if v.gc.wanted {
			v.safePoint()
		}
	}
	if resumable && v.SuspendWanted {
		f.PC--
		v.Suspended = true
		return v.exitOp(Exit{Kind: ExitSuspend})
	}

	// Increment the loop counter and compare against the bound local.
	base := f.Base + 2
	idxVal := v.Stack[base+int(op.A)]
	limVal := v.Stack[base+int(op.B)]
	if idxVal.Kind == KindNum && limVal.Kind == KindNum {
		next := idxVal.Num + 1
		v.Stack[base+int(op.A)] = NumValue(next)
		cond := next < limVal.Num
		if op.Code == OpForLoopLe {
			cond = next <= limVal.Num
		}
		if cond {
			f.PC = int(op.C)
		}
		return execContinue
	}

	// Increment any other counter as ++ does: opaque values fail, and the
	// counter converts by ToNumeric, so an object whose valueOf returns a
	// BigInt steps as a BigInt.
	if e := v.dataOperand(idxVal, incNotData); e != nil {
		return v.throwOp(*e)
	}
	num, thrown := v.toNumeric(idxVal)
	if thrown != nil {
		return v.throwOp(*thrown)
	}
	var next Value
	if num.Kind == KindBig {
		big, errVal := v.execBigUnary(OpInc, num)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		next = big
	} else {
		n, errVal := v.toNumber(num)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		next = NumValue(n + 1)
	}
	v.Stack[base+int(op.A)] = next

	// Compare the new counter with the bound as < or <= does, so a number
	// counter against a BigInt bound compares by value.
	ar := ArithLt
	if op.Code == OpForLoopLe {
		ar = ArithLe
	}
	cond, errCmp := v.compareArith(ar, next, limVal)
	if errCmp != nil {
		return v.throwOp(*errCmp)
	}
	if cond {
		f.PC = int(op.C)
	}
	return execContinue
}

// condJump reports whether conditional jump op takes its branch on cond
// and whether op is a Keep jump, which leaves a taken condition as its
// result, with ok false when cond is a string, symbol, BigInt or other kind
// whose truth needs truthy. It is small enough to inline into runFrames,
// which it keeps under the big function size.
func condJump(cond *Value, op *Op) (take, keep, ok bool) {
	var truth bool
	switch cond.Kind {
	case KindBool:
		truth = cond.Bool
	case KindNum:
		truth = cond.Num != 0 && cond.Num == cond.Num
	case KindObj:
		truth = true
	case KindNull, KindUndef:
	default:
		return false, false, false
	}
	d := op.Code - OpJumpIfFalse
	return truth == (d&1 != 0), d >= 2, true
}

// condJumpOrder fails to compile unless the four conditional jumps are
// consecutive as condJump reads them: the low bit of the offset from
// OpJumpIfFalse picks the jump on true, and an offset of two or more a Keep.
var _ = [1]struct{}{}[(OpJumpIfTrue-OpJumpIfFalse-1)|(OpJumpIfFalseKeep-OpJumpIfFalse-2)|(OpJumpIfTrueKeep-OpJumpIfFalse-3)]

// execJumpOp evaluates branch and jump instructions, metering backward edges.
func (v *Vm) execJumpOp(f *Frame, op *Op, resumable bool) execStatus {
	// Read the jump target and assume the branch is not taken.
	target := int(op.A)
	take := false

	// Determine whether the branch condition is satisfied.
	switch op.Code {
	case OpJump:
		take = true
	case OpJumpIfFalse:
		take = !v.truthy(v.pop())
	case OpJumpIfTrue:
		take = v.truthy(v.pop())
	case OpJumpIfFalseKeep, OpJumpIfTrueKeep:
		take = v.truthy(v.top()) == (op.Code == OpJumpIfTrueKeep)
		if !take {
			v.pop()
		}
	case OpJumpIfNotNullishKeep:
		k := v.top().Kind
		take = k != KindNull && k != KindUndef
		if !take {
			v.pop()
		}
	case OpJumpIfNotUndef:
		take = v.top().Kind != KindUndef
	case OpJumpIfUnwalked:
		take = !v.arraysWalked()
	case OpUnpackArray:
		take = !v.unpackArray(int(op.B))
	case OpJumpIfEntries:
		take = v.openEntriesRecord(iterSlots(f, op.B))
	case OpJumpNullish:
		k := v.pop().Kind
		take = (k == KindNull || k == KindUndef) != (op.B != 0)
	case OpJumpUnless:
		b := v.pop()
		a := v.pop()
		ok, errVal := v.compareArith(op.Arith, a, b)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		take = !ok
	case OpJumpUnlessI:
		ok, errVal := v.compareArith(op.Arith, v.pop(), NumValue(float64(op.Imm)))
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		take = !ok
	case OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal:
		base := f.Base + 2
		a := v.Stack[base+int(op.A)]
		b := v.Stack[base+int(op.B)]
		target = int(op.C)
		code := OpLe
		if op.Code == OpJumpIfFalseLtLocal {
			code = OpLt
		}
		ok, errVal := v.relational(code, a, b)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		take = !ok
	}

	// Meter backward jumps as loop back-edges and allow suspension if resumable.
	if take {
		if target < f.PC {
			return v.backEdge(f, target, resumable)
		}
		f.PC = target
	}
	return execContinue
}

// backEdge takes a loop's backward jump to target: it charges a step, lets a
// wanted collection run at this safe point, and suspends a resumable run
// that wants to. The jump's operands are already consumed, so a suspended
// run resumes at target.
func (v *Vm) backEdge(f *Frame, target int, resumable bool) execStatus {
	if v.tickDue() {
		if errVal := v.tick(); errVal != nil {
			return v.throwOp(*errVal)
		}
		if v.gc.wanted {
			v.safePoint()
		}
	}
	f.PC = target
	if resumable && v.SuspendWanted {
		v.Suspended = true
		return v.exitOp(Exit{Kind: ExitSuspend})
	}
	return execContinue
}

// pushLiteral pushes a new ordinary object with room for the n named
// properties its literal defines.
func (v *Vm) pushLiteral(n int) {
	// Reserve the literal's named property slots up front.
	id, obj := v.newObject(v.Realm.ObjectProto, ObjOrdinary)
	if n > cap(obj.Props.List) {
		obj.Props.List = v.Heap.literalProps(n)
	}

	// Write the object Value's fields straight into the new top slot.
	// A Value built in a temporary takes narrow stores that the copy's
	// 16 byte loads cannot forward from, and stalls.
	v.Stack = append(v.Stack, Value{})
	top := &v.Stack[len(v.Stack)-1]
	top.Kind, top.ref = KindObj, uint32(id)
}

// newLiteral replaces the len(keys) values on top of the stack with a new
// ordinary object that defines them in order, each under the atom in A of
// its OpDefineField in keys, as the same literal built by OpNewObject and
// one OpDefineField per field would. The object exists only after its
// values, which no program can observe: nothing references it until it is
// pushed.
//
// ic, when not nil, is the site's cache of the shape the fields end at. A
// hit writes the fields straight into the reserved list and sets that shape
// once, which is what defineLiteral's shared path does one key at a time.
func (v *Vm) newLiteral(keys []Op, ic *ICSlot) {
	// Reserve the literal's property slots, as pushLiteral does.
	n := len(keys)
	base := len(v.Stack) - n
	id, obj := v.newObject(v.Realm.ObjectProto, ObjOrdinary)
	if n > cap(obj.Props.List) {
		obj.Props.List = v.Heap.literalProps(n)
	}

	// On a hit, write every field in place; a fresh object is ordinary,
	// extensible, empty and unindexed, as defineLiteral's direct path needs.
	if ic != nil && ic.Holder == Id(v.Heap.tag) && v.Heap.tag != 0 && int(ic.Index) == n && obj.Props.index == nil {
		// Reslicing the field over itself stores no pointer, so it pays no
		// garbage collector barrier, where storing a local slice would.
		obj.Props.List = obj.Props.List[:n]
		list := obj.Props.List
		for i := range list {
			val := &v.Stack[base+i]
			v.markContained(*val)
			p := &list[i]
			p.Value, p.Key, p.Flags, p.acc = *val, Atom(keys[i].A), PropDefault, 0
		}
		obj.Props.Shape = ic.Shape
	} else {
		// Define each field from its stack slot, then cache the shape when
		// the fields took n distinct keys along the shared tree.
		for i := range keys {
			v.defineLiteral(id, Atom(keys[i].A), &v.Stack[base+i])
		}
		if ic != nil && n < propIndexMin {
			v.fillLiteralIC(ic, obj, n)
		}
	}

	// Put the object in the first slot, writing it in place as pushLiteral does.
	v.Stack = v.Stack[:base+1]
	top := &v.Stack[base]
	*top = Value{}
	top.Kind, top.ref = KindObj, uint32(id)
}

// fillLiteralIC caches obj's shape in ic when obj holds n distinct fields
// under a shared shape of n keys, so the next literal at the site can take
// it without walking the tree. A repeated key or a unique shape leaves ic.
func (v *Vm) fillLiteralIC(ic *ICSlot, obj *Obj, n int) {
	s := obj.Props.Shape
	if s == 0 || int(s) >= len(v.Heap.shapes) || int(v.Heap.shapes[s].keys) != n || len(obj.Props.List) != n {
		return
	}
	*ic = ICSlot{Shape: s, Index: int32(n), Holder: Id(v.Heap.literalTag())}
}

// defineLiteralField pops the top value and defines it as data property key
// on the object literal under it, reading both in place as pushLiteral wrote
// them.
func (v *Vm) defineLiteralField(key Atom) {
	n := len(v.Stack) - 1
	if t := &v.Stack[n-1]; t.Kind == KindObj {
		v.defineLiteral(t.Obj(), key, &v.Stack[n])
	}
	v.Stack = v.Stack[:n]
}

// execObjOp handles object, array, property, element, concatenation, and template ops.
func (v *Vm) execObjOp(f *Frame, op *Op) execStatus {
	switch op.Code {
	case OpNewObject:
		v.pushLiteral(int(op.A))
	case OpNewLiteral:
		n := int(op.A)
		v.newLiteral(f.Func.Code[f.PC:f.PC+n], f.Func.literalIC(op.B))
		f.PC += n
	case OpNewArray:
		n := int(op.A)
		start := len(v.Stack) - n
		arr := v.NewArrayCopy(v.Stack[start:])
		v.Stack = v.Stack[:start]
		v.push(ObjValue(arr))
	case OpArrayPush:
		val := v.pop()
		arr := v.top()
		if arr.Kind == KindObj && v.Heap.Get(arr.Obj()).Kind == ObjArray {
			obj := v.Heap.Get(arr.Obj())
			if len(obj.Items) >= v.caps.arrayLen {
				return v.throwOp(v.RangeError("Invalid array length"))
			}
			v.markContained(val)
			obj.Items = v.Heap.AppendItems(obj.Items, val)
			if v.HeapMeter != nil {
				v.chargeHeap(elementBytes)
			}
		}
	case OpGetProp:
		return v.execGetPropOp(f, op)
	case OpLoadMethod:
		return v.execLoadMethod(f, op)
	case OpLoadMethodLocal:
		v.push(v.Stack[f.Base+2+int(op.C)])
		return v.execLoadMethod(f, op)
	case OpGetPropThis:
		return v.execGetPropThis(f, op)
	case OpGetPropLocal, OpGetLenLocal:
		objVal := v.Stack[f.Base+2+int(op.A)]
		return v.execGetProp(f, objVal, Atom(op.B), int(op.C))
	case OpSetLocalGetProp:
		objVal := v.pop()
		v.Stack[f.Base+2+int(op.A)] = objVal
		return v.execGetProp(f, objVal, Atom(op.B), int(op.C))
	case OpSetProp:
		val := v.pop()
		return v.execSetProp(f, v.pop(), val, op)
	case OpSetPropThis:
		return v.execSetPropThis(f, op)
	case OpDelProp:
		objVal := v.pop()
		if objVal.Kind != KindObj {
			return v.throwOp(v.deletePrimitive(objVal, Atom(op.A)))
		}
		r := v.deleteObjProp(objVal.Obj(), Atom(op.A))
		if r.IsErr {
			return v.throwOp(r.Err)
		}
		v.push(r.Value)
	case OpGetElem:
		key := v.pop()
		objVal := v.pop()
		return v.execGetElem(objVal, key)
	case OpGetElemConcat:
		return v.execGetElemConcat(f.Base+2, op)
	case OpSetElem, OpSetElemDrop:
		val := v.pop()
		key := v.pop()
		objVal := v.pop()
		if errVal, status := v.execSetElem(objVal, key, val); status != execContinue {
			return v.throwOp(errVal)
		}
		if op.Code == OpSetElem {
			v.push(val)
		}
	case OpDelElem:
		// The key converts first, whatever the base; a namespace path takes
		// only string names.
		key := v.pop()
		objVal := v.pop()
		if key.Kind != KindStr && v.IsNamespace(objVal) {
			return v.throwOp(v.namespaceKeyError(objVal.Obj()))
		}
		a, errVal := v.propKey(key)
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		if objVal.Kind != KindObj {
			return v.throwOp(v.deletePrimitive(objVal, a))
		}
		r := v.deleteObjProp(objVal.Obj(), a)
		if r.IsErr {
			return v.throwOp(r.Err)
		}
		v.push(r.Value)
	case OpDefineField:
		v.defineLiteralField(Atom(op.A))
	case OpDefineMethod:
		if op.Flags&MethodClass != 0 {
			if errVal, ok := v.defineClassMethod(Atom(op.A), op.Flags); !ok {
				return v.throwOp(errVal)
			}
			break
		}
		// An object literal's method is an ordinary property whose home is
		// the object.
		val := v.pop()
		objVal := v.top()
		if objVal.Kind == KindObj {
			if val.Kind == KindObj {
				if cl := v.Heap.Get(val.Obj()).Closure(); cl != nil {
					cl.Home = objVal.Obj()
				}
			}
			v.DefineLiteral(objVal.Obj(), Atom(op.A), val)
		}
	case OpDefineElem:
		val := v.pop()
		key := v.pop()
		objVal := v.top()
		if objVal.Kind != KindObj {
			errVal, _ := v.execSetElem(objVal, key, val)
			return v.throwOp(errVal)
		}
		a, thrown := v.propKey(key)
		if thrown != nil {
			return v.throwOp(*thrown)
		}
		v.DefineLiteral(objVal.Obj(), a, val)
	case OpConcat:
		// Join the parts' texts into one new string; a template's parts are
		// already strings, so no part takes a table slot of its own.
		start := len(v.Stack) - int(op.A)
		joined, errVal := v.concatParts(v.Stack[start:])
		if errVal != nil {
			return v.throwOp(*errVal)
		}
		v.Stack = v.Stack[:start]
		v.push(joined)
	case OpTemplate:
		v.push(v.templateObject(int(op.A)))
	}
	return execContinue
}

// execGetPropThis runs OpGetPropThis: it reads property A of the this binding
// through inline cache slot B, as OpThis then OpGetProp would.
func (v *Vm) execGetPropThis(f *Frame, op *Op) execStatus {
	// A derived constructor's this is uninitialized until super() binds it.
	this := v.Stack[f.Base+1]
	if this.Kind == KindUninit {
		return v.throwOp(v.ReferenceError(thisBeforeSuper))
	}
	return v.execGetProp(f, this, Atom(op.A), int(op.B))
}

// execSetPropThis runs OpSetPropThis: it writes the top to property A of the
// this binding, as OpThis then OpSetProp would after the value.
func (v *Vm) execSetPropThis(f *Frame, op *Op) execStatus {
	// A derived constructor's this is uninitialized until super() binds it.
	this := v.Stack[f.Base+1]
	if this.Kind == KindUninit {
		return v.throwOp(v.ReferenceError(thisBeforeSuper))
	}
	return v.execSetProp(f, this, v.pop(), op)
}

// execSetProp runs a static member write objVal.A = val through inline cache
// slot op.B, pushing val unless op.C is 1.
//
// An own cache entry that still names a writable data property of an
// unfrozen ordinary object is the whole of setProp's work for that write:
// no promise, typed array, array or function rule applies to an ordinary
// object, and an own data property answers before any inherited accessor.
// The circularity check runs as checkAssignment's would, without its
// accessor exemption, which an own data property never takes.
func (v *Vm) execSetProp(f *Frame, objVal, val Value, op *Op) execStatus {
	// A primitive writes only through an inherited setter; an ordinary object
	// tries its own entry.
	key, icIdx := Atom(op.A), int(op.B)
	if objVal.Kind != KindObj {
		if r := v.primitiveWrite(objVal, key, val); r.IsErr {
			return v.throwOp(r.Err)
		}
		if op.C == 0 {
			v.push(val)
		}
		return execContinue
	}
	obj := v.Heap.Get(objVal.Obj())
	if obj.Kind == ObjOrdinary && !obj.Props.shared && atomic.LoadUint32(&v.Heap.cloned) == 0 && obj.Flags&(FlagFrozen|FlagProtector) == 0 && icIdx < len(f.Func.ICSlots) {
		if p := ownICHit(&f.Func.ICSlots[icIdx], obj, key); p != nil && p.Flags&PropWritable != 0 {
			if val.Kind == KindObj {
				if e := v.rejectCircular(objVal.Obj(), val, "Object assignment result"); e != nil {
					return v.throwOp(*e)
				}
				v.Heap.Get(val.Obj()).Contained = true
			}
			p.Value = val
			if op.C == 0 {
				v.push(val)
			}
			return execContinue
		}
	}

	// A prototype entry naming an inherited closure setter runs it in the
	// loop; own entries never reach this check.
	if obj.Kind == ObjOrdinary && icIdx < len(f.Func.ICSlots) && f.Func.ICSlots[icIdx].Proto {
		if s, ok := v.icSetter(&f.Func.ICSlots[icIdx], obj, key); ok {
			return v.pushSetterFrame(s, objVal, val, op.C == 0)
		}
	}

	// The general write, then an own entry for the next one when the write
	// left key as a writable data property of an ordinary object.
	if e := v.checkAssignment(objVal.Obj(), key, val); e != nil {
		return v.throwOp(*e)
	}
	if r := v.setProp(objVal.Obj(), key, val); r.IsErr {
		return v.throwOp(r.Err)
	}
	if obj = v.Heap.Get(objVal.Obj()); obj.Kind == ObjOrdinary && obj.Props.Shape != 0 && icIdx < len(f.Func.ICSlots) {
		if i := obj.Props.Find(key); i >= 0 {
			if p := &obj.Props.List[i]; isCachableData(p) && p.Flags&PropWritable != 0 {
				f.Func.ICSlots[icIdx] = ICSlot{Shape: obj.Props.Shape, Index: int32(i)}
			}
		} else {
			// The write went to the chain, an inherited setter when the
			// direct prototype holds one; icSetter takes only such entries.
			v.fillProtoIC(&f.Func.ICSlots[icIdx], objVal.Obj(), key)
		}
	} else if obj.Kind == ObjOrdinary && len(obj.Props.List) == 0 && icIdx < len(f.Func.ICSlots) {
		v.fillProtoIC(&f.Func.ICSlots[icIdx], objVal.Obj(), key)
	}
	if op.C == 0 {
		v.push(val)
	}
	return execContinue
}

// pushLocalElem answers OpGetElemLocalOff op when local B holds a number
// and local A an array or string arrayElem reads at that number plus Imm,
// pushing the element, and reports whether it did; any other operands take
// the generic read, which converts the key and walks the receiver.
func (v *Vm) pushLocalElem(base int, op *Op) bool {
	// Only a number index adds its offset without a conversion.
	idx := &v.Stack[base+int(op.B)]
	if idx.Kind != KindNum {
		return false
	}

	// Push a present element; a hole or any other receiver declines.
	p := v.arrayElem(&v.Stack[base+int(op.A)], idx.Num+float64(op.Imm))
	if p == nil {
		return false
	}
	v.Stack = append(v.Stack, *p)
	return true
}

// pushDenseLen pushes the length of o when it is a dense array or a string
// already measured, as runHotOps and propLeaf read them, and reports whether
// it did; the own inline cache answers only ordinary objects. It is not
// inlined: runFrames sits at the big function size, past which its own
// helpers stop inlining.
//
//go:noinline
func (v *Vm) pushDenseLen(o *Value) bool {
	// A measured string answers from its entry; nothing on
	// String.prototype shadows its own length.
	if o.Kind == KindStr {
		n, ok := v.Atoms.knownUnits(o.Str())
		if ok {
			v.pushNum(float64(n))
		}
		return ok
	}

	// Only an array without a hidden length property counts its items.
	if o.Kind != KindObj {
		return false
	}
	obj := v.Heap.Get(o.Obj())
	if obj.Kind != ObjArray || obj.Flags&FlagSparse != 0 {
		return false
	}

	// Its length is the item count.
	v.pushNum(float64(len(obj.Items)))
	return true
}

// execLoadMethod runs OpLoadMethod: it reads method A of the top through
// inline cache slot B and leaves [method, receiver].
func (v *Vm) execLoadMethod(f *Frame, op *Op) execStatus {
	// execGetProp reads synchronously and pushes the method above the
	// receiver; the swap puts the receiver on top for the call.
	st := v.readProp(f, v.top(), Atom(op.A), int(op.B), false)
	if st == execContinue {
		n := len(v.Stack)
		v.Stack[n-1], v.Stack[n-2] = v.Stack[n-2], v.Stack[n-1]
	}
	return st
}

// execGetPropOp runs OpGetProp after its own inline cache missed: an update's
// read (GetPropUpdate) checks a primitive base as written first.
func (v *Vm) execGetPropOp(f *Frame, op *Op) execStatus {
	o := v.pop()
	if op.Flags&GetPropUpdate != 0 {
		if e := v.updateBase(o, Atom(op.A)); e != nil {
			return v.throwOp(*e)
		}
	}
	return v.execGetProp(f, o, Atom(op.A), int(op.B))
}

// updateBase checks base o of a member key an assignment or update reads and
// then writes, before the read: a primitive fails unless a setter on its
// chain takes key. An object, and a nullish base, which the read refuses, are
// left to the read.
func (v *Vm) updateBase(o Value, key Atom) *Value {
	if o.Kind == KindObj || o.IsNullish() || o.Kind == KindUninit {
		return nil
	}
	return v.primitiveWritable(o, key)
}

// execGetProp reads property key from objVal, using an inline cache slot when
// available. An inherited getter the cache names may run as a frame of the
// running loop, which pushes its result when it returns.
func (v *Vm) execGetProp(f *Frame, objVal Value, key Atom, icIdx int) execStatus {
	return v.readProp(f, objVal, key, icIdx, true)
}

// readProp is execGetProp; without frames it runs every getter to completion
// before returning, for a caller that uses the result itself.
func (v *Vm) readProp(f *Frame, objVal Value, key Atom, icIdx int, frames bool) execStatus {
	// Nullish receivers throw; other primitives read string length or their
	// realm prototype with the primitive as the getter's receiver.
	if objVal.Kind == KindUndef || objVal.Kind == KindNull {
		return v.throwOp(v.nullishRead(objVal, v.atomText(key)))
	}
	if objVal.Kind != KindObj {
		st := v.execGetPrimitive(objVal, key)
		if st == execContinue && uint(icIdx) < uint(len(f.Func.ICSlots)) {
			v.fillPrimIC(&f.Func.ICSlots[icIdx], objVal, key)
		}
		return st
	}

	// An ordinary object or a function answers first from an own inline
	// cache entry, the common record, instance and static member read. Its
	// own list never holds a virtual length, so the checks below cannot
	// disagree with a hit.
	obj := v.Heap.Get(objVal.Obj())
	if ownICKind(obj.Kind) && icIdx >= 0 && icIdx < len(f.Func.ICSlots) {
		if p := ownICHit(&f.Func.ICSlots[icIdx], obj, key); p != nil {
			v.push(p.Value)
			return execContinue
		}
	}

	// Fast array and typed-array length and monomorphic inline cache check.
	if obj.Kind == ObjArray && key == v.Names.Length {
		v.push(NumValue(float64(v.arrayLen(obj))))
		return execContinue
	}
	if b := typedView(obj); b != nil && key == v.Names.Length {
		v.push(NumValue(float64(b.Len)))
		return execContinue
	}
	if p := v.argumentsLength(obj, key); p != nil {
		v.push(p.Value)
		return execContinue
	}
	if icIdx >= 0 && icIdx < len(f.Func.ICSlots) {
		ic := &f.Func.ICSlots[icIdx]
		if p := v.icHit(ic, obj, key); p != nil {
			v.push(p.Value)
			return execContinue
		}
		if frames && ic.Proto {
			if p := v.protoICProp(ic, obj, key); p != nil && p.IsAccessor() {
				if g, ok := callableHalf(v.Heap.Getter(p)); ok {
					goObj := v.Heap.Get(g.Obj())
					if goObj.Kind == ObjClosure {
						if proto := goObj.Closure().Proto; !proto.IsAsync && !proto.IsGen && !proto.IsCtor {
							return v.pushGetterFrame(g.Obj(), objVal)
						}
					} else if goObj.Kind == ObjNative && goObj.Flags&(FlagCompanion|FlagRestricted) == 0 && (!v.gc.host || v.nativeDepth != 0) {
						if nd := goObj.Native(); nd.Fast != nil {
							if nd.Fast(v, objVal, nil, &v.fastOut) {
								v.push(v.fastOut)
								return execContinue
							}
						}
					}
				}
			}
		}
		// An own property answers first on ordinary objects and functions,
		// before a function's virtual name and length.
		if (obj.Kind == ObjOrdinary || obj.Kind == ObjClosure || obj.Kind == ObjNative) && obj.Props.Shape != 0 {
			for i := range obj.Props.List {
				if obj.Props.List[i].Key == key && isCachableData(&obj.Props.List[i]) {
					*ic = ICSlot{Shape: obj.Props.Shape, Index: int32(i)}
					v.push(obj.Props.List[i].Value)
					return execContinue
				}
			}
		}
	}

	// Read through the prototype chain, then cache a direct prototype hit.
	r := v.memberRead(objVal.Obj(), key)
	if r.IsErr {
		return v.throwOp(r.Err)
	}
	if icIdx >= 0 && icIdx < len(f.Func.ICSlots) {
		v.fillProtoIC(&f.Func.ICSlots[icIdx], objVal.Obj(), key)
	}
	v.push(r.Value)
	return execContinue
}

// ownPropIC answers a read of key on the ordinary object or function in
// objVal from f's own inline cache entry icIdx, or returns nil for
// execGetProp to decide. It is a small leaf so runFrames can try it before
// execGetProp.
func (v *Vm) ownPropIC(f *Frame, objVal *Value, key Atom, icIdx int) *Prop {
	if objVal.Kind != KindObj || uint(icIdx) >= uint(len(f.Func.ICSlots)) {
		return nil
	}
	obj := v.Heap.Get(objVal.Obj())
	if !ownICKind(obj.Kind) {
		return nil
	}
	return ownICHit(&f.Func.ICSlots[icIdx], obj, key)
}

// arrayLength answers a read of key on the dense array in objVal when key is
// length, or reports false for execGetProp to decide. readProp answers the
// same read the same way; a sparse array keeps its length as a property.
func (v *Vm) arrayLength(objVal *Value, key Atom) (float64, bool) {
	if objVal.Kind != KindObj || key != v.Names.Length {
		return 0, false
	}
	obj := v.Heap.Get(objVal.Obj())
	if obj.Kind != ObjArray || obj.Flags&FlagSparse != 0 {
		return 0, false
	}
	return float64(len(obj.Items)), true
}

// propLeaf answers a read of key on objVal from f's own inline cache entry
// icIdx, a dense array's length or a string's already measured length, or
// returns an Uninit value for runFrames to decide. An ordinary object's
// other reads go to ordinaryRead. No answer calls out. A string's own length
// is not configurable, so nothing on String.prototype shadows it; the array
// checks go first, as the commoner read.
//
//go:noinline
func (v *Vm) propLeaf(f *Frame, objVal *Value, key Atom, icIdx int) Value {
	// The own entry, an array's length and a string's length answer first.
	if p := v.ownPropIC(f, objVal, key, icIdx); p != nil {
		return p.Value
	}
	if n, ok := v.arrayLength(objVal, key); ok {
		return Value{Kind: KindNum, Num: n}
	}
	if objVal.Kind == KindStr && key == v.Names.Length {
		if n, ok := v.Atoms.knownUnits(objVal.Str()); ok {
			return Value{Kind: KindNum, Num: float64(n)}
		}
	}

	// Any other object read tries the prototype entry and the chain.
	if objVal.Kind == KindObj {
		return v.ordinaryRead(f, objVal.Obj(), key, icIdx)
	}
	return Value{Kind: KindUninit}
}

// ordinaryRead answers a read of key on the ordinary object id that its own
// inline cache entry missed: from the slot's prototype entry, from an own
// plain data property, which refills the own entry as readProp's scan does,
// or as undefined when no object on a chain of ordinary objects holds key.
// getProp reads such a chain the same way, level by level through
// Props.Get, and memberRead adds only a promise's missing member, so no
// answer here differs from readProp's. An inherited property, any other
// kind on the chain, an accessor or a pending stack returns an Uninit value
// for readProp, which also fills the prototype entry. An absent key fills
// no entry, so before this leaf every such read left runHotOps; a
// polymorphic optional read such as o.a?.b now stays there when one
// receiver lacks the key.
//
//go:noinline
func (v *Vm) ordinaryRead(f *Frame, id Id, key Atom, icIdx int) Value {
	// A live prototype entry answers first, as in readProp.
	obj := v.Heap.Get(id)
	if obj.Kind != ObjOrdinary || uint(icIdx) >= uint(len(f.Func.ICSlots)) {
		return Value{Kind: KindUninit}
	}
	ic := &f.Func.ICSlots[icIdx]
	if p := v.icHit(ic, obj, key); p != nil {
		return p.Value
	}

	// An own plain data property answers and refills the own entry.
	if i := obj.Props.Find(key); i >= 0 {
		p := &obj.Props.List[i]
		if !isCachableData(p) {
			return Value{Kind: KindUninit}
		}
		if obj.Props.Shape != 0 {
			*ic = ICSlot{Shape: obj.Props.Shape, Index: int32(i)}
		}
		return p.Value
	}

	// Walk the rest of the chain while every object is ordinary; an
	// inherited property goes to readProp, and an absent key reads
	// undefined.
	for cur := obj.Proto; cur != NoID; cur = obj.Proto {
		if int(cur) >= v.Heap.Len() {
			return Value{Kind: KindUninit}
		}
		obj = v.Heap.Get(cur)
		if obj.Kind != ObjOrdinary || obj.Props.Find(key) >= 0 {
			return Value{Kind: KindUninit}
		}
	}
	return Value{Kind: KindUndef}
}

// keyLeaf answers a read of string key on the ordinary object in objVal from
// the object's own data property, or returns nil for execGetElem to decide.
// It finds the atom of the key's flat text through Strings.keyAtom, which
// allocates nothing: a name never interned is no property's key. An ordinary object
// keeps index keys among its properties too, and a symbol's atom is never
// interned by text, so the lookup answers exactly as propKey and getProp
// would. No answer calls out.
//
//go:noinline
func (v *Vm) keyLeaf(objVal, key *Value) *Value {
	// Only an ordinary object and a string key qualify.
	if objVal.Kind != KindObj || key.Kind != KindStr {
		return nil
	}
	obj := v.Heap.Get(objVal.Obj())
	if obj.Kind != ObjOrdinary {
		return nil
	}

	// Find the atom of the key's text.
	a, ok := v.Atoms.keyAtom(key.Str())
	if !ok {
		return nil
	}

	// Read the own data property the atom names. A for in reads its keys in list order, so the position after the last
	// one found is tried before the full lookup.
	pt := &obj.Props
	i := int(v.keyAt)
	if i >= len(pt.List) || pt.List[i].Key != a {
		if i = pt.Find(a); i < 0 {
			return nil
		}
	}
	v.keyAt = int32(i + 1)
	p := &pt.List[i]
	if !isCachableData(p) {
		return nil
	}
	return &p.Value
}

// keyKept reports whether writeKey returns computed key k of base o unchanged
// with nothing to check: a number or string key of an object that is neither
// a namespace, which refuses other keys, nor a promise, which checks the
// member. runHot skips OpWriteKey then and leaves any other pair to it.
func (v *Vm) keyKept(o, k *Value) bool {
	if o.Kind != KindObj || (k.Kind != KindNum && k.Kind != KindStr) {
		return false
	}
	kind := v.Heap.Get(o.Obj()).Kind
	return kind != ObjNamespace && kind != ObjPromise
}

// elemWriteLeaf writes non-object val over the in range element key of the
// unrestricted dense array in objVal and reports true, as execSetElem's
// element fast path writes it, or reports false for execSetElem to decide.
// A non-object value needs neither the circularity check nor the Contained
// mark, and an in range write neither grows the array nor reads the chain.
// A number written to a typed array goes on to typedPut, so the hot loop
// makes one call per element write: a second call there for the typed
// write cost zq_typed 3.2 percent in cycles, more than the stack frame the
// typedPut call gives this leaf.
//
//go:noinline
func (v *Vm) elemWriteLeaf(objVal *Value, key float64, val *Value) bool {
	// Only an unrestricted array takes the write.
	if objVal.Kind != KindObj || val.Kind == KindObj {
		return false
	}
	obj := v.Heap.Get(objVal.Obj())
	if obj.Kind != ObjArray || obj.Flags&(FlagFrozen|FlagNonExtensible|FlagSparse) != 0 {
		// A typed array takes only a number here.
		return obj.Kind == ObjBytes && val.Kind == KindNum && v.typedPut(obj, key, val.Num)
	}

	// Write an in range slot, a hole included, as execSetElem does.
	idx, ok := FastIndex(key)
	if !ok || idx >= len(obj.Items) {
		return false
	}
	copyWords(&obj.Items[idx], val)
	return true
}

// dropExtraArgs removes the argc-params arguments past a callee's params
// from the stack window at args, returning a copy of them for the frame
// unless the callee never reads them (NoExtra). The compiler still
// inlines it, but it counts runFrames's size before inlining, so keeping
// this rare path in a helper holds runFrames under the big function size.
func (v *Vm) dropExtraArgs(proto *FuncProto, args, params, argc int) []Value {
	var extra []Value
	if !proto.NoExtra {
		extra = append(v.Heap.literalItems(argc-params), v.Stack[args+params:args+argc]...)
	}
	v.Stack = v.Stack[:args+params]
	return extra
}

// elemLeaf runs an OpWriteKey, OpSetElem, OpSetElemDrop or OpIn on the
// stack top when keyKept or a dense array answers it, as runHot does, and
// reports whether it did; the caller sends anything else to execOp. An
// OpWriteKey answered here leaves the stack as it is. An in test with an
// array index key on an array is answered by inArrayIndex, which converts
// no number to an atom; any other goes to execOp. An OpPrivate goes to
// privateLeaf, since runFrames has no room for a call of its own. It is not
// inlined: runFrames
// sits at the big function size, past which its own helpers stop
// inlining.
//
//go:noinline
func (v *Vm) elemLeaf(f *Frame, op *Op) bool {
	// A private member or globalThis read has its own operands.
	code := op.Code
	if code == OpPrivate {
		return v.privateLeaf(f, op)
	}
	if code == OpGetGlobal {
		if p := v.globalReadLeaf(int(op.A)); p != nil {
			v.push(*p)
			return true
		}
		return false
	}

	// A kept key is already the property key the write needs.
	n := len(v.Stack)
	if code == OpWriteKey {
		return v.keyKept(&v.Stack[n-2], &v.Stack[n-1])
	}

	// An in test leaves true in place of its key and receiver.
	if code == OpIn {
		k, o := &v.Stack[n-2], &v.Stack[n-1]
		if o.Kind != KindObj {
			return false
		}
		has, ok := v.inArrayIndex(*k, o.Obj())
		if !ok {
			return false
		}
		*k = Value{Kind: KindBool, Bool: has}
		v.Stack = v.Stack[:n-1]
		return true
	}

	// A write leaves its value in place of the receiver and key, or drops
	// all three.
	if k := &v.Stack[n-2]; k.Kind != KindNum || !v.elemWriteLeaf(&v.Stack[n-3], k.Num, &v.Stack[n-1]) {
		return false
	}
	if code == OpSetElem {
		copyWords(&v.Stack[n-3], &v.Stack[n-1])
		v.Stack = v.Stack[:n-2]
		return true
	}
	v.Stack = v.Stack[:n-3]
	return true
}

// ownWriteIC answers a write of key to the object in objVal from f's inline
// cache entry icIdx: the own writable data property of an unfrozen ordinary
// object, or nil for execSetProp to decide. Freezing leaves the properties'
// writable flags alone, so the object's flag is checked as execSetProp
// checks it, and a prototype holding a protector slot (FlagProtector) takes
// the general write, which reaches guard. The caller writes only a
// non-object value, which needs neither the circularity check nor the
// Contained mark.
func (v *Vm) ownWriteIC(f *Frame, objVal *Value, key Atom, icIdx int) *Prop {
	// Only an object with a cache entry can hit.
	if objVal.Kind != KindObj || uint(icIdx) >= uint(len(f.Func.ICSlots)) {
		return nil
	}

	// An unfrozen ordinary object's own writable data entry takes the write.
	obj := v.Heap.Get(objVal.Obj())
	if obj.Kind != ObjOrdinary || obj.Props.shared || atomic.LoadUint32(&v.Heap.cloned) != 0 || obj.Flags&(FlagFrozen|FlagProtector) != 0 {
		return nil
	}
	if p := ownICHit(&f.Func.ICSlots[icIdx], obj, key); p != nil && p.Flags&PropWritable != 0 {
		return p
	}
	return nil
}

// methodIC answers a method load of key on the object or primitive in objVal
// from f's inline cache entry icIdx, own or prototype, or returns nil for
// execLoadMethod to decide. execGetProp answers only an array's or a typed
// view's length before this same cache check, so every other object key
// gets the answer execGetProp would give.
func (v *Vm) methodIC(f *Frame, objVal *Value, key Atom, icIdx int) *Prop {
	// A string's length is its own, and only a site with a slot can hit.
	if key == v.Names.Length || uint(icIdx) >= uint(len(f.Func.ICSlots)) {
		return nil
	}

	// A primitive, such as the string in s.trim(), reads its realm
	// prototype's entry.
	ic := &f.Func.ICSlots[icIdx]
	if objVal.Kind != KindObj {
		return v.primICHit(ic, objVal, key)
	}

	// An own entry, such as String.fromCharCode on its constructor, answers
	// through the inlined ownICHit; only a prototype entry calls icHit.
	obj := v.Heap.Get(objVal.Obj())
	if !ic.Proto {
		return ownICHit(ic, obj, key)
	}
	return v.icHit(ic, obj, key)
}

// arrayElem returns the element of the array in objVal at index key, the one
// unit string of an all ASCII string's code unit there or the numeric element
// of a typed array, or nil when objVal is none of these, key is not an
// in-range integer index or the slot is a hole, for execGetElem to decide;
// an arguments object's present item answers the same way.
// runFrames tries it before the full element read; it matches execGetElem's
// own array, string and typed array paths. A string's result points into
// v.CharVals and a typed element's into v.elemRead, which callers copy and
// never write.
//
//go:noinline
func (v *Vm) arrayElem(objVal *Value, key float64) *Value {
	// A flat ASCII string answers from the shared one unit strings.
	if objVal.Kind == KindStr {
		if c, ok := v.Atoms.asciiByte(objVal.Str(), key); ok {
			return &v.CharVals[c]
		}
		return nil
	}

	// Otherwise only an array, arguments or typed array object answers.
	if objVal.Kind != KindObj {
		return nil
	}

	// A typed array decodes its numeric element into v.elemRead through
	// typedElemLeaf, so runFrames reads it through the call it already
	// makes: a second call there grew runFrames and cost record_reads 2 to
	// 7 percent in cycles through code layout alone.
	obj := v.Heap.Get(objVal.Obj())
	if obj.Kind != ObjArray && obj.Kind != ObjArguments {
		p := &v.elemRead
		*p = *objVal
		if !v.typedElemLeaf(p, key) {
			return nil
		}
		return p
	}

	// Read an in-range, present element; a hole reads through the chain.
	// An arguments object's present item shadows any property, as
	// getProp orders them, so its items answer like an array's.
	idx, ok := FastIndex(key)
	if !ok || idx >= len(obj.Items) {
		return nil
	}
	if p := &obj.Items[idx]; p.Kind != KindUninit {
		return p
	}
	return nil
}

// ownICKind reports whether an object of kind k answers a read from an own
// inline cache entry before any other check: an ordinary object keeps every
// own key in its list, and a function's listed key shadows its virtual name
// and length, as readProp's fill orders them. An array's and a typed array's
// virtual length must be read first, so they are left out.
func ownICKind(k ObjKind) bool {
	return k == ObjOrdinary || k == ObjClosure || k == ObjNative
}

// ownICHit returns the property ic's own entry names on obj while obj keeps
// the shape the entry was filled for, or nil. It is small enough to inline.
func ownICHit(ic *ICSlot, obj *Obj, key Atom) *Prop {
	if ic.Proto || ic.Shape == 0 || ic.Shape != obj.Props.Shape || uint(ic.Index) >= uint(len(obj.Props.List)) {
		return nil
	}
	if p := &obj.Props.List[ic.Index]; p.Key == key && isCachableData(p) {
		return p
	}
	return nil
}

// icHit answers a read of key on obj from ic when the slot's own shape entry
// or its direct prototype entry still holds, returning the property or nil.
// A pointer comes back in a register where a Value would go through memory.
func (v *Vm) icHit(ic *ICSlot, obj *Obj, key Atom) *Prop {
	// An own entry holds while obj keeps the shape it was filled for.
	if !ic.Proto {
		if ic.Shape != 0 && ic.Shape == obj.Props.Shape && int(ic.Index) < len(obj.Props.List) {
			if p := &obj.Props.List[ic.Index]; p.Key == key && isCachableData(p) {
				return p
			}
		}
		return nil
	}

	// A prototype entry holds while obj still inherits from Holder and its
	// shape, or its empty property list, rules out an own key; a function's
	// virtual name is an own key no list shows. protoICProp states the same
	// check for accessors; this copy keeps the method load hit free of a
	// call.
	if obj.Proto != ic.Holder && !v.midHolds(ic, obj.Proto) {
		return nil
	}
	fn := obj.Kind == ObjClosure || obj.Kind == ObjNative
	if fn && key == v.Names.Name {
		return nil
	}
	byShape := ic.Shape != 0 && ic.Shape == obj.Props.Shape && (obj.Kind == ObjOrdinary || fn)
	if byShape || (ic.Shape == 0 && len(obj.Props.List) == 0) {
		if h := v.Heap.Get(ic.Holder); int(ic.Index) < len(h.Props.List) {
			if p := &h.Props.List[ic.Index]; p.Key == key && isCachableData(p) {
				return p
			}
		}
	}
	return nil
}

// midHolds reports whether an object whose prototype is proto still reads
// ic's key from ic.Holder one step further: proto keeps the shape that lacked
// the key, and inherits from Holder.
func (v *Vm) midHolds(ic *ICSlot, proto Id) bool {
	if ic.Mid == 0 || proto == NoID {
		return false
	}
	mid := v.Heap.Get(proto)
	return mid.Props.Shape == ic.Mid && mid.Proto == ic.Holder && mid.Kind == ObjOrdinary
}

// protoICProp returns the holder's property for key that ic's prototype
// entry names, data or accessor, while the entry holds for obj: obj still
// inherits from Holder and its shape, or its empty property list, rules out
// an own key, and key is not a function's virtual name.
func (v *Vm) protoICProp(ic *ICSlot, obj *Obj, key Atom) *Prop {
	// The entry must name obj's prototype and a key obj cannot hold itself.
	if !ic.Proto || obj.Proto != ic.Holder && !v.midHolds(ic, obj.Proto) {
		return nil
	}
	fn := obj.Kind == ObjClosure || obj.Kind == ObjNative
	if fn && key == v.Names.Name {
		return nil
	}
	byShape := ic.Shape != 0 && ic.Shape == obj.Props.Shape && (obj.Kind == ObjOrdinary || fn)
	if byShape || (ic.Shape == 0 && len(obj.Props.List) == 0) {
		if h := v.Heap.Get(ic.Holder); int(ic.Index) < len(h.Props.List) {
			if p := &h.Props.List[ic.Index]; p.Key == key {
				return p
			}
		}
	}
	return nil
}

// icGetter returns the getter of the inherited accessor ic names for obj,
// when it is a closure a plain frame runs.
func (v *Vm) icGetter(ic *ICSlot, obj *Obj, key Atom) (Id, bool) {
	// The entry must still name an accessor with a callable closure getter.
	p := v.protoICProp(ic, obj, key)
	if p == nil || !p.IsAccessor() {
		return NoID, false
	}
	g, ok := callableHalf(v.Heap.Getter(p))
	if !ok {
		return NoID, false
	}
	return v.plainClosure(g.Obj())
}

// icSetter returns the setter of the inherited accessor ic names for the
// ordinary object obj, when it is a closure a plain frame runs. setProp would
// reach the same accessor: obj has no own key, so neither its frozen flag nor
// its extensibility applies, and an accessor on the chain exempts the write
// from the circular check.
func (v *Vm) icSetter(ic *ICSlot, obj *Obj, key Atom) (Id, bool) {
	// The entry must still name an accessor with a callable closure setter.
	p := v.protoICProp(ic, obj, key)
	if p == nil || !p.IsAccessor() {
		return NoID, false
	}
	s, ok := callableHalf(v.Heap.Setter(p))
	if !ok {
		return NoID, false
	}
	return v.plainClosure(s.Obj())
}

// plainClosure returns id when it is a closure a plain frame runs: not async,
// a generator or a class constructor.
func (v *Vm) plainClosure(id Id) (Id, bool) {
	obj := v.Heap.Get(id)
	if obj.Kind != ObjClosure {
		return NoID, false
	}
	if proto := obj.Closure().Proto; proto.IsAsync || proto.IsGen || proto.IsCtor {
		return NoID, false
	}
	return id, true
}

// pushSetterFrame runs setter s on receiver with val as a frame of the
// running loop, as accessorWrite's Call would run it to completion. When the
// assignment's value is kept, val goes below the frame, and the frame's
// FrameKindSetter tag drops the setter's return, leaving val as the result.
func (v *Vm) pushSetterFrame(s Id, receiver, val Value, keep bool) execStatus {
	// A setter that only stores its argument on this stores it here, after
	// charging the call as its frame would; a refused call throws at the
	// write and leaves it undone.
	if p := v.thisSetterTarget(s, &receiver, &val); p != nil {
		if thrown, failed := v.chargeFramelessCall(); failed {
			return v.throwOp(thrown)
		}
		copyWords(&p.Value, &val)
		if keep {
			v.push(val)
		}
		return execContinue
	}

	// Record val as held and keep it below the frame if asked.
	v.markContained(val)
	base := len(v.Stack)
	if keep {
		v.push(val)
	}

	// Lay out [setter, receiver, val]; a refused frame throws at the write.
	fpos := len(v.Stack)
	v.push(ObjValue(s))
	v.push(receiver)
	v.push(val)
	if thrown, failed := v.pushClosureFrame(s, fpos, 1, false, false); failed {
		v.Stack = v.Stack[:base]
		return v.throwOp(thrown)
	}
	v.Frames[len(v.Frames)-1].Kind.Tag = FrameKindSetter
	return execContinue
}

// pushGetterFrame calls getter g on receiver as a frame of the running loop,
// as getProp's Call would run it to completion: the same frame, step and
// depth limit, and the getter's result lands where the read's would.
func (v *Vm) pushGetterFrame(g Id, receiver Value) execStatus {
	// A getter that only reads a property of this answers here, after
	// charging the call as its frame would.
	if p := v.thisGetterHit(g, &receiver); p != nil {
		if thrown, failed := v.chargeFramelessCall(); failed {
			return v.throwOp(thrown)
		}
		v.push(p.Value)
		return execContinue
	}

	// Lay out the call as [getter, receiver] with no arguments, then push
	// its frame; a refused frame throws at the read.
	fpos := len(v.Stack)
	v.push(ObjValue(g))
	v.push(receiver)
	if thrown, failed := v.pushClosureFrame(g, fpos, 0, false, false); failed {
		v.Stack = v.Stack[:fpos]
		return v.throwOp(thrown)
	}
	return execContinue
}

// thisGetterHit answers a call of getter g on receiver without a frame
// when g's body is return this.k (bodyThisGetter) and that instruction's
// own cache entry names receiver's own data property k: running the frame
// would read the same entry and return its value, calling nothing and
// unable to throw. It returns nil for the frame to run otherwise, and that
// run fills the entry. An arrow is never classified, since its this is not
// the receiver; the compiler emits OpGetPropThis in an arrow only at
// script level, where this is undefined and the entry never fills, so the
// rule is guarded twice. g is a plain closure (plainClosure).
func (v *Vm) thisGetterHit(g Id, receiver *Value) *Prop {
	// Take only a body classified as return this.k.
	proto := v.Heap.Get(g).Closure().Proto
	if proto.Body != bodyThisGetter {
		return nil
	}
	code := proto.Code

	// Read the receiver through the instruction's cache entry, as
	// ownPropIC does for the frame.
	ic := int(code[0].B)
	if receiver.Kind != KindObj || uint(ic) >= uint(len(proto.ICSlots)) {
		return nil
	}
	obj := v.Heap.Get(receiver.Obj())
	if !ownICKind(obj.Kind) {
		return nil
	}
	return ownICHit(&proto.ICSlots[ic], obj, Atom(code[0].A))
}

// thisSetterTarget returns the property a call of setter s on receiver
// with val would write, for the caller to write without a frame, when s's
// body is this.k = v for its first parameter v (bodyThisSetter). It
// answers only where OpSetPropThis's own fast path would write
// (ownWriteIC): a value that is not an object, so no circularity check or
// containment applies, into the writable own data property k of an
// unfrozen ordinary receiver that the instruction's cache entry names. It
// returns nil for the frame to run otherwise. The frame's result is
// dropped either way.
func (v *Vm) thisSetterTarget(s Id, receiver, val *Value) *Prop {
	// Take only a body classified as this.k = v, with a value that is not
	// an object.
	proto := v.Heap.Get(s).Closure().Proto
	if proto.Body != bodyThisSetter || val.Kind == KindObj {
		return nil
	}
	code := proto.Code

	// Find the write through the instruction's cache entry, as ownWriteIC
	// does for the frame.
	ic := int(code[1].B)
	if receiver.Kind != KindObj || uint(ic) >= uint(len(proto.ICSlots)) {
		return nil
	}
	obj := v.Heap.Get(receiver.Obj())
	if obj.Kind != ObjOrdinary || obj.Props.shared || atomic.LoadUint32(&v.Heap.cloned) != 0 || obj.Flags&(FlagFrozen|FlagProtector) != 0 {
		return nil
	}
	p := ownICHit(&proto.ICSlots[ic], obj, Atom(code[1].A))
	if p == nil || p.Flags&PropWritable == 0 {
		return nil
	}
	return p
}

// chargeFramelessCall makes the checks pushClosureFrame makes before a
// closure's body runs, for a call answered without a frame: the call depth
// limit on the calling frame's depth, and the call's one step, with the interrupt and collection a due step brings. It reports a
// refused call's error as failed.
func (v *Vm) chargeFramelessCall() (thrown Value, failed bool) {
	// Refuse where the frame would have been refused.
	if v.progDepth() > MaxDepth {
		return v.RangeError("Maximum call stack size exceeded"), true
	}

	// Charge the step as pushClosureFrame does.
	if v.tickDue() {
		if errVal := v.tick(); errVal != nil {
			return *errVal, true
		}
		v.deferToBackEdge()
	}
	return Value{}, false
}

// fillPrimIC records in ic a read of key that primitive val answered from
// its realm prototype's own data property, as a prototype entry with no
// shape: a primitive holds no own properties, so primICHit needs only the
// holder's entry to hold. A string's length and index keys are its own and
// never reach the prototype, so they are left alone, as is any key the
// prototype does not hold as plain data.
func (v *Vm) fillPrimIC(ic *ICSlot, val Value, key Atom) {
	// Only a key the prototype answers can be cached.
	if key == v.Names.Length {
		return
	}
	if _, isIdx := v.Atoms.AtomIndex(key); isIdx {
		return
	}
	proto := v.ProtoOf(val)
	if proto == NoID {
		return
	}

	// Cache the prototype's own data property for key.
	h := v.Heap.Get(proto)
	idx := h.Props.Find(key)
	if idx < 0 || !isCachableData(&h.Props.List[idx]) {
		return
	}
	*ic = ICSlot{Index: int32(idx), Holder: proto, Proto: true}
}

// primICHit answers a read of key on primitive val from ic's prototype
// entry while the holder is still val's realm prototype and still holds key
// as plain data at the recorded index, or returns nil. Every slot with a
// prototype entry excludes length and index keys, as fillPrimIC and
// fillProtoIC fill them, so a string's own keys never hit.
func (v *Vm) primICHit(ic *ICSlot, val *Value, key Atom) *Prop {
	// Only a shapeless prototype entry for val's own realm prototype holds.
	// A string, the common receiver, names String.prototype here rather
	// than through ProtoOf, whose switch is too large to inline and takes
	// val by value through the stack.
	if !ic.Proto || ic.Shape != 0 || ic.Holder == NoID {
		return nil
	}
	if val.Kind == KindStr {
		if ic.Holder != v.Realm.StringProto {
			return nil
		}
	} else if ic.Holder != v.ProtoOf(*val) {
		return nil
	}
	h := v.Heap.Get(ic.Holder)
	if uint(ic.Index) >= uint(len(h.Props.List)) {
		return nil
	}
	if p := &h.Props.List[ic.Index]; p.Key == key && isCachableData(p) {
		return p
	}
	return nil
}

// fillProtoIC records in ic a read of key that object id answers from its
// prototype or that object's own, when the ICSlot contract can validate the
// read on a hit.
// It leaves ic alone otherwise. The read may have run a getter, so id is
// looked up again.
func (v *Vm) fillProtoIC(ic *ICSlot, id Id, key Atom) {
	// Only a receiver with no own answer for key reads its prototype first:
	// an object with no own properties, or an ordinary object or function
	// whose shape fixes a key sequence without key. A function's virtual
	// name and length are own keys no list shows.
	obj := v.Heap.Get(id)
	if obj.Proto == NoID {
		return
	}
	fn := obj.Kind == ObjClosure || obj.Kind == ObjNative
	var shape uint32
	if len(obj.Props.List) != 0 {
		if (obj.Kind != ObjOrdinary && !fn) || obj.Props.Shape == 0 || obj.Props.Find(key) >= 0 {
			return
		}
		shape = obj.Props.Shape
	}
	if key == v.Names.Length || (fn && key == v.Names.Name) {
		return
	}
	if _, isIdx := v.Atoms.AtomIndex(key); isIdx {
		return
	}

	// Look on the prototype, then past it when it is an ordinary object whose
	// shape can stand for lacking key.
	holder, mid := obj.Proto, uint32(0)
	h := v.Heap.Get(holder)
	idx := h.Props.Find(key)
	if idx < 0 && h.Kind == ObjOrdinary && h.Proto != NoID {
		if h.Props.Shape == 0 {
			v.reshape(h)
		}
		holder, mid = h.Proto, h.Props.Shape
		h = v.Heap.Get(holder)
		idx = h.Props.Find(key)
	}
	if idx < 0 {
		return
	}

	// Cache a plain data or accessor property; a read takes an accessor entry
	// only through icGetter.
	if p := &h.Props.List[idx]; !isCachableData(p) && !p.IsAccessor() {
		return
	}
	*ic = ICSlot{Shape: shape, Index: int32(idx), Holder: holder, Mid: mid, Proto: true}
}

// ownPrototype reads the prototype of a closure b that holds it as its own
// plain data property, as getProp would read it, and reports false for any
// other b.
func (v *Vm) ownPrototype(b Value) (Res, bool) {
	// Only a closure qualifies; its table answers before any virtual key.
	if b.Kind != KindObj {
		return Res{}, false
	}
	obj := v.Heap.Get(b.Obj())
	if obj.Kind != ObjClosure {
		return Res{}, false
	}
	p, ok := obj.Props.Get(v.Names.Prototype)
	if !ok || !isCachableData(p) {
		return Res{}, false
	}
	return Ok(p.Value), true
}

// isCachableData reports whether p is a data property whose stored Value is
// what a read returns: no accessor and no stack still pending formatting.
func isCachableData(p *Prop) bool {
	return isDataProp(p) && p.Flags&PropPendingStack == 0
}

// memberRead reads member key of object id for a member expression: a
// promise's missing member is a missing await, as psychoscript's
// get_computed reports it.
func (v *Vm) memberRead(id Id, key Atom) Res {
	r := v.getProp(id, key, ObjValue(id))
	if !r.IsErr && r.Value.Kind == KindUndef && v.Heap.Get(id).Kind == ObjPromise && !v.hasProperty(id, key) {
		return ErrRes(v.unawaited())
	}
	return r
}

// unawaited is the failure for a member a promise does not have, read or
// written: a missing await, which points at the member's object.
func (v *Vm) unawaited() Value {
	return v.atSite(v.InvalidData(unawaitedMsg), SiteObject)
}

// primitiveWriteError is psychoscript's TypeError for assigning key on
// primitive val: nullish receivers fail as reads do, a string's length and
// indices are fixed data, and any other write would create a property a
// primitive cannot hold.
func (v *Vm) primitiveWriteError(val Value, key Atom) Value {
	// Messages name a symbol key by its text.
	keyText := v.Atoms.Text(key)
	if IsSymbolAtom(key) {
		keyText = v.SymbolText(SymValue(uint32(key)))
	}
	switch {
	case val.Kind == KindUndef || val.Kind == KindNull || val.Kind == KindUninit:
		return v.nullishRead(val, keyText)
	case v.isStringData(val, key):
		return v.TypeError("Only data fields may be assigned.")
	}
	text, _ := v.primitiveText(val)
	return v.TypeError("Cannot create property '" + keyText + "' on " + v.typeofStr(val) + " '" + text + "'.")
}

// isStringData reports whether key names string val's length or one of its
// code units.
func (v *Vm) isStringData(val Value, key Atom) bool {
	// Only a string's length and index keys below its unit count are data.
	if val.Kind != KindStr || IsSymbolAtom(key) {
		return false
	}
	if key == v.Names.Length {
		return true
	}
	idx, ok := v.Atoms.AtomIndex(key)
	n, _ := v.Atoms.unitInfo(val.Str())
	return ok && idx < n
}

// execGetPrimitive pushes property key of primitive val: a string's length
// or code unit at an index key, or the property its realm prototype gives
// with val as the receiver.
func (v *Vm) execGetPrimitive(val Value, key Atom) execStatus {
	// A string's length is its UTF-16 unit count, and an index key below it
	// names a code unit, as a named read like {0: c} = s reaches it.
	if val.Kind == KindStr && !IsSymbolAtom(key) {
		if key == v.Names.Length {
			n, _ := v.Atoms.unitInfo(val.Str())
			v.push(NumValue(float64(n)))
			return execContinue
		}
		if idx, ok := v.Atoms.AtomIndex(key); ok {
			if u, ok := v.Atoms.UnitAt(val.Str(), idx); ok {
				v.push(v.CharStr(u))
				return execContinue
			}
		}
	}
	proto := v.ProtoOf(val)
	if proto == NoID {
		v.push(UndefValue())
		return execContinue
	}
	r := v.getProp(proto, key, val)
	if r.IsErr {
		return v.throwOp(r.Err)
	}
	v.push(r.Value)
	return execContinue
}

// propKey converts val to a property key atom (ToPropertyKey): a symbol keys
// by its reserved atom and any other value by its text, so an object's
// toString or valueOf may run.
func (v *Vm) propKey(val Value) (Atom, *Value) {
	// An object converts with the string hint first.
	if val.Kind == KindObj {
		// A key that fails to convert fails at the key.
		prim, thrown := v.primitiveOf(val, HintString)
		if thrown != nil {
			e := v.atSite(*thrown, SiteKey)
			return 0, &e
		}
		val = prim
	}
	if val.Kind == KindSym {
		return Atom(val.Sym()), nil
	}

	// A flat string keys by its cached atom, as keyLeaf reads it.
	if val.Kind == KindStr {
		if a, ok := v.Atoms.internKey(val.Str()); ok {
			return a, nil
		}
	}

	// An opaque key stayed an object and keys by its text.
	s, thrown := v.toStringText(val)
	if thrown != nil {
		return 0, thrown
	}
	return v.Atoms.Intern(s), nil
}

// execGetElemConcat answers OpGetElemConcat, the receiver on the top and the
// key string constant A + local[B]. execGetElem keys an object by the atom of
// any string key, so when the receiver is an object, local B a safe integer
// and the joined text already interned, the atom comes from text formatted on
// the stack and memberRead runs with no key string stored. A text never
// interned names no property, but the read may still reach a proxy or a
// getter that sees the key, so that case and every other one builds the key
// as OpConstArithLocal does and runs execGetElem.
func (v *Vm) execGetElemConcat(base int, op *Op) execStatus {
	// A known key reads the member in place of the receiver.
	n := v.Stack[base+int(op.B)]
	objVal := v.Stack[len(v.Stack)-1]
	if objVal.Kind == KindObj && n.Kind == KindNum && isSafeInteger(n.Num) {
		if a, ok := v.Atoms.concatIntAtom(v.Consts[op.A].Str(), n.Num); ok {
			r := v.memberRead(objVal.Obj(), a)
			if r.IsErr {
				return v.throwOp(r.Err)
			}
			v.Stack[len(v.Stack)-1] = r.Value
			return execContinue
		}
	}

	// Otherwise build the key and read through the generic path.
	if st := v.execArithOp(ArithAdd, v.Consts[op.A], n); st != execContinue {
		return st
	}
	key := v.pop()
	return v.execGetElem(v.pop(), key)
}

// execGetElem reads an indexed element or computed property from objVal.
func (v *Vm) execGetElem(objVal, key Value) execStatus {
	// Nullish receivers throw; strings index by UTF-16 code unit.
	if key.Kind != KindStr && v.IsNamespace(objVal) {
		return v.throwOp(v.namespaceKeyError(objVal.Obj()))
	}
	if objVal.Kind == KindUndef || objVal.Kind == KindNull {
		return v.throwOp(v.nullishRead(objVal, v.keyMessage(key)))
	}
	if objVal.Kind == KindStr {
		// A string reads its length or a code unit by numeric or canonical index key.
		idx, ok := FastIndex(key.Num)
		if !ok || key.Kind != KindNum {
			a, thrown := v.propKey(key)
			if thrown != nil {
				return v.throwOp(*thrown)
			}
			if idx, ok = v.Atoms.AtomIndex(a); !ok || IsSymbolAtom(a) {
				return v.execGetPrimitive(objVal, a)
			}
		}
		if u, ok := v.Atoms.UnitAt(objVal.Str(), idx); ok {
			v.push(v.CharStr(u))
		} else {
			v.push(UndefValue())
		}
		return execContinue
	}
	if objVal.Kind != KindObj {
		a, thrown := v.propKey(key)
		if thrown != nil {
			return v.throwOp(*thrown)
		}
		return v.execGetPrimitive(objVal, a)
	}

	// Fast indexed access for arrays and typed arrays, falling back to string
	// property lookup. A hole or an index past the end reads through the
	// prototype chain, which may hold the index.
	obj := v.Heap.Get(objVal.Obj())
	if obj.Kind == ObjArray && key.Kind == KindNum {
		if idx, ok := FastIndex(key.Num); ok && idx < len(obj.Items) && obj.Items[idx].Kind != KindUninit {
			v.push(obj.Items[idx])
			return execContinue
		}
	}
	if b := typedView(obj); b != nil && key.Kind == KindNum {
		if idx, ok := FastIndex(key.Num); ok {
			v.push(v.typedGet(objVal.Obj(), b, idx))
			return execContinue
		}
	}

	// Convert the key and read the property through the generic lookup.
	a, errVal := v.propKey(key)
	if errVal != nil {
		return v.throwOp(*errVal)
	}
	r := v.memberRead(objVal.Obj(), a)
	if r.IsErr {
		return v.throwOp(r.Err)
	}
	v.push(r.Value)
	return execContinue
}

// execSetElem writes an indexed element or computed property on objVal.
func (v *Vm) execSetElem(objVal, key, val Value) (Value, execStatus) {
	// A primitive receiver cannot hold the write; a namespace path takes
	// only string names, as when it is read.
	if key.Kind != KindStr && v.IsNamespace(objVal) {
		return v.namespaceKeyError(objVal.Obj()), execThrow
	}
	if objVal.Kind != KindObj {
		a, thrown := v.propKey(key)
		if thrown != nil {
			return *thrown, execThrow
		}
		if r := v.primitiveWrite(objVal, a, val); r.IsErr {
			return r.Err, execThrow
		}
		return UndefValue(), execContinue
	}

	// An object value's key is converted once, here, and reused below.
	var a Atom
	keyed := false
	if val.Kind == KindObj {
		k, errVal := v.propKey(key)
		if errVal != nil {
			return *errVal, execThrow
		}
		a, keyed = k, true
	}

	// An object value is checked for a cycle before any write.
	if keyed {
		if e := v.checkAssignment(objVal.Obj(), a, val); e != nil {
			return *e, execThrow
		}
		v.markContained(val)
	}
	obj := v.Heap.Get(objVal.Obj())
	if b := typedView(obj); b != nil && key.Kind == KindNum {
		if idx, ok := FastIndex(key.Num); ok {
			if errVal := v.typedSet(objVal.Obj(), b, idx, val); errVal != nil {
				return *errVal, execThrow
			}
			return UndefValue(), execContinue
		}
	}

	// The element fast path serves unrestricted arrays; setProp applies the
	// frozen and non-extensible rules to the rest. As psychoscript's
	// ops.rs set_elem, an append at exactly the length stays dense even past
	// the array cap; only a write that leaves holes past the cap goes sparse.
	// As there, a hole or the append at the length is written in place, and
	// only a write past the end consults the prototypes, which may hold a
	// setter for the index; until any index accessor exists none can.
	if obj.Kind == ObjArray && key.Kind == KindNum && obj.Flags&(FlagFrozen|FlagNonExtensible|FlagSparse) == 0 {
		if idx, ok := FastIndex(key.Num); ok && (idx <= len(obj.Items) || (idx < v.caps.arrayLen && !v.indexAccessors)) {
			if idx < len(obj.Items) {
				obj.Items[idx] = val
				return UndefValue(), execContinue
			}
			// Grow the array with holes up to the new index.
			v.chargeHeap(uint64(idx+1-len(obj.Items)) * elementBytes)
			for len(obj.Items) < idx {
				obj.Items = v.Heap.AppendItems(obj.Items, Value{Kind: KindUninit})
			}
			obj.Items = v.Heap.AppendItems(obj.Items, val)
			return UndefValue(), execContinue
		}
	}
	if !keyed {
		k, errVal := v.propKey(key)
		if errVal != nil {
			return *errVal, execThrow
		}
		a = k
	}
	if r := v.setProp(objVal.Obj(), a, val); r.IsErr {
		return r.Err, execThrow
	}
	return UndefValue(), execContinue
}

// nullishName names a null or undefined receiver for error messages.
func nullishName(val Value) string {
	if val.Kind == KindNull {
		return "null"
	}
	return "undefined"
}

// compareStrings applies relational opcode code to two strings ordered by UTF-16 code units.
func compareStrings(code OpCode, a, b string) bool {
	c := CompareUnits(a, b)
	switch code {
	case OpLt:
		return c < 0
	case OpLe:
		return c <= 0
	case OpGt:
		return c > 0
	default:
		return c >= 0
	}
}

// isDataProp reports whether p is a plain data property without accessors.
func isDataProp(p *Prop) bool {
	return p.acc == 0
}

// coroutineResult returns the promise owned by coroutine c, or undefined if it has none.
func (v *Vm) coroutineResult(c uint32) Value {
	if int(c) < len(v.Coroutines) && v.Coroutines[c].Promise != NoID {
		return ObjValue(v.Coroutines[c].Promise)
	}
	return UndefValue()
}

// inArrayIndex answers the in operator for key on id when id is an array
// and key a number that is a non negative int32, as psychoscript's
// has_property does: the array's own items or its own far element decide,
// so a hole or an index past the items is absent even when a prototype
// holds that index. ok is false for any other key or receiver, which
// hasProperty answers through the prototype chain.
func (v *Vm) inArrayIndex(key Value, id Id) (has, ok bool) {
	// Only an integral number in int32's non negative range takes this path.
	obj := v.Heap.Get(id)
	if key.Kind != KindNum || obj.Kind != ObjArray || !(key.Num >= 0 && key.Num <= math.MaxInt32) || key.Num != math.Trunc(key.Num) {
		return false, false
	}

	// A present item answers; past it, only an own far element can.
	i := int(key.Num)
	if i < len(obj.Items) && obj.Items[i].Kind != KindUninit {
		return true, true
	}
	if obj.Flags&FlagSparse == 0 {
		return false, true
	}
	k, found := v.Atoms.LookupIndex(i)
	if !found {
		return false, true
	}
	_, has = obj.Props.Get(k)
	return has, true
}

// hasProperty reports whether key is an own or inherited property of id, including array indices and length.
func (v *Vm) hasProperty(id Id, key Atom) bool {
	for cur := id; cur != NoID; cur = v.Heap.Get(cur).Proto {
		obj := v.Heap.Get(cur)
		if obj.Kind == ObjProxy {
			return v.hasProperty(obj.Proxy().Target, key)
		}
		if obj.Kind == ObjArray {
			// Arrays expose their length and in-range indices that are
			// not holes.
			if key == v.Names.Length {
				return true
			}
			if idx, ok := v.Atoms.AtomIndex(key); ok && idx < len(obj.Items) && obj.Items[idx].Kind != KindUninit {
				return true
			}
		}
		if idx, ok := v.argItem(obj, key); ok && obj.Items[idx].Kind != KindUninit {
			return true
		}
		if _, ok := v.wrapperSlot(obj, key); ok {
			return true
		}
		// A typed array has exactly its in-range indices.
		if b := typedView(obj); b != nil {
			if idx, ok := v.typedIndex(key); ok {
				return idx < b.Len
			}
		}
		if _, ok := obj.Props.Get(key); ok {
			return true
		}
		if obj.Kind == ObjClosure || obj.Kind == ObjNative {
			if _, ok := v.funcVirtual(obj, key); ok {
				return true
			}
		}
	}
	return false
}

// instanceOf walks the prototype chain of a looking for the prototype property of constructor b.
// As psychoscript's instance_of, the constructor and its prototype are
// checked before the left operand, and a bound function, which has no
// prototype property, is not unwrapped to its target.
func (v *Vm) instanceOf(a, b Value) (bool, *Value) {
	// Read the constructor's prototype: a closure, which is callable, keeps
	// a class's or function's in its own table, and any other constructor
	// is checked callable and read as a member.
	r, ok := v.ownPrototype(b)
	if !ok {
		if v.typeofStr(b) != "function" {
			err := v.TypeError("The right-hand side of 'instanceof' is not callable.")
			return false, &err
		}
		r = v.getProp(b.Obj(), v.Names.Prototype, b)
	}

	// Reject a read that threw, then one without a prototype object.
	if r.IsErr {
		err := r.Err
		return false, &err
	}
	if r.Value.Kind != KindObj {
		err := v.TypeError("The right-hand side of 'instanceof' has no 'prototype' object.")
		return false, &err
	}

	// A primitive left operand is an instance of nothing. A Proxy on the
	// chain may answer for its prototype itself.
	if a.Kind != KindObj {
		return false, nil
	}
	if v.proxyOnChain(a.Obj()) != NoID {
		is, err := v.Inherits(a.Obj(), r.Value.Obj())
		if err != nil {
			thrown := v.ErrorValue(err)
			return false, &thrown
		}
		return is, nil
	}
	for cur := v.Heap.Get(a.Obj()).Proto; cur != NoID; cur = v.Heap.Get(cur).Proto {
		if cur == r.Value.Obj() {
			return true, nil
		}
	}
	return false, nil
}

// templateObject lazily builds and caches the template strings array for site index i.
func (v *Vm) templateObject(i int) Value {
	// Return the cached array, or undefined for an unknown site.
	if i < len(v.templateObjs) && v.templateObjs[i] != NoID {
		return ObjValue(v.templateObjs[i])
	}
	if i < 0 || i >= len(v.templates) {
		return UndefValue()
	}

	// Build the cooked and raw string arrays from the site.
	site := v.templates[i]
	cooked := make([]Value, len(site.Cooked))
	for j, s := range site.Cooked {
		cooked[j] = v.StrVal(s)
		if j < len(site.Invalid) && site.Invalid[j] {
			cooked[j] = UndefValue()
		}
	}
	raw := make([]Value, len(site.Raw))
	for j, s := range site.Raw {
		raw[j] = v.StrVal(s)
	}

	// The strings array carries a read-only raw array of the source text.
	rawArr := v.NewArray(raw)
	arr := v.NewArray(cooked)
	if arr.Kind == KindObj {
		v.Heap.Get(arr.Obj()).Props.PushNew(v.Atoms.Intern("raw"), rawArr, 0)
		if i < len(v.templateObjs) {
			v.templateObjs[i] = arr.Obj()
		}
	}
	return arr
}

// execCallOp handles closure creation, calls, constructors, returns, and frame accessors.
func (v *Vm) execCallOp(f *Frame, op *Op) execStatus {
	switch op.Code {
	case OpClosure:
		v.push(v.makeClosure(f, op.A))
	case OpThis:
		// A derived constructor's this is uninitialized until super() binds it.
		this := v.Stack[f.Base+1]
		if this.Kind == KindUninit {
			return v.throwOp(v.ReferenceError(thisBeforeSuper))
		}
		v.push(this)
	case OpCallee:
		v.push(v.Stack[f.Base])
	case OpRest:
		// A default derived constructor passes its arguments to super() as
		// they are; a rest parameter's array takes them as its elements.
		// The arguments object copies them before the parameters bind, so
		// OpRest is their last reader and the frame drops them.
		if op.Flags == RestArgs {
			v.Stack = append(v.Stack, f.Extra...)
			v.push(NumValue(float64(len(f.Extra))))
			break
		}
		v.push(ObjValue(v.newArray(f.Extra)))
		f.Extra = nil
	case OpArguments:
		v.push(v.newArguments(f))
	case OpCall:
		return v.execCallInstruction(int(op.A))
	case OpNew:
		return v.execNewInstruction(int(op.A))
	case OpReturn:
		return v.returnOp(v.pop())
	}
	return execContinue
}

// returnOp returns val from the top frame. A FrameKindSuper frame's caller
// then binds the instance it gave; class constructor bodies end in OpReturn
// or OpCtorReturn, so a super frame never ends by running off its code.
func (v *Vm) returnOp(val Value) execStatus {
	// Pop the frame, delivering val to the caller or the run's exit.
	tag := v.Frames[len(v.Frames)-1].Kind.Tag
	if exit, done := v.finishFrame(val); done {
		return v.exitOp(exit)
	}

	// A super() that ran in the loop finishes in its derived constructor,
	// and a loop's next in the loop's step.
	switch tag {
	case FrameKindSuper:
		return v.superDone()
	case FrameKindLoopNext:
		return v.loopNextDone()
	}
	return execContinue
}

// makeClosure instantiates a closure for prototype index idx, capturing upvalues from f.
func (v *Vm) makeClosure(f *Frame, idx uint32) Value {
	// Capture each upvalue from the enclosing frame's locals or its own upvalues.
	proto := v.Protos[idx]
	var upvals []uint32
	if len(proto.Captures) > 0 {
		upvals = v.Heap.newUpvals(len(proto.Captures))
		for i, cap := range proto.Captures {
			if cap.Local {
				upvals[i] = v.Stack[f.Base+2+int(cap.Index)].ref
			} else {
				upvals[i] = f.Upvals[cap.Index]
			}
		}
	}

	// Generator and async functions inherit their own kinds' prototypes.
	fp := v.Realm.FunctionProto
	switch {
	case proto.IsGen && proto.IsAsync:
		fp = v.Realm.AsyncGeneratorFunctionProto
	case proto.IsGen:
		fp = v.Realm.GeneratorFunctionProto
	case proto.IsAsync:
		fp = v.Realm.AsyncFunctionProto
	}
	cd := v.Heap.newClosureData()
	cd.Proto, cd.Upvals, cd.Home = proto, upvals, NoID

	// An arrow keeps the this and home of the frame that creates it.
	if proto.IsArrow {
		cd.This = v.Stack[f.Base+1]
		if c := v.Stack[f.Base]; c.Kind == KindObj {
			if cl := v.Heap.Get(c.Obj()).Closure(); cl != nil {
				cd.Home = cl.Home
			}
		}
	}

	// Build the closure object in its heap slot rather than copying it in.
	id, obj := v.newObject(fp, ObjClosure)
	obj.SetClosure(cd)

	// A generator function has its own prototype, which its generators
	// inherit from; like psychoscript's, it is writable and configurable.
	if proto.IsGen {
		parent := v.Realm.GeneratorProto
		if proto.IsAsync {
			parent = v.Realm.AsyncGeneratorProto
		}
		p, _ := v.newObject(parent, ObjOrdinary)
		v.defineOwn(id, v.Names.Prototype, ObjValue(p), PropHidden)
	}
	return ObjValue(id)
}

// execCallInstruction invokes the callee on the stack with argc arguments.
func (v *Vm) execCallInstruction(argc int) execStatus {
	// A host function that borrows its arguments, such as
	// String.fromCharCode, runs on the operand stack from this small frame;
	// every other callee goes to execCall.
	fpos := len(v.Stack) - argc - 2
	if c := v.Stack[fpos]; c.Kind == KindObj {
		if o := v.Heap.Get(c.Obj()); o.Kind == ObjNative {
			return v.execNativeCall(o, fpos, argc)
		}
	}
	return v.execCall(fpos, argc)
}

// execNativeCall is execCallInstruction for the native o, which the callee
// slot at fpos holds, with argc arguments above its receiver. The hot call
// case calls it with the object it already looked up.
func (v *Vm) execNativeCall(o *Obj, fpos, argc int) execStatus {
	// Only a host function that borrows its arguments runs here.
	nd := o.Native()
	if nd.Host == nil || !nd.BorrowsArgs {
		return v.execCall(fpos, argc)
	}
	n := len(v.Stack)
	this, args := v.Stack[fpos+1], v.Stack[fpos+2:n:n]

	// A fast path writes its result over the callee's slot, below the
	// arguments it reads, and spends the call's fuel. The charge is
	// nativeSpent written out, since that call does not inline here.
	if f := nd.Fast; f != nil && f(v, this, args, &v.Stack[fpos]) {
		v.Stack = v.Stack[:fpos+1]
		if m := &v.Host.Meter; m.Bytecode {
			m.Bytecode = false
		} else {
			v.spend(NativeFuel)
		}
		return execContinue
	}
	id := v.Stack[fpos].Obj()
	v.Stack = v.Stack[:fpos]
	return v.callHostOp(nd.Host, id, this, args)
}

// execCall runs the call instruction for the callee at fpos with argc
// arguments above its receiver.
func (v *Vm) execCall(fpos, argc int) execStatus {
	// Locate the callee and receiver on the operand stack. A closure's frame
	// push charges its step and a native call its NativeFuel.
	callee := v.Stack[fpos]
	thisVal := v.Stack[fpos+1]
	if callee.Kind != KindObj {
		v.Stack = v.Stack[:fpos]
		return v.throwOp(v.notAFunction())
	}

	// Push a closure frame directly, or invoke native/bound/namespace callees.
	obj := v.Heap.Get(callee.Obj())
	switch obj.Kind {
	case ObjClosure:
		if thrown, failed := v.pushClosureFrame(callee.Obj(), fpos, argc, false, false); failed {
			v.Stack = v.Stack[:fpos]
			return v.throwOp(thrown)
		}
		return execContinue
	case ObjNative:
		// Function.prototype.call and apply on a plain closure run as a
		// call of it.
		switch callee.Obj() {
		case v.Realm.FunctionCall:
			if st, ok := v.execFunctionCall(fpos, argc); ok {
				return st
			}
		case v.Realm.FunctionApply:
			if st, ok := v.execFunctionApply(fpos, argc); ok {
				return st
			}
		}

		// A borrowing native reads its arguments in place on the operand
		// stack, which nothing changes until it returns; others get a copy.
		nd := obj.Native()
		var args []Value
		if n := len(v.Stack); nd.BorrowsArgs {
			args = v.Stack[fpos+2 : n : n]
		} else {
			args = v.nativeArgs(v.Stack[fpos+2:])
		}
		v.Stack = v.Stack[:fpos]
		if h := nd.Host; h != nil {
			return v.callHostOp(h, callee.Obj(), thisVal, args)
		}
		r := v.callNative(nd.Fn, callee.Obj(), thisVal, args)
		if r.IsErr {
			return v.throwOp(r.Err)
		}
		v.push(r.Value)
		return execContinue
	case ObjBound, ObjNamespace, ObjProxy:
		// A bound native runs as this instruction's call of its target,
		// which CallCounted's call of it matches: the same depth limit,
		// reads memo and one NativeFuel once it returns. It reads the bound
		// and given arguments in place or as one copy, with no joined slice.
		if bd := obj.Bound(); bd != nil && v.nativeTarget(bd.Target) {
			v.Stack[fpos], v.Stack[fpos+1] = bd.Target, bd.This
			if len(bd.Args) > 0 {
				argc = v.insertBoundArgs(bd.Args, fpos, argc)
			}
			return v.execCall(fpos, argc)
		}

		// Other bound functions and host namespaces dispatch through
		// CallCounted.
		args := v.nativeArgs(v.Stack[fpos+2:])
		v.Stack = v.Stack[:fpos]
		r := v.CallCounted(callee, thisVal, args)
		if r.IsErr {
			return v.throwOp(r.Err)
		}
		v.push(r.Value)
		return execContinue
	default:
		v.Stack = v.Stack[:fpos]
		return v.throwOp(v.notAFunction())
	}
}

// nativeTarget reports whether a bound function's target f is a native
// function, which a call instruction runs directly.
func (v *Vm) nativeTarget(f Value) bool {
	return f.Kind == KindObj && v.Heap.Get(f.Obj()).Kind == ObjNative
}

// execFunctionCall runs the call instruction for Function.prototype.call
// at fpos, whose receiver is the function to call, as that function's own
// call from this frame, when it is a plain closure: not a class, async or
// generator function. It reports false, leaving the stack untouched, for any
// other receiver, or at the native depth limit, so execCall runs the native;
// otherwise it reports true with the instruction's status.
//
// The native would spend its NativeFuel, then call the closure counted in
// a nested run, and its BytecodeBuiltin mark would cancel its own counted
// NativeFuel: one NativeFuel, then the frame's step, which this spends in
// the same order. The native's reads memo frame is never read, since the
// closure's program reads run with the memo off. Pushing the frame here
// saves the host call, the argument copy and the nested run; a throw in the
// closure unwinds through this frame's handlers as the native's would.
func (v *Vm) execFunctionCall(fpos, argc int) (execStatus, bool) {
	// Take a plain closure receiver.
	f := v.Stack[fpos+1]
	if !v.handsOn(f) {
		return execContinue, false
	}
	return v.handOnCall(f.Obj(), fpos, v.callArgs(fpos, argc)), true
}

// callArgs drops the slot of Function.prototype.call at fpos with argc
// arguments, so the function it was called on, its receiver and the rest
// of the arguments sit where a call of that function has them, and returns
// their count; without arguments the receiver is undefined.
func (v *Vm) callArgs(fpos, argc int) int {
	// Shift the function and the rest down over call's slot.
	n := len(v.Stack)
	copy(v.Stack[fpos:], v.Stack[fpos+1:])
	if argc == 0 {
		v.Stack[n-1] = UndefValue()
		return 0
	}
	v.Stack = v.Stack[:n-1]
	return argc - 1
}

// applyArgs is callArgs for Function.prototype.apply, when its argument
// list is absent, undefined, null or an array that is not sparse: the lists
// the native reads without running any program code, an array's holes as
// undefined. It puts the function and its receiver where a call of it has
// them, then the list's items as its arguments, and returns their count.
// For any other list, such as an array-like object whose reads may run
// getters, it reports false and leaves the stack untouched.
func (v *Vm) applyArgs(fpos, argc int) (int, bool) {
	// Take only a list read without program code.
	var items []Value
	if argc >= 2 {
		switch a := v.Stack[fpos+3]; a.Kind {
		case KindUndef, KindNull:
		case KindObj:
			o := v.Heap.Get(a.Obj())
			if o.Kind != ObjArray || o.Flags&FlagSparse != 0 {
				return 0, false
			}
			items = o.Items
		default:
			return 0, false
		}
	}

	// Place the function, its receiver and the items.
	this := UndefValue()
	if argc >= 1 {
		this = v.Stack[fpos+2]
	}
	v.Stack[fpos], v.Stack[fpos+1] = v.Stack[fpos+1], this
	v.Stack = v.Stack[:fpos+2]
	for _, it := range items {
		if it.IsUninit() {
			it = UndefValue()
		}
		v.Stack = append(v.Stack, it)
	}
	return len(items), true
}

// padStack grows the stack to n slots with undefined. It is its own
// function, though inlined, because the compiler counts runFrames's size
// before inlining, and runFrames must stay under the big function size.
func (v *Vm) padStack(n int) {
	for len(v.Stack) < n {
		v.Stack = append(v.Stack, Value{Kind: KindUndef})
	}
}

// unwrapCall turns the hot loop's call of obj at fpos with argc
// arguments, when obj is Function.prototype.call or apply, into a call of
// its receiver, as execFunctionCall and execFunctionApply do, provided that
// receiver is a closure the loop pushes inline and the budget covers the
// native's NativeFuel without running out. It spends the fuel as
// handOnCall's spend would and returns the receiver's object and argument
// count, leaving the frame's one step to the loop. Otherwise it changes
// nothing and returns obj and argc, so the cold step runs.
func (v *Vm) unwrapCall(obj *Obj, fpos, argc int) (*Obj, int) {
	// A bound function's target may run in its place.
	if obj.Kind == ObjBound {
		return v.unwrapBound(obj, fpos, argc)
	}

	// Take only call or apply with a closure the loop inlines, below the
	// native depth limit and with fuel to spare.
	id := v.Stack[fpos].Obj()
	if obj.Kind != ObjNative || (id != v.Realm.FunctionCall && id != v.Realm.FunctionApply) {
		return obj, argc
	}
	f := v.Stack[fpos+1]
	if f.Kind != KindObj || v.nativeDepth >= MaxNativeDepth || v.budget <= NativeFuel+1 {
		return obj, argc
	}
	fObj := v.Heap.Get(f.Obj())
	if fObj.Kind != ObjClosure || !fObj.Closure().Proto.inlineCall() {
		return obj, argc
	}

	// Place the arguments, then spend the native's fuel; the budget stays
	// above the frame's step.
	if id == v.Realm.FunctionCall {
		argc = v.callArgs(fpos, argc)
	} else {
		n, ok := v.applyArgs(fpos, argc)
		if !ok {
			return obj, argc
		}
		argc = n
	}
	v.budget -= NativeFuel
	v.Host.Meter.Fuel += NativeFuel
	return fObj, argc
}

// unwrapBound is unwrapCall for a call of the bound function obj, when its
// target is a closure the loop pushes inline, below the native depth limit
// at which the cold call would throw. The target and the bound receiver take
// the callee and receiver slots, and the bound arguments go before the
// call's own. The cold call spends no fuel of its own: CallCounted runs the
// target in a nested run that charges only the frame's step, which the loop
// charges here. Pushing the frame in place saves the argument copy, the
// joined argument slice and the nested run; a throw in the target unwinds
// through this frame's handlers as the nested run's error would. Otherwise
// it changes nothing and returns obj and argc, so the cold step runs.
func (v *Vm) unwrapBound(obj *Obj, fpos, argc int) (*Obj, int) {
	// Take only a closure target the loop inlines.
	bd := obj.Bound()
	if bd == nil || bd.Target.Kind != KindObj || v.nativeDepth >= MaxNativeDepth {
		return obj, argc
	}
	tObj := v.Heap.Get(bd.Target.Obj())
	if tObj.Kind != ObjClosure || !tObj.Closure().Proto.inlineCall() {
		return obj, argc
	}

	// Place the target and its receiver, then any bound arguments.
	v.Stack[fpos], v.Stack[fpos+1] = bd.Target, bd.This
	if len(bd.Args) > 0 {
		argc = v.insertBoundArgs(bd.Args, fpos, argc)
	}
	return tObj, argc
}

// insertBoundArgs turns the call at fpos with argc arguments, whose callee
// and receiver slots already hold a bound function's target and receiver,
// into the call the bound function makes: it moves the call's arguments up
// past the bound arguments args, copies args in before them and returns the
// target's argument count.
func (v *Vm) insertBoundArgs(args []Value, fpos, argc int) int {
	// Grow the stack by the bound arguments and shift the call's own up.
	k, n := len(args), len(v.Stack)
	v.Stack = slices.Grow(v.Stack, k)[:n+k]
	copy(v.Stack[fpos+2+k:], v.Stack[fpos+2:n])
	copy(v.Stack[fpos+2:], args)
	return argc + k
}

// execFunctionApply is execFunctionCall for Function.prototype.apply, when
// its argument list is absent, undefined, null or an array that is not
// sparse: the lists the native reads without running any program code, an
// array's holes as undefined. Any other list, such as an array-like object
// whose reads may run getters, goes to the native.
func (v *Vm) execFunctionApply(fpos, argc int) (execStatus, bool) {
	// Take a plain closure receiver and a list read without program code.
	f := v.Stack[fpos+1]
	if !v.handsOn(f) {
		return execContinue, false
	}
	n, ok := v.applyArgs(fpos, argc)
	if !ok {
		return execContinue, false
	}
	return v.handOnCall(f.Obj(), fpos, n), true
}

// handsOn reports whether Function.prototype.call or apply may run f in
// place: a plain closure, called below the native depth limit at which the
// native would throw.
func (v *Vm) handsOn(f Value) bool {
	if f.Kind != KindObj || v.nativeDepth >= MaxNativeDepth {
		return false
	}
	_, ok := v.plainClosure(f.Obj())
	return ok
}

// handOnCall ends call or apply run in place: it spends the native's
// NativeFuel, then pushes closure id's frame at fpos with argc arguments.
func (v *Vm) handOnCall(id Id, fpos, argc int) execStatus {
	v.spend(NativeFuel)
	if thrown, failed := v.pushClosureFrame(id, fpos, argc, false, false); failed {
		v.Stack = v.Stack[:fpos]
		return v.throwOp(thrown)
	}
	return execContinue
}

// execNewInstruction constructs a new object and invokes the constructor on the stack.
func (v *Vm) execNewInstruction(argc int) execStatus {
	// Dispatch class constructors and borrowing native constructors directly.
	fpos := len(v.Stack) - argc - 1
	callee := v.Stack[fpos]
	if callee.Kind == KindObj {
		id := callee.Obj()
		obj := v.Heap.Get(id)
		if obj.Kind == ObjClosure && obj.Closure() != nil && obj.Closure().Proto != nil && obj.Closure().Proto.IsCtor {
			return v.pushConstructFrame(id, id, fpos, argc, FrameKindConstruct)
		}
		if obj.Kind == ObjNative && obj.Flags&FlagConstructor != 0 {
			if nd := obj.Native(); nd != nil && nd.BorrowsArgs {
				args := v.Stack[fpos+1 : fpos+1+argc]
				v.Stack = v.Stack[:fpos]
				r := v.callNativeUncounted(nd, id, UninitValue(), args)
				if r.IsErr {
					return v.throwOp(r.Err)
				}
				v.push(r.Value)
				return execContinue
			}
		}
	}

	// Copy arguments for generic or non-borrowing constructors, skipping the
	// copy when no arguments were passed.
	var args []Value
	if argc > 0 {
		args = v.nativeArgs(v.Stack[fpos+1:])
	}
	v.Stack = v.Stack[:fpos]

	// Run the construction, throwing its error or pushing the new object.
	r := v.construct(callee, args)
	if r.IsErr {
		return v.throwOp(r.Err)
	}
	v.push(r.Value)
	return execContinue
}

// awaitsNext reports whether the top frame's next instruction is OpAwait,
// so the value about to be pushed is awaited before anything can read it.
func (v *Vm) awaitsNext() bool {
	n := len(v.Frames)
	if n == 0 {
		return false
	}
	f := v.Frames[n-1]
	return f.Func != nil && f.PC < len(f.Func.Code) && f.Func.Code[f.PC].Code == OpAwait
}

// finishFrame pops the current frame and delivers its return value to the caller or generator.
func (v *Vm) finishFrame(val Value) (Exit, bool) {
	// A constructor new or super() ran in the loop gives its instance.
	if f := v.Frames[len(v.Frames)-1]; f.Kind.Tag == FrameKindConstruct || f.Kind.Tag == FrameKindSuper {
		val = v.constructed(f, val)
	}

	// A program or module body that ends has its bindings measured first.
	// Nested module bodies inside an outer entry defer the end-of-body mark to
	// the outer entry unless debt already exceeds the limit.
	if v.HeapMeter != nil && v.Frames[len(v.Frames)-1].Func.IsEntry && (v.heapOver() || !v.hasOuterEntry()) {
		v.heapBodyEnd(val)
	}

	// Pop the frame and drop its handlers and stack window.
	f := v.recycleFrame()
	v.handlers = v.handlers[:f.HBase]
	v.Stack = v.Stack[:f.Base]

	// Handle setter, generator and async coroutine frame completion.
	switch f.Kind.Tag {
	case FrameKindSetter:
		// The assignment's value, when kept, is already below the frame.
		if !f.Pinned {
			pushFrameSlot(&v.spareFrames, f)
		}
		return Exit{}, false
	case FrameKindGenerator:
		genID, isBase, resume := f.Kind.GenID, f.IsBase, f.Kind.Resume
		v.leaveGenerator(genID, nil)
		if !f.Pinned {
			pushFrameSlot(&v.spareFrames, f)
		}
		if v.IsAsyncGenerator(genID) {
			v.asyncGeneratorFinish(genID, Ok(val))
			return Exit{Kind: ExitReturn, Value: UndefValue()}, true
		}
		if isBase {
			return Exit{Kind: ExitReturn, Value: val}, true
		}
		v.generatorDone(resume, val)
		return Exit{}, false
	case FrameKindAsync:
		// Resolve the coroutine's promise, which is the call's result.
		// Settling dropped the coroutine's last hold on the frame, so it
		// goes back to the spare pool like a normal frame.
		// The program's entry hands its completion value on as it is.
		result := v.coroutineResult(f.Kind.Coroutine)
		if f.Func.IsEntry {
			v.settleEntry(f.Kind.Coroutine, val)
		} else {
			v.settleCoroutine(f.Kind.Coroutine, Ok(val))
		}
		if !f.Pinned {
			pushFrameSlot(&v.spareFrames, f)
		}
		if f.IsBase {
			return Exit{Kind: ExitReturn, Value: result}, true
		}
		v.push(result)
		return Exit{}, false
	case FrameKindAsyncFresh:
		// A primitive result the caller awaits at once goes to its OpAwait
		// as it is. Awaiting a primitive queues the job that awaiting the
		// fulfilled promise would, and the promise could reach nothing else.
		if val.Kind != KindObj && !f.IsBase && v.awaitsNext() {
			if !f.Pinned {
				pushFrameSlot(&v.spareFrames, f)
			}
			v.push(val)
			return Exit{}, false
		}

		// An async function that returns before awaiting settles a new
		// promise, as its coroutine would have.
		p := v.NewPromise()
		if f.Func.IsEntry {
			v.fulfillPromise(p, val)
		} else {
			v.ResolveWith(p, val)
		}
		if !f.Pinned {
			pushFrameSlot(&v.spareFrames, f)
		}
		if f.IsBase {
			return Exit{Kind: ExitReturn, Value: ObjValue(p)}, true
		}
		v.push(ObjValue(p))
		return Exit{}, false
	}

	// Normal frame completion: return to caller or exit Run if base frame.
	if f.IsBase {
		if !f.Pinned {
			pushFrameSlot(&v.spareFrames, f)
		}
		return Exit{Kind: ExitReturn, Value: val}, true
	}
	if !f.Pinned {
		pushFrameSlot(&v.spareFrames, f)
	}
	v.push(val)
	return Exit{}, false
}

// handleThrow unwinds active frames until an exception handler catches e or a base frame exits.
// Returns (handled, exitVal, errVal, isErr).
func (v *Vm) handleThrow(e Value) (bool, Exit, Value, bool) {
	// A fatal error cannot be caught: it unwinds straight through handlers.
	// Any other failure still without stack lines gets the frames it is
	// thrown in before they unwind.
	fatal := v.Fatal != nil
	if !fatal {
		v.locateStack(e)
	}
	for len(v.Frames) > 0 {
		f := v.Frames[len(v.Frames)-1]
		if !fatal && len(v.handlers) > int(f.HBase) {
			v.stackCaught(e, f)
			if f.Kind.Tag != FrameKindNative {
				v.ReceiveHostFailure(e)
			}
			h := v.handlers[len(v.handlers)-1]
			v.handlers = v.handlers[:len(v.handlers)-1]
			v.Stack = v.Stack[:h.SP]
			v.push(e)
			f.PC = int(h.PC)
			return true, Exit{}, UndefValue(), false
		}

		// No handler in this frame: unwind it and check generator/async/base boundaries.
		v.recycleFrame()
		v.handlers = v.handlers[:f.HBase]
		v.Stack = v.Stack[:f.Base]
		switch f.Kind.Tag {
		case FrameKindGenerator:
			// An async generator's throw rejects its oldest request.
			genID, isBase, resumeTag := f.Kind.GenID, f.IsBase, f.Kind.Resume.Tag
			v.leaveGenerator(genID, nil)
			if !f.Pinned {
				pushFrameSlot(&v.spareFrames, f)
			}
			if !fatal && v.IsAsyncGenerator(genID) {
				v.asyncGeneratorFinish(genID, ErrRes(e))
				return false, Exit{Kind: ExitReturn, Value: UndefValue()}, UndefValue(), false
			}
			if isBase {
				return false, Exit{}, e, true
			}
			if resumeTag == ResumeLoop {
				v.endLoopRecord()
			}
			continue
		case FrameKindLoopNext:
			// A loop's next that threw fails the step.
			if !f.Pinned {
				pushFrameSlot(&v.spareFrames, f)
			}
			v.endLoopRecord()
			continue
		case FrameKindAsync, FrameKindAsyncFresh:
			// Reject the coroutine's promise, or a new one for a frame that
			// has not awaited, and hand it to the caller instead of the
			// exception. Settling dropped the coroutine's last hold on the
			// frame.
			var result Value
			if f.Kind.Tag == FrameKindAsync {
				result = v.coroutineResult(f.Kind.Coroutine)
				v.settleCoroutine(f.Kind.Coroutine, ErrRes(e))
			} else if !fatal {
				p := v.NewPromise()
				v.RejectPromise(p, e)
				result = ObjValue(p)
			}
			if !f.Pinned {
				pushFrameSlot(&v.spareFrames, f)
			}
			if fatal {
				if f.IsBase {
					return false, Exit{}, e, true
				}
				continue
			}
			if f.IsBase {
				return false, Exit{Kind: ExitReturn, Value: result}, UndefValue(), false
			}
			v.push(result)
			return true, Exit{}, UndefValue(), false
		default:
			isBase := f.IsBase
			if !f.Pinned {
				pushFrameSlot(&v.spareFrames, f)
			}
			if isBase {
				return false, Exit{}, e, true
			}
		}
	}
	return false, Exit{}, e, true
}

// pushNum pushes the number n into a reserved slot.
func (v *Vm) pushNum(n float64) {
	*v.reserve() = Value{Kind: KindNum, Num: n}
}

// reserve extends the operand stack by one slot and returns it. The slot holds
// a stale Value, so the caller must overwrite all of it. Callers copy into the
// slot directly; append(v.Stack, x) instead copies x to a temporary first,
// because growing the stack could move x.
func (v *Vm) reserve() *Value {
	if len(v.Stack) < cap(v.Stack) {
		v.Stack = v.Stack[:len(v.Stack)+1]
	} else {
		v.Stack = append(v.Stack, Value{})
	}
	return &v.Stack[len(v.Stack)-1]
}
