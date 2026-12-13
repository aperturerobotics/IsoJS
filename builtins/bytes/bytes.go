// Package bytes implements TypedArrays, ArrayBuffer, DataView, Base64/Hex codecs,
// TextEncoder, TextDecoder, atob, and btoa.
package bytes

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/vm"
)

// Elem identifies the element kind of a typed array, ArrayBuffer, or DataView.
type Elem uint8

const (
	ElemU8 Elem = iota
	ElemU16
	ElemU32
	ElemI32
	ElemF32
	ElemF64
	ElemArrayBuffer
	ElemDataView
	ElemI8
	ElemU8C
	ElemI16
	ElemF16
	ElemBigI64
	ElemBigU64
)

// TypedElems lists the 12 typed array element kinds in setup order.
var TypedElems = [12]Elem{
	ElemU8, ElemU16, ElemU32, ElemI32, ElemF32, ElemF64,
	ElemI8, ElemU8C, ElemI16, ElemF16, ElemBigI64, ElemBigU64,
}

// IsBig reports whether e stores 64-bit BigInt elements.
func (e Elem) IsBig() bool {
	return e == ElemBigI64 || e == ElemBigU64
}

// HasElements reports whether e is a typed array (not ArrayBuffer or DataView).
func (e Elem) HasElements() bool {
	return e != ElemArrayBuffer && e != ElemDataView
}

// Size returns the byte width of one element.
func (e Elem) Size() int {
	switch e {
	case ElemU8, ElemArrayBuffer, ElemDataView, ElemI8, ElemU8C:
		return 1
	case ElemU16, ElemI16, ElemF16:
		return 2
	case ElemU32, ElemI32, ElemF32:
		return 4
	case ElemF64, ElemBigI64, ElemBigU64:
		return 8
	default:
		return 1
	}
}

// Name returns the ECMAScript constructor name for e.
func (e Elem) Name() string {
	switch e {
	case ElemU8:
		return "Uint8Array"
	case ElemU16:
		return "Uint16Array"
	case ElemU32:
		return "Uint32Array"
	case ElemI32:
		return "Int32Array"
	case ElemF32:
		return "Float32Array"
	case ElemF64:
		return "Float64Array"
	case ElemArrayBuffer:
		return "ArrayBuffer"
	case ElemDataView:
		return "DataView"
	case ElemI8:
		return "Int8Array"
	case ElemU8C:
		return "Uint8ClampedArray"
	case ElemI16:
		return "Int16Array"
	case ElemF16:
		return "Float16Array"
	case ElemBigI64:
		return "BigInt64Array"
	case ElemBigU64:
		return "BigUint64Array"
	default:
		return "Uint8Array"
	}
}

// BoundaryMessage is the InvalidDataValue message for a view of kind e met in
// a value crossing to the host, ported from psychoscript's
// bytes::boundary_message.
func BoundaryMessage(e Elem) string {
	switch e {
	case ElemU8:
		return "A Uint8Array cannot cross to the host; pass text instead, e.g. `new TextDecoder().decode(bytes)` or `bytes.toBase64()`."
	case ElemDataView:
		return "A DataView cannot cross to the host; pass text instead, e.g. `new TextDecoder().decode(bytes)` or `bytes.toBase64()`."
	case ElemArrayBuffer:
		return "An ArrayBuffer cannot cross to the host as data; pass a typed array of it to a host function, or its values, e.g. `Array.from(new Uint8Array(buffer))`."
	}
	article := "A"
	if strings.HasPrefix(e.Name(), "I") {
		article = "An"
	}
	return article + " " + e.Name() + " cannot cross to the host as data; pass it to a host function, or its values, e.g. `Array.from(values)`."
}

// Code returns the numeric wire code for e.
func (e Elem) Code() uint8 {
	return uint8(e)
}

// FromCode decodes a numeric wire code into an Elem.
func FromCode(c uint64) (Elem, bool) {
	if c > uint64(ElemBigU64) {
		return ElemU8, false
	}
	return Elem(c), true
}

// GroupOf returns the prototype group index for e.
func GroupOf(e Elem) uint16 {
	return uint16(e)
}

// Read decodes one little-endian numeric element from the start of b.
func (e Elem) Read(b []byte) float64 {
	switch e {
	case ElemU8, ElemU8C, ElemArrayBuffer, ElemDataView:
		return float64(b[0])
	case ElemI8:
		return float64(int8(b[0]))
	case ElemU16:
		return float64(binary.LittleEndian.Uint16(b))
	case ElemI16:
		return float64(int16(binary.LittleEndian.Uint16(b)))
	case ElemF16:
		return F16ToF64(binary.LittleEndian.Uint16(b))
	case ElemU32:
		return float64(binary.LittleEndian.Uint32(b))
	case ElemI32:
		return float64(int32(binary.LittleEndian.Uint32(b)))
	case ElemF32:
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
	case ElemF64:
		return math.Float64frombits(binary.LittleEndian.Uint64(b))
	case ElemBigI64:
		return float64(int64(binary.LittleEndian.Uint64(b)))
	case ElemBigU64:
		return float64(binary.LittleEndian.Uint64(b))
	default:
		return 0
	}
}

