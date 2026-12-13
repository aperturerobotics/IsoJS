package snapshot

// Settlement represents a completed host call waiting in the VM inbox.
type Settlement struct {
	Kind    SettlementKind
	Failure *HostFailure
	Host    *Settled
	LostMsg string
}
