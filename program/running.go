package program

import (
	"time"
)

// Running holds the active VM and execution bookkeeping for a single program run.
type Running struct {
	// VM is the VM that runs the program.
	VM *VM
	// Code is the program source text.
	Code string
	// EntryProto is the index of the entry prototype.
	EntryProto int
	// TypeScript reports whether the source is TypeScript.
	TypeScript bool
	started    bool
	timerArmed bool
	// ActiveBefore is the active time spent before this resume.
	ActiveBefore time.Duration
	// Carried is the accounting carried over from earlier runs.
	Carried        Carried
	roundTripEvery uint32
	skip           uint32
}

func (r *Running) resumed() bool {
	return r.VM.Resumed
}

func (r *Running) markResumed() {
	r.VM.Resumed = true
}

func (r *Running) resetForSessionCall() {
	// Reset per-call run flags and carried timing state.
	r.started = false
	r.timerArmed = false
	r.ActiveBefore = 0
	r.Carried = Carried{}

	// Reinitialize VM clocks, meters, and stack budgets for the new call.
	r.VM.Start = time.Now()
	r.VM.StartCPUMeter()
	r.VM.Slice = nil
	r.VM.StartStepBudget()
	r.VM.StackBudget = DefaultRunStackBudget
}
