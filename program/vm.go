package program

import (
	"time"
)

// VM represents the virtual machine state driven by a Program.
type VM struct {
	Host             Host
	Limits           Limits
	Start            time.Time
	CPU              *CPUMeter
	Slice            *SliceTracker
	PendingBlock     *PendingBlock
	Inbox            []TaskResult
	Frames           int
	StackBudget      int
	CooperativeBlock bool
	Suspended        bool
	SuspendWanted    bool
	Resumed          bool
	Outcome          *Outcome
	Fatal            *Diagnostic
	Session          *SessionState
	Live             *LiveRoots
	HeapLen          int
	SnapshotBaseHeap int
	GCPending        bool
	HeapMeterEnabled bool

	// Step and lifecycle hooks that concrete VM implementations or tests provide.
	CheckTimeFn      func(*VM) error
	CallMainFn       func(*VM, int)
	ContinueFramesFn func(*VM)
	DriveFn          func(*VM)
	GCPointFn        func(*VM)
	GCIdleFn         func(*VM)
	HeapPointFn      func(*VM, int)
	HeapWaitFn       func(*VM)
	StartStepFn      func(*VM)
	StartRoundTripFn func(*VM, uint32)
	BudgetUsedFn     func(*VM) (time.Duration, Carried)
	RebudgetFn       func(*VM)
	RestartCallsFn   func(*VM)
	FinishFn         func(*VM, string) Outcome
	OutcomeFn        func(*VM, string) Outcome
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
