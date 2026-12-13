package streaming

// Attached holds a reader object created by getReader() and the async HostFunction
// backing its closed promise.
type Attached struct {
	Reader HostValue
	Closed *HostFunction
}
