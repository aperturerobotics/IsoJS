package program

// Refusal describes why snapshot capture could not save a VM's state.
type Refusal struct {
	// Kind says why the suspend was refused.
	Kind RefusalKind
	// Calls lists the calls that block the suspend.
	Calls []RefusalCall
	// Message describes the refusal.
	Message string
}
