package bytes

import (
	"math"
	"slices"

	"github.com/aperturerobotics/isojs/vm"
)

// typedFrom is kind elem's own from. It makes that kind whatever its receiver
// is, as psychoscript's does; %TypedArray%.from runs it only on the kind's own
// constructor.
//
//go:noinline
func typedFrom(elem Elem) vm.HostFn {
	return func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		// A mapFn must be a callback, checked before the source is read.
		src := vm.Arg(args, 0)
		mapFn := vm.Arg(args, 1)
		thisArg := vm.Arg(args, 2)
		hasMap := mapFn.Kind != vm.KindUndef
		if hasMap {
			if err := m.RequireCallback(mapFn, elem.Name()+".from"); err != nil {
				return vm.Undef(), err
			}
		}

		// Copy a typed array of the same kind that no mapper reads.
		if raw, ok := rawElements(m, src, elem); ok && !hasMap {
			return NewTyped(m, slices.Clone(raw), elem), nil
		}

		// Collect the source items and map them, then convert each into a
		// new typed array.
		var buf [64]vm.Value
		items, prelude, err := collectSource(m, src, elem.Name()+".from", elem, hasMap, true, buf[:0])
		if err != nil {
			return vm.Undef(), err
		}
		if hasMap {
			if err := mapCollected(m, items, mapFn, thisArg); err != nil {
				return vm.Undef(), err
			}
		}
		endCollect(m, prelude)
		return newFromValues(m, elem, items)
	}
}

// typedOf is kind elem's own of, which treats its receiver as typedFrom does.
//
//go:noinline
func typedOf(elem Elem) vm.HostFn {
	return func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		out := NewTyped(m, make([]byte, len(args)*elem.Size()), elem)
		b := BytesRef(m, out.Obj())
		for i, item := range args {
			if err := b.SetValue(m, i, item); err != nil {
				return vm.Undef(), err
			}
		}
		return out, nil
	}
}

func typedAt(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Require a typed array receiver and convert the index.
	b, _, err := receiver(m, e, this, "at", anyView)
	if err != nil {
		return vm.Undef(), err
	}

	// The index converts without calling program code, as builtin_integer.
	n, err := BuiltinNumber(m, vm.Arg(args, 0))
	if err != nil {
		return vm.Undef(), err
	}

	// Truncate the index, wrap a negative index from the end, and return undefined
	// outside the array. The range check runs in float64 so an infinite or huge
	// index is never converted to int.
	idx := vm.ToInteger(n)
	if idx < 0 {
		idx += float64(b.Len)
	}
	if idx < 0 || idx >= float64(b.Len) {
		return vm.Undef(), nil
	}
	v, _ := b.Value(m, int(idx))
	return v, nil
}

// typedSetFast is the FastFn for TypedArray.prototype.set when copying from a
// same-element integer typed array at an in-range non-negative integer offset.
//
//go:noinline
func typedSetFast(e Elem) vm.FastFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
		// Validate receiver and argument count.
		if len(args) == 0 || len(args) > 2 {
			return false
		}
		b, ok := AsBytes(m, this)
		if !ok || (e == ElemU8 && b.Elem != ElemU8) || (e != ElemU8 && b.Elem == ElemArrayBuffer) {
			return false
		}

		// Require a same-element typed array source and non-negative integer offset.
		src, ok := AsTyped(m, args[0])
		if !ok || src.Elem != b.Elem {
			return false
		}
		off := 0
		if len(args) == 2 && args[1].Kind != vm.KindUndef {
			if args[1].Kind != vm.KindNum {
				return false
			}
			o, ok := vm.FastIndex(args[1].Num)
			if !ok {
				return false
			}
			off = o
		}

		// Copy source bytes directly once bounds are verified.
		if src.Len > b.Len-off {
			return false
		}
		size := b.Elem.Size()
		copy(b.DataMut(m)[off*size:], src.Data(m))
		*out = vm.Undef()
		return true
	}
}

