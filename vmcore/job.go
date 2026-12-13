package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Job is a queued unit of work, run by RunJob: a call (JobCall, the zero
// kind), a promise reaction with the outcome it reacts to (JobReaction), or a
// thenable's adoption by a promise (JobThenable).
type Job struct {
	Kind JobKind

	// Callee, This, and Args are a JobCall's call.
	Callee value.Value
	This   value.Value
	Args   []value.Value

	// Reaction and Outcome are a JobReaction's reaction and what it reacts to.
	Reaction Reaction
	Outcome  Result

	// Promise adopts Thenable in a JobThenable, through Then; an undefined
	// Then means a program getter for then must be called first.
	Promise  value.Id
	Thenable value.Value
	Then     value.Value
}
