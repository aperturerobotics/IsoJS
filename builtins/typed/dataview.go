// Package typed implements ArrayBuffer, DataView, and the ECMAScript TypedArray family.
package typed

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/big"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

// MaxBufferBytes is the maximum byte length permitted for an ArrayBuffer.
const MaxBufferBytes = runtime.MaxArrayLen * 8

// AsArrayBuffer returns the heap Id of v if v is an ArrayBuffer object.
func AsArrayBuffer(vm *runtime.VM, v runtime.Value) (runtime.Id, bool) {
	// Reject anything that is not an object backed by an ArrayBuffer.
	if !v.IsObj() {
		return 0, false
	}
	o := vm.Obj(v.Obj)
	if o == nil || o.Kind != runtime.ObjBytes || o.BytesData == nil {
		return 0, false
	}
	if o.BytesData.Elem != runtime.ElemArrayBuffer {
		return 0, false
	}
	return v.Obj, true
}

// AsView returns a copy of the Bytes descriptor if v is a DataView or TypedArray.
func AsView(vm *runtime.VM, v runtime.Value) (runtime.Bytes, bool) {
	// Reject anything that is not an object backed by bytes, or that is an
	// ArrayBuffer itself.
	if !v.IsObj() {
		return runtime.Bytes{}, false
	}
	o := vm.Obj(v.Obj)
	if o == nil || o.Kind != runtime.ObjBytes || o.BytesData == nil {
		return runtime.Bytes{}, false
	}
	if o.BytesData.Elem == runtime.ElemArrayBuffer {
		return runtime.Bytes{}, false
	}
	return *o.BytesData, true
}

func requireNew(vm *runtime.VM, this runtime.Value, name string) error {
	if this.Kind != runtime.KindUninit {
		return vm.TypeError("Constructor " + name + " requires 'new'.")
	}
	return nil
}

func toIndex(v runtime.Value) (float64, bool, error) {
	// Convert v to a non-negative safe integer index, returning false if out of range.
	if v.IsUndef() {
		return 0, true, nil
	}
	n, err := runtime.NumberOf(v)
	if err != nil {
		return 0, false, err
	}
	t := runtime.ToInteger(n)
	if t < 0 || math.IsInf(t, 0) || t > float64(MaxBufferBytes) {
		return 0, false, nil
	}
	return t, true, nil
}

// ---------- ArrayBuffer ----------

