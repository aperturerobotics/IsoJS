package vm

import "strconv"

// A typed array's elements are integer-indexed own properties, as in
// psychoscript's ops.rs get_elem and set_elem and accessors.rs own_slot: an
// index below the view's length names a writable, enumerable, configurable
// element; any other index reads undefined without consulting the prototype
// chain, and a write to it converts the value and stores nothing. Keys that
// are not array indices are ordinary properties of the view.
//
// The element codec (widths, wrapping, float16 and BigInt conversion) belongs
// to the bytes built-in, which sets TypedGet and TypedSet at install. Uint8
// views, which Node Buffers share, are read and written here directly.

// The element codes of the views that have no elements.
const (
	// BytesElemArrayBuffer is the element code of an ArrayBuffer.
	BytesElemArrayBuffer uint8 = 6
	// BytesElemDataView is the element code of a DataView.
	BytesElemDataView uint8 = 7
)

// HasElements reports whether b is a typed array view rather than an
// ArrayBuffer or a DataView.
func (b *BytesView) HasElements() bool {
	return b.Elem != BytesElemArrayBuffer && b.Elem != BytesElemDataView
}

// typedView returns obj's typed array view, or nil when obj is not a typed
// array.
func typedView(obj *Obj) *BytesView {
	if obj.Kind != ObjBytes || obj.Bytes() == nil || obj.Bytes().Store == NoID || !obj.Bytes().HasElements() {
		return nil
	}
	return obj.Bytes()
}

// iterView returns obj's view when an exotic iterator can step it: a typed
// array, or a DataView, which the %TypedArray% iterator methods accept as a
// receiver. An ArrayBuffer has no iterator.
func iterView(obj *Obj) *BytesView {
	if obj.Kind != ObjBytes || obj.Bytes() == nil || obj.Bytes().Store == NoID || obj.Bytes().Elem == BytesElemArrayBuffer {
		return nil
	}
	return obj.Bytes()
}

// typedIndex reports the element index key names, if key is an array index.
func (v *Vm) typedIndex(key Atom) (int, bool) {
	if IsSymbolAtom(key) {
		return 0, false
	}
	return arrayIndex(v.Atoms.Text(key))
}

// typedGet reads element idx of typed array id with view b; an index at or
// past the length reads undefined.
func (v *Vm) typedGet(id Id, b *BytesView, idx int) Value {
	if idx < 0 || idx >= b.Len {
		return UndefValue()
	}
	if b.Elem == BytesElemUint8 {
		buf := v.Heap.Get(b.Store).Storage()
		if pos := b.Start + idx; pos < len(buf) {
			return NumValue(float64(buf[pos]))
		}
		return UndefValue()
	}
	if v.TypedGet == nil {
		return UndefValue()
	}
	return v.TypedGet(v, id, idx)
}

// typedSet converts val to b's element type and writes it at idx. The
// conversion runs, and may throw, even when idx is out of range and nothing
// is written.
func (v *Vm) typedSet(id Id, b *BytesView, idx int, val Value) *Value {
	// A number written to a Uint8 view wraps modulo 256 here.
	if b.Elem == BytesElemUint8 && val.Kind == KindNum {
		buf := v.Heap.Get(b.Store).Storage()
		if pos := b.Start + idx; idx >= 0 && idx < b.Len && pos < len(buf) {
			buf[pos] = ToU8(val.Num)
		}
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
