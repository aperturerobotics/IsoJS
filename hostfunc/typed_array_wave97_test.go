package hostfunc

import (
	"encoding/binary"
	"math"
	"testing"
)

func makeWave97TypedArray(kind TypedKind, count int) *TypedArray {
	size := kind.Size()
	raw := make([]byte, count*size)
	for i := range count {
		switch kind {
		case TypedKindUint8, TypedKindUint8Clamped, TypedKindArrayBuffer, TypedKindDataView:
			raw[i] = byte(i * 3)
		case TypedKindInt8:
			raw[i] = byte(int8(i - 64))
		case TypedKindInt16:
			binary.LittleEndian.PutUint16(raw[i*2:], uint16(int16(i-100)))
		case TypedKindUint16:
			binary.LittleEndian.PutUint16(raw[i*2:], uint16(i*7))
		case TypedKindInt32:
			binary.LittleEndian.PutUint32(raw[i*4:], uint32(int32(i-500)))
		case TypedKindUint32:
			binary.LittleEndian.PutUint32(raw[i*4:], uint32(i*13))
		case TypedKindFloat32:
			binary.LittleEndian.PutUint32(raw[i*4:], math.Float32bits(float32(i)*0.5))
		case TypedKindFloat64:
			binary.LittleEndian.PutUint64(raw[i*8:], math.Float64bits(float64(i)*1.25))
		case TypedKindBigInt64:
			binary.LittleEndian.PutUint64(raw[i*8:], uint64(int64(i-100)))
		case TypedKindBigUint64:
			binary.LittleEndian.PutUint64(raw[i*8:], uint64(i*17))
		case TypedKindFloat16:
			binary.LittleEndian.PutUint16(raw[i*2:], 0x3c00)
		}
	}
	ta, ok := NewTypedArray(kind, raw)
	if !ok {
		panic("bad typed array")
	}
	return ta
}

func BenchmarkTypedArrayToVec64(b *testing.B) {
	ta := makeWave97TypedArray(TypedKindUint8, 64)
	b.ReportAllocs()
	for b.Loop() {
		out := ta.ToVec()
		if len(out) != 64 {
			b.Fatal(len(out))
		}
	}
}

func BenchmarkTypedArrayValuesFloat64_256(b *testing.B) {
	ta := makeWave97TypedArray(TypedKindFloat64, 256)
	b.ReportAllocs()
	for b.Loop() {
		out := ta.Values()
		if len(out) != 256 {
			b.Fatal(len(out))
		}
	}
}

func BenchmarkTypedArrayValuesUint8_256(b *testing.B) {
	ta := makeWave97TypedArray(TypedKindUint8, 256)
	b.ReportAllocs()
	for b.Loop() {
		out := ta.Values()
		if len(out) != 256 {
			b.Fatal(len(out))
		}
	}
}

func BenchmarkTypedArrayStringFloat64_32(b *testing.B) {
	ta := makeWave97TypedArray(TypedKindFloat64, 32)
	b.ReportAllocs()
	for b.Loop() {
		s := ta.String()
		if len(s) == 0 {
			b.Fatal("empty")
		}
	}
}

func TestTypedArrayStringAndValuesWave97(t *testing.T) {
	kinds := []TypedKind{
		TypedKindArrayBuffer,
		TypedKindDataView,
		TypedKindInt8,
		TypedKindUint8,
		TypedKindUint8Clamped,
		TypedKindInt16,
		TypedKindUint16,
		TypedKindInt32,
		TypedKindUint32,
		TypedKindFloat32,
		TypedKindFloat64,
		TypedKindBigInt64,
		TypedKindBigUint64,
		TypedKindFloat16,
	}
	for _, kind := range kinds {
		ta := makeWave97TypedArray(kind, 8)
		vals := ta.Values()
		if len(vals) != 8 {
			t.Fatalf("%s: got len %d", kind.Name(), len(vals))
		}
		raw := ta.ToVec()
		size := kind.Size()
		for i := range 8 {
			want := kind.Read(raw[i*size : (i+1)*size])
			if math.IsNaN(want) {
				if !math.IsNaN(vals[i]) {
					t.Fatalf("%s[%d]: got %v, want NaN", kind.Name(), i, vals[i])
				}
			} else if vals[i] != want {
				t.Fatalf("%s[%d]: got %v, want %v", kind.Name(), i, vals[i], want)
			}
		}
		empty, ok := NewTypedArray(kind, nil)
		if !ok {
			t.Fatalf("%s: empty failed", kind.Name())
		}
		if got, want := empty.String(), kind.Name()+"[]"; got != want {
			t.Fatalf("%s empty: got %q, want %q", kind.Name(), got, want)
		}
	}

	// Verify special float64 values match fmt.Sprintf("%s%v", ...).
	specials := []float64{0, math.Copysign(0, -1), math.NaN(), math.Inf(1), math.Inf(-1), 1.5, -42.25}
	raw := make([]byte, len(specials)*8)
	for i, v := range specials {
		binary.LittleEndian.PutUint64(raw[i*8:], math.Float64bits(v))
	}
	ta, ok := NewTypedArray(TypedKindFloat64, raw)
	if !ok {
		t.Fatal("special float64 typed array")
	}
	want := "Float64Array[0 -0 NaN +Inf -Inf 1.5 -42.25]"
	if got := ta.String(); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
