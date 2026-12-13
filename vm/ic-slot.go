package vm

// ICSlot caches a monomorphic property lookup offset for an object shape.
type ICSlot struct {
	// Shape is the object shape the slot was filled for, or zero when empty.
	Shape uint32
	// Index is the position of the property in the object's property list.
	Index int32
}
