package host

// SnapshotNative registers a built-in by name, so a snapshot can name natives
// instead of storing code pointers.
type SnapshotNative struct {
	// Name is the registered name of the native function.
	Name string
	// Fn is the implementation.
	Fn NativeFunc
}