func typedSet(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Copy borrowed arguments before collectSource may invoke JavaScript.
	srcArg, offArg := vm.Arg(args, 0), vm.Arg(args, 1)
	b, _, err := receiver(m, e, this, "set", anyView)
	if err != nil {
		return vm.Undef(), err
	}

	// Check the offset converts, then collect and convert the source's
	// values, as psychoscript's t_set does, before reading the offset.
	if offArg.Kind != vm.KindUndef {
		if _, err := BuiltinNumber(m, offArg); err != nil {
			return vm.Undef(), err
		}
	}
	size := b.Elem.Size()
	src, raw := rawElements(m, srcArg, b.Elem)
	if !raw {
		var buf [64]vm.Value
		items, prelude, err := collectSource(m, srcArg, b.Elem.Name()+".set", b.Elem, false, true, buf[:0])
		if err != nil {
			return vm.Undef(), err
		}
		endCollect(m, prelude)
		src = make([]byte, 0, len(items)*size)
		for _, item := range items {
			el, err := ElementBytes(m, b.Elem, item)
			if err != nil {
				return vm.Undef(), err
			}
			src = append(src, el[:size]...)
		}
	}

	// The values must fit at the offset.
	offset := 0.0
	if o := offArg; o.Kind != vm.KindUndef {
		if offset, err = builtinInteger(m, o); err != nil {
			return vm.Undef(), err
		}
	}
	if offset < 0 || float64(len(src)/size)+offset > float64(b.Len) {
		return vm.Undef(), m.ThrowRangeError(b.Elem.Name() + ".set: the source does not fit at that offset.")
	}
	copy(b.DataMut(m)[int(offset)*size:], src)
	return vm.Undef(), nil
}

func reverseInPlace(m *vm.VM, b Bytes) {
	size := b.Elem.Size()
	d := b.DataMut(m)
	var tmp [8]byte
	for i, j := 0, b.Len-1; i < j; i, j = i+1, j-1 {
		copy(tmp[:size], d[i*size:i*size+size])
		copy(d[i*size:i*size+size], d[j*size:j*size+size])
		copy(d[j*size:j*size+size], tmp[:size])
	}
}

func typedReverse(m *vm.VM, e Elem, this vm.Value, _ []vm.Value) (vm.Value, error) {
	b, _, err := receiver(m, e, this, "reverse", anyView)
	if err != nil {
		return vm.Undef(), err
	}
	reverseInPlace(m, b)
	return this, nil
}

func typedToReversed(m *vm.VM, e Elem, this vm.Value, _ []vm.Value) (vm.Value, error) {
	// Require a typed array receiver, then reverse a copy of its bytes.
	b, _, err := receiver(m, e, this, "toReversed", elementView)
	if err != nil {
		return vm.Undef(), err
	}
	cp := make([]byte, b.ByteLen())
	copy(cp, b.Data(m))
	out := NewTyped(m, cp, b.Elem)
	reverseInPlace(m, BytesRef(m, out.Obj()))
	return out, nil
}

func compareNumeric(x, y float64) int {
	// Order two NaNs as equal, NaN after every number, and other numbers by value.
	xNaN, yNaN := math.IsNaN(x), math.IsNaN(y)
	if xNaN && yNaN {
		return 0
	}
	if xNaN {
		return 1
	}
	if yNaN {
		return -1
	}
	if x < y {
		return -1
	}
	if x > y {
		return 1
	}

	// Distinguish -0 < +0 per ECMAScript TypedArray sort order.
	if x == 0 && y == 0 {
		xn, yn := math.Signbit(x), math.Signbit(y)
		if xn && !yn {
			return -1
		}
		if !xn && yn {
			return 1
		}
	}
	return 0
}

// sortInPlace sorts b's elements by compareFn, or numerically when it is
// undefined; name labels a bad comparator's error, as "Uint8Array.sort".
func sortInPlace(m *vm.VM, b Bytes, compareFn vm.Value, name string) error {
	// Reject a comparator that is not a callback before reading elements.
	if compareFn.Kind != vm.KindUndef {
		if err := m.RequireCallback(compareFn, name); err != nil {
			return err
		}
	}

	// Read the elements; a comparator sorts them as the reference's
	// sort_with does, writing back only when every call returned.
	vals := make([]vm.Value, b.Len)
	for i := 0; i < b.Len; i++ {
		vals[i], _ = b.Value(m, i)
	}
	if compareFn.Kind != vm.KindUndef {
		if err := m.SortWith(vals, compareFn); err != nil {
			return err
		}
	} else {
		slices.SortStableFunc(vals, func(a, c vm.Value) int {
			if b.Elem.IsBig() {
				return m.BigOf(a).Int().Cmp(m.BigOf(c).Int())
			}
			return compareNumeric(a.Num, c.Num)
		})
	}

	// Write the sorted values back.
	for i, v := range vals {
		if err := b.SetValue(m, i, v); err != nil {
			return err
		}
	}
	return nil
}

