package host

// SnapshotNative registers a built-in by name, so a snapshot can name natives
// instead of storing code pointers.
type SnapshotNative struct {
	Name string
	Fn   NativeFunc
}
