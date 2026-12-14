package vm

import (
	"fmt"
	"math"
	"slices"
)

// Call invokes a callable JavaScript value (closure, native function, bound function, or namespace)
// with the given receiver and argument slice.
func (v *Vm) Call(f Value, this Value, args []Value) Res {
	// Reject non-object callees immediately.
	if f.Kind != KindObj {
		return ErrRes(v.TypeError("The called value is not a function."))
	}
	id := f.Obj
	obj := v.Heap.Get(id)

	// Dispatch according to the callee object's kind.
	switch obj.Kind {
	case ObjClosure:
		return v.callClosure(f, id, this, args)
	case ObjNative:
		return v.callNative(obj.Native.Fn, id, this, args)
	case ObjBound:
		bd := obj.Bound
		all := make([]Value, 0, len(bd.Args)+len(args))
		all = append(all, bd.Args...)
		all = append(all, args...)
		return v.Call(bd.Target, bd.This, all)
	case ObjNamespace:
		if obj.Ns != nil && obj.Ns.Root {
			msg := fmt.Sprintf("%s is not a function.", v.Atoms.Text(obj.Ns.Name))
			return ErrRes(v.atSite(v.TypeError(msg), SiteObject))
		}
		if v.Host.OnNamespace != nil {
			return v.Host.OnNamespace(v, id, args, f)
		}
		return ErrRes(v.TypeError("The called value is not a function."))
	default:
		return ErrRes(v.TypeError("The called value is not a function."))
	}
}

// CallbackRunner invokes a non-async, non-generator JS closure repeatedly from
// a native builtin without per-call heap lookup, frame zeroing, slice copying,
// or resumable run setup.
type CallbackRunner struct {
	v      *Vm
	callee Value
	proto  *FuncProto
	upvals []uint32
	params int
	locals int
	depth  uint32
	frame  Frame
	fast   bool
	// arrow marks an arrow callee, which is called with lexThis rather
	// than the receiver it is given.
	arrow   bool
	lexThis Value
}

// PrepareCallback prepares a fast invoker for callee when it is a plain JS
// closure that does not use rest or arguments objects.
func (v *Vm) PrepareCallback(callee Value) CallbackRunner {
	if callee.Kind == KindObj && v.nativeDepth < MaxNativeDepth && len(v.Frames) < MaxDepth {
		obj := v.Heap.Get(callee.Obj)
		if obj.Kind == ObjClosure && obj.Closure != nil {
			proto := obj.Closure.Proto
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
				return CallbackRunner{
					v:      v,
					callee: callee,
					proto:  proto,
					upvals: obj.Closure.Upvals,
					params: params,
					locals: locals,
					depth:  depth,
					frame: Frame{
						Func:    proto,
						Upvals:  obj.Closure.Upvals,
						Kind:    FrameKind{Tag: FrameKindNormal},
						Depth:   depth,
						IsBase:  true,
						Pinned:  true,
						YieldPC: NoYield,
					},
					fast:    true,
					arrow:   proto.IsArrow,
					lexThis: obj.Closure.This,
				}
			}
		}
	}
	return CallbackRunner{v: v, callee: callee}
}

// CallFast invokes the prepared callback with this and args.
func (r *CallbackRunner) CallFast(this Value, args []Value) Res {
	// Fall back to the generic call path when the callee has no prepared frame.
	if !r.fast {
		return r.v.Call(r.callee, this, args)
	}

	// Grow the stack to hold the callee, this and the locals window.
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

	// Place the callee and this, with an arrow function taking its lexical this.
	v.Stack[fpos] = r.callee
	v.Stack[fpos+1] = this
	if r.arrow {
		v.Stack[fpos+1] = r.lexThis
	}

	// Copy up to the declared number of arguments and clear the remaining locals.
	nCopy := len(args)
	if nCopy > r.params {
		nCopy = r.params
	}
	for i := 0; i < nCopy; i++ {
		v.Stack[fpos+2+i] = args[i]
	}
	for i := nCopy; i < r.locals; i++ {
		v.Stack[fpos+2+i] = Value{Kind: KindUndef}
	}

	// Point the prepared frame at the new stack window and push it.
	r.frame.PC = 0
	r.frame.Base = fpos
	r.frame.HBase = uint32(len(v.handlers))
	r.frame.Argc = uint32(len(args))
	v.Frames = append(v.Frames, &r.frame)

	// Run the frame under the native and run depth counters.
	v.nativeDepth++
	v.runDepth += 2
	exit, thrown, hasErr := v.runFrames(false)
	v.runDepth -= 2
	v.nativeDepth--

	// Return the thrown value, undefined for a suspended run, or the exit value.
	if hasErr {
		return ErrRes(thrown)
	}
	if exit.Kind == ExitSuspend {
		return Ok(UndefValue())
	}
	return Ok(exit.Value)
}

// CallFast2 invokes the prepared callback with undefined this and two arguments.
func (r *CallbackRunner) CallFast2(a, b Value) Res {
	// Fall back to the generic call path when the callee has no prepared frame.
	if !r.fast {
		args := [2]Value{a, b}
		return r.v.Call(r.callee, UndefValue(), args[:])
	}

	// Grow the stack to hold the callee, this and the locals window.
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

	// Place the callee and an undefined this, with an arrow function taking its
	// lexical this.
	v.Stack[fpos] = r.callee
	v.Stack[fpos+1] = Value{Kind: KindUndef}
	if r.arrow {
		v.Stack[fpos+1] = r.lexThis
	}

	// Store the two arguments into the declared parameters and clear the remaining
	// locals.
	if r.params >= 1 {
		v.Stack[fpos+2] = a
	}
	if r.params >= 2 {
		v.Stack[fpos+3] = b
	}
	for i := 2; i < r.locals; i++ {
		v.Stack[fpos+2+i] = Value{Kind: KindUndef}
	}

	// Point the prepared frame at the new stack window and push it.
	r.frame.PC = 0
	r.frame.Base = fpos
	r.frame.HBase = uint32(len(v.handlers))
	r.frame.Argc = 2
	v.Frames = append(v.Frames, &r.frame)

	// Run the frame under the native and run depth counters.
	v.nativeDepth++
	v.runDepth += 2
	exit, thrown, hasErr := v.runFrames(false)
	v.runDepth -= 2
	v.nativeDepth--

	// Return the thrown value, undefined for a suspended run, or the exit value.
	if hasErr {
		return ErrRes(thrown)
	}
	if exit.Kind == ExitSuspend {
		return Ok(UndefValue())
	}
	return Ok(exit.Value)
}

// Invoke calls the prepared callback with this and args and returns a thrown
// value as an error, as Vm.Invoke does. The caller may reuse args once Invoke
// returns: the prepared path copies them into its frame, and the generic path
// passes a copy because a native callee may keep its argument slice.
func (r *CallbackRunner) Invoke(this Value, args []Value) (Value, error) {
	var res Res
	if r.fast {
		res = r.CallFast(this, args)
	} else {
		res = r.v.Call(r.callee, this, slices.Clone(args))
	}
	if res.IsErr {
		return UndefValue(), r.v.Throw(res.Err)
	}
	return res.Value, nil
}

// callClosure pushes a base closure frame and runs it to completion.
func (v *Vm) callClosure(callee Value, id Id, this Value, args []Value) Res {
	return v.runClosure(callee, id, this, args, false)
}

// runClosure pushes a base closure frame and runs it to completion; construct
// marks a class constructor's construct call, the only way it may run.
func (v *Vm) runClosure(callee Value, id Id, this Value, args []Value, construct bool) Res {
	// Guard against native recursion overflow.
	if v.nativeDepth >= MaxNativeDepth {
		return ErrRes(v.RangeError("Maximum call stack size exceeded"))
	}
	fpos := len(v.Stack)
	v.push(callee)
	v.push(this)
	v.Stack = append(v.Stack, args...)

	// Push the closure frame and execute until it exits.
	if r := v.pushClosureFrame(id, fpos, len(args), true, construct); r.IsErr {
		v.Stack = v.Stack[:fpos]
		return r
	}
	v.nativeDepth++
	exit, thrown, hasErr := v.Run()
	v.nativeDepth--
	if hasErr {
		return ErrRes(thrown)
	}
	if exit.Kind == ExitSuspend {
		return Ok(UndefValue())
	}
	return Ok(exit.Value)
}

