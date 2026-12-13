package sessions

// AllocatedBytes breaks down approximate memory usage for a session.
type AllocatedBytes struct {
	// HeapBytes is the bytes of the reachable heap objects.
	HeapBytes int
	// TableBytes is the bytes of the atom, global and handle tables.
	TableBytes int
	// SharedBytes is the bytes of data shared with other sessions or snapshots,
	// counted once.
	SharedBytes int
	// LiveStoreBytes is the bytes of the host store behind a live session.
	LiveStoreBytes int
	// TotalBytes is the sum of the other four.
	TotalBytes int
}
