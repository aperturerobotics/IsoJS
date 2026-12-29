// Package bytes implements TypedArrays, ArrayBuffer, DataView, Base64/Hex codecs,
// TextEncoder, TextDecoder, atob, and btoa.
package bytes

import (
	"encoding/binary"
	"math"
	"math/big"
	"strconv"
	"strings"
	"sync"

	"github.com/aperturerobotics/isojs/builtins/bigint"

	"github.com/aperturerobotics/isojs/vm"
)

// Elem identifies the element kind of a typed array, ArrayBuffer, or DataView.
// Its values are the vm package's element codes, which own the element codec.
type Elem uint8

const (
	// ElemU8 is Uint8Array.
	ElemU8 = Elem(vm.BytesElemUint8)
	// ElemU16 is Uint16Array.
	ElemU16 = Elem(vm.BytesElemUint16)
	// ElemU32 is Uint32Array.
	ElemU32 = Elem(vm.BytesElemUint32)
	// ElemI32 is Int32Array.
	ElemI32 = Elem(vm.BytesElemInt32)
	// ElemF32 is Float32Array.
	ElemF32 = Elem(vm.BytesElemFloat32)
	// ElemF64 is Float64Array.
	ElemF64 = Elem(vm.BytesElemFloat64)
	// ElemArrayBuffer is ArrayBuffer.
	ElemArrayBuffer = Elem(vm.BytesElemArrayBuffer)
	// ElemDataView is DataView.
	ElemDataView = Elem(vm.BytesElemDataView)
	// ElemI8 is Int8Array.
	ElemI8 = Elem(vm.BytesElemInt8)
	// ElemU8C is Uint8ClampedArray.
	ElemU8C = Elem(vm.BytesElemUint8Clamped)
	// ElemI16 is Int16Array.
	ElemI16 = Elem(vm.BytesElemInt16)
	// ElemF16 is Float16Array.
	ElemF16 = Elem(vm.BytesElemFloat16)
	// ElemBigI64 is BigInt64Array.
	ElemBigI64 = Elem(vm.BytesElemBigInt64)
	// ElemBigU64 is BigUint64Array.
	ElemBigU64 = Elem(vm.BytesElemBigUint64)
)

// TypedElems lists the 12 typed array element kinds in setup order.
var TypedElems = [12]Elem{
	ElemU8, ElemU16, ElemU32, ElemI32, ElemF32, ElemF64,
	ElemI8, ElemU8C, ElemI16, ElemF16, ElemBigI64, ElemBigU64,
}

// IsBig reports whether e stores 64-bit BigInt elements.
func (e Elem) IsBig() bool {
	return uint8(e) >= vm.BytesElemBigInt64
}

// HasElements reports whether e is a typed array (not ArrayBuffer or DataView).
func (e Elem) HasElements() bool {
	return e != ElemArrayBuffer && e != ElemDataView
}

// Size returns the byte width of one element.
func (e Elem) Size() int {
	return vm.ElemSize(uint8(e))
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

// Read decodes one little-endian numeric element from the start of b.
func (e Elem) Read(b []byte) float64 {
	return vm.ReadElem(uint8(e), b)
}

// ReadBig decodes one little-endian 64-bit integer element from the start of b.
func (e Elem) ReadBig(b []byte) int64 {
	return int64(binary.LittleEndian.Uint64(b))
}

// Write encodes n as one little-endian element at the start of out.
func (e Elem) Write(n float64, out []byte) {
	vm.WriteElem(uint8(e), n, out)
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
			s, err := BuiltinString(m, v)
			if err != nil {
				return raw, err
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
	return o.Storage()
}

// NewStorage allocates a new VM storage object holding data.
func NewStorage(m *vm.VM, data []byte) vm.ID {
	return m.NewStorage(data)
}

// ByteLen returns the byte length of the view.
func (b Bytes) ByteLen() int {
	return b.Len * b.Elem.Size()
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
			return m.BigVal(vm.BigUnsigned(uint64(n))), true
		}
		return m.BigVal(vm.BigSmall(n)), true
	}
	return vm.NumVal(b.Num(m, i)), true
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
	return m.NewBytesObj(proto, vm.BytesView{
		Store:  b.Store,
		Start:  b.Start,
		Len:    b.Len,
		Buffer: b.Buffer,
		Elem:   b.Elem.Code(),
	})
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
		m.Obj(store).Proto = v.Obj()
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
	o := m.Obj(v.Obj())
	if o == nil || o.Kind != vm.ObjBytes || o.Bytes() == nil {
		return Bytes{}, false
	}
	return fromView(*o.Bytes()), true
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
	if o == nil || o.Kind != vm.ObjBytes || o.Bytes() == nil {
		return Bytes{}
	}
	return fromView(*o.Bytes())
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
		Len:   len(store.Storage()),
		Elem:  ElemArrayBuffer,
	})
	store.Proto = ab.Obj()
	return ab.Obj()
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
const inspectHexDigits = "0123456789abcdef"

