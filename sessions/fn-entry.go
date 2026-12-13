package sessions

// FnEntry stores a registered host function in the VM host table.
type FnEntry struct {
	Kind        CalleeKind
	Direct      DirectFn
	LiveID      uint64
	Slot        uint32
	Generation  uint32
	Label       string
	Reclaimable bool
}
