package sessions

import (
	"reflect"
	"time"
)

// LiveSession is a non-snapshotable live VM session designed for high-frequency direct
// host-to-JS calls with pinned Root handles, GC-reclaimed local closures, and typed host data.
type LiveSession struct {
	program *Program
}

func (s *LiveSession) vm() *VM {
	return s.program.sessionVM()
}

func (s *LiveSession) liveID() uint64 {
	return s.vm().Live.liveID
}

// Close releases the LiveSession's backing liveStore (local closures and typed host data).
func (s *LiveSession) Close() {
	if vm := s.vm(); vm != nil && vm.Live != nil {
		unregisterLiveStore(vm.Live.liveID)
	}
}

// Enter runs f directly inside the live VM under the session's configured limits.
func (s *LiveSession) Enter(f func(*HostCtx)) *Diagnostic {
	limits := s.vm().Limits
	return s.EnterWith(limits, f)
}

// EnterWith runs f inside the live VM under temporary limits, restoring the session's
// own limits afterwards even on panic. Invalid limits are rejected without poisoning the session.
func (s *LiveSession) EnterWith(limits Limits, f func(*HostCtx)) (diag *Diagnostic) {
	// Validate override limits and check for an existing sticky fatal error.
	if err := limits.Validate(); err != nil {
		return &Diagnostic{Kind: DiagnosticExecutionFailure, Message: err.Error()}
	}
	vm := s.vm()
	if vm.Fatal != nil {
		return vm.Fatal
	}

	// Save previous limits, step counter, and heap meter, restoring on exit.
	previous := vm.Limits
	previousSteps := vm.Host.Steps
	savedHeap := vm.EnterHeapLimit(limits.MaxHeapBytes)

	// A wall clock override suspends the CPU meter until the call returns.
	var savedCPU *CPUMeter
	if limits.Clock == ClockWall {
		savedCPU = vm.CPU
		vm.CPU = nil
	}

	// An override without a slice limit suspends the slice meter until the call returns.
	previousHadSlice := vm.Slice != nil
	var savedSlice *SliceMeter
	if limits.SliceMs == nil {
		savedSlice = vm.Slice
		vm.Slice = nil
	}
	vm.Limits = limits

	// Restore all saved execution meters and limits regardless of normal return or panic.
	defer func() {
		// Put back the limits and heap meter, then the CPU meter. A wall clock caller had none, and
		// otherwise the saved or surviving meter is reset to start fresh.
		vm.Limits = previous
		vm.RestoreHeapLimit(savedHeap)
		if previous.Clock == ClockWall {
			vm.CPU = nil
		} else if savedCPU != nil {
			savedCPU.Reset()
			vm.CPU = savedCPU
		} else if vm.CPU != nil {
			vm.CPU.Reset()
		}

		// Restore the slice meter the caller had, or none, and the step counter.
		if previous.SliceMs == nil {
			vm.Slice = nil
		} else if savedSlice != nil {
			vm.Slice = savedSlice
		} else if !previousHadSlice {
			vm.Slice = nil
		}
		vm.Host.Steps = previousSteps
	}()

	// Initialize per-entry timers, step budget, and heap usage baseline.
	now := time.Now()
	vm.Start = now
	if limits.Clock == ClockThreadCPU && vm.CPU == nil {
		vm.CPU = &CPUMeter{}
	}
	if limits.TimeoutMs != nil && vm.CPU != nil {
		vm.CPU.EnterAt(now)
	}
	if limits.SliceMs != nil {
		vm.Slice = &SliceMeter{StartedAt: now}
	}
	vm.StackBudget = RunStackBudget
	vm.Host.Steps = 0
	usedBefore := vm.Heap.Used

	// Execute f and drain any queued microtasks, converting panics into a sticky fatal failure.
	panicked := false
	func() {
		// A panic in f or in the job drain marks the call as panicked instead of unwinding.
		defer func() {
			if recover() != nil {
				panicked = true
			}
		}()

		// Run f, close its host span, and drain pending jobs unless the VM went fatal.
		ctx := NewHostCtx(vm, &now)
		f(ctx)
		vm.EndHostSpan(ctx.span)
		if vm.Fatal == nil && len(vm.PendingJobs) > 0 {
			vm.DrainJobs()
		}
	}()
	if panicked {
		const msg = "The host panicked during a live session call."
		if vm.Fatal == nil {
			vm.Fatal = &Diagnostic{Kind: DiagnosticExecutionFailure, Message: msg}
		}
		return vm.Fatal
	}

	// Run bounded exit GC when not fatal, then surface any fatal diagnostic.
	if vm.Fatal == nil {
		vm.GCLiveExit(usedBefore)
	}
	return vm.Fatal
}

