package sessions

// BytesData holds backing bytes for a typed array, ArrayBuffer, or DataView.
type BytesData struct {
	// Elem is the kind of view the bytes back.
	Elem BytesElemKind
	// Len is the length of the view.
	Len int
	// Buf is the backing bytes.
	Buf []byte
}
