package program

// RefusalCall identifies a call ID and path reported by snapshot capture.
type RefusalCall struct {
	// CallID identifies the call that refuses the suspend.
	CallID uint64
	// Path is the host function path of the call.
	Path string
}
