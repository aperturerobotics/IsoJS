package program

// SuspendBlockers lists active resources that prevent suspending or saving a run.
type SuspendBlockers struct {
	// Responses lists the open responses that block suspending.
	Responses []string
	// Guards lists the guards that block suspending.
	Guards []string
}
