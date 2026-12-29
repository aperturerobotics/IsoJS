package vm

// Reaction is what happens when a promise settles. It is a union over Kind:
// each variant reads only the fields its comment names, and the two Value
// fields carry a ReactionFinally's cleanup and a ReactionRestore's stored
// outcome as well as handlers, which keeps a Reaction, and the Job that
// carries one, small enough to copy on every promise settlement and job pop.
// Build those two variants with FinallyReaction and RestoreReaction.
type Reaction struct {
	// Kind is the reaction's variant, which selects the fields it uses.
	Kind ReactionKind
	// Done is the done flag of the iterator result to answer.
	Done bool
	// Failed reports whether a ReactionRestore's stored outcome is a
	// rejection.
	Failed bool
	// OnFul is the handler called with a fulfilled value, a
	// ReactionFinally's cleanup callback, or a ReactionRestore's stored
	// value.
	OnFul Value
	// OnRej is the handler called with a rejection reason, or a
	// ReactionRestore's stored reason.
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
	// GenID is the async generator the reaction answers.
	GenID Id
	// Made is the iterator result promise to answer.
	Made Id
	// Close is the iterator to close on rejection, or NoID.
	Close Id
}

// FinallyReaction runs cleanup when a promise settles, then settles derived
// with the promise's outcome unless cleanup throws or rejects.
func FinallyReaction(cleanup Value, derived Id) Reaction {
	return Reaction{Kind: ReactionFinally, OnFul: cleanup, Derived: derived}
}

// RestoreReaction settles derived with stored once a finally cleanup's
// promise fulfills, or with the cleanup's rejection.
func RestoreReaction(derived Id, stored Res) Reaction {
	return Reaction{Kind: ReactionRestore, Derived: derived, OnFul: stored.Value, OnRej: stored.Err, Failed: stored.IsErr}
}

// Cleanup returns a ReactionFinally's cleanup callback.
func (r *Reaction) Cleanup() Value {
	return r.OnFul
}

// Stored returns a ReactionRestore's stored outcome.
func (r *Reaction) Stored() Res {
	return Res{Value: r.OnFul, Err: r.OnRej, IsErr: r.Failed}
}

// PromiseCombinator is implemented by a promise combinator payload stored on
// Reaction.Comb so ReactionComb settles inputs directly without per-input
// closure or derived-promise allocations.
type PromiseCombinator interface {
	// SettleInput records the settlement outcome of input index.
	SettleInput(v *Vm, index uint32, outcome Res)
}