// callNative invokes a native built-in function while enforcing native depth limits.
func (v *Vm) callNative(fn NativeFn, callee Id, this Value, args []Value) Res {
	// Enforce native call depth and charge native fuel around the invocation.
	if v.nativeDepth >= MaxNativeDepth {
		return ErrRes(v.RangeError("Maximum call stack size exceeded"))
	}
	v.nativeDepth++
	v.spend(NativeFuel)
	r := fn(v, this, args, callee)
	v.nativeDepth--
	return r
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
	v.Frames = append(v.Frames, f)
}

// recycleFrame pops the top frame and keeps it in the spare pool for reuse.
func (v *Vm) recycleFrame() *Frame {
	n := len(v.Frames) - 1
	f := v.Frames[n]
	v.Frames = v.Frames[:n]
	return f
}

// allocFrame obtains a Frame from the spare pool or allocates a new one.
func (v *Vm) allocFrame() *Frame {
	if n := len(v.spareFrames); n > 0 {
		f := v.spareFrames[n-1]
		v.spareFrames = v.spareFrames[:n-1]
		*f = Frame{}
		return f
	}
	return &Frame{}
}

// pushClosureFrame prepares the stack slots and pushes a call frame for closure
// id. A class constructor runs only for a construct call.
func (v *Vm) pushClosureFrame(id Id, fpos int, argc int, isBase, construct bool) Res {
	// Enforce the maximum JavaScript call-stack depth.
	if len(v.Frames) >= MaxDepth {
		return ErrRes(v.RangeError("Maximum call stack size exceeded"))
	}
	cl := v.Heap.Get(id).Closure
	proto := cl.Proto
	if proto.IsCtor && !construct {
		return ErrRes(v.classCallError(id))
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
			extra = make([]Value, argc-params)
			copy(extra, v.Stack[fpos+2+params:fpos+2+argc])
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

	// Allocate the activation frame at the closure's code and stack window.
	f := v.allocFrame()
	f.Func = proto
	f.PC = 0
	f.Base = fpos

	// Bind the captured variables, handler base and extra arguments.
	f.Upvals = cl.Upvals
	f.HBase = uint32(len(v.handlers))
	f.Extra = extra
	f.Argc = uint32(argc)

	// Mark the frame kind, giving an async function its own coroutine.
	f.Kind = FrameKind{Tag: FrameKindNormal}
	if proto.IsAsync && !proto.IsGen {
		// An async function settles its own promise through a coroutine.
		f.Kind = FrameKind{Tag: FrameKindAsync, Coroutine: v.allocCoroutine(v.NewPromise())}
	}
	f.IsBase = isBase
	f.YieldPC = NoYield

	// Push the frame.
	v.pushFrame(f)
	return Ok(UndefValue())
}

// Run executes the active frames on the VM stack until the base frame returns, yields,
// suspends, or throws an uncaught exception.
func (v *Vm) Run() (Exit, Value, bool) {
	// Only a top-level resumable run can suspend at a loop back-edge.
	resumable := v.ResumableRun && v.runDepth == 0
	v.ResumableRun = false
	depth := uint32(2)
	if resumable {
		depth = 1
	}

	// Track nested run depth around the dispatch loop.
	v.runDepth += depth
	exit, thrown, hasErr := v.runFrames(resumable)
	v.runDepth -= depth
	return exit, thrown, hasErr
}

// ContinueFrames resumes frames left on the stack by an earlier suspension.
func (v *Vm) ContinueFrames() Res {
	// Do nothing when no frames were left suspended.
	if len(v.Frames) == 0 {
		return Ok(UndefValue())
	}
	v.ResumableRun = true
	_, thrown, hasErr := v.Run()
	v.ResumableRun = false
	if hasErr {
		return ErrRes(thrown)
	}
	return Ok(UndefValue())
}

// runFrames is the main bytecode dispatch loop with an inlined hot path for
// numeric, local, jump, loop, and direct closure call instructions.
func (v *Vm) runFrames(resumable bool) (Exit, Value, bool) {
	// Nothing to run when the frame stack is empty.
	if len(v.Frames) == 0 {
		return Exit{Kind: ExitReturn, Value: UndefValue()}, UndefValue(), false
	}
	f := v.Frames[len(v.Frames)-1]
	code := f.Func.Code
	base := f.Base + 2

	// Dispatch instructions of the top frame until it exits, throws or suspends.
	for {
		if f.PC >= len(code) {
			if exit, done := v.finishFrame(UndefValue()); done {
				return exit, UndefValue(), false
			}
			if len(v.Frames) == 0 {
				return Exit{Kind: ExitReturn, Value: UndefValue()}, UndefValue(), false
			}
			f = v.Frames[len(v.Frames)-1]
			code = f.Func.Code
			base = f.Base + 2
			continue
		}

		op := code[f.PC]
		f.PC++

		switch op.Code {
		case OpInt:
			v.Stack = append(v.Stack, Value{Kind: KindNum, Num: float64(op.Imm)})
			continue
		case OpConst:
			v.Stack = append(v.Stack, v.Consts[op.A])
			continue
		case OpUndef:
			v.Stack = append(v.Stack, Value{Kind: KindUndef})
			continue
		case OpNull:
			v.Stack = append(v.Stack, Value{Kind: KindNull})
			continue
		case OpTrue:
			v.Stack = append(v.Stack, Value{Kind: KindBool, Bool: true})
			continue
		case OpFalse:
			v.Stack = append(v.Stack, Value{Kind: KindBool})
			continue
		case OpPop:
			v.Stack = v.Stack[:len(v.Stack)-1]
			continue
		case OpDup:
			v.Stack = append(v.Stack, v.Stack[len(v.Stack)-1])
			continue
		case OpGetLocal:
			v.Stack = append(v.Stack, v.Stack[base+int(op.A)])
			continue
		case OpGetLocal2:
			v.Stack = append(v.Stack, v.Stack[base+int(op.A)], v.Stack[base+int(op.B)])
			continue
		case OpGetLocalChk:
			val := v.Stack[base+int(op.A)]
			if val.Kind != KindUninit {
				v.Stack = append(v.Stack, val)
				continue
			}
			f.PC--
		case OpSetLocal:
			v.Stack[base+int(op.A)] = v.Stack[len(v.Stack)-1]
			continue
		case OpSetLocalPop:
			n := len(v.Stack) - 1
			v.Stack[base+int(op.A)] = v.Stack[n]
			v.Stack = v.Stack[:n]
			continue
		case OpGetCell:
			idx := uint32(v.Stack[base+int(op.A)].Num)
			v.Stack = append(v.Stack, v.Cells[idx])
			continue
		case OpGetCellChk:
			idx := uint32(v.Stack[base+int(op.A)].Num)
			val := v.Cells[idx]
			if val.Kind != KindUninit {
				v.Stack = append(v.Stack, val)
				continue
			}
			f.PC--
		case OpSetCellPop:
			n := len(v.Stack) - 1
			idx := uint32(v.Stack[base+int(op.A)].Num)
			v.Cells[idx] = v.Stack[n]
			v.Stack = v.Stack[:n]
			continue
		case OpGetUpval:
			v.Stack = append(v.Stack, v.Cells[f.Upvals[op.A]])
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
			val := v.Globals[op.A]
			if val.Kind != KindUninit {
				v.Stack = append(v.Stack, val)
				continue
			}
			f.PC--
		case OpAdd:
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n-2] = Value{Kind: KindNum, Num: a.Num + b.Num}
				v.Stack = v.Stack[:n-1]
				continue
			}
			if a.Kind == KindStr && b.Kind == KindStr {
				v.Stack[n-2] = Value{Kind: KindStr, Str: v.Atoms.ConcatPair(a.Str, b.Str)}
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpSub:
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n-2] = Value{Kind: KindNum, Num: a.Num - b.Num}
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpMul:
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n-2] = Value{Kind: KindNum, Num: a.Num * b.Num}
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpDiv:
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n-2] = Value{Kind: KindNum, Num: a.Num / b.Num}
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpMod:
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				ai, bi := int64(a.Num), int64(b.Num)
				if bi != 0 && float64(ai) == a.Num && float64(bi) == b.Num {
					v.Stack[n-2] = Value{Kind: KindNum, Num: float64(ai % bi)}
				} else {
					v.Stack[n-2] = Value{Kind: KindNum, Num: JsRem(a.Num, b.Num)}
				}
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
			n := len(v.Stack) - 1
			a, b := v.Stack[base+int(op.A)], v.Stack[n]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n] = Value{Kind: KindNum, Num: a.Num + b.Num}
				continue
			}
			if a.Kind == KindStr && b.Kind == KindStr {
				v.Stack[n] = Value{Kind: KindStr, Str: v.Atoms.ConcatPair(a.Str, b.Str)}
				continue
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
				v.Stack[n] = arithNum(op.Arith, v.Stack[n].Num, float64(op.Imm))
				continue
			}
			f.PC--
		case OpArithLocalL:
			n := len(v.Stack) - 1
			a, b := v.Stack[base+int(op.A)], v.Stack[n]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n] = arithNum(op.Arith, a.Num, b.Num)
				continue
			}
			f.PC--
		case OpArithLocalR:
			n := len(v.Stack) - 1
			a, b := v.Stack[n], v.Stack[base+int(op.A)]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n] = arithNum(op.Arith, a.Num, b.Num)
				continue
			}
			f.PC--
		case OpArithLocals:
			a, b := v.Stack[base+int(op.A)], v.Stack[base+int(op.B)]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack = append(v.Stack, arithNum(op.Arith, a.Num, b.Num))
				continue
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
		case OpLt:
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n-2] = Value{Kind: KindBool, Bool: a.Num < b.Num}
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpLe:
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n-2] = Value{Kind: KindBool, Bool: a.Num <= b.Num}
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpStrictEq:
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n-2] = Value{Kind: KindBool, Bool: a.Num == b.Num}
				v.Stack = v.Stack[:n-1]
				continue
			}
			f.PC--
		case OpStrictNe:
			n := len(v.Stack)
			a, b := v.Stack[n-2], v.Stack[n-1]
			if a.Kind == KindNum && b.Kind == KindNum {
				v.Stack[n-2] = Value{Kind: KindBool, Bool: a.Num != b.Num}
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
				continue
			}
			f.PC--
		case OpJumpIfFalse:
			n := len(v.Stack) - 1
			cond := v.Stack[n]
			v.Stack = v.Stack[:n]
			if (cond.Kind == KindBool && !cond.Bool) || cond.Kind == KindNull || cond.Kind == KindUndef ||
				(cond.Kind == KindNum && (cond.Num == 0 || cond.Num != cond.Num)) {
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
				v.Stack = append(v.Stack, cond)
				f.PC--
			} else if cond.Kind == KindBool || cond.Kind == KindNum || cond.Kind == KindObj {
				continue
			} else {
				v.Stack = append(v.Stack, cond)
				f.PC--
			}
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
					v.Stack[dst] = Value{Kind: KindStr, Str: v.Atoms.ConcatPair(aVal.Str, bVal.Str)}
					continue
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
				if next < v.Stack[base+int(op.B)].Num {
					if v.budget > 1 && (!resumable || !v.SuspendWanted) {
						v.budget--
						f.PC = int(op.C)
						continue
					}
					v.Stack[iSlot].Num = next - 1
					f.PC--
				} else {
					continue
				}
			} else {
				f.PC--
			}
		case OpForLoopLe:
			iSlot := base + int(op.A)
			if v.Stack[iSlot].Kind == KindNum && v.Stack[base+int(op.B)].Kind == KindNum {
				next := v.Stack[iSlot].Num + 1
				v.Stack[iSlot].Num = next
				if next <= v.Stack[base+int(op.B)].Num {
					if v.budget > 1 && (!resumable || !v.SuspendWanted) {
						v.budget--
						f.PC = int(op.C)
						continue
					}
					v.Stack[iSlot].Num = next - 1
					f.PC--
				} else {
					continue
				}
			} else {
				f.PC--
			}
		case OpCall:
			// Fast path for non-async, non-generator JS closure calls: push a frame
			// directly onto v.Frames without re-entering Go's v.Run() recursively.
			argc := int(op.A)
			fpos := len(v.Stack) - argc - 2
			callee := v.Stack[fpos]
			if callee.Kind == KindObj && v.budget > 1 && len(v.Frames) < MaxDepth {
				cObj := v.Heap.Get(callee.Obj)
				if cObj.Kind == ObjClosure && cObj.Closure != nil && cObj.Closure.Proto.inlineCall() {
					v.budget--
					proto := cObj.Closure.Proto
					if proto.IsArrow {
						v.Stack[fpos+1] = cObj.Closure.This
					}
					params := int(proto.Params)
					locals := int(proto.Locals)
					if locals < params {
						locals = params
					}
					var extra []Value
					if argc > params {
						if !proto.NoExtra {
							extra = make([]Value, argc-params)
							copy(extra, v.Stack[fpos+2+params:fpos+2+argc])
						}
						v.Stack = v.Stack[:fpos+2+params]
					}
					need := fpos + 2 + locals
					for len(v.Stack) < need {
						v.Stack = append(v.Stack, Value{Kind: KindUndef})
					}
					nf := v.allocFrame()
					nf.Func = proto
					nf.PC = 0
					nf.Base = fpos
					nf.Upvals = cObj.Closure.Upvals
					nf.HBase = uint32(len(v.handlers))
					nf.Extra = extra
					nf.Argc = uint32(argc)
					nf.Kind = FrameKind{Tag: FrameKindNormal}
					nf.Depth = f.Depth + 1
					nf.IsBase = false
					nf.YieldPC = NoYield
					v.Frames = append(v.Frames, nf)
					f = nf
					code = proto.Code
					base = fpos + 2
					continue
				}
			}
			f.PC--
		case OpReturn:
			n := len(v.Stack) - 1
			ret := v.Stack[n]
			v.Stack = v.Stack[:n]
			if f.Kind.Tag == FrameKindNormal {
				v.handlers = v.handlers[:f.HBase]
				v.Stack = v.Stack[:f.Base]
				v.Frames = v.Frames[:len(v.Frames)-1]
				if !f.Pinned {
					v.spareFrames = append(v.spareFrames, f)
				}
				if f.IsBase {
					return Exit{Kind: ExitReturn, Value: ret}, UndefValue(), false
				}
				v.Stack = append(v.Stack, ret)
				f = v.Frames[len(v.Frames)-1]
				code = f.Func.Code
				base = f.Base + 2
				continue
			}
			v.Stack = append(v.Stack, ret)
			f.PC--
		default:
			f.PC--
		}

		// Cold path: delegate to execOp.
		op = code[f.PC]
		f.PC++
		exit, thrown, status := v.execOp(f, op, resumable)
		switch status {
		case execContinue:
			if len(v.Frames) == 0 {
				return Exit{Kind: ExitReturn, Value: UndefValue()}, UndefValue(), false
			}
			f = v.Frames[len(v.Frames)-1]
			code = f.Func.Code
			base = f.Base + 2
		case execExit:
			return exit, UndefValue(), false
		case execThrow:
			if handled, exitVal, errVal, isErr := v.handleThrow(thrown); !handled {
				if isErr {
					return Exit{}, errVal, true
				}
				return exitVal, UndefValue(), false
			}
			if len(v.Frames) == 0 {
				return Exit{Kind: ExitReturn, Value: UndefValue()}, UndefValue(), false
			}
			f = v.Frames[len(v.Frames)-1]
			code = f.Func.Code
			base = f.Base + 2
		}
	}
}

