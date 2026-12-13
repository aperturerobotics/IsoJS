package snapshot

// Settlement represents a completed host call waiting in the VM inbox.
type Settlement struct {
	// Kind selects which of the remaining fields is populated.
	Kind SettlementKind
	// Failure is the failure when Kind is SettlementFailure.
	Failure *HostFailure
	// Host is the call outcome when Kind is SettlementHost.
	Host *Settled
	// LostMsg is the message when Kind is SettlementLost.
	LostMsg string
}