func Inspect(m *vm.VM, id vm.ID) string {
	// Storage objects show their size only.
	b := BytesRef(m, id)
	switch b.Elem {
	case ElemArrayBuffer:
		return "ArrayBuffer { byteLength: " + strconv.Itoa(b.ByteLen()) + " }"
	case ElemDataView:
		return "DataView { byteLength: " + strconv.Itoa(b.ByteLen()) + ", byteOffset: " + strconv.Itoa(b.Start) + " }"
	}
	if b.Elem.IsBig() {
		var sb strings.Builder
		name := b.Elem.Name()
		sb.Grow(len(name) + 12 + b.Len*4)
		sb.WriteString(name)
		sb.WriteByte('(')
		sb.WriteString(strconv.Itoa(b.Len))
		sb.WriteString(") [")
		for i := range b.Len {
			if i > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(b.BigText(m, i))
			sb.WriteByte('n')
		}
		sb.WriteByte(']')
		return sb.String()
	}
	if b.Elem != ElemU8 || !b.Buffer {
		return b.Elem.Name() + "(" + strconv.Itoa(b.Len) + ") [" + JoinNums(m, b, ",") + "]"
	}

	// A Buffer shows its first 50 bytes in hex without copying the whole storage.
	data := b.Data(m)
	shown := min(50, len(data))
	need := 8 + shown*3
	if len(data) > 50 {
		need += 24
	}
	var sb strings.Builder
	sb.Grow(need)
	sb.WriteString("<Buffer")
	var pair [3]byte
	pair[0] = ' '
	for _, x := range data[:shown] {
		pair[1] = inspectHexDigits[x>>4]
		pair[2] = inspectHexDigits[x&0x0f]
		sb.Write(pair[:])
	}
	if len(data) > 50 {
		sb.WriteString(" ... ")
		sb.WriteString(strconv.Itoa(len(data) - 50))
		sb.WriteString(" more bytes")
	}
	sb.WriteByte('>')
	return sb.String()
}

// RelIndex resolves a relative slice/subarray index against len, using def when v is undefined.
func RelIndex(m *vm.VM, v vm.Value, length int, def int) (int, error) {
	// Handle undefined default, negative wrap-around, and clamping to [0, length].
	if v.Kind == vm.KindUndef {
		return def, nil
	}

	// Convert without calling program code, as psychoscript's rel_index
	// does through builtin_integer: an object reads as its builtin text.
	n, err := BuiltinNumber(m, v)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(n) {
		return 0, nil
	}

	// Truncate the number, wrapping a negative index from the end, and clamp it to
	// [0, length] in float64, so an infinite or huge index never reaches the int
	// conversion, whose result Go leaves to the platform.
	idx := math.Trunc(n)
	if idx < 0 {
		return int(max(float64(length)+idx, 0)), nil
	}
	return int(min(idx, float64(length))), nil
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
	m.BuiltinText = BuiltinString

	// Register ArrayBuffer, DataView, and all 12 TypedArray constructors.
	setupArrayBuffer(m)
	setupDataView(m)
	kinds := typedKinds()
	for i, elem := range TypedElems {
		setupTyped(m, elem, &kinds[i])
	}

	// Register Node Buffer, TextEncoder, TextDecoder, atob, and btoa.
	setupEncoding(m)
}

// typedProtoProps is how many properties setupTyped defines on the
// prototype of kind e: constructor, BYTES_PER_ELEMENT, four accessors, 30
// methods and Symbol.iterator, and Uint8Array's four Base64 and hex methods.
func typedProtoProps(e Elem) int {
	if e == ElemU8 {
		return 41
	}
	return 37
}

// typedMethod is one prototype method setupTyped defines.
type typedMethod struct {
	// name is the method's property key and function name.
	name string
	// length is the function's length property.
	length int
	// fn is the host function.
	fn vm.HostFn
}

// typedKind is the host functions of one typed array kind: its constructor
// and statics, and its prototype methods in definition order.
type typedKind struct {
	ctor, from, of vm.HostFn
	methods        []typedMethod
}

