package vm

// Reaction is what happens when a promise settles.
type Reaction struct {
	Kind      ReactionKind
	OnFul     Value
	OnRej     Value
	Derived   Id
	Coroutine uint32
	Target    Id
	Comb      Id
	Index     uint32
	Cleanup   Value
	Outcome   Res
	GenID     Id
	Made      Id
	Done      bool
	// Close is the iterator to close on rejection, or NoID.
	Close Id
}
