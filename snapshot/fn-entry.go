package snapshot

// FnEntry binds a registered host function in a VM's host table.
type FnEntry struct {
	// Label is the call label the function reports.
	Label string
	// Owner names the module that registered the function.
	Owner string
	// Fn is the host function implementation.
	Fn *HostFunction
	// Durable is set when the function persists across restarts.
	Durable *DurableFunction
	// Snapshot holds the optional hooks that encode and decode values it owns.
	Snapshot *SnapshotHooks
}
