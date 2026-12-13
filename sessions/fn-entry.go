package sessions

// FnEntry stores a registered host function in the VM host table.
type FnEntry struct {
	// Kind is how the function is dispatched.
	Kind CalleeKind
	// Direct is the function to call, for a CalleeDirect entry.
	Direct DirectFn
	// LiveID is the live store that holds the function, for a CalleeLocal entry.
	LiveID uint64
	// Slot is the position of the function in its live store.
	Slot uint32
	// Generation tells a reused slot from the function this entry was made for.
	Generation uint32
	// Label names the call for the host's watched-call accounting, and is empty
	// for an unwatched call.
	Label string
	// Reclaimable is set while the garbage collector may free the function's slot
	// when its object dies.
	Reclaimable bool
}
