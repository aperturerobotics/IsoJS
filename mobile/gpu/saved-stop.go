package gpu

// SavedStop records a single persisted canvas stop for snapshot restoration.
type SavedStop struct {
	Kind    GpuErrorKind
	Message string
}
