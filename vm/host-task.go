package vm

// HostTask represents a settled host promise ready to be delivered to the VM inbox.
type HostTask struct {
	// Promise is the promise the host task settles.
	Promise Id
	// Settlement is the outcome of the host task.
	Settlement Settlement
}
