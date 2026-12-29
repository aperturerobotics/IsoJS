package bytes

import (
	"math"
	"slices"
	"strconv"

	"github.com/aperturerobotics/isojs/vm"
)

// This file ports the ArrayBuffer, DataView and typed array constructors and
// the source collection of psychoscript's typed.rs and bytes.rs. Lengths and
// offsets convert with BuiltinInteger except the DataView's, which call the
// program's valueOf as psychoscript's view_number does.

// requiresNew throws psychoscript's TypeError for a constructor called
// without new.
func requiresNew(m *vm.VM, this vm.Value, name string) error {
	if this.Kind == vm.KindUninit {
		return nil
	}
	return m.ThrowTypeError("Constructor " + name + " requires 'new'.")
}

// toIndex is psychoscript's to_index: undefined is 0, fractions truncate,
// and a negative result reports false.
func toIndex(m *vm.VM, v vm.Value) (float64, bool, error) {
	if v.Kind == vm.KindUndef {
		return 0, true, nil
	}
	n, err := builtinInteger(m, v)
	return n, n >= 0, err
}

// builtinInteger is ToIntegerOrInfinity over BuiltinNumber.
func builtinInteger(m *vm.VM, v vm.Value) (float64, error) {
	n, err := BuiltinNumber(m, v)
	if err != nil || math.IsNaN(n) {
		return 0, err
	}
	return math.Trunc(n) + 0, nil
}

// valueText is v's text for a RangeError message; v is a primitive or an
// object already converted without program code.
func valueText(m *vm.VM, v vm.Value) (string, error) {
	if v.Kind == vm.KindObj {
		return BuiltinString(m, v)
	}
	return m.ToString(v)
}

// arrayBufferCtor is new ArrayBuffer(length).
func arrayBufferCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Require new and a non-negative length within the array limit.
	if err := requiresNew(m, this, "ArrayBuffer"); err != nil {
		return vm.Undef(), err
	}
	n, ok, err := toIndex(m, vm.Arg(args, 0))
	if err != nil {
		return vm.Undef(), err
	}
	if !ok || n > float64(m.MaxArrayLength())*8 {
		return vm.Undef(), m.ThrowRangeError("Invalid array buffer length")
	}
	if err := m.AdmitHeap(int(n), false); err != nil {
		return vm.Undef(), err
	}
	return NewTyped(m, make([]byte, int(n)), ElemArrayBuffer), nil
}

// dataViewCtor is new DataView(buffer, byteOffset, byteLength). Both numbers
// convert before either is checked.
func dataViewCtor(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Copy borrowed arguments before viewInteger may invoke JavaScript.
	a0, a1, a2 := vm.Arg(args, 0), vm.Arg(args, 1), vm.Arg(args, 2)
	if err := requiresNew(m, this, "DataView"); err != nil {
		return vm.Undef(), err
	}
	ab, ok := AsBytes(m, a0)
	if !ok || ab.Elem != ElemArrayBuffer {
		return vm.Undef(), m.ThrowTypeError("First argument to DataView constructor must be an ArrayBuffer")
	}

	// The offset must lie within the buffer.
	offset, err := viewInteger(m, a1)
	if err != nil {
		return vm.Undef(), err
	}
	available := float64(ab.Len)
	if offset < 0 || offset > available {
		return vm.Undef(), m.ThrowRangeError("Start offset " + vm.FormatNumber(offset) + " is outside the bounds of the buffer")
	}

	// The length defaults to the rest of the buffer and must fit in it.
	raw, err := viewInteger(m, a2)
	if err != nil {
		return vm.Undef(), err
	}
	length := available - offset
	if a2.Kind != vm.KindUndef {
		length = raw
	}
	if length < 0 || offset+length > available {
		return vm.Undef(), m.ThrowRangeError("Invalid DataView length " + vm.FormatNumber(length))
	}
	return ViewValue(m, Bytes{Store: ab.Store, Start: int(offset), Len: int(length), Elem: ElemDataView}), nil
}

// typedArrayCtor is new <elem>Array(source, byteOffset, length): a view of
// an ArrayBuffer, a copy of an object's values, or a zeroed array of a
// primitive length.
//
//go:noinline
func typedArrayCtor(elem Elem) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		// Require new, then dispatch on the source.
		name := elem.Name()
		if err := requiresNew(m, this, name); err != nil {
			return vm.Undef(), err
		}
		source, a1, a2 := vm.Arg(args, 0), vm.Arg(args, 1), vm.Arg(args, 2)
		if ab, ok := AsBytes(m, source); ok && ab.Elem == ElemArrayBuffer {
			return fromBuffer(m, elem, ab, a1, a2)
		}
		if raw, ok := rawElements(m, source, elem); ok {
			return NewTyped(m, slices.Clone(raw), elem), nil
		}
		if source.Kind == vm.KindObj {
			if elem == ElemU8 {
				if out, ok, err := fastUint8FromDenseArray(m, source.Obj()); ok {
					return out, err
				}
			}
			var buf [64]vm.Value
			items, prelude, err := collectSource(m, source, "new "+name+"(...)", elem, false, false, buf[:0])
			if err != nil {
				return vm.Undef(), err
			}
			endCollect(m, prelude)
			return newFromValues(m, elem, items)
		}

		// A primitive is a length.
		n, err := typedLength(m, source)
		if err != nil {
			return vm.Undef(), err
		}
		if n > math.MaxInt/elem.Size() {
			return vm.Undef(), m.ThrowRangeError("Invalid typed array length")
		}
		if err := m.AdmitHeap(n*elem.Size(), false); err != nil {
			return vm.Undef(), err
		}
		return NewTyped(m, m.AllocBytes(n*elem.Size()), elem), nil
	}
}

