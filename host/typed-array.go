package host

// TypedArray is a view over an ArrayBuffer object, for typed arrays and DataViews.
type TypedArray struct {
	// Buffer is the backing ArrayBuffer.
	Buffer ID
	// Elem is the element type.
	Elem TypedElem
	// Offset is the byte offset into the buffer.
	Offset uint32
	// Length counts elements for a typed array and bytes for a DataView.
	Length uint32
	// Tracking marks a view whose length follows a resizable buffer.
	Tracking bool
}
