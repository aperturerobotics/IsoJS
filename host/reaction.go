package host

// Reaction is a pending subscription to a promise's settlement.
type Reaction struct {
	Kind        ReactionKind
	OnFulfilled Value
	OnRejected  Value
	// Derived is the promise a Then reaction settles, or NoID.
	Derived   ID
	Coroutine uint32
	Callback  func(vm *VM, state PromiseState, v Value) error
}
