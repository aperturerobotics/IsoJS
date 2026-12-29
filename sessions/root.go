package sessions

// Root is a host-held ABA-safe handle to a value pinned inside a LiveSession.
type Root struct {
	// sessionID identifies the owning LiveRoots instance.
	sessionID uint64
	// slot is the index into LiveRoots.pinned.
	slot uint32
	// generation distinguishes reused slots from stale handles.
	generation uint32
}
