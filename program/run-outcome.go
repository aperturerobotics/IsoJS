package program

// RunOutcome describes how a run ended: either completed with an Outcome or
// suspended with its saved state.
type RunOutcome struct {
	// Kind says whether the run finished or suspended.
	Kind RunOutcomeKind
	// Outcome is the outcome when the run finished.
	Outcome *Outcome
	// Suspended is the suspended state when the run suspended.
	Suspended *Suspended
}

// IsDone reports whether the run finished with an Outcome.
func (r RunOutcome) IsDone() bool {
	return r.Kind == RunOutcomeDone
}

// IsSuspended reports whether the run ended by suspending.
func (r RunOutcome) IsSuspended() bool {
	return r.Kind == RunOutcomeSuspended
}