// TakeLogs drains and returns all lines logged via console.* since the last call.
func (s *LiveSession) TakeLogs() []string {
	raw := s.vm().TakeLogs()
	out := make([]string, len(raw))
	for i, l := range raw {
		out[i] = HostText(l)
	}
	return out
}

// TakeUnhandledRejections drains all queued unhandled promise rejections and returns
// their formatted reasons without invoking JavaScript.
func (s *LiveSession) TakeUnhandledRejections() []string {
	// Take the queue so a later call returns only newer rejections.
	vm := s.vm()
	unhandled := vm.Host.Unhandled
	vm.Host.Unhandled = nil

	// Format each rejection reason without running JavaScript.
	out := make([]string, len(unhandled))
	for i, u := range unhandled {
		out[i] = FormatValReadonly(vm, u.Reason)
	}
	return out
}

// Unroot unpins a slice of Root handles in O(1) per root without entering JS.
func (s *LiveSession) Unroot(roots []Root) {
	if live := s.vm().Live; live != nil {
		for _, r := range roots {
			live.Remove(r)
		}
	}
}

// SetData stores a typed host value on this LiveSession, replacing any previous value of the same type.
func (s *LiveSession) SetData(val any) {
	storeSetData(s.liveID(), val)
}

// WithData passes the stored host value of type typ to f, returning false if absent.
func (s *LiveSession) WithData(typ reflect.Type, f func(any)) bool {
	return storeWithData(s.liveID(), typ, f)
}

// WithDataMut passes a pointer to the stored host value of type typ to f for in-place mutation.
func (s *LiveSession) WithDataMut(typ reflect.Type, f func(*any)) bool {
	return storeWithDataMut(s.liveID(), typ, f)
}

// HeapBytes measures and returns the live reachable heap bytes of this session.
func (s *LiveSession) HeapBytes() int {
	vm := s.vm()
	bytes := vm.MeasureHeapBytes()
	vm.Host.HeapBytes = bytes
	return int(bytes)
}

// AllocatedBytes returns a breakdown of approximate heap and VM-table bytes for this session.
func (s *LiveSession) AllocatedBytes() AllocatedBytes {
	return s.vm().AllocatedBytes()
}

// AllocatedBytesDedup returns approximate bytes, deduplicating shared structures against seenShared.
func (s *LiveSession) AllocatedBytesDedup(seenShared map[uintptr]struct{}) AllocatedBytes {
	return s.vm().AllocatedBytesDedup(seenShared)
}

// GCStep runs one bounded incremental GC step when a cycle is active or due.
func (s *LiveSession) GCStep() {
	s.vm().GCStepBounded()
}

// CollectGarbage finishes any active GC cycle and runs one complete collection cycle to Idle.
func (s *LiveSession) CollectGarbage() {
	s.vm().GCCollectFull()
}

// EvalCompiled merges a precompiled module into this session and executes it synchronously.
func (s *LiveSession) EvalCompiled(module *CompiledModule) Outcome {
	return s.program.driveSessionGuarded(func(vm *VM) (Value, *Value) {
		return evalCompiledInSession(vm, module)
	})
}

// EvalModule compiles source as a named module and executes it in this session.
func (s *LiveSession) EvalModule(source, name string) Outcome {
	return s.program.evalModule(source, name)
}

// IsFatal reports whether this LiveSession has terminated with a fatal error.
func (s *LiveSession) IsFatal() bool {
	return s.vm().Fatal != nil
}
