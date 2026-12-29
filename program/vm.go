package program

import (
	"time"

	"github.com/aperturerobotics/isojs/engine"
)

// VM represents the virtual machine state driven by a Program.
type VM struct {
	// EngineSession is the backing real engine.Session (and vm.Vm) when created by default Runtime.
	EngineSession *engine.Session
	// Host is the host state.
	Host Host
	// Limits holds the run limits.
	Limits Limits
	// Start is when the run started.
	Start time.Time
	// CPU meters CPU time.
	CPU *CPUMeter
	// Slice tracks the current time slice.
	Slice *SliceTracker
	// PendingBlock is the wait the program is blocked on, or nil.
	PendingBlock *PendingBlock
	// Inbox holds settled tasks waiting for delivery.
	Inbox []TaskResult
	// Frames is the number of active call frames.
	Frames int
	// StackBudget is the remaining stack budget.
	StackBudget int
	// CooperativeBlock reports whether blocks are handled cooperatively.
	CooperativeBlock bool
	// Suspended reports whether the VM is suspended.
	Suspended bool
	// SuspendWanted reports whether a suspend was requested.
	SuspendWanted bool
	// Resumed reports whether the VM was resumed from a snapshot.
	Resumed bool
	// Outcome is the final outcome, or nil while the run goes on.
	Outcome *Outcome
	// Fatal is the fatal diagnostic, or nil when none occurred.
	Fatal *Diagnostic
	// Session is the session state, or nil outside a session.
	Session *SessionState
	// Live holds the live roots of the VM.
	Live *LiveRoots
	// HeapLen is the current heap length.
	HeapLen int
	// SnapshotBaseHeap is the length of the snapshot's base heap.
	SnapshotBaseHeap int
	// GCPending reports whether a garbage collection point is due.
	GCPending bool
	// HeapMeterEnabled reports whether the heap meter is enabled.
	HeapMeterEnabled bool

	// CheckTimeFn checks the run's limits at each step.
	CheckTimeFn func(*VM) error
	// CallMainFn calls the entry function with the given prototype index.
	CallMainFn func(*VM, int)
	// ContinueFramesFn continues the pending call frames.
	ContinueFramesFn func(*VM)
	// DriveFn drives the run forward.
	DriveFn func(*VM)
	// GCPointFn runs a garbage collection point.
	GCPointFn func(*VM)
	// GCIdleFn runs garbage collection while the VM is idle.
	GCIdleFn func(*VM)
	// HeapPointFn runs a heap measurement point.
	HeapPointFn func(*VM, int)
	// HeapWaitFn waits for the heap measurement.
	HeapWaitFn func(*VM)
	// StartStepFn starts one step of the run.
	StartStepFn func(*VM)
	// StartRoundTripFn starts a round trip through a snapshot.
	StartRoundTripFn func(*VM, uint32)
	// BudgetUsedFn returns the active time used and the carried accounting.
	BudgetUsedFn func(*VM) (time.Duration, Carried)
	// RebudgetFn recomputes the time budget after a restore.
	RebudgetFn func(*VM)
	// RestartCallsFn restarts host calls after a restore.
	RestartCallsFn func(*VM)
	// FinishFn finishes the run for the given code and returns its outcome.
	FinishFn func(*VM, string) Outcome
	// OutcomeFn builds the outcome for the given code.
	OutcomeFn func(*VM, string) Outcome
}

// CheckTime verifies whether the VM has exceeded its configured time limit.
func (vm *VM) CheckTime() error {
	if vm.CheckTimeFn != nil {
		return vm.CheckTimeFn(vm)
	}
	if vm.Limits.TimeoutMS != nil && !vm.Start.IsZero() {
		limit := time.Duration(*vm.Limits.TimeoutMS) * time.Millisecond
		if time.Since(vm.Start) >= limit {
			vm.Fatal = &Diagnostic{
				Kind:    DiagnosticTimeout,
				Message: "Execution timed out.",
			}
			return vm.Fatal
		}
	}
	return nil
}

// StartCPUMeter resets the VM's CPU meter for a new session call.
func (vm *VM) StartCPUMeter() {
	if vm.CPU != nil {
		vm.CPU.Start(0, Carried{})
	}
}

// StartStepBudget initializes or resets the VM's step budget.
func (vm *VM) StartStepBudget() {
	if vm.StartStepFn != nil {
		vm.StartStepFn(vm)
	}
}

// SliceStart initializes wall-clock compute slice accounting.
func (vm *VM) SliceStart(carried Carried) {
	if vm.Slice != nil && vm.Slice.Wall != nil {
		*vm.Slice.Wall = carried.SliceUsed
	}
}

// StartRoundTrip arms the VM's round-trip back-edge counter.
func (vm *VM) StartRoundTrip(every uint32) {
	if vm.StartRoundTripFn != nil {
		vm.StartRoundTripFn(vm, every)
	}
}

// ContinueFrames advances any active call frames.
func (vm *VM) ContinueFrames() {
	if vm.ContinueFramesFn != nil {
		vm.ContinueFramesFn(vm)
	}
}

// Drive runs microtasks and pending jobs.
func (vm *VM) Drive() {
	if vm.DriveFn != nil {
		vm.DriveFn(vm)
	}
}

// GCPoint executes a pending garbage-collection safe point.
func (vm *VM) GCPoint() {
	if vm.GCPointFn != nil {
		vm.GCPointFn(vm)
	}
}

// GCIdle executes idle garbage collection while waiting.
func (vm *VM) GCIdle() {
	if vm.GCIdleFn != nil {
		vm.GCIdleFn(vm)
	}
}

// HeapPoint updates the VM's heap meter at a safe point.
func (vm *VM) HeapPoint(delta int) {
	if vm.HeapPointFn != nil {
		vm.HeapPointFn(vm, delta)
	}
}

// HeapWait notifies the heap meter that the VM is entering a wait state.
func (vm *VM) HeapWait() {
	if vm.HeapWaitFn != nil {
		vm.HeapWaitFn(vm)
	}
}

// BudgetUsed returns the active time and carried budgets consumed so far.
func (vm *VM) BudgetUsed() (time.Duration, Carried) {
	if vm.BudgetUsedFn != nil {
		return vm.BudgetUsedFn(vm)
	}
	if vm.Start.IsZero() {
		return 0, Carried{}
	}
	return time.Since(vm.Start), Carried{}
}

// Rebudget recomputes VM budgets after restoring from a snapshot.
func (vm *VM) Rebudget() {
	if vm.RebudgetFn != nil {
		vm.RebudgetFn(vm)
	}
}
