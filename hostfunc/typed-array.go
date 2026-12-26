package hostfunc

import (
	"encoding/binary"
	"math"
	"strconv"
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

// viewBytesLocked returns the bounded byte slice for t while t.buf.mu is held.
func (t *TypedArray) viewBytesLocked() []byte {
	end := t.start + t.ByteLen()
	if t.start < 0 || end > len(t.buf.data) {
		return nil
	}
	return t.buf.data[t.start:end]
}

// WithBytes invokes fn with a borrowed slice of the view bytes.
func (t *TypedArray) WithBytes(fn func([]byte)) {
	// Lock the backing buffer and pass the bounded view slice to fn.
	if t == nil || t.buf == nil {
		fn(nil)
		return
	}
	t.buf.mu.Lock()
	defer t.buf.mu.Unlock()
	fn(t.viewBytesLocked())
}

// WithBytesMut invokes fn with a mutable borrowed slice of the view bytes.
func (t *TypedArray) WithBytesMut(fn func([]byte)) {
	t.WithBytes(fn)
}

// ToVec returns a freshly allocated copy of the view bytes.
func (t *TypedArray) ToVec() []byte {
	if t == nil || t.buf == nil {
		return []byte{}
	}
	t.buf.mu.Lock()
	b := t.viewBytesLocked()
	out := make([]byte, len(b))
	copy(out, b)
	t.buf.mu.Unlock()
	return out
}

// Values decodes and returns all elements as float64 values.
func (t *TypedArray) Values() []float64 {
	if t == nil || t.buf == nil {
		return []float64{}
	}
	t.buf.mu.Lock()
	b := t.viewBytesLocked()
	out := decodeTypedValues(t.kind, b)
	t.buf.mu.Unlock()
	return out
}

// decodeTypedValues decodes all little-endian elements of kind from b.
func decodeTypedValues(kind TypedKind, b []byte) []float64 {
	size := kind.Size()
	count := len(b) / size
	out := make([]float64, count)
	if count == 0 {
		return out
	}
	switch kind {
	case TypedKindArrayBuffer, TypedKindDataView, TypedKindUint8, TypedKindUint8Clamped:
		for i := range count {
			out[i] = float64(b[i])
		}
	case TypedKindInt8:
		for i := range count {
			out[i] = float64(int8(b[i]))
		}
	case TypedKindInt16:
		for i := range count {
			out[i] = float64(int16(binary.LittleEndian.Uint16(b[i*2:])))
		}
	case TypedKindUint16:
		for i := range count {
			out[i] = float64(binary.LittleEndian.Uint16(b[i*2:]))
		}
	case TypedKindInt32:
		for i := range count {
			out[i] = float64(int32(binary.LittleEndian.Uint32(b[i*4:])))
		}
	case TypedKindUint32:
		for i := range count {
			out[i] = float64(binary.LittleEndian.Uint32(b[i*4:]))
		}
	case TypedKindFloat32:
		for i := range count {
			out[i] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:])))
		}
	case TypedKindFloat64:
		for i := range count {
			out[i] = math.Float64frombits(binary.LittleEndian.Uint64(b[i*8:]))
		}
	case TypedKindBigInt64:
		for i := range count {
			out[i] = float64(int64(binary.LittleEndian.Uint64(b[i*8:])))
		}
	case TypedKindBigUint64:
		for i := range count {
			out[i] = float64(binary.LittleEndian.Uint64(b[i*8:]))
		}
	case TypedKindFloat16:
		for i := range count {
			out[i] = float16(binary.LittleEndian.Uint16(b[i*2:]))
		}
	}
	return out
}

// String implements fmt.Stringer.
func (t *TypedArray) String() string {
	name := t.kind.Name()
	if t.buf == nil {
		return name + "[]"
	}
	t.buf.mu.Lock()
	b := t.viewBytesLocked()
	size := t.kind.Size()
	count := len(b) / size
	if count == 0 {
		t.buf.mu.Unlock()
		return name + "[]"
	}
	var stack [128]byte
	buf := stack[:0]
	if need := len(name) + 2 + count*6; need > cap(buf) {
		buf = make([]byte, 0, need)
	}
	buf = append(buf, name...)
	buf = append(buf, '[')
	for i := range count {
		if i > 0 {
			buf = append(buf, ' ')
		}
		buf = strconv.AppendFloat(buf, t.kind.Read(b[i*size:(i+1)*size]), 'g', -1, 64)
	}
	t.buf.mu.Unlock()
	buf = append(buf, ']')
	return string(buf)
}
