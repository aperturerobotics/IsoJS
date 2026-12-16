package vm

// Job is one microtask. A JobReaction runs Reaction with Outcome; a
// JobThenable keeps its promise, thenable and then method in Reaction's
// Target, OnFul and OnRej, so the job is no larger than a reaction job. Build
// one with ThenableJob and read it with Thenable.
type Job struct {
	// Kind is the job's variant, which selects the fields it uses.
	Kind JobKind
	// Reaction is the reaction a JobReaction runs.
	Reaction Reaction
	// Outcome is the settled outcome a JobReaction runs with.
	Outcome Res
	// Thrown records where a rejection's reason was thrown, if known.
	Thrown *Thrown
}

// ThenableJob resolves promise p by calling then on thenable, as the
// spec's NewPromiseResolveThenableJob does.
func ThenableJob(p Id, thenable, then Value) Job {
	return Job{Kind: JobThenable, Reaction: Reaction{Target: p, OnFul: thenable, OnRej: then}}
}

// Thenable returns a JobThenable's promise, thenable and then method.
func (j *Job) Thenable() (p Id, thenable, then Value) {
	return j.Reaction.Target, j.Reaction.OnFul, j.Reaction.OnRej
}
