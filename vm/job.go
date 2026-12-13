package vm

// Job is one microtask.
type Job struct {
	// Kind is the job's variant, which selects the fields it uses.
	Kind JobKind
	// Reaction is the reaction a JobReaction runs.
	Reaction Reaction
	// Outcome is the settled outcome a JobReaction runs with.
	Outcome Res
	// Thrown records where a rejection's reason was thrown, if known.
	Thrown *Thrown
	// Promise is the promise a JobThenable resolves.
	Promise Id
	// Thenable is the object whose Then method a JobThenable calls.
	Thenable Value
	// Then is the then method a JobThenable calls.
	Then Value
}
