package streaming

// Attached holds a reader object created by getReader() and the async HostFunction
// backing its closed promise.
type Attached struct {
	// Reader is the reader object.
	Reader HostValue
	// Closed backs the reader's closed promise.
	Closed *HostFunction
}