// typedLength is psychoscript's typed_length: a primitive length as ToIndex
// reads it, where fractions truncate and NaN is 0.
func typedLength(m *vm.VM, source vm.Value) (int, error) {
	// Undefined is 0; anything else converts without program code.
	n := 0.0
	if source.Kind != vm.KindUndef {
		var err error
		if n, err = builtinInteger(m, source); err != nil {
			return 0, err
		}
	}
	if math.IsInf(n, 0) || n < 0 {
		s, err := m.ToString(source)
		if err != nil {
			return 0, err
		}
		return 0, m.ThrowRangeError("Invalid typed array length: " + s)
	}
	if n > float64(m.MaxArrayLength()) {
		return 0, m.ThrowRangeError("Invalid array length")
	}
	return int(n), nil
}

// fromBuffer is psychoscript's from_buffer: a view of elem over ArrayBuffer
// ab from byte offset for length elements, by default the rest of it.
func fromBuffer(m *vm.VM, elem Elem, ab Bytes, offset, length vm.Value) (vm.Value, error) {
	// The offset must be a non-negative multiple of the element size.
	name, size, total := elem.Name(), elem.Size(), ab.Len
	start, ok, err := toIndex(m, offset)
	if err != nil {
		return vm.Undef(), err
	}
	if !ok {
		s, err := valueText(m, offset)
		if err != nil {
			return vm.Undef(), err
		}
		return vm.Undef(), m.ThrowRangeError("Start offset " + s + " is outside the bounds of the buffer")
	}
	if math.Mod(start, float64(size)) != 0 {
		return vm.Undef(), m.ThrowRangeError("start offset of " + name + " should be a multiple of " + strconv.Itoa(size))
	}

	// Without a length the view takes the rest of a whole-element buffer.
	if length.Kind == vm.KindUndef {
		if total%size != 0 {
			return vm.Undef(), m.ThrowRangeError("byte length of " + name + " should be a multiple of " + strconv.Itoa(size))
		}
		if start > float64(total) {
			return vm.Undef(), m.ThrowRangeError("Start offset " + vm.FormatNumber(start) + " is outside the bounds of the buffer")
		}
		return ViewValue(m, Bytes{Store: ab.Store, Start: int(start), Len: (total - int(start)) / size, Elem: elem}), nil
	}

	// A given length must fit after the offset.
	n, ok, err := toIndex(m, length)
	if err != nil {
		return vm.Undef(), err
	}
	if !ok || start+n*float64(size) > float64(total) {
		s, err := valueText(m, length)
		if err != nil {
			return vm.Undef(), err
		}
		return vm.Undef(), m.ThrowRangeError("Invalid typed array length: " + s)
	}
	return ViewValue(m, Bytes{Store: ab.Store, Start: int(start), Len: int(n), Elem: elem}), nil
}

// fastUint8FromDenseArray constructs a Uint8Array directly from an unmodified
// plain dense Array whose elements are all numbers, paying the same collectBytes
// fuel while skipping iterator dispatch and per-element view lookups.
func fastUint8FromDenseArray(m *vm.VM, id vm.ID) (vm.Value, bool, error) {
	// Require untouched array iteration and a dense plain array of numbers.
	if !m.ArraysWalked() {
		return vm.Undef(), false, nil
	}
	o := m.Heap.Get(id)
	if o.Kind != vm.ObjArray || o.Flags&vm.FlagSparse != 0 || o.Proto != m.Realm.ArrayProto || len(o.Props.List) != 0 {
		return vm.Undef(), false, nil
	}
	items := o.Items
	for i := range items {
		if items[i].Kind != vm.KindNum {
			return vm.Undef(), false, nil
		}
	}

	// Charge collectBytes fuel and copy bytes directly into a slab-backed slice.
	m.Fuel(vm.FnFuel + vm.NativeFuel)
	m.FuelSteps(len(items))
	endCollect(m, true)
	data := m.AllocBytes(len(items))
	for i := range items {
		x := items[i].Num
		if x >= 0 && x <= 255 && float64(uint8(x)) == x {
			data[i] = uint8(x)
		} else {
			data[i] = vm.ToU8(x)
		}
	}
	return NewTyped(m, data, ElemU8), true, nil
}

