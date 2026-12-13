package rt

// Bytes represents an ArrayBuffer, DataView, or TypedArray view over shared byte storage.
type Bytes struct {
	Store    Id
	Start    int
	Len      int
	IsBuffer bool
	Elem     Elem
}

// ByteLen returns the total byte length of the view.
func (b Bytes) ByteLen() int {
	return b.Len * b.Elem.Size()
}
