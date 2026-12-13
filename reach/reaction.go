package reach

// Reaction is a pending reaction attached to a promise or job.
type Reaction struct {
	// Kind selects which of the other fields the reaction holds.
	Kind ReactionKind
	// OnFul is the callback for fulfillment.
	OnFul Value
	// OnRej is the callback for rejection.
	OnRej Value
	// Cleanup is the callback a finally reaction runs.
	Cleanup Value
	// Derived is the promise the reaction settles.
	Derived Id
	// Target is the object the reaction resumes or resolves.
	Target Id
	// Close is the iterator an async-from-sync reaction closes, or nil when none.
	Close *Id
	// Outcome is the outcome a restore reaction reinstates.
	Outcome Outcome
}
