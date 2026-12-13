package snapshot

// TypedArray represents a view over a SharedBytes buffer.
type TypedArray struct {
	// Kind is the element type.
	Kind TypedArrayKind
	// Buf is the backing buffer.
	Buf *SharedBytes
	// Offset is the byte offset into Buf.
	Offset int
	// Length is the number of elements.
	Length int
}

// ToBytes returns a copy of the bytes visible through this TypedArray view.
func (ta *TypedArray) ToBytes() []byte {
	// Slice the underlying buffer according to the view's offset and length.
	if ta == nil || ta.Buf == nil {
		return nil
	}
	raw := ta.Buf.CopyBytes()
	if ta.Offset >= len(raw) {
		return nil
	}
	end := len(raw)
	if ta.Length > 0 && ta.Offset+ta.Length < end {
		end = ta.Offset + ta.Length
	}
	return raw[ta.Offset:end]
}
