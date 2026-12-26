package vm

import (
	"strconv"
	"strings"
)

// A typed array's elements are integer-indexed own properties, as in
// psychoscript's ops.rs get_elem and set_elem and accessors.rs own_slot: an
// index below the view's length names a writable, enumerable, configurable
// element; any other index reads undefined without consulting the prototype
// chain, and a write to it converts the value and stores nothing. Keys that
// are not array indices are ordinary properties of the view.
//
// Numeric elements are read and written here through the element codec in
// typed-codec.go. BigInt elements, which allocate and convert through
// BigInt, and values that are not numbers go through the bytes built-in's
// TypedGet and TypedSet, which it sets at install.

// HasElements reports whether b is a typed array view rather than an
// ArrayBuffer or a DataView.
func (b *BytesView) HasElements() bool {
	return b.Elem != BytesElemArrayBuffer && b.Elem != BytesElemDataView
}

// typedView returns obj's typed array view, or nil when obj is not a typed
// array.
func typedView(obj *Obj) *BytesView {
	// Assert the payload once; the element reads and writes call this on
	// every access.
	if obj.Kind != ObjBytes {
		return nil
	}
	b, _ := obj.Payload.(*BytesView)
	if b == nil || b.Store == NoID || !b.HasElements() {
		return nil
	}
	return b
}

// iterView returns obj's view when an exotic iterator can step it: a typed
// array, or a DataView, which the %TypedArray% iterator methods accept as a
// receiver. An ArrayBuffer has no iterator.
func iterView(obj *Obj) *BytesView {
	// Assert the payload once, as typedView does.
	if obj.Kind != ObjBytes {
		return nil
	}
	b, _ := obj.Payload.(*BytesView)
	if b == nil || b.Store == NoID || b.Elem == BytesElemArrayBuffer {
		return nil
	}
	return b
}

// typedIndex reports the element index key names, if key is an array index.
func (v *Vm) typedIndex(key Atom) (int, bool) {
	if IsSymbolAtom(key) {
		return 0, false
	}
	return v.Atoms.AtomIndex(key)
}

// typedGet reads element idx of typed array id with view b; an index at or
// past the length, or past the end of the storage, reads undefined.
func (v *Vm) typedGet(id Id, b *BytesView, idx int) Value {
	// A numeric element decodes through typedNum; a BigInt element
	// allocates through the bytes built-in.
	if b.Elem < BytesElemBigInt64 {
		if n, ok := v.typedNum(b, idx); ok {
			return NumValue(n)
		}
		return UndefValue()
	}
	if v.TypedGet == nil || idx < 0 || idx >= b.Len {
		return UndefValue()
	}
	return v.TypedGet(v, id, idx)
}

// typedNum decodes element idx of the numeric view b, whose Elem is below
// BytesElemBigInt64, and reports false for an index at or past the length
// or past the end of the storage. It returns the number in a register: a
// Value result returns in memory, where the caller's 16 byte copy of it
// stalled on the narrow stores that built it (about a tenth of zq_typed).
func (v *Vm) typedNum(b *BytesView, idx int) (float64, bool) {
	// A Uint8 view, the common case Node Buffers share, skips the width
	// switch.
	if idx < 0 || idx >= b.Len {
		return 0, false
	}
	buf := b.storage(&v.Heap)
	if b.Elem == BytesElemUint8 {
		if pos := b.Start + idx; pos < len(buf) {
			return float64(buf[pos]), true
		}
		return 0, false
	}
	size := ElemSize(b.Elem)
	if pos := b.Start + idx*size; pos+size <= len(buf) {
		return ReadElem(b.Elem, buf[pos:]), true
	}
	return 0, false
}

// typedElemLeaf replaces the typed array in o with its element at index
// key, as typedGet reads it, and reports true when key is an in range
// integer index and the element is a number; any other object, a BigInt
// element, which allocates, and any other key report false for
// execGetElem to decide. Like keyLeaf it is a small leaf the hot loop calls
// with no program code run. It decodes the element itself rather than
// through typedNum, which is too large to inline, so a Uint8 element reads
// with no further call and any other with only ReadElem.
//
//go:noinline
func (v *Vm) typedElemLeaf(o *Value, key float64) bool {
	// Only a numeric view at an in range integer index answers.
	b := typedView(v.Heap.Get(o.Obj()))
	if b == nil || b.Elem >= BytesElemBigInt64 {
		return false
	}
	idx, ok := FastIndex(key)
	if !ok || idx >= b.Len {
		return false
	}

	// A Uint8 view, the common case Node Buffers share, skips the width
	// switch; an element past the end of the storage does not answer.
	buf := b.storage(&v.Heap)
	if b.Elem == BytesElemUint8 {
		pos := b.Start + idx
		if pos >= len(buf) {
			return false
		}
		*o = NumValue(float64(buf[pos]))
		return true
	}
	size := ElemSize(b.Elem)
	pos := b.Start + idx*size
	if pos+size > len(buf) {
		return false
	}
	*o = NumValue(ReadElem(b.Elem, buf[pos:]))
	return true
}