// ReadBig decodes one little-endian 64-bit integer element from the start of b.
func (e Elem) ReadBig(b []byte) int64 {
	return int64(binary.LittleEndian.Uint64(b))
}

// Write encodes n as one little-endian element at the start of out.
func (e Elem) Write(n float64, out []byte) {
	switch e {
	case ElemU8, ElemArrayBuffer, ElemDataView:
		out[0] = ToU8(n)
	case ElemU8C:
		out[0] = ToU8Clamped(n)
	case ElemI8:
		out[0] = byte(ToI8(n))
	case ElemU16:
		binary.LittleEndian.PutUint16(out, ToU16(n))
	case ElemI16:
		binary.LittleEndian.PutUint16(out, uint16(ToI16(n)))
	case ElemF16:
		binary.LittleEndian.PutUint16(out, F64ToF16(n))
	case ElemU32:
		binary.LittleEndian.PutUint32(out, ToU32(n))
	case ElemI32:
		binary.LittleEndian.PutUint32(out, uint32(ToI32(n)))
	case ElemF32:
		f := float32(n)
		if math.IsNaN(n) {
			f = float32(math.NaN())
		}
		binary.LittleEndian.PutUint32(out, math.Float32bits(f))
	case ElemF64:
		f := n
		if math.IsNaN(n) {
			f = math.NaN()
		}
		binary.LittleEndian.PutUint64(out, math.Float64bits(f))
	case ElemBigI64, ElemBigU64:
		var i int64
		if !math.IsNaN(n) && !math.IsInf(n, 0) {
			i = int64(math.Trunc(n))
		}
		binary.LittleEndian.PutUint64(out, uint64(i))
	}
}

// Encode encodes a slice of float64 values into little-endian bytes for e.
func (e Elem) Encode(values []float64) []byte {
	// Allocate exact byte buffer and write each element sequentially.
	size := e.Size()
	out := make([]byte, len(values)*size)
	for i, v := range values {
		e.Write(v, out[i*size:])
	}
	return out
}

// F16ToF64 converts an IEEE-754 binary16 bit pattern to float64.
func F16ToF64(h uint16) float64 {
	// Extract sign, 5-bit exponent, and 10-bit significand.
	sign := 1.0
	if h&0x8000 != 0 {
		sign = -1.0
	}
	exp := int((h >> 10) & 0x1F)
	frac := float64(h & 0x3FF)

	// Reconstruct subnormal, infinity/NaN, or normal float64 value.
	switch exp {
	case 0:
		return sign * frac * math.Ldexp(1, -24)
	case 0x1F:
		if frac == 0 {
			return sign * math.Inf(1)
		}
		return math.NaN()
	default:
		return sign * (1.0 + frac/1024.0) * math.Ldexp(1, exp-15)
	}
}

// F64ToF16 rounds n to the nearest IEEE-754 binary16 bit pattern (ties to even).
func F64ToF16(n float64) uint16 {
	// Handle NaN, sign bit, and subnormal range (< 2^-14).
	if math.IsNaN(n) {
		return 0x7E00
	}
	var sign uint16
	if math.Signbit(n) {
		sign = 0x8000
	}
	a := math.Abs(n)
	if a < math.Ldexp(1, -14) {
		return sign | uint16(math.RoundToEven(a*math.Ldexp(1, 24)))
	}

	// Compute unbiased exponent and round significand with ties-to-even.
	e := int((math.Float64bits(a)>>52)&0x7FF) - 1023
	if e > 15 {
		return sign | 0x7C00
	}
	m := math.RoundToEven(a * math.Ldexp(1, 10-e))
	if m == 2048.0 {
		m = 1024.0
		e++
	}
	if e > 15 {
		return sign | 0x7C00
	}
	return sign | (uint16(e+15) << 10) | uint16(m-1024)
}

func remEuclid(x, mod float64) float64 {
	r := math.Mod(x, mod)
	if r < 0 {
		r += mod
	}
	return r
}