// typedKinds holds each kind of TypedElems' host functions, built once per
// process in TypedElems order. They capture only their kind, never a VM's
// state, so every VM installs the same functions.
var typedKinds = sync.OnceValue(func() []typedKind {
	kinds := make([]typedKind, len(TypedElems))
	for i, e := range TypedElems {
		kinds[i] = newTypedKind(e)
	}
	return kinds
})

// newTypedKind builds kind e's host functions, in psychoscript's typed.rs
// and bytes.rs order: Uint8Array has the Base64 and hex methods after
// toString.
func newTypedKind(e Elem) typedKind {
	// b binds a method of the shared elemFn signature to e.
	b := func(name string, length int, f elemFn) typedMethod {
		return typedMethod{name, length, bindElem(e, f)}
	}
	methods := []typedMethod{
		// Element access and copying methods.
		b("at", 1, typedAt),
		b("slice", 2, typedSlice),
		b("subarray", 2, typedSubarray),
		b("set", 1, typedSet),

		// Fill, reorder, and copy with a change.
		b("fill", 1, typedFill),
		b("reverse", 0, typedReverse),
		b("sort", 1, typedSort),
		b("toSorted", 1, typedToSorted),
		b("toReversed", 0, typedToReversed),
		b("with", 2, typedWith),
		b("copyWithin", 2, typedCopyWithin),

		// Search methods.
		b("indexOf", 1, typedIndexOf),
		b("lastIndexOf", 1, typedLastIndexOf),
		b("includes", 1, typedIncludes),

		// Join and string conversion methods.
		b("join", 1, typedJoin),
		b("toString", 0, typedToString),
	}
	if e == ElemU8 {
		methods = append(methods,
			typedMethod{"toBase64", 0, uint8ToBase64},
			typedMethod{"toHex", 0, uint8ToHex},
			typedMethod{"setFromBase64", 1, uint8SetFromBase64},
			typedMethod{"setFromHex", 1, uint8SetFromHex},
		)
	}
	methods = append(methods,
		// Methods that produce an iterator, and callback methods that visit
		// each element.
		typedMethod{"keys", 0, typedIter(e, "keys", vm.IterKeys)},
		typedMethod{"values", 0, typedIter(e, "values", vm.IterValues)},
		typedMethod{"entries", 0, typedIter(e, "entries", vm.IterEntries)},
		typedMethod{"map", 1, walk(e, walkMap, "map")},
		typedMethod{"filter", 1, walk(e, walkFilter, "filter")},
		typedMethod{"forEach", 1, walk(e, walkForEach, "forEach")},
		typedMethod{"some", 1, walk(e, walkSome, "some")},
		typedMethod{"every", 1, walk(e, walkEvery, "every")},

		// Find and reduce methods.
		typedMethod{"find", 1, walk(e, walkFind, "find")},
		typedMethod{"findIndex", 1, walk(e, walkFindIndex, "findIndex")},
		typedMethod{"findLast", 1, walk(e, walkFindLast, "findLast")},
		typedMethod{"findLastIndex", 1, walk(e, walkFindLastIndex, "findLastIndex")},
		typedMethod{"reduce", 1, reduce(e, false)},
		typedMethod{"reduceRight", 1, reduce(e, true)},
	)
	return typedKind{
		ctor:    typedArrayCtor(e),
		from:    typedFrom(e),
		of:      typedOf(e),
		methods: methods,
	}
}

