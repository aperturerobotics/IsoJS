package program

// SuspendBlockers lists active resources that prevent suspending or saving a run.
type SuspendBlockers struct {
	Responses []string
	Guards    []string
}