// typedPut writes the number n over the in range element key of the typed
// array obj, as typedSet writes it, and reports true; any other object, a
// BigInt view or another key report false for execSetElem to decide. A
// number converts without running program code. elemWriteLeaf calls it for
// every number written to an object that is not an unrestricted array. It
// encodes the element itself rather than through typedPutNum, which is too
// large to inline.
//
//go:noinline
func (v *Vm) typedPut(obj *Obj, key float64, n float64) bool {
	// Only a numeric view at an in range integer index.
	b := typedView(obj)
	if b == nil || b.Elem >= BytesElemBigInt64 {
		return false
	}
	idx, ok := FastIndex(key)
	if !ok || idx >= b.Len {
		return false
	}

	// A Uint8 view, the common case Node Buffers share, skips the width
	// switch; an element past the end of the storage writes nothing.
	buf := b.storage(&v.Heap)
	if b.Elem == BytesElemUint8 {
		if pos := b.Start + idx; pos < len(buf) {
			buf[pos] = ToU8(n)
		}
		return true
	}
	size := ElemSize(b.Elem)
	if pos := b.Start + idx*size; pos+size <= len(buf) {
		WriteElem(b.Elem, n, buf[pos:])
	}
	return true
}

// typedSet converts val to b's element type and writes it at idx. The
// conversion runs, and may throw, even when idx is out of range and nothing
// is written.
func (v *Vm) typedSet(id Id, b *BytesView, idx int, val Value) *Value {
	// A number written to a numeric view encodes in place.
	if b.Elem < BytesElemBigInt64 && val.Kind == KindNum {
		v.typedPutNum(b, idx, val.Num)
		return nil
	}

	// Every other write goes through the bytes built-in's codec, which
	// converts without calling program code.
	if v.TypedSet == nil {
		return nil
	}
	if err := v.TypedSet(v, id, idx, val); err != nil {
		e := v.errToValue(err)
		return &e
	}
	return nil
}

// typedPutNum encodes n as element idx of the numeric view b, whose Elem is
// below BytesElemBigInt64; an index out of range, or past the end of the
// storage, writes nothing. It takes the number rather than a Value, which
// the register ABI passes in memory and the callee copies whole.
func (v *Vm) typedPutNum(b *BytesView, idx int, n float64) {
	// A Uint8 view, the common case Node Buffers share, skips the width
	// switch.
	if idx < 0 || idx >= b.Len {
		return
	}
	buf := b.storage(&v.Heap)
	if b.Elem == BytesElemUint8 {
		if pos := b.Start + idx; pos < len(buf) {
			buf[pos] = ToU8(n)
		}
		return
	}
	size := ElemSize(b.Elem)
	if pos := b.Start + idx*size; pos+size <= len(buf) {
		WriteElem(b.Elem, n, buf[pos:])
	}
}

// canonicalNumeric reports whether key is a canonical numeric string, such
// as "-1", "1.5" or "-0", as psychoscript's bytes.rs set_prop tests it.
func (v *Vm) canonicalNumeric(key Atom) bool {
	// A symbol is never numeric; "-0" is the one key that does not round
	// trip through a number.
	if IsSymbolAtom(key) {
		return false
	}
	text := v.Atoms.Text(key)
	if text == "-0" {
		return true
	}

	// Skip the parse, and the error it allocates, for a key that starts as no
	// canonical number does, as most property names do.
	if text == "" || strings.IndexByte("-0123456789IN", text[0]) < 0 {
		return false
	}

	// Any other key is canonical when its number prints back as the key.
	n, err := strconv.ParseFloat(text, 64)
	return err == nil && formatJSNumber(n) == text
}

// defineTypedElement applies descriptor d to element idx of typed array id,
// as psychoscript's define_byte does: an element is always a writable,
// enumerable, configurable data property, so only its value may change.
func (v *Vm) defineTypedElement(id Id, b *BytesView, idx int, key Atom, d *Descriptor) error {
	// Refuse an accessor, an element past the end, and any attribute the
	// element does not have.
	if d.IsAccessor() {
		return v.ThrowTypeError("Accessor properties are not supported on array elements; store the value or use a plain object.")
	}
	if idx >= b.Len {
		return v.ThrowTypeError("Cannot redefine property: " + v.Atoms.Text(key))
	}
	if d.clearsAttribute() {
		return v.ThrowTypeError("Array elements share their attributes; only writable, enumerable and configurable equal to the array's are supported.")
	}

	// Store a given value through the element codec.
	if !d.HasValue || v.TypedSet == nil {
		return nil
	}
	return v.TypedSet(v, id, idx, d.Value)
}

// clearsAttribute reports whether d sets writable, enumerable or
// configurable to false.
func (d *Descriptor) clearsAttribute() bool {
	switch {
	case d.HasWritable && !d.Writable:
		return true
	case d.HasEnumerable && !d.Enumerable:
		return true
	default:
		return d.HasConfigurable && !d.Configurable
	}
}
