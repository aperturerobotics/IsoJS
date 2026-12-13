package sessions

// BytesData holds backing bytes for a typed array, ArrayBuffer, or DataView.
type BytesData struct {
	Elem BytesElemKind
	Len  int
	Buf  []byte
}
