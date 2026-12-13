package vmcore

import (
	"github.com/aperturerobotics/isojs/value"
)

// Job is a queued unit of work, run by RunJob: a call (JobCall, the zero
// kind), a promise reaction with the outcome it reacts to (JobReaction), or a
// thenable's adoption by a promise (JobThenable).
type Job struct {
	// Kind is which kind of work the job is, and so which of the other
	// fields it uses.
	Kind JobKind

	// Callee is the function a JobCall calls.
	Callee value.Value
	// This is the receiver of a JobCall's call.
	This value.Value
	// Args are the arguments of a JobCall's call.
	Args []value.Value

	// Reaction is the promise reaction a JobReaction runs.
	Reaction Reaction
	// Outcome is what the reaction's promise settled with, which a
	// JobReaction reacts to.
	Outcome Result

	// Promise adopts Thenable in a JobThenable, through Then.
	Promise value.Id
	// Thenable is the object a JobThenable's promise adopts.
	Thenable value.Value
	// Then is the thenable's then method; undefined means a program getter
	// for then must be called first.
	Then value.Value
}
