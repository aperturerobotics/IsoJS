package vm

import (
	"encoding/binary"
	"math"
)

// The element codes of typed arrays, ArrayBuffer and DataView, in the order
// the bytes built-in installs their prototypes. The bytes built-in's Elem
// kinds take these values, so a code means one element kind everywhere.
const (
	// BytesElemUint8 is the element code of Uint8Array views, which Node
	// Buffers share.
	BytesElemUint8 uint8 = iota
	// BytesElemUint16 is the element code of a Uint16Array.
	BytesElemUint16
	// BytesElemUint32 is the element code of a Uint32Array.
	BytesElemUint32
	// BytesElemInt32 is the element code of an Int32Array.
	BytesElemInt32
	// BytesElemFloat32 is the element code of a Float32Array.
	BytesElemFloat32
	// BytesElemFloat64 is the element code of a Float64Array.
	BytesElemFloat64
	// BytesElemArrayBuffer is the element code of an ArrayBuffer.
	BytesElemArrayBuffer
	// BytesElemDataView is the element code of a DataView.
	BytesElemDataView
	// BytesElemInt8 is the element code of an Int8Array.
	BytesElemInt8
	// BytesElemUint8Clamped is the element code of a Uint8ClampedArray.
	BytesElemUint8Clamped
	// BytesElemInt16 is the element code of an Int16Array.
	BytesElemInt16
	// BytesElemFloat16 is the element code of a Float16Array.
	BytesElemFloat16
	// BytesElemBigInt64 is the element code of a BigInt64Array; it and
	// every code above it hold BigInt elements.
	BytesElemBigInt64
	// BytesElemBigUint64 is the element code of a BigUint64Array.
	BytesElemBigUint64
)

// ElemSize returns the byte width of one element of code elem; ArrayBuffer
// and DataView count single bytes.
func ElemSize(elem uint8) int {
	switch elem {
	case BytesElemUint16, BytesElemInt16, BytesElemFloat16:
		return 2
	case BytesElemUint32, BytesElemInt32, BytesElemFloat32:
		return 4
	case BytesElemFloat64, BytesElemBigInt64, BytesElemBigUint64:
		return 8
	default:
		return 1
	}
}

// ReadElem decodes the little-endian element of code elem at the start of b,
// which holds at least ElemSize(elem) bytes. A BigInt element reads as the
// nearest number.
func ReadElem(elem uint8, b []byte) float64 {
	switch elem {
	case BytesElemInt8:
		return float64(int8(b[0]))
	case BytesElemUint16:
		return float64(binary.LittleEndian.Uint16(b))
	case BytesElemInt16:
		return float64(int16(binary.LittleEndian.Uint16(b)))
	case BytesElemFloat16:
		return Float16ToFloat64(binary.LittleEndian.Uint16(b))
	case BytesElemUint32:
		return float64(binary.LittleEndian.Uint32(b))
	case BytesElemInt32:
		return float64(int32(binary.LittleEndian.Uint32(b)))
	case BytesElemFloat32:
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
	case BytesElemFloat64:
		return math.Float64frombits(binary.LittleEndian.Uint64(b))
	case BytesElemBigInt64:
		return float64(int64(binary.LittleEndian.Uint64(b)))
	case BytesElemBigUint64:
		return float64(binary.LittleEndian.Uint64(b))
	default:
		return float64(b[0])
	}
}

// WriteElem encodes n as the little-endian element of code elem at the start
// of out, which holds at least ElemSize(elem) bytes. Integer kinds wrap n
// modulo their width as ToInt32 does, Uint8Clamped rounds and clamps, the
// float kinds round and store NaN in its canonical form, and the BigInt kinds
// store n truncated, or 0 when n is not finite.
func WriteElem(elem uint8, n float64, out []byte) {
	switch elem {
	case BytesElemUint8Clamped:
		out[0] = ToUint8Clamp(n)
	case BytesElemInt8:
		out[0] = byte(ToInt32(n))
	case BytesElemUint16, BytesElemInt16:
		binary.LittleEndian.PutUint16(out, uint16(ToInt32(n)))
	case BytesElemFloat16:
		binary.LittleEndian.PutUint16(out, Float64ToFloat16(n))
	case BytesElemUint32, BytesElemInt32:
		binary.LittleEndian.PutUint32(out, uint32(ToInt32(n)))
	case BytesElemFloat32:
		f := float32(n)
		if n != n {
			f = float32(math.NaN())
		}
		binary.LittleEndian.PutUint32(out, math.Float32bits(f))
	case BytesElemFloat64:
		if n != n {
			n = math.NaN()
		}
		binary.LittleEndian.PutUint64(out, math.Float64bits(n))
	case BytesElemBigInt64, BytesElemBigUint64:
		var i int64
		if !math.IsNaN(n) && !math.IsInf(n, 0) {
			i = int64(math.Trunc(n))
		}
		binary.LittleEndian.PutUint64(out, uint64(i))
	default:
		out[0] = ToU8(n)
	}
}