// ToU32 implements ECMAScript ToUint32 (modulo 2^32, NaN/Inf -> 0).
func ToU32(n float64) uint32 {
	if n >= 0 && n < 4294967296.0 {
		return uint32(n)
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return uint32(remEuclid(math.Trunc(n), 4294967296.0))
}

// ToI32 implements ECMAScript ToInt32.
func ToI32(n float64) int32 {
	if n >= -2147483648.0 && n < 2147483648.0 {
		return int32(n)
	}
	return int32(ToU32(n))
}

// ToU16 implements ECMAScript ToUint16.
func ToU16(n float64) uint16 {
	if n >= 0 && n < 65536.0 {
		return uint16(n)
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return uint16(remEuclid(math.Trunc(n), 65536.0))
}

// ToI16 implements ECMAScript ToInt16.
func ToI16(n float64) int16 {
	if n >= -32768.0 && n < 32768.0 {
		return int16(n)
	}
	return int16(ToU16(n))
}

// ToU8 implements ECMAScript ToUint8.
func ToU8(n float64) uint8 {
	if n >= 0 && n < 256.0 {
		return uint8(n)
	}
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	return uint8(remEuclid(math.Trunc(n), 256.0))
}

// ToI8 implements ECMAScript ToInt8.
func ToI8(n float64) int8 {
	if n >= -128.0 && n < 128.0 {
		return int8(n)
	}
	return int8(ToU8(n))
}

// ToU8Clamped implements ECMAScript ToUint8Clamp (NaN -> 0, clamped 0..255, ties to even).
func ToU8Clamped(n float64) uint8 {
	if n >= 0 && n <= 255.0 {
		return uint8(math.RoundToEven(n))
	}
	if n > 255.0 {
		return 255
	}
	return 0
}

// BigBytes returns the little-endian 8-byte representation of a BigInt value.
func BigBytes(m *vm.VM, v vm.Value) [8]byte {
	var raw [8]byte
	if v.Kind == vm.KindBigInt {
		// Wrap to the low 64 bits in two's complement, as BigInt64/BigUint64 stores do.
		n := m.BigOf(v).Int()
		n.And(n, new(big.Int).SetUint64(math.MaxUint64))
		binary.LittleEndian.PutUint64(raw[:], n.Uint64())
	}
	return raw
}

// ElementBytes converts v into its little-endian element bytes for elem.
func ElementBytes(m *vm.VM, elem Elem, v vm.Value) ([8]byte, error) {
	// Convert BigInt elements directly or numeric elements via ToNumber.
	var raw [8]byte
	if elem.IsBig() {
		if v.Kind != vm.KindBigInt {
			return raw, m.ThrowTypeError("Cannot convert value to a BigInt")
		}
		return BigBytes(m, v), nil
	}
	n, err := m.ToNumber(v)
	if err != nil {
		return raw, err
	}
	elem.Write(n, raw[:])
	return raw, nil
}

// Bytes describes a typed-array, DataView, or ArrayBuffer view over a VM storage object.
type Bytes struct {
	Store  vm.ID
	Start  int
	Len    int
	Buffer bool
	Elem   Elem
}

// Storage returns the immutable byte slice of storage object store.
func Storage(m *vm.VM, store vm.ID) []byte {
	o := m.Obj(store)
	if o == nil || o.Kind != vm.ObjStorage {
		return nil
	}
	return o.Storage
}

// StorageMut returns the mutable byte slice of storage object store.
func StorageMut(m *vm.VM, store vm.ID) []byte {
	return Storage(m, store)
}

// NewStorage allocates a new VM storage object holding data.
func NewStorage(m *vm.VM, data []byte) vm.ID {
	return m.Alloc(vm.Obj{
		Kind:    vm.ObjStorage,
		Storage: data,
	})
}

// ByteLen returns the byte length of the view.
func (b Bytes) ByteLen() int {
	return b.Len * b.Elem.Size()
}

// Whole reports whether b covers the entire underlying storage from byte 0.
func (b Bytes) Whole(m *vm.VM) bool {
	return b.Start == 0 && b.ByteLen() == len(Storage(m, b.Store))
}

// Data returns the immutable byte slice covered by this view.
func (b Bytes) Data(m *vm.VM) []byte {
	// Slice underlying storage safely within bounds.
	s := Storage(m, b.Store)
	end := b.Start + b.ByteLen()
	if b.Start < 0 || end > len(s) {
		return nil
	}
	return s[b.Start:end]
}

// DataMut returns the mutable byte slice covered by this view.
func (b Bytes) DataMut(m *vm.VM) []byte {
	return b.Data(m)
}

// ToVec returns a fresh copy of the view's bytes.
func (b Bytes) ToVec(m *vm.VM) []byte {
	// Copy the view's bytes into a freshly allocated slice.
	src := b.Data(m)
	out := make([]byte, len(src))
	copy(out, src)
	return out
}

// Get returns the numeric element at index i, or false if out of range.
func (b Bytes) Get(m *vm.VM, i int) (float64, bool) {
	// Bounds-check index i and decode the little-endian element.
	if i < 0 || i >= b.Len {
		return 0, false
	}
	size := b.Elem.Size()
	d := b.Data(m)
	return b.Elem.Read(d[i*size:]), true
}

// Num returns the numeric element at index i (0 if out of range).
func (b Bytes) Num(m *vm.VM, i int) float64 {
	v, _ := b.Get(m, i)
	return v
}

// Nums returns all elements of b as a float64 slice.
func (b Bytes) Nums(m *vm.VM) []float64 {
	// Decode each element sequentially into a new slice.
	out := make([]float64, b.Len)
	d := b.Data(m)
	size := b.Elem.Size()
	for i := 0; i < b.Len; i++ {
		out[i] = b.Elem.Read(d[i*size:])
	}
	return out
}

// Big returns the 64-bit integer element at index i.
func (b Bytes) Big(m *vm.VM, i int) (int64, bool) {
	if i < 0 || i >= b.Len {
		return 0, false
	}
	d := b.Data(m)
	return b.Elem.ReadBig(d[i*8:]), true
}

// Value returns the VM Value at element index i.
func (b Bytes) Value(m *vm.VM, i int) (vm.Value, bool) {
	if i < 0 || i >= b.Len {
		return vm.Undef(), false
	}
	if b.Elem.IsBig() {
		n, _ := b.Big(m, i)
		if b.Elem == ElemBigU64 {
			return vm.BigVal(vm.BigUnsigned(uint64(n))), true
		}
		return vm.BigVal(vm.BigSmall(n)), true
	}
	return vm.NumVal(b.Num(m, i)), true
}

// Put writes a numeric value n at element index i if in range.
func (b Bytes) Put(m *vm.VM, i int, n float64) {
	if i < 0 || i >= b.Len {
		return
	}
	size := b.Elem.Size()
	d := b.DataMut(m)
	b.Elem.Write(n, d[i*size:])
}

// SetNum writes n at element index i.
func (b Bytes) SetNum(m *vm.VM, i int, n float64) {
	b.Put(m, i, n)
}

// SetValue coerces and writes v at element index i.
func (b Bytes) SetValue(m *vm.VM, i int, v vm.Value) error {
	// Coerce element before checking bounds so conversion errors still throw.
	raw, err := ElementBytes(m, b.Elem, v)
	if err != nil {
		return err
	}
	if i < 0 || i >= b.Len {
		return nil
	}
	size := b.Elem.Size()
	copy(b.DataMut(m)[i*size:i*size+size], raw[:size])
	return nil
}

// View creates a subview over the same storage with byte offset start and element count n.
func (b Bytes) View(start, n int, elem Elem) Bytes {
	return Bytes{
		Store:  b.Store,
		Start:  start,
		Len:    n,
		Buffer: b.Buffer && elem == ElemU8,
		Elem:   elem,
	}
}

// ViewValue allocates a heap object for Bytes view b. A Buffer view
// inherits from Buffer.prototype once Buffer is installed.
func ViewValue(m *vm.VM, b Bytes) vm.Value {
	proto := m.Realm.BytesProtos[b.Elem.Code()]
	if b.Buffer && m.Realm.BufferProto != vm.NoID {
		proto = m.Realm.BufferProto
	}
	id := m.Alloc(vm.Obj{
		Proto: proto,
		Kind:  vm.ObjBytes,
		Bytes: &vm.BytesView{
			Store:  b.Store,
			Start:  b.Start,
			Len:    b.Len,
			Buffer: b.Buffer,
			Elem:   b.Elem.Code(),
		},
	})
	return vm.ObjVal(id)
}

// NewTyped allocates a new typed array holding data with element kind elem.
func NewTyped(m *vm.VM, data []byte, elem Elem) vm.Value {
	store := NewStorage(m, data)
	return ViewValue(m, Bytes{
		Store: store,
		Start: 0,
		Len:   len(data) / elem.Size(),
		Elem:  elem,
	})
}

// NewLike allocates new typed array storage holding data of src's kind: a
// Buffer's copy is a Buffer, as psychoscript's slice, map and filter make it.
func NewLike(m *vm.VM, data []byte, src Bytes) vm.Value {
	if src.Elem == ElemU8 {
		return NewBytes(m, data, src.Buffer)
	}
	return NewTyped(m, data, src.Elem)
}

// NewBytes allocates a new Uint8Array (or Node Buffer if buffer is true) holding data.
func NewBytes(m *vm.VM, data []byte, buffer bool) vm.Value {
	store := NewStorage(m, data)
	return ViewValue(m, Bytes{
		Store:  store,
		Start:  0,
		Len:    len(data),
		Buffer: buffer,
		Elem:   ElemU8,
	})
}

func fromView(bv vm.BytesView) Bytes {
	return Bytes{
		Store:  bv.Store,
		Start:  bv.Start,
		Len:    bv.Len,
		Buffer: bv.Buffer,
		Elem:   Elem(bv.Elem),
	}
}

// AsBytes extracts a Bytes view if v is an ArrayBuffer, DataView, or typed array.
func AsBytes(m *vm.VM, v vm.Value) (Bytes, bool) {
	if v.Kind != vm.KindObj {
		return Bytes{}, false
	}
	o := m.Obj(v.Obj)
	if o == nil || o.Kind != vm.ObjBytes || o.Bytes == nil {
		return Bytes{}, false
	}
	return fromView(*o.Bytes), true
}

// AsTyped extracts a Bytes view only if v is a typed array (has elements).
func AsTyped(m *vm.VM, v vm.Value) (Bytes, bool) {
	b, ok := AsBytes(m, v)
	if !ok || !b.Elem.HasElements() {
		return Bytes{}, false
	}
	return b, true
}

// BytesOf returns a copy of the underlying bytes if v is a bytes object.
func BytesOf(m *vm.VM, v vm.Value) ([]byte, bool) {
	b, ok := AsBytes(m, v)
	if !ok {
		return nil, false
	}
	return b.ToVec(m), true
}

// BytesRef returns the Bytes view of heap object id.
func BytesRef(m *vm.VM, id vm.ID) Bytes {
	o := m.Obj(id)
	if o == nil || o.Kind != vm.ObjBytes || o.Bytes == nil {
		return Bytes{}
	}
	return fromView(*o.Bytes)
}

// ArrayBufferOf returns an ArrayBuffer object referencing the storage of id.
func ArrayBufferOf(m *vm.VM, id vm.ID) vm.ID {
	b := BytesRef(m, id)
	if b.Elem == ElemArrayBuffer {
		return id
	}
	ab := ViewValue(m, Bytes{
		Store: b.Store,
		Start: 0,
		Len:   len(Storage(m, b.Store)),
		Elem:  ElemArrayBuffer,
	})
	return ab.Obj
}

// IndexLen returns the element count for typed arrays, or 0 for ArrayBuffer/DataView.
func IndexLen(m *vm.VM, id vm.ID) int {
	b := BytesRef(m, id)
	if !b.Elem.HasElements() {
		return 0
	}
	return b.Len
}

// HasOwn reports whether bytes object id has an own property for key.
func HasOwn(m *vm.VM, id vm.ID, key vm.Atom) bool {
	b := BytesRef(m, id)
	name := m.Atoms.Text(key)
	if b.Elem.HasElements() {
		if idx, err := strconv.Atoi(name); err == nil && idx >= 0 && idx < b.Len {
			return true
		}
	}
	return false
}

// GetProp reads an indexed element or intrinsic property on bytes object id.
func GetProp(m *vm.VM, id vm.ID, key vm.Atom) (vm.Value, bool) {
	// Resolve standard byteLength, byteOffset, length, and buffer properties first.
	b := BytesRef(m, id)
	switch m.Atoms.Text(key) {
	case "byteLength":
		return vm.NumVal(float64(b.ByteLen())), true
	case "byteOffset":
		if b.Elem != ElemArrayBuffer {
			return vm.NumVal(float64(b.Start)), true
		}
	case "length":
		if b.Elem.HasElements() {
			return vm.NumVal(float64(b.Len)), true
		}
	case "buffer":
		if b.Elem != ElemArrayBuffer {
			return vm.ObjVal(ArrayBufferOf(m, id)), true
		}
	case "BYTES_PER_ELEMENT":
		if b.Elem.HasElements() {
			return vm.NumVal(float64(b.Elem.Size())), true
		}
	}

	// Check numeric element index for typed arrays.
	if b.Elem.HasElements() {
		if idx, err := strconv.Atoi(m.Atoms.Text(key)); err == nil && idx >= 0 {
			if v, ok := b.Value(m, idx); ok {
				return v, true
			}
			return vm.Undef(), true
		}
	}
	return vm.Undef(), false
}

// SetProp writes an indexed element on typed array id.
func SetProp(m *vm.VM, id vm.ID, key vm.Atom, val vm.Value) (bool, error) {
	b := BytesRef(m, id)
	if !b.Elem.HasElements() {
		return false, nil
	}
	idx, err := strconv.Atoi(m.Atoms.Text(key))
	if err != nil || idx < 0 {
		return false, nil
	}
	return true, b.SetValue(m, idx, val)
}

// JoinBytes joins raw byte values as decimal strings separated by sep.
func JoinBytes(data []byte, sep string) string {
	// Format each byte directly into a pre-sized builder.
	var sb strings.Builder
	for i, v := range data {
		if i > 0 {
			sb.WriteString(sep)
		}
		sb.WriteString(strconv.Itoa(int(v)))
	}
	return sb.String()
}

// JoinNums joins all elements of b as strings separated by sep.
func JoinNums(m *vm.VM, b Bytes, sep string) string {
	// Format BigInt or numeric elements according to the view's Elem kind.
	var sb strings.Builder
	for i := 0; i < b.Len; i++ {
		if i > 0 {
			sb.WriteString(sep)
		}
		if b.Elem.IsBig() {
			n, _ := b.Big(m, i)
			sb.WriteString(strconv.FormatInt(n, 10))
		} else {
			sb.WriteString(vm.FormatNumber(b.Num(m, i)))
		}
	}
	return sb.String()
}

// Inspect formats a human-readable summary of bytes object id.
func Inspect(m *vm.VM, id vm.ID) string {
	b := BytesRef(m, id)
	if b.Elem == ElemArrayBuffer {
		return fmt.Sprintf("ArrayBuffer(%d)", b.ByteLen())
	}
	if b.Elem == ElemDataView {
		return fmt.Sprintf("DataView(%d)", b.ByteLen())
	}
	return fmt.Sprintf("%s(%d) [ %s ]", b.Elem.Name(), b.Len, JoinNums(m, b, ", "))
}

// JSONValue converts a typed array into a plain object mapping index strings to element values.
func JSONValue(m *vm.VM, id vm.ID, boundary bool) (vm.Value, error) {
	// Reject BigInt typed arrays when serializing to JSON.
	b := BytesRef(m, id)
	if b.Elem.IsBig() {
		if boundary {
			return vm.Undef(), m.ThrowTypeError(BoundaryMessage(b.Elem))
		}
		return vm.Undef(), m.ThrowTypeError("Do not know how to serialize a BigInt")
	}
	objID := m.NewPlain()
	for i := 0; i < b.Len; i++ {
		v, _ := b.Value(m, i)
		m.Define(objID, m.Atoms.Intern(strconv.Itoa(i)), v)
	}
	return vm.ObjVal(objID), nil
}

// RelIndex resolves a relative slice/subarray index against len, using def when v is undefined.
func RelIndex(m *vm.VM, v vm.Value, length int, def int) (int, error) {
	// Handle undefined default, negative wrap-around, and clamping to [0, length].
	if v.Kind == vm.KindUndef {
		return def, nil
	}
	n, err := m.ToNumber(v)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(n) {
		return 0, nil
	}
	if math.IsInf(n, -1) {
		return 0, nil
	}
	if math.IsInf(n, 1) {
		return length, nil
	}
	idx := int(math.Trunc(n))
	if idx < 0 {
		idx += length
		if idx < 0 {
			return 0, nil
		}
		return idx, nil
	}
	if idx > length {
		return length, nil
	}
	return idx, nil
}

// IterStep returns the next yielded value for a typed-array iterator at position pos.
func IterStep(m *vm.VM, target vm.ID, pos int, kind vm.IterKind) (vm.Value, bool) {
	// Bounds-check pos and format value according to iterator kind.
	b := BytesRef(m, target)
	if pos < 0 || pos >= b.Len {
		return vm.Undef(), false
	}
	switch kind {
	case vm.IterKeys:
		return vm.NumVal(float64(pos)), true
	case vm.IterValues:
		v, _ := b.Value(m, pos)
		return v, true
	default:
		v, _ := b.Value(m, pos)
		return m.NewArray([]vm.Value{vm.NumVal(float64(pos)), v}), true
	}
}

// Setup registers ArrayBuffer, DataView, all 12 TypedArrays, Buffer, TextEncoder,
// TextDecoder, atob, and btoa on m.
func Setup(m *vm.VM) {
	// Register ArrayBuffer, DataView, and all 12 TypedArray constructors.
	m.Ctor("ArrayBuffer", 1, arrayBufferCtor, m.Realm.BytesProtos[ElemArrayBuffer.Code()], vm.Undef())
	m.Ctor("DataView", 1, dataViewCtor, m.Realm.BytesProtos[ElemDataView.Code()], vm.Undef())
	for _, elem := range TypedElems {
		e := elem
		proto := m.Realm.BytesProtos[e.Code()]
		ctorID := m.Ctor(e.Name(), 3, typedArrayCtor(e), proto, vm.Undef())
		m.Method(ctorID.Obj, "from", 1, typedFrom(e))
		m.Method(ctorID.Obj, "of", 0, typedOf(e))
		m.DefineHidden(ctorID.Obj, m.Atoms.Intern("BYTES_PER_ELEMENT"), vm.NumVal(float64(e.Size())))
		m.DefineHidden(proto, m.Atoms.Intern("BYTES_PER_ELEMENT"), vm.NumVal(float64(e.Size())))
		m.Method(proto, "at", 1, typedAt)
		m.Method(proto, "subarray", 2, typedSubarray)
		m.Method(proto, "slice", 2, typedSlice)
		m.Method(proto, "set", 1, typedSet)
		m.Method(proto, "fill", 1, typedFill)
		m.Method(proto, "reverse", 0, typedReverse)
		m.Method(proto, "sort", 1, typedSort)
		m.Method(proto, "toSorted", 1, typedToSorted)
		m.Method(proto, "toReversed", 0, typedToReversed)
		m.Method(proto, "with", 2, typedWith)
		m.Method(proto, "copyWithin", 2, typedCopyWithin)
		m.Method(proto, "indexOf", 1, typedIndexOf)
		m.Method(proto, "lastIndexOf", 1, typedLastIndexOf)
		m.Method(proto, "includes", 1, typedIncludes)
		m.Method(proto, "join", 1, typedJoin)
		m.Method(proto, "toString", 0, typedToString)
		m.Method(proto, "keys", 0, typedIter(vm.IterKeys))
		m.Method(proto, "values", 0, typedIter(vm.IterValues))
		m.Method(proto, "entries", 0, typedIter(vm.IterEntries))
		m.DefineHidden(proto, vm.SymIterator, m.GetObj(proto, m.Atoms.Intern("values")))
		m.Method(proto, "map", 1, typedMap)
		m.Method(proto, "filter", 1, typedFilter)
		m.Method(proto, "forEach", 1, typedForEach)
		m.Method(proto, "some", 1, typedSome)
		m.Method(proto, "every", 1, typedEvery)
		m.Method(proto, "find", 1, typedFind(false, false))
		m.Method(proto, "findIndex", 1, typedFind(false, true))
		m.Method(proto, "findLast", 1, typedFind(true, false))
		m.Method(proto, "findLastIndex", 1, typedFind(true, true))
		m.Method(proto, "reduce", 1, typedReduce(false))
		m.Method(proto, "reduceRight", 1, typedReduce(true))
		if e == ElemU8 {
			m.Method(ctorID.Obj, "fromBase64", 1, uint8FromBase64)
			m.Method(ctorID.Obj, "fromHex", 1, uint8FromHex)
			m.Method(proto, "toBase64", 0, uint8ToBase64)
			m.Method(proto, "toHex", 0, uint8ToHex)
			m.Method(proto, "setFromBase64", 1, uint8SetFromBase64)
			m.Method(proto, "setFromHex", 1, uint8SetFromHex)
		}
	}

	// Register Node Buffer, TextEncoder, TextDecoder, atob, and btoa.
	setupEncoding(m)
}

func arrayBufferCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Enforce 'new' and allocate zeroed byte storage of requested byteLength.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor ArrayBuffer requires 'new'")
	}
	n, err := m.ToNumber(vm.Arg(args, 0))
	if err != nil {
		return vm.Undef(), err
	}
	length := 0
	if !math.IsNaN(n) && !math.IsInf(n, 0) {
		length = int(math.Trunc(n))
	}
	if length < 0 {
		return vm.Undef(), m.ThrowRangeError("Invalid array buffer length")
	}
	return NewTyped(m, make([]byte, length), ElemArrayBuffer), nil
}

func dataViewCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Enforce 'new' and validate ArrayBuffer argument, byteOffset, and byteLength.
	if this.Kind != vm.KindUninit {
		return vm.Undef(), m.ThrowTypeError("Constructor DataView requires 'new'")
	}
	ab, ok := AsBytes(m, vm.Arg(args, 0))
	if !ok || ab.Elem != ElemArrayBuffer {
		return vm.Undef(), m.ThrowTypeError("First argument to DataView constructor must be an ArrayBuffer")
	}
	offset := 0
	if len(args) > 1 && args[1].Kind != vm.KindUndef {
		n, err := m.ToNumber(args[1])
		if err != nil {
			return vm.Undef(), err
		}
		offset = int(math.Trunc(n))
	}
	if offset < 0 || offset > ab.Len {
		return vm.Undef(), m.ThrowRangeError("Start offset is outside the bounds of the buffer")
	}
	byteLen := ab.Len - offset
	if len(args) > 2 && args[2].Kind != vm.KindUndef {
		n, err := m.ToNumber(args[2])
		if err != nil {
			return vm.Undef(), err
		}
		byteLen = int(math.Trunc(n))
	}
	if byteLen < 0 || offset+byteLen > ab.Len {
		return vm.Undef(), m.ThrowRangeError("Invalid DataView length")
	}
	return ViewValue(m, Bytes{Store: ab.Store, Start: offset, Len: byteLen, Elem: ElemDataView}), nil
}

