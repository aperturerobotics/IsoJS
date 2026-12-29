package bytes

import (
	"encoding/binary"
	"math"
	"sync"

	"github.com/aperturerobotics/isojs/builtins/bigint"
	"github.com/aperturerobotics/isojs/vm"
)

// This file ports the accessors, ArrayBuffer statics and DataView methods of
// psychoscript's typed.rs and bytes.rs get_prop. A view prototype's length,
// byteLength, byteOffset and buffer are getters without setters, so a write
// to one throws; reading one answers only for a view of the matching kind,
// whatever its prototype is.

// abstractName is the name of %TypedArray%, whose getters serve every kind.
const abstractName = "TypedArray"

// setupAccessors defines the getters keys on view prototype owner, whose
// constructor is named ctorName. Each getter reads owner from its callee
// data, so its host function, from viewGetters, is shared by every VM.
func setupAccessors(m *vm.VM, owner vm.ID, ctorName string, keys ...string) {
	getters := viewGetters()
	for _, key := range keys {
		g, ok := getters[[2]string{ctorName, key}]
		if !ok {
			panic("bytes: no view getter " + ctorName + "." + key)
		}
		fn := m.BorrowArgs(m.NativeFunction(g.name, 0, g.fn, vm.ObjVal(owner)))
		m.SetFast(fn, g.fast)
		m.DefineGetter(owner, m.Atoms.Intern(key), fn)
	}
}

// viewKeys are the accessors of a typed array kind, in definition order.
var viewKeys = []string{"length", "byteLength", "byteOffset", "buffer"}

// viewGetter is the function name, host function, and FastFn of one view accessor.
type viewGetter struct {
	name string
	fn   vm.HostFn
	fast vm.FastFn
}

// viewGetters maps each constructor name and key setupAccessors defines to
// its getter, built once per process.
var viewGetters = sync.OnceValue(func() map[[2]string]viewGetter {
	// add builds the getters of one constructor's keys, for views whose kind
	// accepts reports.
	out := make(map[[2]string]viewGetter)
	add := func(ctorName string, accepts func(Elem) bool, keys ...string) {
		for _, key := range keys {
			get := func(m *vm.VM, this vm.Value, _ []vm.Value, callee vm.ID) (vm.Value, error) {
				b, ok := AsBytes(m, this)
				if !ok || !accepts(b.Elem) {
					return vm.Undef(), m.AccessorIncompatible(callee, m.CalleeData(callee).Obj(), key, this)
				}
				return viewAccessor(m, this.Obj(), b, key), nil
			}
			fast := func(m *vm.VM, this vm.Value, _ []vm.Value, res *vm.Value) bool {
				b, ok := AsBytes(m, this)
				if !ok || !accepts(b.Elem) {
					return false
				}
				*res = viewAccessor(m, this.Obj(), b, key)
				return true
			}
			out[[2]string{ctorName, key}] = viewGetter{"get " + key, get, fast}
		}
	}

	// A constructor's getters accept its own kind, and %TypedArray%'s accept
	// every typed array.
	only := func(e Elem) func(Elem) bool { return func(got Elem) bool { return got == e } }
	add("ArrayBuffer", only(ElemArrayBuffer), "byteLength")
	add("DataView", only(ElemDataView), "buffer", "byteLength", "byteOffset")
	for _, e := range TypedElems {
		add(e.Name(), only(e), viewKeys...)
	}
	add(abstractName, Elem.HasElements, viewKeys...)
	return out
})

// viewAccessor reads key, one of its kind's accessors, of view id, which is b.
func viewAccessor(m *vm.VM, id vm.ID, b Bytes, key string) vm.Value {
	switch key {
	case "length":
		return vm.NumVal(float64(b.Len))
	case "byteLength":
		return vm.NumVal(float64(b.ByteLen()))
	case "byteOffset":
		return vm.NumVal(float64(b.Start))
	default:
		return vm.ObjVal(ArrayBufferOf(m, id))
	}
}

// setupArrayBuffer registers ArrayBuffer with isView, its byteLength getter
// and slice, in psychoscript's order.
func setupArrayBuffer(m *vm.VM) {
	// Install the constructor, then its static and prototype members.
	proto := m.Realm.BytesProtos[ElemArrayBuffer.Code()]
	ctor := m.BorrowArgs(m.Ctor("ArrayBuffer", 1, arrayBufferCtor, proto, vm.Undef()))
	m.BorrowArgs(m.Method(ctor.Obj(), "isView", 1, arrayBufferIsView))
	setupAccessors(m, proto, "ArrayBuffer", "byteLength")
	m.BorrowArgs(m.Method(proto, "slice", 2, arrayBufferSlice))
}