// newFromValues is a new elem typed array holding items converted.
func newFromValues(m *vm.VM, elem Elem, items []vm.Value) (vm.Value, error) {
	size := elem.Size()
	data := make([]byte, len(items)*size)
	for i, item := range items {
		raw, err := ElementBytes(m, elem, item)
		if err != nil {
			return vm.Undef(), err
		}
		copy(data[i*size:i*size+size], raw[:size])
	}
	return NewTyped(m, data, elem), nil
}

// rawElements returns the bytes of source, a typed array of elem's own kind,
// for a copy that needs no element converted: one memory move in place of two
// conversions and a Value per element. Converting such an element gives back
// its bytes and spends no fuel. It leaves floats to collectSource, whose
// conversions may rewrite a NaN's payload.
func rawElements(m *vm.VM, source vm.Value, elem Elem) ([]byte, bool) {
	tb, ok := AsTyped(m, source)
	if !ok || tb.Elem != elem || elem == ElemF16 || elem == ElemF32 || elem == ElemF64 {
		return nil, false
	}
	return tb.Data(m), true
}

// collectSource is the values source describes for a typed array of elem,
// as psychoscript's collect reads them: a typed array's elements, an
// iterable's values, or an array-like's indices up to its length. Without a
// mapper, a typed array source must agree with elem on being BigInt and is
// read directly; every other source goes through the reference's prelude
// collectBytes, reported by prelude, whose end the caller spends with
// endCollect.
//
// collectBytes spends a unit to enter, or a native call and a unit when a
// native hands on to it (native), then fifty. An array-like's values are
// read first, then cost fifty for its length and a back-edge each; an
// iterable costs its open and a back-edge per value.
func collectSource(m *vm.VM, source vm.Value, name string, elem Elem, mapped, native bool, buf []vm.Value) (items []vm.Value, prelude bool, err error) {
	// A typed array gives its elements.
	if tb, ok := AsTyped(m, source); ok && !mapped {
		if tb.Elem.IsBig() != elem.IsBig() {
			return nil, false, m.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
		}
		items := make([]vm.Value, tb.Len)
		for i := range items {
			items[i], _ = tb.Value(m, i)
		}
		return items, false, nil
	}

	// An array-like's values are read before collectBytes starts.
	nullish := source.IsNullish() || source.Kind == vm.KindUninit
	like := !nullish && !m.IsIterable(source)
	if like {
		if items, err = arrayLikeValues(m, source); err != nil {
			return nil, false, err
		}
	}

	// Enter collectBytes; nullish is refused.
	if native {
		m.Fuel(vm.NativeFuel)
	}
	m.Fuel(vm.FnFuel + vm.NativeFuel)
	if nullish {
		return nil, false, m.ThrowTypeError(name + " expects a Uint8Array, an array, an iterable, or an array-like of numbers, received " + m.DescribeValue(source) + ".")
	}
	if like {
		m.Fuel(vm.NativeFuel)
		m.FuelSteps(len(items))
		return items, true, nil
	}

	// An iterable is drained, a back-edge after each value.
	if hint := m.SizeHint(source); hint <= cap(buf) {
		items = buf[:0]
	} else {
		items = make([]vm.Value, 0, hint)
	}
	err = m.EachIterable(source, func(x vm.Value) error {
		items = append(items, x)
		m.FuelStep()
		return nil
	})
	return items, true, err
}

// arrayLikeValues is an array-like's length, then each index in order; a
// primitive that is not iterable has none.
func arrayLikeValues(m *vm.VM, source vm.Value) ([]vm.Value, error) {
	// Read the length, without program code, capped like arrays.
	if source.Kind != vm.KindObj {
		return nil, nil
	}
	lenVal, err := m.Get(source.Obj(), m.Names.Length)
	if err != nil {
		return nil, err
	}
	n, err := builtinInteger(m, lenVal)
	if err != nil {
		return nil, err
	}
	n = max(n, 0)
	if n > float64(m.MaxArrayLength()) {
		return nil, m.ThrowRangeError("Invalid array length")
	}

	// Read each index; a getter may throw.
	items := make([]vm.Value, int(n))
	for i := range items {
		if items[i], err = m.Get(source.Obj(), m.Atoms.Intern(strconv.Itoa(i))); err != nil {
			return nil, err
		}
	}
	return items, nil
}

// mapCollected calls collectBytes's mapper on each collected value and its
// index as bytecode calls it, with a back-edge after each, replacing the
// values in place.
func mapCollected(m *vm.VM, items []vm.Value, mapFn, thisArg vm.Value) error {
	run := m.PrepareCallback(mapFn)
	defer run.Release()
	for i, item := range items {
		a := [2]vm.Value{item, vm.NumVal(float64(i))}
		v, err := run.Invoke(thisArg, a[:])
		if err != nil {
			return err
		}
		items[i] = v
		m.FuelStep()
	}
	return nil
}

// endCollect is the end of collectBytes, before its values convert: fifty,
// and the built-in ends as bytecode.
func endCollect(m *vm.VM, prelude bool) {
	if prelude {
		m.Fuel(vm.NativeFuel)
		m.BytecodeBuiltin()
	}
}
