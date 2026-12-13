package hostfunc

// SnapshotHooks holds encode and decode callbacks for preserving host functions across snapshots.
type SnapshotHooks struct {
	// Encode encodes a host function into a snapshot.
	Encode SnapshotEncode
	// Decode decodes a host function out of a snapshot.
	Decode SnapshotDecode
}
