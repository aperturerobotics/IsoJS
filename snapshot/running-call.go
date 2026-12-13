package snapshot

// RunningCall identifies an in-flight host call that blocked snapshot capture.
type RunningCall struct {
	Call  uint64
	Label string
}