// arrayBufferIsView is ArrayBuffer.isView: true for a typed array or a
// DataView.
func arrayBufferIsView(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsBytes(m, vm.Arg(args, 0))
	return vm.BoolVal(ok && b.Elem != ElemArrayBuffer), nil
}

// arrayBufferSlice is ArrayBuffer.prototype.slice: a new ArrayBuffer holding
// a copy of the relative range [start, end).
func arrayBufferSlice(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// The receiver must be an ArrayBuffer.
	b, ok := AsBytes(m, this)
	if !ok || b.Elem != ElemArrayBuffer {
		return vm.Undef(), m.ThrowIncompatible("ArrayBuffer.prototype.slice", this)
	}

	// Copy borrowed arguments before RelIndex, then resolve the range.
	a0, a1 := vm.Arg(args, 0), vm.Arg(args, 1)
	s, err := RelIndex(m, a0, b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	e, err := RelIndex(m, a1, b.Len, b.Len)
	if err != nil {
		return vm.Undef(), err
	}
	e = max(e, s)
	return NewTyped(m, append([]byte(nil), b.Data(m)[s:e]...), ElemArrayBuffer), nil
}

// viewType is one DataView element type: its name and byte width.
type viewType struct {
	name string
	size int
}

// viewTypes are the DataView element types in psychoscript's VIEW_TYPES
// order; a get or set method's native data is its index here.
var viewTypes = [...]viewType{
	{"Int8", 1}, {"Uint8", 1}, {"Int16", 2}, {"Uint16", 2}, {"Int32", 4}, {"Uint32", 4},
	{"Float16", 2}, {"Float32", 4}, {"Float64", 8}, {"BigInt64", 8}, {"BigUint64", 8},
}

// viewOutside is the RangeError of a DataView access past its bounds.
const viewOutside = "Offset is outside the bounds of the DataView"

// setupDataView registers DataView with its getters and its get and set
// methods, in psychoscript's order.
func setupDataView(m *vm.VM) {
	proto := m.Realm.BytesProtos[ElemDataView.Code()]
	m.BorrowArgs(m.Ctor("DataView", 1, dataViewCtor, proto, vm.Undef()))
	setupAccessors(m, proto, "DataView", "buffer", "byteLength", "byteOffset")
	for i, t := range viewTypes {
		data := vm.NumVal(float64(i))
		m.DefineHidden(proto, m.Atoms.Intern("get"+t.name), m.BorrowArgs(m.NativeFunction("get"+t.name, 1, dataViewGet, data)))
		m.DefineHidden(proto, m.Atoms.Intern("set"+t.name), m.BorrowArgs(m.NativeFunction("set"+t.name, 2, dataViewSet, data)))
	}
}

// dataViewThis returns the DataView receiver of method prefix+type and the
// method's type index.
func dataViewThis(m *vm.VM, this vm.Value, callee vm.ID, prefix string) (Bytes, int, error) {
	ty := int(m.CalleeData(callee).Num) % len(viewTypes)
	b, ok := AsBytes(m, this)
	if !ok || b.Elem != ElemDataView {
		return Bytes{}, ty, m.ThrowIncompatible("DataView.prototype."+prefix+viewTypes[ty].name, this)
	}
	return b, ty, nil
}

// viewInteger is ToIntegerOrInfinity of v after ToNumber.
func viewInteger(m *vm.VM, v vm.Value) (float64, error) {
	n, err := m.ToNumber(v)
	if err != nil || math.IsNaN(n) {
		return 0, err
	}
	return math.Trunc(n) + 0, nil
}

// viewStart converts index argument v and returns where an element of size
// bytes at it starts in b's storage, or the RangeError when it does not fit.
func viewStart(m *vm.VM, b Bytes, v vm.Value, size int) (int, error) {
	at, err := viewInteger(m, v)
	if err != nil {
		return 0, err
	}
	if at < 0 || at > 9007199254740991 || at+float64(size) > float64(b.Len) {
		return 0, m.ThrowRangeError(viewOutside)
	}
	return b.Start + int(at), nil
}

// dataViewGet is DataView.prototype.get<Type>(byteOffset, littleEndian).
func dataViewGet(m *vm.VM, this vm.Value, args []vm.Value, callee vm.ID) (vm.Value, error) {
	// Copy borrowed arguments before viewStart may invoke JavaScript.
	a0, a1 := vm.Arg(args, 0), vm.Arg(args, 1)
	b, ty, err := dataViewThis(m, this, callee, "get")
	if err != nil {
		return vm.Undef(), err
	}
	size := viewTypes[ty].size
	start, err := viewStart(m, b, a0, size)
	if err != nil {
		return vm.Undef(), err
	}

	// Copy the bytes out little-endian first.
	var raw [8]byte
	copy(raw[:size], Storage(m, b.Store)[start:start+size])
	if !m.Truthy(a1) {
		reverse(raw[:size])
	}
	return viewDecode(m, ty, raw), nil
}

// viewDecode decodes little-endian raw as DataView type ty.
func viewDecode(m *vm.VM, ty int, raw [8]byte) vm.Value {
	switch ty {
	case 0:
		return vm.NumVal(float64(int8(raw[0])))
	case 1:
		return vm.NumVal(float64(raw[0]))
	case 2:
		return vm.NumVal(float64(int16(binary.LittleEndian.Uint16(raw[:]))))
	case 3:
		return vm.NumVal(float64(binary.LittleEndian.Uint16(raw[:])))
	case 4:
		return vm.NumVal(float64(int32(binary.LittleEndian.Uint32(raw[:]))))
	case 5:
		return vm.NumVal(float64(binary.LittleEndian.Uint32(raw[:])))
	case 6:
		return vm.NumVal(vm.Float16ToFloat64(binary.LittleEndian.Uint16(raw[:])))
	case 7:
		return vm.NumVal(float64(math.Float32frombits(binary.LittleEndian.Uint32(raw[:]))))
	case 8:
		return vm.NumVal(math.Float64frombits(binary.LittleEndian.Uint64(raw[:])))
	case 9:
		return m.BigVal(vm.BigSmall(int64(binary.LittleEndian.Uint64(raw[:]))))
	default:
		return m.BigVal(vm.BigUnsigned(binary.LittleEndian.Uint64(raw[:])))
	}
}

// viewElems are the element kinds whose codec encodes each numeric DataView
// type, by type index.
var viewElems = [...]Elem{ElemI8, ElemU8, ElemI16, ElemU16, ElemI32, ElemU32, ElemF16, ElemF32, ElemF64}

// dataViewSet is DataView.prototype.set<Type>(byteOffset, value,
// littleEndian). The index and then the value convert before the bounds
// check.
func dataViewSet(m *vm.VM, this vm.Value, args []vm.Value, callee vm.ID) (vm.Value, error) {
	// Copy borrowed arguments before conversions may invoke JavaScript.
	a0, a1, a2 := vm.Arg(args, 0), vm.Arg(args, 1), vm.Arg(args, 2)
	b, ty, err := dataViewThis(m, this, callee, "set")
	if err != nil {
		return vm.Undef(), err
	}
	at, err := viewInteger(m, a0)
	if err != nil {
		return vm.Undef(), err
	}
	if at < 0 || at > 9007199254740991 {
		return vm.Undef(), m.ThrowRangeError(viewOutside)
	}
	raw, err := viewEncode(m, ty, a1)
	if err != nil {
		return vm.Undef(), err
	}

	// Store the bytes, big-endian unless littleEndian is truthy.
	size := viewTypes[ty].size
	if at+float64(size) > float64(b.Len) {
		return vm.Undef(), m.ThrowRangeError(viewOutside)
	}
	if !m.Truthy(a2) {
		reverse(raw[:size])
	}
	start := b.Start + int(at)
	copy(Storage(m, b.Store)[start:start+size], raw[:size])
	return vm.Undef(), nil
}

// viewEncode converts v to DataView type ty as little-endian bytes: after
// ToPrimitive, a BigInt type takes BigInt's own conversion and any other
// ToNumber, as psychoscript's view_set does.
func viewEncode(m *vm.VM, ty int, v vm.Value) ([8]byte, error) {
	// Convert to a primitive, which may call the program's valueOf.
	var raw [8]byte
	prim, err := m.ToPrimitive(v, vm.HintNumber)
	if err != nil {
		return raw, err
	}

	// A BigInt type takes BigInt's conversion; any other takes ToNumber.
	if ty >= 9 {
		n, err := bigint.BigIntOf(m, prim)
		if err != nil {
			return raw, err
		}
		return BigBytes(m, n), nil
	}
	n, err := m.ToNumber(prim)
	if err != nil {
		return raw, err
	}
	viewElems[ty].Write(n, raw[:])
	return raw, nil
}

// reverse reverses b in place.
func reverse(b []byte) {
	for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
		b[i], b[j] = b[j], b[i]
	}
}
