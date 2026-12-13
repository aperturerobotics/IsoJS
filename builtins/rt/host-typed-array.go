package rt

// HostTypedArray describes a typed-array or ArrayBuffer view passed from host code.
type HostTypedArray struct {
	// Kind is the element kind of the view.
	Kind Elem
	// Buf is the host buffer that holds the bytes.
	Buf *HostBuffer
	// Start is the byte offset of the view in the buffer.
	Start int
	// Len is the length of the view in elements.
	Len int
}
