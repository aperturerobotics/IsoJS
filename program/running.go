package program

import (
	"time"
)

// Running holds the active VM and execution bookkeeping for a single program run.
type Running struct {
	VM             *VM
	Code           string
	EntryProto     int
	TypeScript     bool
	started        bool
	timerArmed     bool
	ActiveBefore   time.Duration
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
