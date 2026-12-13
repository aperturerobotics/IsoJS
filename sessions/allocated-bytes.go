package sessions

// AllocatedBytes breaks down approximate memory usage for a session.
type AllocatedBytes struct {
	HeapBytes      int
	TableBytes     int
	SharedBytes    int
	LiveStoreBytes int
	TotalBytes     int
}
