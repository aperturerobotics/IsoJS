package ops

// BytesView is the element store of a typed array.
type BytesView struct {
	// HasElements reports that the view exposes indexed elements.
	HasElements bool
	// IsBig marks BigInt elements, which the numeric fast paths skip.
	IsBig bool
	// Data holds the elements as float64 values, indexed by element.
	Data []float64
}

// GetNum returns element i.
func (b *BytesView) GetNum(i int) (float64, bool) {
	if i < 0 || i >= len(b.Data) {
		return 0, false
	}
	return b.Data[i], true
}

// SetNum stores x as element i; writes out of range are ignored.
func (b *BytesView) SetNum(i int, x float64) {
	if i >= 0 && i < len(b.Data) {
		b.Data[i] = x
	}
}
