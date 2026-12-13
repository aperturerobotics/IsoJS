package vm

// ICSlot caches a monomorphic property lookup offset for an object shape.
type ICSlot struct {
	Shape uint32
	Index int32
}
