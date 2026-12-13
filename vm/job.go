package vm

// Job is one microtask.
type Job struct {
	Kind     JobKind
	Reaction Reaction
	Outcome  Res
	// Thrown records where a rejection's reason was thrown, if known.
	Thrown   *Thrown
	Promise  Id
	Thenable Value
	Then     Value
}
