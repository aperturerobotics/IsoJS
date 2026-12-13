// Package program manages a single execution of a Isojs program,
// supporting synchronous runs, context-aware asynchronous runs, cooperative
// suspension and resumption, session-scoped multi-call runs, and worker
// offloading for long compute stretches.
package program

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// DefaultCompileStackBytes is the default native stack budget allocated for
	// compiling a module in place.
	DefaultCompileStackBytes = 8 * 1024 * 1024

	// DefaultRunStackBudget is the default call stack budget for a program run.
	DefaultRunStackBudget = 1024

	// OffloadAfter is the continuous compute threshold after which an async run
	// moves execution to a background worker goroutine.
	OffloadAfter = time.Millisecond

	// RoundTripTicks is the initial back-edge interval for round-trip testing mode.
	RoundTripTicks uint32 = 64

	// RoundTripMax is the maximum back-edge interval for round-trip testing mode.
	RoundTripMax uint32 = 1 << 16

	// roundTripHeapDivisor scales the heap-delta contribution to round-trip skip counts.
	roundTripHeapDivisor = 800

	// roundTripBytesDivisor scales the snapshot-size contribution to round-trip skip counts.
	roundTripBytesDivisor = 400_000
)

// ErrInterrupted is returned when a host call interrupts a running program.
var ErrInterrupted = errors.New("program run interrupted")

// DiagnosticKind categorizes a fatal or returned execution diagnostic.
type DiagnosticKind int

const (
	// DiagnosticExecutionFailure indicates an execution or host failure.
	DiagnosticExecutionFailure DiagnosticKind = iota
	// DiagnosticMemoryLimitExceeded indicates the run exceeded its heap limit.
	DiagnosticMemoryLimitExceeded
	// DiagnosticTimeout indicates the run exceeded its time budget.
	DiagnosticTimeout
	// DiagnosticCompileError indicates the program failed to compile.
	DiagnosticCompileError
)

// Diagnostic describes an error produced during compilation or execution.
type Diagnostic struct {
	// Kind is the category of the diagnostic.
	Kind DiagnosticKind
	// Message is the human readable description.
	Message string
}

// Error implements the error interface.
func (d Diagnostic) Error() string {
	return d.Message
}

// RunOutcomeKind distinguishes between a completed run and a suspended run.
type RunOutcomeKind int

const (
	// RunOutcomeDone indicates the run finished with an Outcome.
	RunOutcomeDone RunOutcomeKind = iota
	// RunOutcomeSuspended indicates the run was suspended with a saved Snapshot.
	RunOutcomeSuspended
)

// DoneOutcome constructs a RunOutcome representing a completed run.
func DoneOutcome(outcome Outcome) RunOutcome {
	copyOutcome := outcome
	return RunOutcome{
		Kind:    RunOutcomeDone,
		Outcome: &copyOutcome,
	}
}

// SuspendedOutcome constructs a RunOutcome representing a suspended run.
func SuspendedOutcome(suspended Suspended) RunOutcome {
	copySuspended := suspended
	return RunOutcome{
		Kind:      RunOutcomeSuspended,
		Suspended: &copySuspended,
	}
}

func newRunningSuspendError(running []RunningCall) *SuspendError {
	// Format active call paths with singular/plural grammar.
	paths := make([]string, len(running))
	for i, call := range running {
		paths[i] = call.Path
	}
	verb := "are"
	if len(paths) == 1 {
		verb = "is"
	}
	return &SuspendError{
		Message: fmt.Sprintf("The run can't be suspended while %s %s running.", strings.Join(paths, ", "), verb),
		Running: running,
	}
}

func newOtherSuspendError(message string) *SuspendError {
	return &SuspendError{
		Message: message,
	}
}

// SuspendWatch is the observation interface exposed by Shared to the host layer.
type SuspendWatch interface {
	// Requested reports whether a suspend was requested.
	Requested() bool
	// Watched reports whether the run is under watch.
	Watched() bool
	// EnterSync marks entry into a sync call identified by key and path.
	EnterSync(key, path string)
	// LeaveSync marks the end of the sync call.
	LeaveSync()
}

// RefusalKind classifies why snapshot capture refused to save VM state.
type RefusalKind int

const (
	// RefusalRunning indicates un-suspendable host calls are currently active.
	RefusalRunning RefusalKind = iota
	// RefusalOther indicates a general serialization or state refusal.
	RefusalOther
)

// SettlementKind classifies how an asynchronous host task resolved.
type SettlementKind int

const (
	// SettlementResolved indicates the host task completed with a value.
	SettlementResolved SettlementKind = iota
	// SettlementRejected indicates the host task failed with an error.
	SettlementRejected
	// SettlementInterrupted indicates the host task requested run interruption.
	SettlementInterrupted
)
