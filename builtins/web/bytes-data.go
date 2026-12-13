package web

// BytesData holds backing storage and view window for ArrayBuffer, DataView, and typed arrays.
type BytesData struct {
	Store  []byte
	Offset int
	Length int
	Elem   ElemKind
	Buffer ObjID // backing ArrayBuffer object ID, if any
}

// Slice returns the active byte slice of the view.
func (b *BytesData) Slice() []byte {
	return b.Store[b.Offset : b.Offset+b.Length]
}
