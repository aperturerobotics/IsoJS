package snapshot

// SnapshotHooks allows a host function to encode/decode custom values during snapshot capture/restore.
type SnapshotHooks struct {
	// Encode converts a value owned by owner into its stored form.
	Encode func(owner string, v HostValue) (HostValue, error)
	// Decode converts a stored value back into the form owner uses.
	Decode func(owner string, v HostValue) (HostValue, error)
}
