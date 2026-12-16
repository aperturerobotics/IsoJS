package hostfunc

import (
	"fmt"
)

// TypedArray represents an ArrayBuffer, DataView, or typed array view on the host side.
type TypedArray struct {
	kind  TypedKind
	buf   *SharedBytes
	start int
	len   int
}

// NewTypedArray creates a TypedArray of kind over bytes without copying.
// It returns (nil, false) when len(bytes) is not a whole multiple of kind.Size().
func NewTypedArray(kind TypedKind, bytes []byte) (*TypedArray, bool) {
	size := kind.Size()
	if len(bytes)%size != 0 {
		return nil, false
	}
	return &TypedArray{
		kind:  kind,
		buf:   &SharedBytes{data: bytes},
		start: 0,
		len:   len(bytes) / size,
	}, true
}

// NewTypedArrayView returns a view of kind over buf: n elements from byte
// offset start. Views over the same buf share its bytes.
func NewTypedArrayView(kind TypedKind, buf *SharedBytes, start, n int) *TypedArray {
	return &TypedArray{kind: kind, buf: buf, start: start, len: n}
}

// Shared returns the buffer the view reads.
func (t *TypedArray) Shared() *SharedBytes { return t.buf }

// Start returns the view's byte offset within its buffer.
func (t *TypedArray) Start() int { return t.start }

// Kind returns the element kind of the TypedArray.
func (t *TypedArray) Kind() TypedKind { return t.kind }

// Len returns the number of elements (or bytes for an ArrayBuffer).
func (t *TypedArray) Len() int { return t.len }

// IsEmpty reports whether the view has zero elements.
func (t *TypedArray) IsEmpty() bool { return t.len == 0 }

// ByteLen returns the byte length of the view.
func (t *TypedArray) ByteLen() int { return t.len * t.kind.Size() }

// WithBytes invokes fn with a borrowed slice of the view bytes.
func (t *TypedArray) WithBytes(fn func([]byte)) {
	// Lock the backing buffer and pass the bounded view slice to fn.
	if t == nil || t.buf == nil {
		fn(nil)
		return
	}
	t.buf.mu.Lock()
	defer t.buf.mu.Unlock()
	end := t.start + t.ByteLen()
	if t.start < 0 || end > len(t.buf.data) {
		fn(nil)
		return
	}
	fn(t.buf.data[t.start:end])
}

// WithBytesMut invokes fn with a mutable borrowed slice of the view bytes.
func (t *TypedArray) WithBytesMut(fn func([]byte)) {
	t.WithBytes(fn)
}

// ToVec returns a freshly allocated copy of the view bytes.
func (t *TypedArray) ToVec() []byte {
	var out []byte
	t.WithBytes(func(b []byte) {
		out = make([]byte, len(b))
		copy(out, b)
	})
	return out
}

// Values decodes and returns all elements as float64 values.
func (t *TypedArray) Values() []float64 {
	// Decode each element in the view into float64.
	size := t.kind.Size()
	var out []float64
	t.WithBytes(func(b []byte) {
		count := len(b) / size
		out = make([]float64, count)
		for i := range count {
			out[i] = t.kind.Read(b[i*size : (i+1)*size])
		}
	})
	return out
}

// String implements fmt.Stringer.
func (t *TypedArray) String() string {
	return fmt.Sprintf("%s%v", t.kind.Name(), t.Values())
}
