package vm

// BytesView describes an ArrayBuffer, DataView, or typed array over a storage object.
type BytesView struct {
	// Store is the ObjStorage object holding the bytes.
	Store Id
	// Start is the byte offset of the view within the storage.
	Start int
	// Len is the element count (the byte count for ArrayBuffer and DataView).
	Len int
	// Buffer marks a Node Buffer rather than a plain Uint8Array.
	Buffer bool
	// Elem is the element code of the view kind.
	Elem uint8
}