func typedSort(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	b, label, err := receiver(m, e, this, "sort", elementView)
	if err != nil {
		return vm.Undef(), err
	}
	if err := sortInPlace(m, b, vm.Arg(args, 0), label+".sort"); err != nil {
		return vm.Undef(), err
	}
	return this, nil
}

func typedToSorted(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Require a typed array receiver, then sort a copy of its bytes.
	b, label, err := receiver(m, e, this, "toSorted", elementView)
	if err != nil {
		return vm.Undef(), err
	}
	cp := make([]byte, b.ByteLen())
	copy(cp, b.Data(m))
	out := NewTyped(m, cp, b.Elem)
	if err := sortInPlace(m, BytesRef(m, out.Obj()), vm.Arg(args, 0), label+".toSorted"); err != nil {
		return vm.Undef(), err
	}
	return out, nil
}

func typedWith(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Copy borrowed arguments before withIndex may invoke JavaScript.
	a0, value := vm.Arg(args, 0), vm.Arg(args, 1)
	b, _, err := receiver(m, e, this, "with", elementView)
	if err != nil {
		return vm.Undef(), err
	}

	// Read the index, then convert the new value.
	rel, err := withIndex(m, e, a0)
	if err != nil {
		return vm.Undef(), err
	}
	if e != ElemU8 && value.Kind == vm.KindObj {
		// The other kinds convert an object value through the program's
		// valueOf first, as psychoscript's typed.rs t_with does; Uint8Array's
		// own with, from bytes.rs, converts it without its methods.
		value, err = m.ToPrimitive(value, vm.HintNumber)
		if err != nil {
			return vm.Undef(), err
		}
	}
	raw, err := ElementBytes(m, b.Elem, value)
	if err != nil {
		return vm.Undef(), err
	}

	// Resolve the index, rejecting one out of range. The range check runs in
	// float64 so an infinite or huge index is never converted to int.
	if rel < 0 {
		rel += float64(b.Len)
	}
	if rel < 0 || rel >= float64(b.Len) {
		// Uint8Array's own with reports itself; the other typed arrays share
		// one message, as psychoscript's bytes.rs and typed.rs do.
		if e == ElemU8 {
			return vm.Undef(), m.ThrowRangeError("Uint8Array.with index is out of range.")
		}
		return vm.Undef(), m.ThrowRangeError("Invalid typed array index")
	}

	// Copy the bytes and replace the element.
	cp := make([]byte, b.ByteLen())
	copy(cp, b.Data(m))
	idx, size := int(vm.ToInteger(rel)), b.Elem.Size()
	copy(cp[idx*size:idx*size+size], raw[:size])
	return NewTyped(m, cp, b.Elem), nil
}

// withIndex is with's index before the length is added for a negative one.
// Uint8Array's own with, psychoscript's bytes.rs u_with, reads it without
// calling program code (an object is its builtin text) and truncates only
// after adding the length, so -0.5 names the last element. The other kinds,
// typed.rs t_with, call the program's valueOf and truncate first, so -0.5
// names the first. An undefined or NaN index is 0.
func withIndex(m *vm.VM, e Elem, v vm.Value) (float64, error) {
	// An absent index is 0.
	if v.Kind == vm.KindUndef {
		return 0, nil
	}

	// Convert by the kind's rule.
	if e != ElemU8 {
		n, err := m.ToNumber(v)
		return vm.ToInteger(n), err
	}
	n, err := BuiltinNumber(m, v)
	if n != n {
		n = 0
	}
	return n, err
}

