package host

// Reaction is a pending subscription to a promise's settlement.
type Reaction struct {
	// Kind selects what the reaction does when it runs.
	Kind ReactionKind
	// OnFulfilled is the handler for fulfillment.
	OnFulfilled Value
	// OnRejected is the handler for rejection.
	OnRejected Value
	// Derived is the promise a Then reaction settles, or NoID.
	Derived ID
	// Coroutine is the coroutine a ReactionAwait resumes.
	Coroutine uint32
	// Callback is what a ReactionCallback calls.
	Callback func(vm *VM, state PromiseState, v Value) error
}