func typedArrayCtor(elem Elem) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		// Enforce 'new' invocation.
		if this.Kind != vm.KindUninit {
			return vm.Undef(), m.ThrowTypeError(fmt.Sprintf("Constructor %s requires 'new'", elem.Name()))
		}
		first := vm.Arg(args, 0)

		// Handle ArrayBuffer view construction with optional byteOffset and length.
		if ab, ok := AsBytes(m, first); ok && ab.Elem == ElemArrayBuffer {
			offset := 0
			if len(args) > 1 && args[1].Kind != vm.KindUndef {
				n, err := m.ToNumber(args[1])
				if err != nil {
					return vm.Undef(), err
				}
				offset = int(math.Trunc(n))
			}
			if offset < 0 || offset%elem.Size() != 0 || offset > ab.Len {
				return vm.Undef(), m.ThrowRangeError("Start offset of typed array must be aligned and within buffer")
			}
			avail := ab.Len - offset
			count := avail / elem.Size()
			if len(args) > 2 && args[2].Kind != vm.KindUndef {
				n, err := m.ToNumber(args[2])
				if err != nil {
					return vm.Undef(), err
				}
				count = int(math.Trunc(n))
			} else if avail%elem.Size() != 0 {
				return vm.Undef(), m.ThrowRangeError("Buffer byte length must be a multiple of element size")
			}
			if count < 0 || offset+count*elem.Size() > ab.Len {
				return vm.Undef(), m.ThrowRangeError("Invalid typed array length")
			}
			return ViewValue(m, Bytes{Store: ab.Store, Start: offset, Len: count, Elem: elem}), nil
		}

		// Handle array initialization or numeric length allocation.
		if first.Kind == vm.KindObj {
			if o := m.Obj(first.Obj); o != nil && o.Kind == vm.ObjArray {
				data := make([]byte, len(o.Items)*elem.Size())
				v := NewTyped(m, data, elem)
				b := BytesRef(m, v.Obj)
				for i, item := range o.Items {
					if err := b.SetValue(m, i, item); err != nil {
						return vm.Undef(), err
					}
				}
				return v, nil
			}
		}
		n, err := m.ToNumber(first)
		if err != nil {
			return vm.Undef(), err
		}
		count := 0
		if !math.IsNaN(n) && !math.IsInf(n, 0) {
			count = int(math.Trunc(n))
		}
		if count < 0 {
			return vm.Undef(), m.ThrowRangeError("Invalid typed array length")
		}
		return NewTyped(m, make([]byte, count*elem.Size()), elem), nil
	}
}

