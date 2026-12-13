package rt

// Bytes represents an ArrayBuffer, DataView, or TypedArray view over shared byte storage.
type Bytes struct {
	// Store is the id of the storage object that holds the bytes.
	Store Id
	// Start is the byte offset of the view in the storage.
	Start int
	// Len is the length of the view in elements.
	Len int
	// IsBuffer marks an ArrayBuffer, as opposed to a view over one.
	IsBuffer bool
	// Elem is the element kind of the view.
	Elem Elem
}

// ByteLen returns the total byte length of the view.
func (b Bytes) ByteLen() int {
	return b.Len * b.Elem.Size()
}
