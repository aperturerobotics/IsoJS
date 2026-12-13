package snapshot

// RunningCall identifies an in-flight host call that blocked snapshot capture.
type RunningCall struct {
	// Call is the call sequence number.
	Call uint64
	// Label is the call label.
	Label string
}
