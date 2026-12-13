package vm

// Reaction is what happens when a promise settles.
type Reaction struct {
	// Kind is the reaction's variant, which selects the fields it uses.
	Kind ReactionKind
	// OnFul is the handler called with a fulfilled value.
	OnFul Value
	// OnRej is the handler called with a rejection reason.
	OnRej Value
	// Derived is the promise settled with the result.
	Derived Id
	// Coroutine is the index of the coroutine to resume.
	Coroutine uint32
	// Target is the promise or host crossing to settle.
	Target Id
	// Comb is the promise combinator that collects the outcome.
	Comb Id
	// Index is the position of this input within the combinator.
	Index uint32
	// Cleanup is the finally callback.
	Cleanup Value
	// Outcome is the stored outcome to settle Derived with.
	Outcome Res
	// GenID is the async generator the reaction answers.
	GenID Id
	// Made is the iterator result promise to answer.
	Made Id
	// Done is the done flag of the iterator result to answer.
	Done bool
	// Close is the iterator to close on rejection, or NoID.
	Close Id
}
