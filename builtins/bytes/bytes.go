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

	"github.com/aperturerobotics/isojs/builtins/bigint"

	"github.com/aperturerobotics/isojs/vm"
)

// Elem identifies the element kind of a typed array, ArrayBuffer, or DataView.
type Elem uint8

const (
	// ElemU8 is Uint8Array.
	ElemU8 Elem = iota
	// ElemU16 is Uint16Array.
	ElemU16
	// ElemU32 is Uint32Array.
	ElemU32
	// ElemI32 is Int32Array.
	ElemI32
	// ElemF32 is Float32Array.
	ElemF32
	// ElemF64 is Float64Array.
	ElemF64
	// ElemArrayBuffer is ArrayBuffer.
	ElemArrayBuffer
	// ElemDataView is DataView.
	ElemDataView
	// ElemI8 is Int8Array.
	ElemI8
	// ElemU8C is Uint8ClampedArray.
	ElemU8C
	// ElemI16 is Int16Array.
	ElemI16
	// ElemF16 is Float16Array.
	ElemF16
	// ElemBigI64 is BigInt64Array.
	ElemBigI64
	// ElemBigU64 is BigUint64Array.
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

// ElementBytes converts v into its little-endian element bytes for elem, as
// psychoscript's element_bytes does, without calling program code: a number
// element takes BuiltinNumber of v, and a BigInt element converts v, or an
// object's BuiltinString text, with BigInt's own conversion.
func ElementBytes(m *vm.VM, elem Elem, v vm.Value) ([8]byte, error) {
	// Convert a BigInt element from the value, or from an object's text, with
	// BigInt's own conversion; convert any other element through BuiltinNumber.
	var raw [8]byte
	if elem.IsBig() {
		if v.Kind == vm.KindObj {
			s, ok, err := BuiltinString(m, v)
			if err != nil {
				return raw, err
			}
			if !ok {
				s = "[object " + m.TagOf(v) + "]"
			}
			v = m.StrVal(s)
		}
		n, err := bigint.BigIntOf(m, v)
		if err != nil {
			return raw, err
		}
		return BigBytes(m, n), nil
	}
	n, err := BuiltinNumber(m, v)
	if err != nil {
		return raw, err
	}
	elem.Write(n, raw[:])
	return raw, nil
}

// Bytes describes a typed-array, DataView, or ArrayBuffer view over a VM storage object.
type Bytes struct {
	// Store is the storage object that holds the bytes.
	Store vm.ID
	// Start is the byte offset of the view within the storage.
	Start int
	// Len is the number of elements in the view.
	Len int
	// Buffer marks a view that inherits from Buffer.prototype once Buffer is
	// installed.
	Buffer bool
	// Elem is the element kind.
	Elem Elem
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
	return m.NewStorage(data)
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
	// A BigUint64Array element is these bits read unsigned; see BigText.
	if i < 0 || i >= b.Len {
		return 0, false
	}
	d := b.Data(m)
	return b.Elem.ReadBig(d[i*8:]), true
}

// BigText is the decimal text of BigInt element i, read unsigned for a
// BigUint64Array.
func (b Bytes) BigText(m *vm.VM, i int) string {
	n, _ := b.Big(m, i)
	if b.Elem == ElemBigU64 {
		return strconv.FormatUint(uint64(n), 10)
	}
	return strconv.FormatInt(n, 10)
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
// A new ArrayBuffer owns its storage.
func NewTyped(m *vm.VM, data []byte, elem Elem) vm.Value {
	store := NewStorage(m, data)
	v := ViewValue(m, Bytes{
		Store: store,
		Start: 0,
		Len:   len(data) / elem.Size(),
		Elem:  elem,
	})
	if elem == ElemArrayBuffer {
		m.Obj(store).Proto = v.Obj
	}
	return v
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

// ArrayBufferOf returns the ArrayBuffer that owns the storage of view id,
// making it the first time a view's buffer is needed, as psychoscript's
// array_buffer_of does. The storage object's Proto records the owner.
func ArrayBufferOf(m *vm.VM, id vm.ID) vm.ID {
	// An ArrayBuffer is its own buffer, and an owned storage names its owner.
	b := BytesRef(m, id)
	if b.Elem == ElemArrayBuffer {
		return id
	}
	store := m.Obj(b.Store)
	if store.Proto != vm.NoID {
		return store.Proto
	}

	// The owner spans the whole storage.
	ab := ViewValue(m, Bytes{
		Store: b.Store,
		Start: 0,
		Len:   len(store.Storage),
		Elem:  ElemArrayBuffer,
	})
	store.Proto = ab.Obj
	return ab.Obj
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
			sb.WriteString(b.BigText(m, i))
		} else {
			sb.WriteString(vm.FormatNumber(b.Num(m, i)))
		}
	}
	return sb.String()
}

// Inspect is bytes object id as console shows it, as psychoscript's
// bytes::inspect: an ArrayBuffer or DataView by its byte range, a Buffer as
// hex pairs (50 at most), and any other typed array as Name(n) [a,b].
func Inspect(m *vm.VM, id vm.ID) string {
	// Storage objects show their size only.
	b := BytesRef(m, id)
	switch b.Elem {
	case ElemArrayBuffer:
		return fmt.Sprintf("ArrayBuffer { byteLength: %d }", b.ByteLen())
	case ElemDataView:
		return fmt.Sprintf("DataView { byteLength: %d, byteOffset: %d }", b.ByteLen(), b.Start)
	}
	if b.Elem.IsBig() {
		parts := make([]string, b.Len)
		for i := range parts {
			parts[i] = b.BigText(m, i) + "n"
		}
		return fmt.Sprintf("%s(%d) [%s]", b.Elem.Name(), b.Len, strings.Join(parts, ","))
	}
	if b.Elem != ElemU8 || !b.Buffer {
		return fmt.Sprintf("%s(%d) [%s]", b.Elem.Name(), b.Len, JoinNums(m, b, ","))
	}

	// A Buffer shows its first 50 bytes in hex.
	data := b.ToVec(m)
	var sb strings.Builder
	sb.WriteString("<Buffer")
	for _, x := range data[:min(50, len(data))] {
		fmt.Fprintf(&sb, " %02x", x)
	}
	if len(data) > 50 {
		fmt.Fprintf(&sb, " ... %d more bytes", len(data)-50)
	}
	sb.WriteByte('>')
	return sb.String()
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

	// Truncate the number, wrapping a negative index from the end, and clamp it to
	// the length.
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
	// Element reads and writes on every typed array go through this codec.
	m.TypedGet = func(m *vm.VM, id vm.ID, idx int) vm.Value {
		v, _ := BytesRef(m, id).Value(m, idx)
		return v
	}
	m.TypedSet = func(m *vm.VM, id vm.ID, idx int, val vm.Value) error {
		return BytesRef(m, id).SetValue(m, idx, val)
	}

	// Register ArrayBuffer, DataView, and all 12 TypedArray constructors.
	setupArrayBuffer(m)
	setupDataView(m)
	for _, elem := range TypedElems {
		setupTyped(m, elem)
	}

	// Register Node Buffer, TextEncoder, TextDecoder, atob, and btoa.
	setupEncoding(m)
}

// setupTyped registers the typed array constructor of elem and its
// prototype, in psychoscript's typed.rs and bytes.rs order: Uint8Array has
// the Base64 and hex methods after toString.
func setupTyped(m *vm.VM, e Elem) {
	// The constructor carries from, of and BYTES_PER_ELEMENT.
	proto := m.Realm.BytesProtos[e.Code()]
	ctorID := m.Ctor(e.Name(), 3, typedArrayCtor(e), proto, vm.Undef())
	m.Method(ctorID.Obj, "from", 1, typedFrom(e))
	m.Method(ctorID.Obj, "of", 0, typedOf(e))
	if e == ElemU8 {
		m.Method(ctorID.Obj, "fromBase64", 1, uint8FromBase64)
		m.Method(ctorID.Obj, "fromHex", 1, uint8FromHex)
	}
	m.DefineHidden(ctorID.Obj, m.Atoms.Intern("BYTES_PER_ELEMENT"), vm.NumVal(float64(e.Size())))
	m.DefineHidden(proto, m.Atoms.Intern("BYTES_PER_ELEMENT"), vm.NumVal(float64(e.Size())))
	setupAccessors(m, proto, e.Name(), "length", "byteLength", "byteOffset", "buffer")

	// Element access and copying methods.
	m.Method(proto, "at", 1, bindElem(e, typedAt))
	m.Method(proto, "slice", 2, bindElem(e, typedSlice))
	m.Method(proto, "subarray", 2, bindElem(e, typedSubarray))
	m.Method(proto, "set", 1, bindElem(e, typedSet))

	// Fill, reorder, and copy with a change.
	m.Method(proto, "fill", 1, bindElem(e, typedFill))
	m.Method(proto, "reverse", 0, bindElem(e, typedReverse))
	m.Method(proto, "sort", 1, bindElem(e, typedSort))
	m.Method(proto, "toSorted", 1, bindElem(e, typedToSorted))
	m.Method(proto, "toReversed", 0, bindElem(e, typedToReversed))
	m.Method(proto, "with", 2, bindElem(e, typedWith))
	m.Method(proto, "copyWithin", 2, bindElem(e, typedCopyWithin))

	// Search methods.
	m.Method(proto, "indexOf", 1, bindElem(e, typedIndexOf))
	m.Method(proto, "lastIndexOf", 1, bindElem(e, typedLastIndexOf))
	m.Method(proto, "includes", 1, bindElem(e, typedIncludes))

	// Join and string conversion methods, and the Base64 and hex methods that only
	// Uint8Array has.
	m.Method(proto, "join", 1, bindElem(e, typedJoin))
	m.Method(proto, "toString", 0, bindElem(e, typedToString))
	if e == ElemU8 {
		m.Method(proto, "toBase64", 0, uint8ToBase64)
		m.Method(proto, "toHex", 0, uint8ToHex)
		m.Method(proto, "setFromBase64", 1, uint8SetFromBase64)
		m.Method(proto, "setFromHex", 1, uint8SetFromHex)
	}

	// Methods that produce an iterator, and callback methods that visit each element.
	m.Method(proto, "keys", 0, typedIter(e, "keys", vm.IterKeys))
	m.Method(proto, "values", 0, typedIter(e, "values", vm.IterValues))
	m.Method(proto, "entries", 0, typedIter(e, "entries", vm.IterEntries))
	m.Method(proto, "map", 1, bindElem(e, typedMap))
	m.Method(proto, "filter", 1, bindElem(e, typedFilter))
	m.Method(proto, "forEach", 1, bindElem(e, typedForEach))
	m.Method(proto, "some", 1, bindElem(e, typedSome))
	m.Method(proto, "every", 1, bindElem(e, typedEvery))

	// Find and reduce methods.
	m.Method(proto, "find", 1, typedFind(e, "find", false, false))
	m.Method(proto, "findIndex", 1, typedFind(e, "findIndex", false, true))
	m.Method(proto, "findLast", 1, typedFind(e, "findLast", true, false))
	m.Method(proto, "findLastIndex", 1, typedFind(e, "findLastIndex", true, true))
	m.Method(proto, "reduce", 1, typedReduce(e, false))
	m.Method(proto, "reduceRight", 1, typedReduce(e, true))

	// Make Symbol.iterator the same function as values.
	m.DefineHidden(proto, vm.SymIterator, m.GetObj(proto, m.Atoms.Intern("values")))
}

func typedSubarray(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Resolve relative [begin, end) bounds and return a view sharing storage.
	b, _, err := receiver(m, e, this, "subarray", anyView)
	if err != nil {
		return vm.Undef(), err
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

func typedSlice(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Copy elements in [begin, end) into a new typed array with independent storage.
	b, _, err := receiver(m, e, this, "slice", anyView)
	if err != nil {
		return vm.Undef(), err
	}

	// Resolve the relative bounds, making an inverted range empty.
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

	// Copy the bytes of the range into new storage.
	size := b.Elem.Size()
	src := b.Data(m)[start*size : end*size]
	cp := make([]byte, len(src))
	copy(cp, src)
	return NewLike(m, cp, b), nil
}

func typedFill(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Fill elements in [start, end) with the coerced fill value.
	b, _, err := receiver(m, e, this, "fill", anyView)
	if err != nil {
		return vm.Undef(), err
	}

	// Encode the fill value as element bytes, and resolve the range.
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

	// Write the value into each element of the range.
	size := b.Elem.Size()
	d := b.DataMut(m)
	for i := start; i < end; i++ {
		copy(d[i*size:i*size+size], raw[:size])
	}
	return this, nil
}

func typedJoin(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Join elements with ',' or the stringified separator argument.
	b, _, err := receiver(m, e, this, "join", anyView)
	if err != nil {
		return vm.Undef(), err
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