func bufferCtor(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require new, then convert the length to an index and reject one that is too
	// large.
	if err := requireNew(vm, this, "ArrayBuffer"); err != nil {
		return runtime.UndefValue(), err
	}
	n, ok, err := toIndex(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	if !ok || int(n) > MaxBufferBytes {
		return runtime.UndefValue(), vm.RangeError("Invalid array buffer length")
	}

	// Allocate zero-initialized backing storage and ArrayBuffer wrapper.
	size := int(n)
	store := vm.NewStorage(make([]byte, size))
	id := vm.Alloc(vm.Realm.ArrayBufferProto, runtime.ObjBytes)
	vm.Obj(id).BytesData = &runtime.Bytes{
		Store:    store,
		Start:    0,
		Len:      size,
		IsBuffer: true,
		Elem:     runtime.ElemArrayBuffer,
	}
	vm.Obj(store).Proto = id
	return runtime.ObjValue(id), nil
}

func bufferIsView(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	_, ok := AsView(vm, runtime.Arg(args, 0))
	return runtime.BoolValue(ok), nil
}

func bufferSlice(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Validate ArrayBuffer receiver and compute clamped [start, end) byte slice.
	bufID, ok := AsArrayBuffer(vm, this)
	if !ok {
		return runtime.UndefValue(), vm.TypeError("Method ArrayBuffer.prototype.slice called on incompatible receiver")
	}
	b := vm.Obj(bufID).BytesData
	start, end, err := clampRange(b.Len, runtime.Arg(args, 0), runtime.Arg(args, 1))
	if err != nil {
		return runtime.UndefValue(), err
	}

	// Copy the selected byte range into a new ArrayBuffer.
	src := vm.StorageBytes(b.Store)[b.Start+start : b.Start+end]
	copied := make([]byte, len(src))
	copy(copied, src)
	store := vm.NewStorage(copied)
	id := vm.Alloc(vm.Realm.ArrayBufferProto, runtime.ObjBytes)
	vm.Obj(id).BytesData = &runtime.Bytes{
		Store:    store,
		Start:    0,
		Len:      len(copied),
		IsBuffer: true,
		Elem:     runtime.ElemArrayBuffer,
	}
	vm.Obj(store).Proto = id
	return runtime.ObjValue(id), nil
}

func clampRange(total int, startVal, endVal runtime.Value) (int, int, error) {
	// Normalize optional negative/out-of-bounds start and end indices.
	start := 0
	if !startVal.IsUndef() {
		n, err := runtime.NumberOf(startVal)
		if err != nil {
			return 0, 0, err
		}
		start = clampIndex(runtime.ToInteger(n), total)
	}
	end := total
	if !endVal.IsUndef() {
		n, err := runtime.NumberOf(endVal)
		if err != nil {
			return 0, 0, err
		}
		end = clampIndex(runtime.ToInteger(n), total)
	}
	if end < start {
		end = start
	}
	return start, end, nil
}

func clampIndex(idx float64, total int) int {
	// Clamp relative index in float64 space before converting to int to avoid overflow.
	if idx < 0 {
		idx += float64(total)
		if idx <= 0 {
			return 0
		}
	}
	if idx >= float64(total) {
		return total
	}
	return int(idx)
}

// ---------- DataView ----------

type viewTypeSpec struct {
	name string
	elem runtime.Elem
}

var viewSpecs = []viewTypeSpec{
	{"Int8", runtime.ElemInt8},
	{"Uint8", runtime.ElemUint8},
	{"Int16", runtime.ElemInt16},
	{"Uint16", runtime.ElemUint16},
	{"Int32", runtime.ElemInt32},
	{"Uint32", runtime.ElemUint32},
	{"Float16", runtime.ElemFloat16},
	{"Float32", runtime.ElemFloat32},
	{"Float64", runtime.ElemFloat64},
	{"BigInt64", runtime.ElemBigInt64},
	{"BigUint64", runtime.ElemBigUint64},
}

func viewCtor(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require new, an ArrayBuffer argument, and a start offset inside the buffer.
	if err := requireNew(vm, this, "DataView"); err != nil {
		return runtime.UndefValue(), err
	}
	bufID, ok := AsArrayBuffer(vm, runtime.Arg(args, 0))
	if !ok {
		return runtime.UndefValue(), vm.TypeError("First argument to DataView constructor must be an ArrayBuffer")
	}
	buf := vm.Obj(bufID).BytesData
	offsetF, ok, err := toIndex(runtime.Arg(args, 1))
	if err != nil {
		return runtime.UndefValue(), err
	}
	if !ok || int(offsetF) > buf.Len {
		return runtime.UndefValue(), vm.RangeError("Start offset is outside the bounds of the buffer")
	}

	// Compute the view byte length, defaulting to the remainder of the buffer.
	offset := int(offsetF)
	byteLen := buf.Len - offset
	if lenArg := runtime.Arg(args, 2); !lenArg.IsUndef() {
		lF, ok, err := toIndex(lenArg)
		if err != nil {
			return runtime.UndefValue(), err
		}
		if !ok || offset+int(lF) > buf.Len {
			return runtime.UndefValue(), vm.RangeError("Invalid DataView length")
		}
		byteLen = int(lF)
	}
	id := vm.Alloc(vm.Realm.DataViewProto, runtime.ObjBytes)
	vm.Obj(id).BytesData = &runtime.Bytes{
		Store: buf.Store,
		Start: buf.Start + offset,
		Len:   byteLen,
		Elem:  runtime.ElemDataView,
	}
	return runtime.ObjValue(id), nil
}

func requireDataView(vm *runtime.VM, this runtime.Value, method string) (*runtime.Bytes, error) {
	if !this.IsObj() {
		return nil, vm.TypeError("Method " + method + " called on incompatible receiver")
	}
	o := vm.Obj(this.Obj)
	if o == nil || o.Kind != runtime.ObjBytes || o.BytesData == nil || o.BytesData.Elem != runtime.ElemDataView {
		return nil, vm.TypeError("Method " + method + " called on incompatible receiver")
	}
	return o.BytesData, nil
}

func viewGet(vm *runtime.VM, this runtime.Value, args []runtime.Value, callee runtime.Id) (runtime.Value, error) {
	// Validate receiver, offset bounds, and read value with requested endianness.
	spec := viewSpecs[int(vm.Obj(callee).NativeData.Num)]
	dv, err := requireDataView(vm, this, "DataView.prototype.get"+spec.name)
	if err != nil {
		return runtime.UndefValue(), err
	}
	offF, ok, err := toIndex(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	size := spec.elem.Size()
	if !ok || int(offF)+size > dv.Len {
		return runtime.UndefValue(), vm.RangeError("Offset is outside the bounds of the DataView")
	}

	// Read the bytes at the offset, in the requested byte order.
	raw := vm.StorageBytes(dv.Store)[dv.Start+int(offF) : dv.Start+int(offF)+size]
	le := runtime.Arg(args, 1).Truthy()
	return readBytes(spec.elem, raw, le), nil
}

func viewSet(vm *runtime.VM, this runtime.Value, args []runtime.Value, callee runtime.Id) (runtime.Value, error) {
	// Validate receiver, offset bounds, and write encoded value with requested endianness.
	spec := viewSpecs[int(vm.Obj(callee).NativeData.Num)]
	dv, err := requireDataView(vm, this, "DataView.prototype.set"+spec.name)
	if err != nil {
		return runtime.UndefValue(), err
	}
	offF, ok, err := toIndex(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	size := spec.elem.Size()
	if !ok || int(offF)+size > dv.Len {
		return runtime.UndefValue(), vm.RangeError("Offset is outside the bounds of the DataView")
	}

	// Encode the value into the bytes at the offset, in the requested byte order.
	raw := vm.StorageBytes(dv.Store)[dv.Start+int(offF) : dv.Start+int(offF)+size]
	le := runtime.Arg(args, 2).Truthy()
	if err := writeBytes(vm, spec.elem, raw, runtime.Arg(args, 1), le); err != nil {
		return runtime.UndefValue(), err
	}
	return runtime.UndefValue(), nil
}

func byteOrder(littleEndian bool) binary.ByteOrder {
	if littleEndian {
		return binary.LittleEndian
	}
	return binary.BigEndian
}

func readBytes(elem runtime.Elem, raw []byte, littleEndian bool) runtime.Value {
	bo := byteOrder(littleEndian)
	switch elem {
	case runtime.ElemInt8:
		return runtime.NumValue(float64(int8(raw[0])))
	case runtime.ElemUint8, runtime.ElemUint8Clamped:
		return runtime.NumValue(float64(raw[0]))
	case runtime.ElemInt16:
		return runtime.NumValue(float64(int16(bo.Uint16(raw))))
	case runtime.ElemUint16:
		return runtime.NumValue(float64(bo.Uint16(raw)))
	case runtime.ElemInt32:
		return runtime.NumValue(float64(int32(bo.Uint32(raw))))
	case runtime.ElemUint32:
		return runtime.NumValue(float64(bo.Uint32(raw)))
	case runtime.ElemFloat16:
		return runtime.NumValue(float16ToFloat64(bo.Uint16(raw)))
	case runtime.ElemFloat32:
		return runtime.NumValue(float64(math.Float32frombits(bo.Uint32(raw))))
	case runtime.ElemFloat64:
		return runtime.NumValue(math.Float64frombits(bo.Uint64(raw)))
	case runtime.ElemBigInt64:
		return runtime.BigValue(runtime.NewBigNum(int64(bo.Uint64(raw))))
	case runtime.ElemBigUint64:
		bi := new(big.Int).SetUint64(bo.Uint64(raw))
		return runtime.BigValue(runtime.BigNum{Value: bi})
	default:
		return runtime.NumValue(0)
	}
}

var uint64Mask = new(big.Int).SetUint64(^uint64(0))

func writeBytes(vm *runtime.VM, elem runtime.Elem, raw []byte, v runtime.Value, littleEndian bool) error {
	// Store a BigInt as 64 bits.
	bo := byteOrder(littleEndian)
	if elem.IsBigInt() {
		if v.Kind != runtime.KindBig || v.Big.Value == nil {
			return vm.TypeError(fmt.Sprintf("Cannot convert value to a BigInt for %s", elem.Name()))
		}
		// Mask to 64 bits so negative values are stored in two's complement.
		bo.PutUint64(raw, new(big.Int).And(v.Big.Value, uint64Mask).Uint64())
		return nil
	}

	// Convert the value to a number, and encode it as the element type.
	n, err := runtime.NumberOf(v)
	if err != nil {
		return err
	}
	switch elem {
	case runtime.ElemInt8:
		raw[0] = byte(int8(runtime.ToInt32(n)))
	case runtime.ElemUint8:
		raw[0] = byte(runtime.ToUint32(n))
	case runtime.ElemUint8Clamped:
		raw[0] = clampUint8(n)
	case runtime.ElemInt16:
		bo.PutUint16(raw, uint16(int16(runtime.ToInt32(n))))
	case runtime.ElemUint16:
		bo.PutUint16(raw, uint16(runtime.ToUint32(n)))
	case runtime.ElemInt32:
		bo.PutUint32(raw, uint32(runtime.ToInt32(n)))
	case runtime.ElemUint32:
		bo.PutUint32(raw, runtime.ToUint32(n))
	case runtime.ElemFloat16:
		bo.PutUint16(raw, float64ToFloat16(n))
	case runtime.ElemFloat32:
		bo.PutUint32(raw, math.Float32bits(float32(n)))
	case runtime.ElemFloat64:
		bo.PutUint64(raw, math.Float64bits(n))
	}
	return nil
}

// clampUint8 implements ECMAScript ToUint8Clamp (round ties to even).
func clampUint8(n float64) byte {
	if math.IsNaN(n) || n <= 0 {
		return 0
	}
	if n >= 255 {
		return 255
	}
	return byte(math.RoundToEven(n))
}

// float16ToFloat64 decodes an IEEE-754 binary16 bit pattern to float64.
func float16ToFloat64(h uint16) float64 {
	// Unpack sign, 5-bit exponent, and 10-bit significand from binary16 bits.
	sign := uint64(h>>15) << 63
	exp := uint64((h >> 10) & 0x1f)
	mant := uint64(h & 0x03ff)
	switch exp {
	case 0:
		if mant == 0 {
			return math.Float64frombits(sign)
		}
		// Subnormal binary16 value: (-1)^sign * mant * 2^-24.
		v := math.Ldexp(float64(mant), -24)
		if sign != 0 {
			return -v
		}
		return v
	case 0x1f:
		if mant == 0 {
			return math.Float64frombits(sign | 0x7ff0000000000000)
		}
		return math.NaN()
	default:
		// Normal binary16 value: rebias exponent from 15 to 1023.
		bits := sign | ((exp + 1008) << 52) | (mant << 42)
		return math.Float64frombits(bits)
	}
}

// float64ToFloat16 encodes f to an IEEE-754 binary16 bit pattern with round-to-nearest-even.
func float64ToFloat16(f float64) uint16 {
	// Extract IEEE-754 float64 sign, unbiased exponent, and significand.
	bits := math.Float64bits(f)
	sign := uint16((bits >> 48) & 0x8000)
	if math.IsNaN(f) {
		return 0x7e00
	}
	exp := int((bits>>52)&0x7ff) - 1023
	mant := bits & 0x000fffffffffffff
	if exp > 15 {
		return sign | 0x7c00
	}
	if exp >= -14 {
		// Normal binary16: round 52-bit significand down to 10 bits (ties to even).
		hExp := uint16(exp + 15)
		hMant := uint16(mant >> 42)
		rem := mant & ((uint64(1) << 42) - 1)
		half := uint64(1) << 41
		if rem > half || (rem == half && (hMant&1) != 0) {
			hMant++
			if hMant == 0x0400 {
				hMant = 0
				hExp++
				if hExp >= 0x1f {
					return sign | 0x7c00
				}
			}
		}
		return sign | (hExp << 10) | hMant
	}
	if exp < -25 {
		return sign
	}

	// Subnormal binary16: add implicit leading 1 bit and shift right with round-to-nearest-even.
	full := (uint64(1) << 52) | mant
	shift := uint(-14 - exp + 42)
	hMant := uint16(full >> shift)
	rem := full & ((uint64(1) << shift) - 1)
	half := uint64(1) << (shift - 1)
	if rem > half || (rem == half && (hMant&1) != 0) {
		hMant++
		if hMant == 0x0400 {
			return sign | 0x0400
		}
	}
	return sign | hMant
}