type execStatus uint8

const (
	execContinue execStatus = iota
	execExit
	execThrow
)

// execOp executes a single bytecode instruction in frame f.
func (v *Vm) execOp(f *Frame, op Op, resumable bool) (Exit, Value, execStatus) {
	switch op.Code {
	case OpNop:
		return Exit{}, UndefValue(), execContinue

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
	case OpSetLocal:
		v.Stack[f.Base+2+int(op.A)] = v.top()
	case OpGetLocal2:
		v.push(v.Stack[f.Base+2+int(op.A)])
		v.push(v.Stack[f.Base+2+int(op.B)])
	case OpGetLocalChk:
		val := v.Stack[f.Base+2+int(op.A)]
		if val.Kind == KindUninit {
			return Exit{}, v.tdzError(Atom(op.B)), execThrow
		}
		v.push(val)
	case OpGetGlobal:
		val := v.Globals[op.A]
		if val.Kind == KindUninit {
			name := v.Atoms.Text(v.GlobalNames[op.A])
			return Exit{}, v.ReferenceError(fmt.Sprintf("Unknown identifier '%s'.", name)), execThrow
		}
		v.push(val)
	case OpSetGlobal:
		v.Globals[op.A] = v.top()
		if int(op.A) < len(v.GlobalNames) {
			v.GlobalMap[v.GlobalNames[op.A]] = v.top()
		}
	case OpGetUpval:
		v.push(v.Cells[f.Upvals[op.A]])
	case OpSetUpval:
		v.Cells[f.Upvals[op.A]] = v.top()
	case OpGetUpvalChk:
		val := v.Cells[f.Upvals[op.A]]
		if val.Kind == KindUninit {
			return Exit{}, v.tdzError(Atom(op.B)), execThrow
		}
		v.push(val)
	case OpNewCell:
		idx := v.newCell()
		if len(v.Stack) > f.Base+2+int(f.Func.Locals) {
			v.Cells[idx] = v.pop()
			v.push(NumValue(float64(idx)))
		} else {
			v.Stack[f.Base+2+int(op.A)] = NumValue(float64(idx))
		}
	case OpGetCell:
		idx := uint32(v.Stack[f.Base+2+int(op.A)].Num)
		v.push(v.Cells[idx])
	case OpSetCell:
		idx := uint32(v.Stack[f.Base+2+int(op.A)].Num)
		v.Cells[idx] = v.top()
	case OpGetCellChk:
		idx := uint32(v.Stack[f.Base+2+int(op.A)].Num)
		val := v.Cells[idx]
		if val.Kind == KindUninit {
			return Exit{}, v.tdzError(Atom(op.B)), execThrow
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
		OpIncLocal, OpDecLocal, OpArithI, OpArithLocalL, OpArithLocalR, OpArithLocals,
		OpForLoopLt, OpForLoopLe:
		return v.execFusedOp(f, op, resumable)

	// Control flow.
	case OpJump, OpJumpIfFalse, OpJumpIfTrue, OpJumpIfFalseKeep, OpJumpIfTrueKeep,
		OpJumpIfNotNullishKeep, OpJumpIfNotUndef, OpJumpUnless, OpJumpUnlessI,
		OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal:
		return v.execJumpOp(f, op, resumable)

	// Objects, arrays, properties, and strings.
	case OpNewObject, OpNewArray, OpArrayPush, OpGetProp, OpGetPropLocal, OpSetProp,
		OpDelProp, OpGetElem, OpSetElem, OpSetElemDrop, OpDelElem, OpDefineField,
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
		return Exit{}, v.pop(), execThrow
	case OpThrowType:
		return Exit{}, v.TypeError(v.Atoms.Text(Atom(op.A))), execThrow
	case OpThrowRange:
		return Exit{}, v.RangeError(v.Atoms.Text(Atom(op.A))), execThrow
	case OpThrowReference:
		return Exit{}, v.ReferenceError(v.Atoms.Text(Atom(op.A))), execThrow
	case OpThrowSyntax:
		return Exit{}, v.SyntaxError(v.Atoms.Text(Atom(op.A))), execThrow
	case OpThrowUnsupported:
		return Exit{}, v.Failure(v.Realm.SyntaxErrorProto, v.Atoms.Text(Atom(op.A)), DiagnosticUnsupportedSyntax), execThrow

	// Generators, coroutines, and suspension.
	case OpGeneratorStart, OpYield, OpYieldDrop, OpYieldStar, OpAwait, OpEntryPause:
		return v.execCoroOp(f, op, resumable)

	default:
		return v.execExtOp(f, op)
	}
	return Exit{}, UndefValue(), execContinue
}

// execArithOrUnary evaluates standard stack-based arithmetic, bitwise, comparison, and unary ops.
func (v *Vm) execArithOrUnary(op Op) (Exit, Value, execStatus) {
	// BigInt operands of -, ++, -- and ~ stay BigInts.
	switch op.Code {
	case OpNeg, OpInc, OpDec, OpBitNot:
		if v.top().Kind == KindBig {
			res, errVal := v.execBigUnary(op.Code, v.pop())
			if errVal != nil {
				return Exit{}, *errVal, execThrow
			}
			v.push(res)
			return Exit{}, UndefValue(), execContinue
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
			return Exit{}, *e, execThrow
		}
	}
	switch op.Code {
	case OpNeg:
		n, errVal := v.toNumber(v.pop())
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.push(NumValue(-n))
		return Exit{}, UndefValue(), execContinue
	case OpInc:
		n, errVal := v.toNumber(v.pop())
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.push(NumValue(n + 1))
		return Exit{}, UndefValue(), execContinue
	case OpDec:
		n, errVal := v.toNumber(v.pop())
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.push(NumValue(n - 1))
		return Exit{}, UndefValue(), execContinue
	case OpBitNot:
		n, errVal := v.toNumber(v.pop())
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.push(NumValue(float64(^ToInt32(n))))
		return Exit{}, UndefValue(), execContinue
	case OpNot:
		v.push(BoolValue(!v.truthy(v.pop())))
		return Exit{}, UndefValue(), execContinue
	case OpTypeof:
		v.push(v.StaticStr(v.typeofStr(v.pop())))
		return Exit{}, UndefValue(), execContinue
	case OpTypeofGlobal:
		v.push(v.StaticStr(v.typeofStr(v.Globals[op.A])))
		return Exit{}, UndefValue(), execContinue
	case OpToNumber:
		n, errVal := v.toNumber(v.pop())
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.push(NumValue(n))
		return Exit{}, UndefValue(), execContinue
	case OpToStr:
		s, errVal := v.toStringText(v.pop())
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.push(v.StrVal(s))
		return Exit{}, UndefValue(), execContinue
	}

	// Pop right then left operand for binary operators.
	b := v.pop()
	a := v.pop()
	return v.execBinary(op.Code, a, b)
}

// addValues is the + operator: objects become primitives with no hint, then
// a string on either side concatenates, a BigInt pair adds as BigInts, and
// anything else adds as numbers.
func (v *Vm) addValues(a, b Value) (Value, *Value) {
	// Opaque operands fail; objects convert first, left then right.
	if e := v.dataOperands(a, b); e != nil {
		return UndefValue(), e
	}
	var thrown *Value
	if a.Kind == KindObj {
		if a, thrown = v.primitiveOf(a, HintDefault); thrown != nil {
			return UndefValue(), thrown
		}
	}
	if b.Kind == KindObj {
		if b, thrown = v.primitiveOf(b, HintDefault); thrown != nil {
			return UndefValue(), thrown
		}
	}

	// A string on either side concatenates, but + refuses a symbol's text.
	if a.Kind == KindStr || b.Kind == KindStr {
		if a.Kind == KindSym || b.Kind == KindSym {
			errVal := v.TypeError("Cannot convert a symbol to a string")
			return UndefValue(), &errVal
		}
		sa, errA := v.toStringText(a)
		if errA != nil {
			return UndefValue(), errA
		}
		sb, errB := v.toStringText(b)
		if errB != nil {
			return UndefValue(), errB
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

// execBinary evaluates a binary opcode on operands a and b and pushes the result.
func (v *Vm) execBinary(code OpCode, a, b Value) (Exit, Value, execStatus) {
	// Fast numeric path for common arithmetic and comparison operators.
	if a.Kind == KindNum && b.Kind == KindNum {
		switch code {
		case OpAdd:
			v.push(NumValue(a.Num + b.Num))
			return Exit{}, UndefValue(), execContinue
		case OpSub:
			v.push(NumValue(a.Num - b.Num))
			return Exit{}, UndefValue(), execContinue
		case OpMul:
			v.push(NumValue(a.Num * b.Num))
			return Exit{}, UndefValue(), execContinue
		case OpDiv:
			v.push(NumValue(a.Num / b.Num))
			return Exit{}, UndefValue(), execContinue
		case OpMod:
			v.push(NumValue(JsRem(a.Num, b.Num)))
			return Exit{}, UndefValue(), execContinue
		case OpPow:
			v.push(NumValue(JsPow(a.Num, b.Num)))
			return Exit{}, UndefValue(), execContinue
		case OpLt:
			v.push(BoolValue(a.Num < b.Num))
			return Exit{}, UndefValue(), execContinue
		case OpLe:
			v.push(BoolValue(a.Num <= b.Num))
			return Exit{}, UndefValue(), execContinue
		case OpGt:
			v.push(BoolValue(a.Num > b.Num))
			return Exit{}, UndefValue(), execContinue
		case OpGe:
			v.push(BoolValue(a.Num >= b.Num))
			return Exit{}, UndefValue(), execContinue
		}
	}

	// Refuse an opaque operand. + has its own conversion; other operators
	// but equality, in and instanceof convert objects to primitives with the
	// number hint.
	if e := v.binaryOperands(code, a, b); e != nil {
		return Exit{}, *e, execThrow
	}
	switch code {
	case OpAdd:
		sum, thrown := v.addValues(a, b)
		if thrown != nil {
			return Exit{}, *thrown, execThrow
		}
		v.push(sum)
		return Exit{}, UndefValue(), execContinue
	case OpStrictEq, OpStrictNe, OpEq, OpNe, OpIn, OpInstanceOf:
	default:
		var thrown *Value
		if a.Kind == KindObj {
			if a, thrown = v.primitiveOf(a, HintNumber); thrown != nil {
				return Exit{}, *thrown, execThrow
			}
		}
		if b.Kind == KindObj {
			if b, thrown = v.primitiveOf(b, HintNumber); thrown != nil {
				return Exit{}, *thrown, execThrow
			}
		}
	}

	// Hand BigInt operands to the BigInt arithmetic.
	if a.Kind == KindBig || b.Kind == KindBig {
		res, errVal, handled := v.execBigBinary(code, a, b)
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		if handled {
			v.push(res)
			return Exit{}, UndefValue(), execContinue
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
			return Exit{}, *thrown, execThrow
		}
		v.push(BoolValue(eq))
	case OpNe:
		eq, thrown := v.looseEqual(a, b)
		if thrown != nil {
			return Exit{}, *thrown, execThrow
		}
		v.push(BoolValue(!eq))
	case OpIn:
		if b.Kind != KindObj {
			return Exit{}, v.TypeError("The 'in' operator requires a data object on the right-hand side."), execThrow
		}
		key, err := v.KeyOf(a)
		if err != nil {
			return Exit{}, v.ErrorValue(err), execThrow
		}
		v.push(BoolValue(v.hasProperty(b.Obj, key)))
	case OpLt, OpLe, OpGt, OpGe:
		ok, errVal := v.relational(code, a, b)
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.push(BoolValue(ok))
	case OpInstanceOf:
		ok, errVal := v.instanceOf(a, b)
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.push(BoolValue(ok))
	default:
		na, errA := v.operandNumber(a)
		if errA != nil {
			return Exit{}, *errA, execThrow
		}
		nb, errB := v.operandNumber(b)
		if errB != nil {
			return Exit{}, *errB, execThrow
		}
		v.push(evalNumericBinary(code, na, nb))
	}
	return Exit{}, UndefValue(), execContinue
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
func (v *Vm) execFusedOp(f *Frame, op Op, resumable bool) (Exit, Value, execStatus) {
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
	case OpAddLocalI:
		lv := v.Stack[base+int(op.A)]
		if lv.Kind == KindNum {
			v.Stack[base+int(op.A)] = NumValue(lv.Num + float64(op.Imm))
			return Exit{}, UndefValue(), execContinue
		}
		na, errVal := v.toNumber(lv)
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.Stack[base+int(op.A)] = NumValue(na + float64(op.Imm))
	case OpSubLocalI:
		lv := v.Stack[base+int(op.A)]
		if lv.Kind == KindNum {
			v.Stack[base+int(op.A)] = NumValue(lv.Num - float64(op.Imm))
			return Exit{}, UndefValue(), execContinue
		}
		na, errVal := v.toNumber(lv)
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.Stack[base+int(op.A)] = NumValue(na - float64(op.Imm))
	case OpIncLocal:
		lv := v.Stack[base+int(op.A)]
		if e := v.dataOperand(lv, updateNotData(false)); e != nil {
			return Exit{}, *e, execThrow
		}
		if lv.Kind == KindBig {
			res, errVal := v.execBigUnary(OpInc, lv)
			if errVal != nil {
				return Exit{}, *errVal, execThrow
			}
			v.Stack[base+int(op.A)] = res
			return Exit{}, UndefValue(), execContinue
		}
		na, errVal := v.toNumber(lv)
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.Stack[base+int(op.A)] = NumValue(na + 1)
	case OpDecLocal:
		lv := v.Stack[base+int(op.A)]
		if e := v.dataOperand(lv, updateNotData(true)); e != nil {
			return Exit{}, *e, execThrow
		}
		if lv.Kind == KindBig {
			res, errVal := v.execBigUnary(OpDec, lv)
			if errVal != nil {
				return Exit{}, *errVal, execThrow
			}
			v.Stack[base+int(op.A)] = res
			return Exit{}, UndefValue(), execContinue
		}
		na, errVal := v.toNumber(lv)
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.Stack[base+int(op.A)] = NumValue(na - 1)
	case OpArithI:
		a := v.pop()
		if a.Kind != KindNum {
			return v.execArithOp(op.Arith, a, NumValue(float64(op.Imm)))
		}
		v.push(arithNum(op.Arith, a.Num, float64(op.Imm)))
	case OpArithLocalL:
		b := v.pop()
		a := v.Stack[base+int(op.A)]
		if a.Kind == KindNum && b.Kind == KindNum {
			v.push(arithNum(op.Arith, a.Num, b.Num))
			return Exit{}, UndefValue(), execContinue
		}
		return v.execArithOp(op.Arith, a, b)
	case OpArithLocalR:
		a := v.pop()
		b := v.Stack[base+int(op.A)]
		if a.Kind == KindNum && b.Kind == KindNum {
			v.push(arithNum(op.Arith, a.Num, b.Num))
			return Exit{}, UndefValue(), execContinue
		}
		return v.execArithOp(op.Arith, a, b)
	case OpArithLocals:
		a := v.Stack[base+int(op.A)]
		b := v.Stack[base+int(op.B)]
		if a.Kind == KindNum && b.Kind == KindNum {
			v.push(arithNum(op.Arith, a.Num, b.Num))
			return Exit{}, UndefValue(), execContinue
		}
		return v.execArithOp(op.Arith, a, b)
	case OpForLoopLt, OpForLoopLe:
		return v.execForLoop(f, op, resumable)
	}
	return Exit{}, UndefValue(), execContinue
}

// execArithOp maps an ArithOp to execBinary for non-numeric fallback operands.
func (v *Vm) execArithOp(ar ArithOp, a, b Value) (Exit, Value, execStatus) {
	return v.execBinary(arithOpCodes[ar], a, b)
}

// arithOpCodes maps each ArithOp to the opcode with the same semantics.
var arithOpCodes = [11]OpCode{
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
}

// execForLoop increments local A, compares against local B, and jumps back to C if the loop continues.
func (v *Vm) execForLoop(f *Frame, op Op, resumable bool) (Exit, Value, execStatus) {
	// Charge fuel on the loop back-edge and honor suspend requests.
	if r := v.tick(); r.IsErr {
		return Exit{}, r.Err, execThrow
	}
	if resumable && v.SuspendWanted {
		f.PC--
		v.Suspended = true
		return Exit{Kind: ExitSuspend}, UndefValue(), execExit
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
		return Exit{}, UndefValue(), execContinue
	}

	// A BigInt counter increments and compares as a BigInt.
	if idxVal.Kind == KindBig {
		next, errVal := v.execBigUnary(OpInc, idxVal)
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		v.Stack[base+int(op.A)] = next
		ord, ok, errCmp := v.bigCompare(next, limVal)
		if errCmp != nil {
			return Exit{}, *errCmp, execThrow
		}
		if ok && (ord < 0 || (ord == 0 && op.Code == OpForLoopLe)) {
			f.PC = int(op.C)
		}
		return Exit{}, UndefValue(), execContinue
	}

	// Any other counter converts both operands to numbers; opaque ones fail.
	if e := v.dataOperand(idxVal, incNotData); e != nil {
		return Exit{}, *e, execThrow
	}
	if e := v.dataOperand(limVal, binaryNotData); e != nil {
		return Exit{}, *e, execThrow
	}
	na, errA := v.toNumber(idxVal)
	if errA != nil {
		return Exit{}, *errA, execThrow
	}
	nb, errB := v.toNumber(limVal)
	if errB != nil {
		return Exit{}, *errB, execThrow
	}
	next := na + 1
	v.Stack[base+int(op.A)] = NumValue(next)

	// Increment the counter, store it and loop back while it is within the bound.
	cond := next < nb
	if op.Code == OpForLoopLe {
		cond = next <= nb
	}
	if cond {
		f.PC = int(op.C)
	}
	return Exit{}, UndefValue(), execContinue
}

// execJumpOp evaluates branch and jump instructions, metering backward edges.
func (v *Vm) execJumpOp(f *Frame, op Op, resumable bool) (Exit, Value, execStatus) {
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
	case OpJumpIfFalseKeep:
		take = !v.truthy(v.top())
	case OpJumpIfTrueKeep:
		take = v.truthy(v.top())
	case OpJumpIfNotNullishKeep:
		k := v.top().Kind
		take = k != KindNull && k != KindUndef
	case OpJumpIfNotUndef:
		take = v.top().Kind != KindUndef
	case OpJumpUnless:
		b := v.pop()
		a := v.pop()
		ok, errVal := v.compareArith(op.Arith, a, b)
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		take = !ok
	case OpJumpUnlessI:
		ok, errVal := v.compareArith(op.Arith, v.pop(), NumValue(float64(op.Imm)))
		if errVal != nil {
			return Exit{}, *errVal, execThrow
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
			return Exit{}, *errVal, execThrow
		}
		take = !ok
	}

	// Meter backward jumps as loop back-edges and allow suspension if resumable.
	if take {
		if target < f.PC {
			if r := v.tick(); r.IsErr {
				return Exit{}, r.Err, execThrow
			}
			if resumable && v.SuspendWanted {
				// The condition is already consumed: continue at the loop head.
				f.PC = target
				v.Suspended = true
				return Exit{Kind: ExitSuspend}, UndefValue(), execExit
			}
		}
		f.PC = target
	}
	return Exit{}, UndefValue(), execContinue
}

// execObjOp handles object, array, property, element, concatenation, and template ops.
func (v *Vm) execObjOp(f *Frame, op Op) (Exit, Value, execStatus) {
	switch op.Code {
	case OpNewObject:
		// Reserve the literal's named property slots up front.
		id := v.NewObject()
		if op.A > 0 {
			v.Heap.Get(id).Props.List = make([]Prop, 0, op.A)
		}
		v.push(ObjValue(id))
	case OpNewArray:
		n := int(op.A)
		start := len(v.Stack) - n
		items := make([]Value, n)
		copy(items, v.Stack[start:])
		v.Stack = v.Stack[:start]
		v.push(v.NewArray(items))
	case OpArrayPush:
		val := v.pop()
		arr := v.top()
		if arr.Kind == KindObj && v.Heap.Get(arr.Obj).Kind == ObjArray {
			v.markContained(val)
			obj := v.Heap.Get(arr.Obj)
			obj.Items = AppendItems(obj.Items, val)
		}
	case OpGetProp:
		return v.execGetProp(f, v.pop(), Atom(op.A), int(op.B))
	case OpGetPropLocal:
		objVal := v.Stack[f.Base+2+int(op.A)]
		return v.execGetProp(f, objVal, Atom(op.B), int(op.C))
	case OpSetProp:
		val := v.pop()
		objVal := v.pop()
		if objVal.Kind != KindObj {
			return Exit{}, v.primitiveWriteError(objVal, Atom(op.A)), execThrow
		}
		if e := v.checkAssignment(objVal.Obj, Atom(op.A), val); e != nil {
			return Exit{}, *e, execThrow
		}
		if r := v.setProp(objVal.Obj, Atom(op.A), val); r.IsErr {
			return Exit{}, r.Err, execThrow
		}
		v.push(val)
	case OpDelProp:
		objVal := v.pop()
		if objVal.Kind != KindObj {
			return Exit{}, v.deletePrimitive(objVal, Atom(op.A)), execThrow
		}
		r := v.deleteObjProp(objVal.Obj, Atom(op.A))
		if r.IsErr {
			return Exit{}, r.Err, execThrow
		}
		v.push(r.Value)
	case OpGetElem:
		key := v.pop()
		objVal := v.pop()
		return v.execGetElem(objVal, key)
	case OpSetElem, OpSetElemDrop:
		val := v.pop()
		key := v.pop()
		objVal := v.pop()
		if errVal, status := v.execSetElem(objVal, key, val); status != execContinue {
			return Exit{}, errVal, execThrow
		}
		if op.Code == OpSetElem {
			v.push(val)
		}
	case OpDelElem:
		// The key converts first, whatever the base.
		key := v.pop()
		objVal := v.pop()
		a, errVal := v.propKey(key)
		if errVal != nil {
			return Exit{}, *errVal, execThrow
		}
		if objVal.Kind != KindObj {
			return Exit{}, v.deletePrimitive(objVal, a), execThrow
		}
		r := v.deleteObjProp(objVal.Obj, a)
		if r.IsErr {
			return Exit{}, r.Err, execThrow
		}
		v.push(r.Value)
	case OpDefineField:
		val := v.pop()
		objVal := v.top()
		if objVal.Kind == KindObj {
			v.setObjProp(objVal.Obj, Atom(op.A), val)
		}
	case OpDefineMethod:
		if op.Flags&MethodClass != 0 {
			if errVal, ok := v.defineClassMethod(Atom(op.A), op.Flags); !ok {
				return Exit{}, errVal, execThrow
			}
			break
		}
		// An object literal's method is an ordinary property whose home is
		// the object.
		val := v.pop()
		objVal := v.top()
		if objVal.Kind == KindObj {
			if val.Kind == KindObj {
				if cl := v.Heap.Get(val.Obj).Closure; cl != nil {
					cl.Home = objVal.Obj
				}
			}
			v.setObjProp(objVal.Obj, Atom(op.A), val)
		}
	case OpDefineElem:
		val := v.pop()
		key := v.pop()
		objVal := v.top()
		if errVal, status := v.execSetElem(objVal, key, val); status != execContinue {
			return Exit{}, errVal, execThrow
		}
	case OpConcat:
		n := int(op.A)
		start := len(v.Stack) - n
		parts := make([]StrID, n)
		for i := 0; i < n; i++ {
			s, errVal := v.toStringText(v.Stack[start+i])
			if errVal != nil {
				return Exit{}, *errVal, execThrow
			}
			parts[i] = v.Atoms.Alloc(s)
		}
		v.Stack = v.Stack[:start]
		v.push(v.ConcatStrs(parts))
	case OpTemplate:
		v.push(v.templateObject(int(op.A)))
	}
	return Exit{}, UndefValue(), execContinue
}

// execGetProp reads property key from objVal, using an inline cache slot when available.
func (v *Vm) execGetProp(f *Frame, objVal Value, key Atom, icIdx int) (Exit, Value, execStatus) {
	// Nullish receivers throw; other primitives read string length or their
	// realm prototype with the primitive as the getter's receiver.
	if objVal.Kind == KindUndef || objVal.Kind == KindNull {
		return Exit{}, v.nullishRead(objVal, v.atomText(key)), execThrow
	}
	if objVal.Kind != KindObj {
		return v.execGetPrimitive(objVal, key)
	}

	// Fast array and typed-array length and monomorphic inline cache check.
	obj := v.Heap.Get(objVal.Obj)
	if obj.Kind == ObjArray && key == v.Names.Length {
		v.push(NumValue(float64(v.arrayLen(obj))))
		return Exit{}, UndefValue(), execContinue
	}
	if b := typedView(obj); b != nil && key == v.Names.Length {
		v.push(NumValue(float64(b.Len)))
		return Exit{}, UndefValue(), execContinue
	}
	if icIdx >= 0 && icIdx < len(f.Func.ICSlots) {
		ic := &f.Func.ICSlots[icIdx]
		if ic.Shape != 0 && ic.Shape == obj.Shape && int(ic.Index) < len(obj.Props.List) && isDataProp(&obj.Props.List[ic.Index]) {
			v.push(obj.Props.List[ic.Index].Value)
			return Exit{}, UndefValue(), execContinue
		}
		if obj.Kind == ObjOrdinary && obj.Shape != 0 {
			for i := range obj.Props.List {
				if obj.Props.List[i].Key == key && isDataProp(&obj.Props.List[i]) {
					ic.Shape = obj.Shape
					ic.Index = int32(i)
					v.push(obj.Props.List[i].Value)
					return Exit{}, UndefValue(), execContinue
				}
			}
		}
	}
	r := v.memberRead(objVal.Obj, key)
	if r.IsErr {
		return Exit{}, r.Err, execThrow
	}
	v.push(r.Value)
	return Exit{}, UndefValue(), execContinue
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
	return v.TypeError(fmt.Sprintf("Cannot create property '%s' on %s '%s'.", keyText, v.typeofStr(val), text))
}

// isStringData reports whether key names string val's length or one of its
// code units.
func (v *Vm) isStringData(val Value, key Atom) bool {
	if val.Kind != KindStr || IsSymbolAtom(key) {
		return false
	}
	if key == v.Names.Length {
		return true
	}
	idx, ok := arrayIndex(v.Atoms.Text(key))
	return ok && idx < UnitLen(v.Atoms.Get(val.Str))
}

// execGetPrimitive pushes property key of primitive val: a string's length,
// or the property its realm prototype gives with val as the receiver.
func (v *Vm) execGetPrimitive(val Value, key Atom) (Exit, Value, execStatus) {
	// A string's length is its UTF-16 unit count.
	if val.Kind == KindStr && key == v.Names.Length {
		v.push(NumValue(float64(UnitLen(v.Atoms.Get(val.Str)))))
		return Exit{}, UndefValue(), execContinue
	}
	proto := v.ProtoOf(val)
	if proto == NoID {
		v.push(UndefValue())
		return Exit{}, UndefValue(), execContinue
	}
	r := v.getProp(proto, key, val)
	if r.IsErr {
		return Exit{}, r.Err, execThrow
	}
	v.push(r.Value)
	return Exit{}, UndefValue(), execContinue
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
		return Atom(val.Sym), nil
	}

	// An opaque key stayed an object and keys by its text.
	s, thrown := v.toStringText(val)
	if thrown != nil {
		return 0, thrown
	}
	return v.Atoms.Intern(s), nil
}

// execGetElem reads an indexed element or computed property from objVal.
func (v *Vm) execGetElem(objVal, key Value) (Exit, Value, execStatus) {
	// Nullish receivers throw; strings index by UTF-16 code unit.
	if objVal.Kind == KindUndef || objVal.Kind == KindNull {
		return Exit{}, v.nullishRead(objVal, v.keyMessage(key)), execThrow
	}
	if objVal.Kind == KindStr {
		// A string reads its length or a code unit by numeric or canonical index key.
		units := UnitsOf(v.Atoms.Get(objVal.Str))
		idx, ok := FastIndex(key.Num)
		if !ok || key.Kind != KindNum {
			a, thrown := v.propKey(key)
			if thrown != nil {
				return Exit{}, *thrown, execThrow
			}
			if idx, ok = arrayIndex(v.Atoms.Text(a)); !ok || IsSymbolAtom(a) {
				return v.execGetPrimitive(objVal, a)
			}
		}
		if idx < len(units) {
			v.push(v.CharStr(units[idx]))
		} else {
			v.push(UndefValue())
		}
		return Exit{}, UndefValue(), execContinue
	}
	if objVal.Kind != KindObj {
		a, thrown := v.propKey(key)
		if thrown != nil {
			return Exit{}, *thrown, execThrow
		}
		return v.execGetPrimitive(objVal, a)
	}

	// Fast indexed access for arrays and typed arrays, falling back to string property lookup.
	obj := v.Heap.Get(objVal.Obj)
	if obj.Kind == ObjArray && key.Kind == KindNum {
		if idx, ok := FastIndex(key.Num); ok && (idx < len(obj.Items) || obj.Flags&FlagSparse == 0) {
			if idx < len(obj.Items) {
				v.push(obj.Items[idx])
			} else {
				v.push(UndefValue())
			}
			return Exit{}, UndefValue(), execContinue
		}
	}
	if b := typedView(obj); b != nil && key.Kind == KindNum {
		if idx, ok := FastIndex(key.Num); ok {
			v.push(v.typedGet(objVal.Obj, b, idx))
			return Exit{}, UndefValue(), execContinue
		}
	}

	// Convert the key and read the property through the generic lookup.
	a, errVal := v.propKey(key)
	if errVal != nil {
		return Exit{}, *errVal, execThrow
	}
	r := v.memberRead(objVal.Obj, a)
	if r.IsErr {
		return Exit{}, r.Err, execThrow
	}
	v.push(r.Value)
	return Exit{}, UndefValue(), execContinue
}

// execSetElem writes an indexed element or computed property on objVal.
func (v *Vm) execSetElem(objVal, key, val Value) (Value, execStatus) {
	// A primitive receiver cannot hold the write.
	if objVal.Kind != KindObj {
		a, thrown := v.propKey(key)
		if thrown != nil {
			return *thrown, execThrow
		}
		return v.primitiveWriteError(objVal, a), execThrow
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
		if e := v.checkAssignment(objVal.Obj, a, val); e != nil {
			return *e, execThrow
		}
		v.markContained(val)
	}
	obj := v.Heap.Get(objVal.Obj)
	if b := typedView(obj); b != nil && key.Kind == KindNum {
		if idx, ok := FastIndex(key.Num); ok {
			if errVal := v.typedSet(objVal.Obj, b, idx, val); errVal != nil {
				return *errVal, execThrow
			}
			return UndefValue(), execContinue
		}
	}

	// The element fast path serves unrestricted arrays; setProp applies the
	// frozen and non-extensible rules to the rest.
	if obj.Kind == ObjArray && key.Kind == KindNum && obj.Flags&(FlagFrozen|FlagNonExtensible|FlagSparse) == 0 {
		if idx, ok := FastIndex(key.Num); ok && idx < MaxArrayItems {
			if idx < len(obj.Items) {
				obj.Items[idx] = val
				return UndefValue(), execContinue
			}
			// Grow the array with holes up to the new index.
			v.chargeHeap(uint64(idx+1-len(obj.Items)) * elementBytes)
			for len(obj.Items) < idx {
				obj.Items = AppendItems(obj.Items, Value{Kind: KindUninit})
			}
			obj.Items = AppendItems(obj.Items, val)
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
	if r := v.setProp(objVal.Obj, a, val); r.IsErr {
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
	c := slices.Compare(UnitsOf(a), UnitsOf(b))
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
	return p.Getter == nil && p.Setter == nil
}

// coroutineResult returns the promise owned by coroutine c, or undefined if it has none.
func (v *Vm) coroutineResult(c uint32) Value {
	if int(c) < len(v.Coroutines) && v.Coroutines[c].Promise != NoID {
		return ObjValue(v.Coroutines[c].Promise)
	}
	return UndefValue()
}

// hasProperty reports whether key is an own or inherited property of id, including array indices and length.
func (v *Vm) hasProperty(id Id, key Atom) bool {
	for cur := id; cur != NoID; cur = v.Heap.Get(cur).Proto {
		obj := v.Heap.Get(cur)
		if obj.Kind == ObjArray {
			// Arrays expose their length and in-range indices that are
			// not holes.
			name := v.Atoms.Text(key)
			if name == "length" {
				return true
			}
			if idx, ok := arrayIndex(name); ok && idx < len(obj.Items) && obj.Items[idx].Kind != KindUninit {
				return true
			}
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
	// Reject a non-callable constructor, then one without a prototype object.
	if v.typeofStr(b) != "function" {
		err := v.TypeError("The right-hand side of 'instanceof' is not callable.")
		return false, &err
	}
	r := v.getProp(b.Obj, v.Names.Prototype, b)
	if r.IsErr {
		err := r.Err
		return false, &err
	}
	if r.Value.Kind != KindObj {
		err := v.TypeError("The right-hand side of 'instanceof' has no 'prototype' object.")
		return false, &err
	}

	// A primitive left operand is an instance of nothing.
	if a.Kind != KindObj {
		return false, nil
	}
	for cur := v.Heap.Get(a.Obj).Proto; cur != NoID; cur = v.Heap.Get(cur).Proto {
		if cur == r.Value.Obj {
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
		v.Heap.Get(arr.Obj).Props.PushNew(v.Atoms.Intern("raw"), rawArr, 0)
		if i < len(v.templateObjs) {
			v.templateObjs[i] = arr.Obj
		}
	}
	return arr
}

// execCallOp handles closure creation, calls, constructors, returns, and frame accessors.
func (v *Vm) execCallOp(f *Frame, op Op) (Exit, Value, execStatus) {
	switch op.Code {
	case OpClosure:
		v.push(v.makeClosure(f, op.A))
	case OpThis:
		// A derived constructor's this is uninitialized until super() binds it.
		this := v.Stack[f.Base+1]
		if this.Kind == KindUninit {
			return Exit{}, v.ReferenceError(thisBeforeSuper), execThrow
		}
		v.push(this)
	case OpCallee:
		v.push(v.Stack[f.Base])
	case OpRest:
		rest := make([]Value, len(f.Extra))
		copy(rest, f.Extra)
		v.push(v.NewArray(rest))
	case OpArguments:
		v.push(v.newArguments(f))
	case OpCall:
		return v.execCallInstruction(int(op.A))
	case OpNew:
		return v.execNewInstruction(int(op.A))
	case OpReturn:
		val := v.pop()
		if exit, done := v.finishFrame(val); done {
			return exit, UndefValue(), execExit
		}
	}
	return Exit{}, UndefValue(), execContinue
}

// makeClosure instantiates a closure for prototype index idx, capturing upvalues from f.
func (v *Vm) makeClosure(f *Frame, idx uint32) Value {
	// Capture each upvalue from the enclosing frame's locals or its own upvalues.
	proto := v.Protos[idx]
	upvals := make([]uint32, len(proto.Captures))
	for i, cap := range proto.Captures {
		if cap.Local {
			upvals[i] = uint32(v.Stack[f.Base+2+int(cap.Index)].Num)
		} else {
			upvals[i] = f.Upvals[cap.Index]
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
	obj := NewObj(fp, ObjClosure)
	obj.Closure = &ClosureData{Proto: proto, Upvals: upvals, Home: NoID}

	// An arrow keeps the this and home of the frame that creates it.
	if proto.IsArrow {
		obj.Closure.This = v.Stack[f.Base+1]
		if c := v.Stack[f.Base]; c.Kind == KindObj {
			if cl := v.Heap.Get(c.Obj).Closure; cl != nil {
				obj.Closure.Home = cl.Home
			}
		}
	}
	id := v.Alloc(obj)

	// A generator function has its own prototype, which its generators
	// inherit from; like psychoscript's, it is writable and configurable.
	if proto.IsGen {
		parent := v.Realm.GeneratorProto
		if proto.IsAsync {
			parent = v.Realm.AsyncGeneratorProto
		}
		p := v.Alloc(NewObj(parent, ObjOrdinary))
		v.defineOwn(id, v.Names.Prototype, ObjValue(p), PropHidden)
	}
	return ObjValue(id)
}

// execCallInstruction invokes the callee on the stack with argc arguments.
func (v *Vm) execCallInstruction(argc int) (Exit, Value, execStatus) {
	// Charge call fuel and locate the callee and receiver on the operand stack.
	if r := v.tick(); r.IsErr {
		return Exit{}, r.Err, execThrow
	}
	fpos := len(v.Stack) - argc - 2
	callee := v.Stack[fpos]
	thisVal := v.Stack[fpos+1]
	if callee.Kind != KindObj {
		v.Stack = v.Stack[:fpos]
		return Exit{}, v.notAFunction(), execThrow
	}

	// Push a closure frame directly, or invoke native/bound/namespace callees.
	obj := v.Heap.Get(callee.Obj)
	switch obj.Kind {
	case ObjClosure:
		if r := v.pushClosureFrame(callee.Obj, fpos, argc, false, false); r.IsErr {
			v.Stack = v.Stack[:fpos]
			return Exit{}, r.Err, execThrow
		}
		return Exit{}, UndefValue(), execContinue
	case ObjNative:
		args := make([]Value, argc)
		copy(args, v.Stack[fpos+2:])
		v.Stack = v.Stack[:fpos]
		r := v.callNative(obj.Native.Fn, callee.Obj, thisVal, args)
		if r.IsErr {
			return Exit{}, r.Err, execThrow
		}
		v.push(r.Value)
		return Exit{}, UndefValue(), execContinue
	case ObjBound, ObjNamespace:
		// Bound functions and host namespaces dispatch through Call.
		args := make([]Value, argc)
		copy(args, v.Stack[fpos+2:])
		v.Stack = v.Stack[:fpos]
		r := v.Call(callee, thisVal, args)
		if r.IsErr {
			return Exit{}, r.Err, execThrow
		}
		v.push(r.Value)
		return Exit{}, UndefValue(), execContinue
	default:
		v.Stack = v.Stack[:fpos]
		return Exit{}, v.notAFunction(), execThrow
	}
}

// execNewInstruction constructs a new object and invokes the constructor on the stack.
func (v *Vm) execNewInstruction(argc int) (Exit, Value, execStatus) {
	// Take the constructor and its arguments off the stack and construct.
	fpos := len(v.Stack) - argc - 1
	callee := v.Stack[fpos]
	args := make([]Value, argc)
	copy(args, v.Stack[fpos+1:])
	v.Stack = v.Stack[:fpos]

	// Run the construction, throwing its error or pushing the new object.
	r := v.construct(callee, args)
	if r.IsErr {
		return Exit{}, r.Err, execThrow
	}
	v.push(r.Value)
	return Exit{}, UndefValue(), execContinue
}

// finishFrame pops the current frame and delivers its return value to the caller or generator.
func (v *Vm) finishFrame(val Value) (Exit, bool) {
	// Pop the frame and drop its handlers and stack window.
	f := v.recycleFrame()
	v.handlers = v.handlers[:f.HBase]
	v.Stack = v.Stack[:f.Base]

	// Handle generator and async coroutine frame completion.
	switch f.Kind.Tag {
	case FrameKindGenerator:
		v.leaveGenerator(f.Kind.GenID, nil)
		if v.IsAsyncGenerator(f.Kind.GenID) {
			v.asyncGeneratorFinish(f.Kind.GenID, Ok(val))
			return Exit{Kind: ExitReturn, Value: UndefValue()}, true
		}
		if f.IsBase {
			return Exit{Kind: ExitReturn, Value: val}, true
		}
		v.generatorDone(f.Kind.Resume, val)
		return Exit{}, false
	case FrameKindAsync:
		// Resolve the coroutine's promise, which is the call's result.
		result := v.coroutineResult(f.Kind.Coroutine)
		v.settleCoroutine(f.Kind.Coroutine, Ok(val))
		if f.IsBase {
			return Exit{Kind: ExitReturn, Value: result}, true
		}
		v.push(result)
		return Exit{}, false
	}

	// Normal frame completion: return to caller or exit Run if base frame.
	if f.IsBase {
		if !f.Pinned {
			v.spareFrames = append(v.spareFrames, f)
		}
		return Exit{Kind: ExitReturn, Value: val}, true
	}
	if !f.Pinned {
		v.spareFrames = append(v.spareFrames, f)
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
			v.leaveGenerator(f.Kind.GenID, nil)
			if !fatal && v.IsAsyncGenerator(f.Kind.GenID) {
				v.asyncGeneratorFinish(f.Kind.GenID, ErrRes(e))
				return false, Exit{Kind: ExitReturn, Value: UndefValue()}, UndefValue(), false
			}
			if f.IsBase {
				return false, Exit{}, e, true
			}
			continue
		case FrameKindAsync:
			// Reject the coroutine's promise and hand it to the caller instead of the exception.
			result := v.coroutineResult(f.Kind.Coroutine)
			v.settleCoroutine(f.Kind.Coroutine, ErrRes(e))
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
				v.spareFrames = append(v.spareFrames, f)
			}
			if isBase {
				return false, Exit{}, e, true
			}
		}
	}
	return false, Exit{}, e, true
}
