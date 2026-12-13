package host

// SnapshotHooks save the functions in a host function's results across a
// suspend and bring them back on resume.
type SnapshotHooks struct {
	Save    func(v HostValue) (HostValue, error)
	Restore func(saved HostValue) (HostValue, error)
}
