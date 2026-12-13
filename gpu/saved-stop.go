package gpu

// SavedStop stores a snapshot-serializable stop error.
type SavedStop struct {
	Kind    ErrorKind
	Message string
}