func typedSubarray(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Resolve relative [begin, end) bounds and return a view sharing storage.
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.subarray called on incompatible receiver")
	}
	start, err := RelIndex(m, vm.Arg(args, 0), b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	end, err := RelIndex(m, vm.Arg(args, 1), b.Len, b.Len)
	if err != nil {
		return vm.Undef(), err
	}
	if end < start {
		end = start
	}
	return ViewValue(m, b.View(b.Start+start*b.Elem.Size(), end-start, b.Elem)), nil
}

func typedSlice(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Copy elements in [begin, end) into a new typed array with independent storage.
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.slice called on incompatible receiver")
	}
	start, err := RelIndex(m, vm.Arg(args, 0), b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	end, err := RelIndex(m, vm.Arg(args, 1), b.Len, b.Len)
	if err != nil {
		return vm.Undef(), err
	}
	if end < start {
		end = start
	}
	size := b.Elem.Size()
	src := b.Data(m)[start*size : end*size]
	cp := make([]byte, len(src))
	copy(cp, src)
	return NewLike(m, cp, b), nil
}

func typedFill(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Fill elements in [start, end) with the coerced fill value.
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.fill called on incompatible receiver")
	}
	raw, err := ElementBytes(m, b.Elem, vm.Arg(args, 0))
	if err != nil {
		return vm.Undef(), err
	}
	start, err := RelIndex(m, vm.Arg(args, 1), b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	end, err := RelIndex(m, vm.Arg(args, 2), b.Len, b.Len)
	if err != nil {
		return vm.Undef(), err
	}
	size := b.Elem.Size()
	d := b.DataMut(m)
	for i := start; i < end; i++ {
		copy(d[i*size:i*size+size], raw[:size])
	}
	return this, nil
}

func typedJoin(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Join elements with ',' or the stringified separator argument.
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.join called on incompatible receiver")
	}
	sep := ","
	if len(args) > 0 && args[0].Kind != vm.KindUndef {
		s, err := m.ToString(args[0])
		if err != nil {
			return vm.Undef(), err
		}
		sep = s
	}
	return m.StrVal(JoinNums(m, b, sep)), nil
}
