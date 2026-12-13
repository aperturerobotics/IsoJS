package mobile

import (
	"fmt"

	"github.com/aperturerobotics/isojs/core"
)

// ErrorKind classifies errors returned by Program, RunSession, and LiveRun.
type ErrorKind uint8

const (
	ErrorSyntax ErrorKind = iota
	ErrorRuntime
	ErrorTimeout
	ErrorOutputTooLarge
	ErrorMemoryLimitExceeded
	ErrorInvalidInput
	// ErrorInvalidState is a call on a live run that has already ended, or isn't in the state
	// the call needs (Resume of a run that isn't paused, Snapshot of one that is running).
	ErrorInvalidState
	// ErrorSliceBudget is a live run whose program computed for longer than its slice budget
	// (LiveOptions.SliceBudgetMs) without waiting on its host; BudgetMs carries the budget.
	ErrorSliceBudget
	// ErrorSnapshot is a live run's state that can't be saved (LiveRun.Snapshot while a fetch
	// is in flight) or restored (RestoreLiveRun of bytes that aren't a snapshot).
	ErrorSnapshot
)

// IsoJSError is the structured error returned across the mobile boundary.
type IsoJSError struct {
	Kind           ErrorKind
	RuntimeKind    string
	ReasonText     string
	Line           *uint32
	Column         *uint32
	TimeoutMs      *uint64
	MaxOutputBytes uint64
	MaxHeapBytes   *uint64
	// BudgetMs is the slice budget an ErrorSliceBudget went over, in milliseconds.
	BudgetMs uint64
}

// Reason returns the human-readable error message.
func (e *IsoJSError) Reason() string {
	if e == nil {
		return ""
	}
	return e.ReasonText
}

// Error implements the error interface.
func (e *IsoJSError) Error() string {
	if e == nil {
		return ""
	}
	if e.Kind == ErrorRuntime && e.RuntimeKind != "" {
		return fmt.Sprintf("%s: %s", e.RuntimeKind, e.ReasonText)
	}
	return e.ReasonText
}

// FromDiagnostic converts a core VM Diagnostic into a IsoJSError.
func FromDiagnostic(diag *core.Diagnostic, timeoutMs *uint64, maxHeapBytes *uint64) *IsoJSError {
	if diag == nil {
		return nil
	}
	// Map each VM diagnostic category to its corresponding mobile error variant.
	switch diag.Kind {
	case core.DiagnosticSyntax:
		return &IsoJSError{
			Kind:       ErrorSyntax,
			ReasonText: diag.MessageLossy(),
			Line:       diag.Line,
			Column:     diag.Column,
		}
	case core.DiagnosticTimeout:
		return &IsoJSError{
			Kind:       ErrorTimeout,
			ReasonText: diag.MessageLossy(),
			TimeoutMs:  timeoutMs,
		}
	case core.DiagnosticMemoryLimit:
		return &IsoJSError{
			Kind:         ErrorMemoryLimitExceeded,
			ReasonText:   diag.MessageLossy(),
			MaxHeapBytes: maxHeapBytes,
		}
	default:
		kind := diag.RuntimeKind
		if kind == "" {
			kind = "Error"
		}
		return &IsoJSError{
			Kind:        ErrorRuntime,
			RuntimeKind: kind,
			ReasonText:  diag.MessageLossy(),
			Line:        diag.Line,
			Column:      diag.Column,
		}
	}
}
