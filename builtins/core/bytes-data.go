package core

// BytesData holds backing storage and view metadata for ArrayBuffer, DataView,
// TypedArray, and Buffer objects.
type BytesData struct {
	Elem   Elem
	Buffer bool
	Data   []byte
	Offset int
	Length int
}

// ToSlice returns the active byte slice for this buffer or view.
func (b *BytesData) ToSlice(_ *VM) []byte {
	// Clamp offset and length to the backing slice bounds.
	if b == nil {
		return nil
	}
	end := b.Offset + b.Length
	if b.Length == 0 && b.Offset == 0 {
		return b.Data
	}
	if b.Offset < 0 || b.Length < 0 || b.Offset > len(b.Data) {
		return nil
	}
	if end > len(b.Data) {
		end = len(b.Data)
	}
	return b.Data[b.Offset:end]
}