// setupTyped registers the typed array constructor of elem and its
// prototype from fns, elem's entry in typedKinds.
func setupTyped(m *vm.VM, e Elem, fns *typedKind) {
	// Size the prototype's property list for everything defined below, so
	// it and its key index are built once instead of doubling.
	proto := m.Realm.BytesProtos[e.Code()]
	m.ReserveProps(proto, typedProtoProps(e))

	// Make the constructor, which the realm keeps for built-ins to compare
	// with.
	ctorID := m.BorrowArgs(m.Ctor(e.Name(), 3, fns.ctor, proto, vm.Undef()))
	m.Realm.BytesCtors[e.Code()] = ctorID.Obj()

	// The constructor carries from, of and BYTES_PER_ELEMENT.
	m.BorrowArgs(m.Method(ctorID.Obj(), "from", 1, fns.from))
	m.Method(ctorID.Obj(), "of", 0, fns.of)
	if e == ElemU8 {
		m.BorrowArgs(m.Method(ctorID.Obj(), "fromBase64", 1, uint8FromBase64))
		m.BorrowArgs(m.Method(ctorID.Obj(), "fromHex", 1, uint8FromHex))
	}
	m.DefineConst(ctorID.Obj(), m.Atoms.Intern("BYTES_PER_ELEMENT"), vm.NumVal(float64(e.Size())))
	m.DefineConst(proto, m.Atoms.Intern("BYTES_PER_ELEMENT"), vm.NumVal(float64(e.Size())))
	setupAccessors(m, proto, e.Name(), viewKeys...)
	for _, f := range fns.methods {
		fn := m.BorrowArgs(m.Method(proto, f.name, f.length, f.fn))
		switch f.name {
		case "set":
			if e != ElemF16 && e != ElemF32 && e != ElemF64 {
				m.SetFast(fn, typedSetFast(e))
			}
		case "subarray":
			m.SetFast(fn, typedSubarrayFast(e))
		}
	}

	// Make Symbol.iterator the same function as values.
	m.DefineHidden(proto, vm.SymIterator, m.GetObj(proto, m.Atoms.Intern("values")))
}

// typedSubarrayFast is the FastFn for TypedArray.prototype.subarray on
// non-negative in-range numeric bounds.
//
//go:noinline
func typedSubarrayFast(e Elem) vm.FastFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
		// Validate the receiver and check argument count.
		if len(args) > 2 {
			return false
		}
		b, ok := AsBytes(m, this)
		if !ok || (e == ElemU8 && b.Elem != ElemU8) || (e != ElemU8 && b.Elem == ElemArrayBuffer) {
			return false
		}

		// Parse non-negative in-range start and end bounds without coercion.
		start, end := 0, b.Len
		if len(args) >= 1 && args[0].Kind != vm.KindUndef {
			if args[0].Kind != vm.KindNum {
				return false
			}
			s, ok := vm.FastIndex(args[0].Num)
			if !ok || s > b.Len {
				return false
			}
			start = s
		}
		if len(args) == 2 && args[1].Kind != vm.KindUndef {
			if args[1].Kind != vm.KindNum {
				return false
			}
			eIdx, ok := vm.FastIndex(args[1].Num)
			if !ok || eIdx > b.Len {
				return false
			}
			end = eIdx
		}
		if end < start {
			end = start
		}
		*out = ViewValue(m, b.View(b.Start+start*b.Elem.Size(), end-start, b.Elem))
		return true
	}
}

func typedSubarray(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Copy borrowed arguments and validate the typed array receiver.
	a0, a1 := vm.Arg(args, 0), vm.Arg(args, 1)
	b, _, err := receiver(m, e, this, "subarray", anyView)
	if err != nil {
		return vm.Undef(), err
	}

	// Resolve relative [begin, end) bounds and return a view sharing storage.
	start, err := RelIndex(m, a0, b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	end, err := RelIndex(m, a1, b.Len, b.Len)
	if err != nil {
		return vm.Undef(), err
	}
	if end < start {
		end = start
	}
	return ViewValue(m, b.View(b.Start+start*b.Elem.Size(), end-start, b.Elem)), nil
}

func typedSlice(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Copy borrowed arguments before RelIndex.
	a0, a1 := vm.Arg(args, 0), vm.Arg(args, 1)
	b, _, err := receiver(m, e, this, "slice", anyView)
	if err != nil {
		return vm.Undef(), err
	}

	// Resolve the relative bounds, making an inverted range empty.
	start, err := RelIndex(m, a0, b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	end, err := RelIndex(m, a1, b.Len, b.Len)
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
	// Copy borrowed arguments before coercion.
	a0, a1, a2 := vm.Arg(args, 0), vm.Arg(args, 1), vm.Arg(args, 2)
	b, _, err := receiver(m, e, this, "fill", anyView)
	if err != nil {
		return vm.Undef(), err
	}

	// Encode the fill value as element bytes, and resolve the range.
	raw, err := ElementBytes(m, b.Elem, a0)
	if err != nil {
		return vm.Undef(), err
	}
	start, err := RelIndex(m, a1, b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	end, err := RelIndex(m, a2, b.Len, b.Len)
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

	// A text past the string limit is a RangeError, as in psychoscript's
	// t_join and u_join, which measure it in UTF-8 bytes.
	out := JoinNums(m, b, sep)
	if len(out) > vm.MaxStringLen {
		return vm.Undef(), m.ThrowRangeError("Invalid string length")
	}
	return m.StrVal(out), nil
}
