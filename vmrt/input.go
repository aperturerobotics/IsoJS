package vmrt

// Input resumes a native frame.
type Input struct {
	Kind  InputKind
	Slot  Slot
	Error Value
}
