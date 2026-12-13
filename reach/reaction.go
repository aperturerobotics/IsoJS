package reach

// Reaction is a pending reaction attached to a promise or job.
type Reaction struct {
	Kind    ReactionKind
	OnFul   Value
	OnRej   Value
	Cleanup Value
	Derived Id
	Target  Id
	Close   *Id
	Outcome Outcome
}
