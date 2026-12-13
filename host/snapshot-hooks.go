package host

// SnapshotHooks save the functions in a host function's results across a
// suspend and bring them back on resume.
type SnapshotHooks struct {
	// Save converts the functions in a result into their stored form.
	Save func(v HostValue) (HostValue, error)
	// Restore converts a stored result back into functions.
	Restore func(saved HostValue) (HostValue, error)
}