func typedCopyWithin(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Require a typed array receiver, and resolve the destination, source, and end
	// indexes.
	b, _, err := receiver(m, e, this, "copyWithin", elementView)
	if err != nil {
		return vm.Undef(), err
	}

	// The kinds other than Uint8Array convert the three arguments through
	// the program once one is an object, as psychoscript's typed.rs
	// t_copy_within does with a conversion list; an undefined one stays
	// undefined, its default. Uint8Array's u_copy_within converts none.
	orig := [3]vm.Value{vm.Arg(args, 0), vm.Arg(args, 1), vm.Arg(args, 2)}
	list := []vm.Value{orig[0], orig[1], orig[2]}
	var c vm.Conversions
	if e != ElemU8 {
		if err := c.Convert(m, []vm.Hint{vm.HintNumber}, list, true); err != nil {
			return vm.Undef(), err
		}
		for i := range list {
			if orig[i].Kind == vm.KindUndef {
				list[i] = vm.Undef()
			}
		}
	}

	// Resolve the indexes without calling program code.
	to, err := RelIndex(m, list[0], b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	from, err := RelIndex(m, list[1], b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	final, err := RelIndex(m, list[2], b.Len, b.Len)
	if err != nil {
		return vm.Undef(), err
	}

	// Copy the overlapping range, limited to the room after the destination.
	count := min(final-from, b.Len-to)
	if count > 0 {
		size := b.Elem.Size()
		d := b.DataMut(m)
		copy(d[to*size:(to+count)*size], d[from*size:(from+count)*size])
	}
	c.Finish(m, nil)
	return this, nil
}

func sameElemValue(m *vm.VM, b Bytes, i int, target vm.Value, sameValueZero bool) bool {
	// Compare a BigInt element with a BigInt target by value, and any other
	// element with a number target, where NaN equals NaN only when sameValueZero
	// is set.
	if b.Elem.IsBig() {
		if target.Kind != vm.KindBigInt {
			return false
		}
		v, _ := b.Value(m, i)
		return m.BigOf(v).Int().Cmp(m.BigOf(target).Int()) == 0
	}
	if target.Kind != vm.KindNum {
		return false
	}
	cur := b.Num(m, i)
	if sameValueZero && math.IsNaN(cur) && math.IsNaN(target.Num) {
		return true
	}
	return cur == target.Num
}

func typedIndexOf(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Require a typed array receiver, return -1 for an empty one, and resolve the
	// start index, then return the first element equal to the target.
	b, _, err := receiver(m, e, this, "indexOf", anyView)
	if err != nil {
		return vm.Undef(), err
	}
	if b.Len == 0 {
		return vm.NumVal(-1), nil
	}
	target, fromArg := vm.Arg(args, 0), vm.Arg(args, 1)
	start, err := RelIndex(m, fromArg, b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	for i := start; i < b.Len; i++ {
		if sameElemValue(m, b, i, target, false) {
			return vm.NumVal(float64(i)), nil
		}
	}
	return vm.NumVal(-1), nil
}

func typedLastIndexOf(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Require a typed array receiver, return -1 for an empty one, and resolve the
	// start index, where a negative one counts from the end, then return the last
	// element equal to the target.
	b, _, err := receiver(m, e, this, "lastIndexOf", anyView)
	if err != nil {
		return vm.Undef(), err
	}
	if b.Len == 0 {
		return vm.NumVal(-1), nil
	}
	from := b.Len - 1
	if len(args) > 1 {
		// The start converts without calling program code, as builtin_integer.
		n, err := BuiltinNumber(m, args[1])
		if err != nil {
			return vm.Undef(), err
		}
		// Clamp in float64 so an infinite or huge index is never converted to int;
		// a start below -length leaves no element to search.
		idx := vm.ToInteger(n)
		if idx < 0 {
			from = int(max(float64(b.Len)+idx, -1))
		} else if idx < float64(from) {
			from = int(idx)
		}
	}
	target := vm.Arg(args, 0)
	for i := from; i >= 0; i-- {
		if sameElemValue(m, b, i, target, false) {
			return vm.NumVal(float64(i)), nil
		}
	}
	return vm.NumVal(-1), nil
}

func typedIncludes(m *vm.VM, e Elem, this vm.Value, args []vm.Value) (vm.Value, error) {
	// Require a typed array receiver, answer false for an empty one, and resolve
	// the start index, then report whether an element equals the target, treating
	// NaN as equal to itself.
	b, _, err := receiver(m, e, this, "includes", anyView)
	if err != nil {
		return vm.Undef(), err
	}
	if b.Len == 0 {
		return vm.BoolVal(false), nil
	}
	target, fromArg := vm.Arg(args, 0), vm.Arg(args, 1)
	start, err := RelIndex(m, fromArg, b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	for i := start; i < b.Len; i++ {
		if sameElemValue(m, b, i, target, true) {
			return vm.BoolVal(true), nil
		}
	}
	return vm.BoolVal(false), nil
}

func typedToString(m *vm.VM, e Elem, this vm.Value, _ []vm.Value) (vm.Value, error) {
	b, _, err := receiver(m, e, this, "toString", anyView)
	if err != nil {
		return vm.Undef(), err
	}
	return m.StrVal(JoinNums(m, b, ",")), nil
}

// typedIter is a typed array's keys, values or entries: the VM's live
// iterator over the view, as psychoscript's ExoticIter.
//
//go:noinline
func typedIter(e Elem, name string, kind vm.IterKind) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		// Check the receiver, then iterate it.
		if _, _, err := receiver(m, e, this, name, anyView); err != nil {
			return vm.Undef(), err
		}
		return m.NewExoticIter(this.Obj(), kind), nil
	}
}

// uint8Receiver checks the receiver of a Uint8Array only method.
func uint8Receiver(m *vm.VM, this vm.Value, name string) (Bytes, error) {
	b, _, err := receiver(m, ElemU8, this, name, anyView)
	return b, err
}

func readBase64Options(m *vm.VM, v vm.Value, name string, withPad bool) (url bool, pad bool, lastMode int, err error) {
	// Return the defaults when the options are undefined, and reject options that
	// are not an object, then read the alphabet.
	pad = true
	if v.Kind == vm.KindUndef {
		return false, true, 0, nil
	}
	if v.Kind != vm.KindObj {
		return false, false, 0, m.ThrowTypeError(name + " requires that options be an object.")
	}
	alphaVal := m.GetObj(v.Obj(), m.Atoms.Intern("alphabet"))
	if alphaVal.Kind != vm.KindUndef {
		if alphaVal.Kind != vm.KindStr {
			return false, false, 0, m.ThrowTypeError(name + " requires that alphabet be \"base64\" or \"base64url\".")
		}
		switch m.Text(alphaVal.Str()) {
		case "base64":
			url = false
		case "base64url":
			url = true
		default:
			return false, false, 0, m.ThrowTypeError(name + " requires that alphabet be \"base64\" or \"base64url\".")
		}
	}
	if withPad {
		omitVal := m.GetObj(v.Obj(), m.Atoms.Intern("omitPadding"))
		if omitVal.Kind != vm.KindUndef {
			pad = !m.Truthy(omitVal)
		}
		return url, pad, 0, nil
	}

	// Parse lastChunkHandling option for decoding methods.
	lastVal := m.GetObj(v.Obj(), m.Atoms.Intern("lastChunkHandling"))
	if lastVal.Kind != vm.KindUndef {
		if lastVal.Kind != vm.KindStr {
			return false, false, 0, m.ThrowTypeError(name + " requires that lastChunkHandling be \"loose\" or \"strict\" or \"stop-before-partial\".")
		}
		switch m.Text(lastVal.Str()) {
		case "loose":
			lastMode = 0
		case "strict":
			lastMode = 1
		case "stop-before-partial":
			lastMode = 2
		default:
			return false, false, 0, m.ThrowTypeError(name + " requires that lastChunkHandling be \"loose\" or \"strict\" or \"stop-before-partial\".")
		}
	}
	return url, true, lastMode, nil
}

func isASCIIWS(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\f' || r == '\r'
}

func decodeBase64Chunk(chunk []uint32, strict bool, out *[]byte) bool {
	switch len(chunk) {
	case 2:
		if strict && (chunk[1]&0x0F) != 0 {
			return false
		}
		*out = append(*out, byte((chunk[0]<<2)|(chunk[1]>>4)))
		return true
	case 3:
		if strict && (chunk[2]&0x03) != 0 {
			return false
		}
		*out = append(*out, byte((chunk[0]<<2)|(chunk[1]>>4)), byte(((chunk[1]&0x0F)<<4)|(chunk[2]>>2)))
		return true
	case 4:
		*out = append(*out,
			byte((chunk[0]<<2)|(chunk[1]>>4)),
			byte(((chunk[1]&0x0F)<<4)|(chunk[2]>>2)),
			byte(((chunk[2]&0x03)<<6)|chunk[3]),
		)
		return true
	default:
		return false
	}
}

// decodeBase64Proposal decodes base64 per the TC39 Uint8Array base64 proposal,
// as psychoscript's base64_into does. lastMode is 0 loose, 1 strict or 2
// stop-before-partial. When maxBytes >= 0 it stops, valid, as soon as the next
// value would need a byte past maxBytes or the output reaches maxBytes, and
// reports the code units read up to the last whole chunk; any text after that
// point is not checked. On invalid text it returns the bytes decoded before
// the failure with ok false, which setFromBase64 still writes.
func decodeBase64Proposal(text string, url bool, lastMode int, maxBytes int) (out []byte, read int, ok bool) {
	// A target with no room reads nothing.
	if maxBytes == 0 {
		return nil, 0, true
	}

	// Collect the code points and define a helper that skips ASCII whitespace.
	// Every code point a valid read passes is ASCII, so a rune index is also a
	// UTF-16 index wherever read is reported.
	runes := []rune(text)
	skipWS := func(i int) int {
		for i < len(runes) && isASCIIWS(runes[i]) {
			i++
		}
		return i
	}
	urlMode := 0
	if url {
		urlMode = 1
	}
	var chunk [4]uint32
	chunkLen := 0
	i := 0
	for {
		// At the end, a partial chunk decodes only in loose mode.
		i = skipWS(i)
		if i == len(runes) {
			if chunkLen == 0 {
				return out, len(runes), true
			}
			if lastMode == 2 {
				return out, read, true
			}
			if lastMode == 0 && chunkLen > 1 && decodeBase64Chunk(chunk[:chunkLen], false, &out) {
				return out, len(runes), true
			}
			return out, read, false
		}
		c := runes[i]
		i++

		// Padding ends the text: one or two '=' after two or three values.
		if c == '=' {
			if chunkLen < 2 {
				return out, read, false
			}
			i = skipWS(i)
			if chunkLen == 2 {
				if i == len(runes) {
					return out, read, lastMode == 2
				}
				if runes[i] == '=' {
					i = skipWS(i + 1)
				}
			}
			if i != len(runes) || !decodeBase64Chunk(chunk[:chunkLen], lastMode == 1, &out) {
				return out, read, false
			}
			return out, len(runes), true
		}

		// A value stops the read when its chunk could not fit; a full chunk
		// decodes and stops the read once the output is full.
		v, valid := b64Val(c, urlMode)
		if !valid {
			return out, read, false
		}
		if maxBytes > 0 {
			room := maxBytes - len(out)
			if (room == 1 && chunkLen == 2) || (room == 2 && chunkLen == 3) {
				return out, read, true
			}
		}
		chunk[chunkLen] = v
		chunkLen++
		if chunkLen == 4 {
			decodeBase64Chunk(chunk[:4], false, &out)
			chunkLen = 0
			read = i
			if len(out) == maxBytes {
				return out, read, true
			}
		}
	}
}

var hexNibbleTable = func() [256]byte {
	var tbl [256]byte
	for i := range tbl {
		tbl[i] = 0xFF
	}
	for c := byte('0'); c <= '9'; c++ {
		tbl[c] = c - '0'
	}
	for c := byte('a'); c <= 'f'; c++ {
		tbl[c] = c - 'a' + 10
	}
	for c := byte('A'); c <= 'F'; c++ {
		tbl[c] = c - 'A' + 10
	}
	return tbl
}()

func hexNibble(b byte) (byte, bool) {
	v := hexNibbleTable[b]
	return v, v < 16
}

func uint8FromBase64(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Require a string, read the options, and decode it as base64.
	first := vm.Arg(args, 0)
	if first.Kind != vm.KindStr {
		return vm.Undef(), m.ThrowTypeError("Uint8Array.fromBase64 expects a string.")
	}
	url, _, lastMode, err := readBase64Options(m, vm.Arg(args, 1), "Uint8Array.fromBase64", false)
	if err != nil {
		return vm.Undef(), err
	}
	data, _, ok := decodeBase64Proposal(m.Text(first.Str()), url, lastMode, -1)
	if !ok {
		return vm.Undef(), m.NewError(m.Realm.SyntaxErrorProto, "SyntaxError", "Uint8Array.fromBase64: the string is not valid base64.")
	}
	return NewBytes(m, data, false), nil
}

func uint8FromHex(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Require a string of even length, and decode each pair of hex digits.
	first := vm.Arg(args, 0)
	if first.Kind != vm.KindStr {
		return vm.Undef(), m.ThrowTypeError("Uint8Array.fromHex expects a string.")
	}
	s := m.Text(first.Str())
	if len(s)%2 != 0 {
		return vm.Undef(), m.NewError(m.Realm.SyntaxErrorProto, "SyntaxError", "Uint8Array.fromHex: the string is not valid hex.")
	}
	out := make([]byte, len(s)/2)
	for i := 0; i < len(s); i += 2 {
		hi, ok1 := hexNibble(s[i])
		lo, ok2 := hexNibble(s[i+1])
		if !ok1 || !ok2 {
			return vm.Undef(), m.NewError(m.Realm.SyntaxErrorProto, "SyntaxError", "Uint8Array.fromHex: the string is not valid hex.")
		}
		out[i/2] = (hi << 4) | lo
	}
	return NewBytes(m, out, false), nil
}

func uint8ToBase64(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Require a Uint8Array receiver and read the options, then encode its bytes as
	// base64.
	b, err := uint8Receiver(m, this, "toBase64")
	if err != nil {
		return vm.Undef(), err
	}
	url, pad, _, err := readBase64Options(m, vm.Arg(args, 0), "Uint8Array.prototype.toBase64", true)
	if err != nil {
		return vm.Undef(), err
	}
	return m.StrVal(vm.Base64Encode(b.Data(m), url, pad)), nil
}

func uint8ToHex(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	b, err := uint8Receiver(m, this, "toHex")
	if err != nil {
		return vm.Undef(), err
	}
	return m.StrVal(vm.HexEncode(b.Data(m))), nil
}

func makeReadWritten(m *vm.VM, read, written int) vm.Value {
	objID := m.NewPlain()
	m.Define(objID, m.Atoms.Intern("read"), vm.NumVal(float64(read)))
	m.Define(objID, m.Atoms.Intern("written"), vm.NumVal(float64(written)))
	return vm.ObjVal(objID)
}

func uint8SetFromBase64(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Require a Uint8Array receiver and a string.
	b, err := uint8Receiver(m, this, "setFromBase64")
	if err != nil {
		return vm.Undef(), err
	}
	first := vm.Arg(args, 0)
	if first.Kind != vm.KindStr {
		return vm.Undef(), m.ThrowTypeError("Uint8Array.prototype.setFromBase64 expects a string.")
	}

	// Decode as much of the string as fits, and copy it into the array.
	url, _, lastMode, err := readBase64Options(m, vm.Arg(args, 1), "Uint8Array.prototype.setFromBase64", false)
	if err != nil {
		return vm.Undef(), err
	}
	data, read, ok := decodeBase64Proposal(m.Text(first.Str()), url, lastMode, b.Len)
	copy(b.DataMut(m), data)
	if !ok {
		return vm.Undef(), m.NewError(m.Realm.SyntaxErrorProto, "SyntaxError", "Uint8Array.prototype.setFromBase64: the string is not valid base64.")
	}
	return makeReadWritten(m, read, len(data)), nil
}

func uint8SetFromHex(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	// Require a Uint8Array receiver and a string of even length.
	b, err := uint8Receiver(m, this, "setFromHex")
	if err != nil {
		return vm.Undef(), err
	}
	first := vm.Arg(args, 0)
	if first.Kind != vm.KindStr {
		return vm.Undef(), m.ThrowTypeError("Uint8Array.prototype.setFromHex expects a string.")
	}
	s := m.Text(first.Str())
	if len(s)%2 != 0 {
		return vm.Undef(), m.NewError(m.Realm.SyntaxErrorProto, "SyntaxError", "Uint8Array.prototype.setFromHex: the string is not valid hex.")
	}

	// Decode pairs of hex digits into the array while it has room, and reject a
	// digit that is not hex.
	d := b.DataMut(m)
	written := 0
	for i := 0; i < len(s) && written < b.Len; i += 2 {
		hi, ok1 := hexNibble(s[i])
		lo, ok2 := hexNibble(s[i+1])
		if !ok1 || !ok2 {
			return vm.Undef(), m.NewError(m.Realm.SyntaxErrorProto, "SyntaxError", "Uint8Array.prototype.setFromHex: the string is not valid hex.")
		}
		d[written] = (hi << 4) | lo
		written++
	}
	return makeReadWritten(m, written*2, written), nil
}
