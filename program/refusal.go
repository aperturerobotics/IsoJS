package program

// Refusal describes why snapshot capture could not save a VM's state.
type Refusal struct {
	Kind    RefusalKind
	Calls   []RefusalCall
	Message string
}
