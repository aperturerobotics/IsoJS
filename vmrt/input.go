package vmrt

// Input resumes a native frame.
type Input struct {
	// Kind says what the frame resumes with.
	Kind InputKind
	// Slot holds the result when Kind is InputReturned.
	Slot Slot
	// Error is the thrown value when Kind is InputThrew.
	Error Value
}
