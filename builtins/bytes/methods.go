package bytes

import (
	"math"
	"slices"
	"strconv"

	"github.com/aperturerobotics/isojs/vm"
)

func typedFrom(elem Elem) vm.HostFn {
	return func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		src := vm.Arg(args, 0)
		mapFn := vm.Arg(args, 1)
		thisArg := vm.Arg(args, 2)
		hasMap := mapFn.Kind != vm.KindUndef
		if hasMap && !m.IsCallable(mapFn) {
			return vm.Undef(), m.ThrowTypeError("TypedArray.from mapFn is not a function")
		}

		items, err := collectSourceValues(m, src)
		if err != nil {
			return vm.Undef(), err
		}
		out := NewTyped(m, make([]byte, len(items)*elem.Size()), elem)
		b := BytesRef(m, out.Obj)
		for i, item := range items {
			val := item
			if hasMap {
				val, err = m.Invoke(mapFn, thisArg, []vm.Value{item, vm.NumVal(float64(i))})
				if err != nil {
					return vm.Undef(), err
				}
			}
			if err := b.SetValue(m, i, val); err != nil {
				return vm.Undef(), err
			}
		}
		return out, nil
	}
}

func typedOf(elem Elem) vm.HostFn {
	return func(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		out := NewTyped(m, make([]byte, len(args)*elem.Size()), elem)
		b := BytesRef(m, out.Obj)
		for i, item := range args {
			if err := b.SetValue(m, i, item); err != nil {
				return vm.Undef(), err
			}
		}
		return out, nil
	}
}

func collectSourceValues(m *vm.VM, src vm.Value) ([]vm.Value, error) {
	if src.Kind == vm.KindNull || src.Kind == vm.KindUndef {
		return nil, m.ThrowTypeError("Cannot convert undefined or null to object")
	}
	if tb, ok := AsTyped(m, src); ok {
		items := make([]vm.Value, tb.Len)
		for i := 0; i < tb.Len; i++ {
			items[i], _ = tb.Value(m, i)
		}
		return items, nil
	}
	if src.Kind == vm.KindStr {
		s := m.Text(src.Str)
		var items []vm.Value
		for _, r := range s {
			items = append(items, m.StrVal(string(r)))
		}
		return items, nil
	}
	if src.Kind == vm.KindObj {
		o := m.Obj(src.Obj)
		if o != nil && o.Kind == vm.ObjArray {
			items := make([]vm.Value, len(o.Items))
			copy(items, o.Items)
			return items, nil
		}
		lenVal := m.GetObj(src.Obj, m.Atoms.Intern("length"))
		n, err := m.ToNumber(lenVal)
		if err != nil {
			return nil, err
		}
		count := 0
		if !math.IsNaN(n) && n > 0 {
			if math.IsInf(n, 1) {
				return nil, m.ThrowRangeError("Invalid typed array length")
			}
			count = int(math.Trunc(n))
		}
		items := make([]vm.Value, count)
		for i := 0; i < count; i++ {
			items[i] = m.GetObj(src.Obj, m.Atoms.Intern(strconv.Itoa(i)))
		}
		return items, nil
	}
	return nil, nil
}

func typedAt(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.at called on incompatible receiver")
	}
	n, err := m.ToNumber(vm.Arg(args, 0))
	if err != nil {
		return vm.Undef(), err
	}
	idx := 0
	if !math.IsNaN(n) {
		if math.IsInf(n, 0) {
			return vm.Undef(), nil
		}
		idx = int(math.Trunc(n))
	}
	if idx < 0 {
		idx += b.Len
	}
	if idx < 0 || idx >= b.Len {
		return vm.Undef(), nil
	}
	v, _ := b.Value(m, idx)
	return v, nil
}

func typedSet(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.set called on incompatible receiver")
	}
	offset := 0
	if len(args) > 1 && args[1].Kind != vm.KindUndef {
		n, err := m.ToNumber(args[1])
		if err != nil {
			return vm.Undef(), err
		}
		if math.IsInf(n, 0) {
			return vm.Undef(), m.ThrowRangeError("offset is out of bounds")
		}
		if !math.IsNaN(n) {
			offset = int(math.Trunc(n))
		}
	}
	if offset < 0 {
		return vm.Undef(), m.ThrowRangeError("offset is out of bounds")
	}

	// Fast path when source is another TypedArray of the same element kind.
	src := vm.Arg(args, 0)
	if sb, ok := AsTyped(m, src); ok {
		if offset+sb.Len > b.Len {
			return vm.Undef(), m.ThrowRangeError("offset is out of bounds")
		}
		if sb.Elem.IsBig() != b.Elem.IsBig() {
			return vm.Undef(), m.ThrowTypeError("Cannot mix BigInt and other types")
		}
		if sb.Elem == b.Elem {
			size := b.Elem.Size()
			tmp := make([]byte, sb.Len*size)
			copy(tmp, sb.Data(m))
			copy(b.DataMut(m)[offset*size:], tmp)
			return vm.Undef(), nil
		}
		vals := make([]vm.Value, sb.Len)
		for i := 0; i < sb.Len; i++ {
			vals[i], _ = sb.Value(m, i)
		}
		for i, v := range vals {
			if err := b.SetValue(m, offset+i, v); err != nil {
				return vm.Undef(), err
			}
		}
		return vm.Undef(), nil
	}

	items, err := collectSourceValues(m, src)
	if err != nil {
		return vm.Undef(), err
	}
	if offset+len(items) > b.Len {
		return vm.Undef(), m.ThrowRangeError("offset is out of bounds")
	}
	for i, item := range items {
		if err := b.SetValue(m, offset+i, item); err != nil {
			return vm.Undef(), err
		}
	}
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

func typedReverse(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.reverse called on incompatible receiver")
	}
	reverseInPlace(m, b)
	return this, nil
}

func typedToReversed(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.toReversed called on incompatible receiver")
	}
	cp := make([]byte, b.ByteLen())
	copy(cp, b.Data(m))
	out := NewTyped(m, cp, b.Elem)
	reverseInPlace(m, BytesRef(m, out.Obj))
	return out, nil
}

func compareNumeric(x, y float64) int {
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

func sortInPlace(m *vm.VM, b Bytes, compareFn vm.Value) error {
	if compareFn.Kind != vm.KindUndef && !m.IsCallable(compareFn) {
		return m.ThrowTypeError("The comparison function must be either a function or undefined")
	}
	if b.Len <= 1 {
		return nil
	}

	vals := make([]vm.Value, b.Len)
	for i := 0; i < b.Len; i++ {
		vals[i], _ = b.Value(m, i)
	}
	var sortErr error
	slices.SortStableFunc(vals, func(a, c vm.Value) int {
		if sortErr != nil {
			return 0
		}
		if compareFn.Kind != vm.KindUndef {
			res, err := m.Invoke(compareFn, vm.Undef(), []vm.Value{a, c})
			if err != nil {
				sortErr = err
				return 0
			}
			n, err := m.ToNumber(res)
			if err != nil {
				sortErr = err
				return 0
			}
			if math.IsNaN(n) || n == 0 {
				return 0
			}
			if n < 0 {
				return -1
			}
			return 1
		}
		if b.Elem.IsBig() {
			return m.BigOf(a).Int().Cmp(m.BigOf(c).Int())
		}
		return compareNumeric(a.Num, c.Num)
	})
	if sortErr != nil {
		return sortErr
	}
	for i, v := range vals {
		if err := b.SetValue(m, i, v); err != nil {
			return err
		}
	}
	return nil
}

func typedSort(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.sort called on incompatible receiver")
	}
	if err := sortInPlace(m, b, vm.Arg(args, 0)); err != nil {
		return vm.Undef(), err
	}
	return this, nil
}

func typedToSorted(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.toSorted called on incompatible receiver")
	}
	cp := make([]byte, b.ByteLen())
	copy(cp, b.Data(m))
	out := NewTyped(m, cp, b.Elem)
	if err := sortInPlace(m, BytesRef(m, out.Obj), vm.Arg(args, 0)); err != nil {
		return vm.Undef(), err
	}
	return out, nil
}

func typedWith(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.with called on incompatible receiver")
	}
	n, err := m.ToNumber(vm.Arg(args, 0))
	if err != nil {
		return vm.Undef(), err
	}
	raw, err := ElementBytes(m, b.Elem, vm.Arg(args, 1))
	if err != nil {
		return vm.Undef(), err
	}
	if math.IsInf(n, 0) {
		return vm.Undef(), m.ThrowRangeError("Invalid index")
	}
	idx := 0
	if !math.IsNaN(n) {
		idx = int(math.Trunc(n))
	}
	if idx < 0 {
		idx += b.Len
	}
	if idx < 0 || idx >= b.Len {
		return vm.Undef(), m.ThrowRangeError("Invalid index")
	}
	cp := make([]byte, b.ByteLen())
	copy(cp, b.Data(m))
	size := b.Elem.Size()
	copy(cp[idx*size:idx*size+size], raw[:size])
	return NewTyped(m, cp, b.Elem), nil
}

func typedCopyWithin(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.copyWithin called on incompatible receiver")
	}
	to, err := RelIndex(m, vm.Arg(args, 0), b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	from, err := RelIndex(m, vm.Arg(args, 1), b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	final, err := RelIndex(m, vm.Arg(args, 2), b.Len, b.Len)
	if err != nil {
		return vm.Undef(), err
	}
	count := min(final-from, b.Len-to)
	if count > 0 {
		size := b.Elem.Size()
		d := b.DataMut(m)
		copy(d[to*size:(to+count)*size], d[from*size:(from+count)*size])
	}
	return this, nil
}

func sameElemValue(m *vm.VM, b Bytes, i int, target vm.Value, sameValueZero bool) bool {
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

func typedIndexOf(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.indexOf called on incompatible receiver")
	}
	if b.Len == 0 {
		return vm.NumVal(-1), nil
	}
	start, err := RelIndex(m, vm.Arg(args, 1), b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	target := vm.Arg(args, 0)
	for i := start; i < b.Len; i++ {
		if sameElemValue(m, b, i, target, false) {
			return vm.NumVal(float64(i)), nil
		}
	}
	return vm.NumVal(-1), nil
}

func typedLastIndexOf(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.lastIndexOf called on incompatible receiver")
	}
	if b.Len == 0 {
		return vm.NumVal(-1), nil
	}
	from := b.Len - 1
	if len(args) > 1 {
		n, err := m.ToNumber(args[1])
		if err != nil {
			return vm.Undef(), err
		}
		if math.IsInf(n, -1) {
			return vm.NumVal(-1), nil
		}
		if !math.IsNaN(n) && !math.IsInf(n, 1) {
			idx := int(math.Trunc(n))
			if idx < 0 {
				from = b.Len + idx
			} else if idx < from {
				from = idx
			}
		} else if math.IsNaN(n) {
			from = 0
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

func typedIncludes(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.includes called on incompatible receiver")
	}
	if b.Len == 0 {
		return vm.BoolVal(false), nil
	}
	start, err := RelIndex(m, vm.Arg(args, 1), b.Len, 0)
	if err != nil {
		return vm.Undef(), err
	}
	target := vm.Arg(args, 0)
	for i := start; i < b.Len; i++ {
		if sameElemValue(m, b, i, target, true) {
			return vm.BoolVal(true), nil
		}
	}
	return vm.BoolVal(false), nil
}

func typedToString(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.toString called on incompatible receiver")
	}
	return m.StrVal(JoinNums(m, b, ",")), nil
}

func typedIter(kind vm.IterKind) vm.HostFn {
	return func(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
		if _, ok := AsTyped(m, this); !ok {
			return vm.Undef(), m.ThrowTypeError("TypedArray iterator called on incompatible receiver")
		}
		target := this.Obj
		pos := 0
		id := m.Alloc(vm.Obj{Proto: m.Realm.IterProto, Kind: vm.ObjPlain})
		m.Method(id, "next", 0, func(m *vm.VM, _ vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
			// Advance the typed-array iterator cursor one element at a time.
			val, ok := IterStep(m, target, pos, kind)
			if !ok {
				return m.IterResult(vm.Undef(), true), nil
			}
			pos++
			return m.IterResult(val, false), nil
		})
		m.DefineHidden(id, m.Atoms.Intern(vm.SymIteratorName), m.NativeFunction("[Symbol.iterator]", 0, func(_ *vm.VM, self vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
			return self, nil
		}, vm.Undef()))
		return vm.ObjVal(id), nil
	}
}

func typedMap(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.map called on incompatible receiver")
	}
	fn := vm.Arg(args, 0)
	if !m.IsCallable(fn) {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.map callback is not a function")
	}
	thisArg := vm.Arg(args, 1)
	out := NewTyped(m, make([]byte, b.ByteLen()), b.Elem)
	ob := BytesRef(m, out.Obj)
	for i := 0; i < b.Len; i++ {
		v, _ := b.Value(m, i)
		res, err := m.Invoke(fn, thisArg, []vm.Value{v, vm.NumVal(float64(i)), this})
		if err != nil {
			return vm.Undef(), err
		}
		if err := ob.SetValue(m, i, res); err != nil {
			return vm.Undef(), err
		}
	}
	return out, nil
}

func typedFilter(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.filter called on incompatible receiver")
	}
	fn := vm.Arg(args, 0)
	if !m.IsCallable(fn) {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.filter callback is not a function")
	}
	thisArg := vm.Arg(args, 1)
	var kept []vm.Value
	for i := 0; i < b.Len; i++ {
		v, _ := b.Value(m, i)
		res, err := m.Invoke(fn, thisArg, []vm.Value{v, vm.NumVal(float64(i)), this})
		if err != nil {
			return vm.Undef(), err
		}
		if m.Truthy(res) {
			kept = append(kept, v)
		}
	}
	out := NewTyped(m, make([]byte, len(kept)*b.Elem.Size()), b.Elem)
	ob := BytesRef(m, out.Obj)
	for i, v := range kept {
		if err := ob.SetValue(m, i, v); err != nil {
			return vm.Undef(), err
		}
	}
	return out, nil
}

func typedForEach(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.forEach called on incompatible receiver")
	}
	fn := vm.Arg(args, 0)
	if !m.IsCallable(fn) {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.forEach callback is not a function")
	}
	thisArg := vm.Arg(args, 1)
	for i := 0; i < b.Len; i++ {
		v, _ := b.Value(m, i)
		if _, err := m.Invoke(fn, thisArg, []vm.Value{v, vm.NumVal(float64(i)), this}); err != nil {
			return vm.Undef(), err
		}
	}
	return vm.Undef(), nil
}

func typedSome(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.some called on incompatible receiver")
	}
	fn := vm.Arg(args, 0)
	if !m.IsCallable(fn) {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.some callback is not a function")
	}
	thisArg := vm.Arg(args, 1)
	for i := 0; i < b.Len; i++ {
		v, _ := b.Value(m, i)
		res, err := m.Invoke(fn, thisArg, []vm.Value{v, vm.NumVal(float64(i)), this})
		if err != nil {
			return vm.Undef(), err
		}
		if m.Truthy(res) {
			return vm.BoolVal(true), nil
		}
	}
	return vm.BoolVal(false), nil
}

func typedEvery(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, ok := AsTyped(m, this)
	if !ok {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.every called on incompatible receiver")
	}
	fn := vm.Arg(args, 0)
	if !m.IsCallable(fn) {
		return vm.Undef(), m.ThrowTypeError("TypedArray.prototype.every callback is not a function")
	}
	thisArg := vm.Arg(args, 1)
	for i := 0; i < b.Len; i++ {
		v, _ := b.Value(m, i)
		res, err := m.Invoke(fn, thisArg, []vm.Value{v, vm.NumVal(float64(i)), this})
		if err != nil {
			return vm.Undef(), err
		}
		if !m.Truthy(res) {
			return vm.BoolVal(false), nil
		}
	}
	return vm.BoolVal(true), nil
}

func typedFind(reverse bool, returnIndex bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		b, ok := AsTyped(m, this)
		if !ok {
			return vm.Undef(), m.ThrowTypeError("TypedArray find called on incompatible receiver")
		}
		fn := vm.Arg(args, 0)
		if !m.IsCallable(fn) {
			return vm.Undef(), m.ThrowTypeError("TypedArray find callback is not a function")
		}
		thisArg := vm.Arg(args, 1)
		start, end, step := 0, b.Len, 1
		if reverse {
			start, end, step = b.Len-1, -1, -1
		}
		for i := start; i != end; i += step {
			v, _ := b.Value(m, i)
			res, err := m.Invoke(fn, thisArg, []vm.Value{v, vm.NumVal(float64(i)), this})
			if err != nil {
				return vm.Undef(), err
			}
			if m.Truthy(res) {
				if returnIndex {
					return vm.NumVal(float64(i)), nil
				}
				return v, nil
			}
		}
		if returnIndex {
			return vm.NumVal(-1), nil
		}
		return vm.Undef(), nil
	}
}

func typedReduce(right bool) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		b, ok := AsTyped(m, this)
		if !ok {
			return vm.Undef(), m.ThrowTypeError("TypedArray reduce called on incompatible receiver")
		}
		fn := vm.Arg(args, 0)
		if !m.IsCallable(fn) {
			return vm.Undef(), m.ThrowTypeError("TypedArray reduce callback is not a function")
		}
		hasInit := len(args) > 1
		if b.Len == 0 && !hasInit {
			return vm.Undef(), m.ThrowTypeError("Reduce of empty array with no initial value")
		}
		start, end, step := 0, b.Len, 1
		if right {
			start, end, step = b.Len-1, -1, -1
		}
		var acc vm.Value
		if hasInit {
			acc = args[1]
		} else {
			acc, _ = b.Value(m, start)
			start += step
		}
		for i := start; i != end; i += step {
			v, _ := b.Value(m, i)
			var err error
			acc, err = m.Invoke(fn, vm.Undef(), []vm.Value{acc, v, vm.NumVal(float64(i)), this})
			if err != nil {
				return vm.Undef(), err
			}
		}
		return acc, nil
	}
}

func requireUint8(m *vm.VM, this vm.Value, name string) (Bytes, error) {
	b, ok := AsTyped(m, this)
	if !ok || b.Elem != ElemU8 {
		return Bytes{}, m.ThrowTypeError(name + " requires a Uint8Array receiver")
	}
	return b, nil
}

func readBase64Options(m *vm.VM, v vm.Value, name string, withPad bool) (url bool, pad bool, lastMode int, err error) {
	pad = true
	if v.Kind == vm.KindUndef {
		return false, true, 0, nil
	}
	if v.Kind != vm.KindObj {
		return false, false, 0, m.ThrowTypeError(name + " requires that options be an object.")
	}
	alphaVal := m.GetObj(v.Obj, m.Atoms.Intern("alphabet"))
	if alphaVal.Kind != vm.KindUndef {
		if alphaVal.Kind != vm.KindStr {
			return false, false, 0, m.ThrowTypeError(name + " requires that alphabet be \"base64\" or \"base64url\".")
		}
		switch m.Text(alphaVal.Str) {
		case "base64":
			url = false
		case "base64url":
			url = true
		default:
			return false, false, 0, m.ThrowTypeError(name + " requires that alphabet be \"base64\" or \"base64url\".")
		}
	}
	if withPad {
		omitVal := m.GetObj(v.Obj, m.Atoms.Intern("omitPadding"))
		if omitVal.Kind != vm.KindUndef {
			pad = !m.Truthy(omitVal)
		}
		return url, pad, 0, nil
	}

	// Parse lastChunkHandling option for decoding methods.
	lastVal := m.GetObj(v.Obj, m.Atoms.Intern("lastChunkHandling"))
	if lastVal.Kind != vm.KindUndef {
		if lastVal.Kind != vm.KindStr {
			return false, false, 0, m.ThrowTypeError(name + " requires that lastChunkHandling be \"loose\", \"strict\" or \"stop-before-partial\".")
		}
		switch m.Text(lastVal.Str) {
		case "loose":
			lastMode = 0
		case "strict":
			lastMode = 1
		case "stop-before-partial":
			lastMode = 2
		default:
			return false, false, 0, m.ThrowTypeError(name + " requires that lastChunkHandling be \"loose\", \"strict\" or \"stop-before-partial\".")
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

// decodeBase64Proposal decodes base64 per the TC39 Uint8Array base64 proposal.
// When maxBytes >= 0, stops before exceeding maxBytes and reports UTF-16 code units read.
func decodeBase64Proposal(text string, url bool, lastMode int, maxBytes int) ([]byte, int, bool) {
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
	var out []byte
	var chunk [4]uint32
	chunkLen := 0
	read := 0
	i := 0
	for {
		i = skipWS(i)
		if i == len(runes) {
			if chunkLen > 0 {
				if lastMode == 2 {
					return out, read, true
				}
				if lastMode == 0 && chunkLen > 1 {
					if maxBytes >= 0 && len(out)+(chunkLen-1) > maxBytes {
						return out, read, true
					}
					if !decodeBase64Chunk(chunk[:chunkLen], false, &out) {
						return nil, 0, false
					}
					return out, len(runes), true
				}
				return nil, 0, false
			}
			return out, len(runes), true
		}
		c := runes[i]
		i++
		if c == '=' {
			if chunkLen < 2 {
				return nil, 0, false
			}
			i = skipWS(i)
			if chunkLen == 2 {
				if i == len(runes) {
					if lastMode == 2 {
						return out, read, true
					}
					return nil, 0, false
				}
				if runes[i] != '=' {
					return nil, 0, false
				}
				i++
				i = skipWS(i)
			}
			if i != len(runes) {
				return nil, 0, false
			}
			if maxBytes >= 0 && len(out)+(chunkLen-1) > maxBytes {
				return out, read, true
			}
			if !decodeBase64Chunk(chunk[:chunkLen], lastMode == 1, &out) {
				return nil, 0, false
			}
			return out, len(runes), true
		}
		v, ok := b64Val(c, urlMode)
		if !ok {
			return nil, 0, false
		}
		chunk[chunkLen] = v
		chunkLen++
		if chunkLen == 4 {
			if maxBytes >= 0 && len(out)+3 > maxBytes {
				return out, read, true
			}
			decodeBase64Chunk(chunk[:4], false, &out)
			chunkLen = 0
			read = i
		}
	}
}

func hexNibble(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func uint8FromBase64(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	first := vm.Arg(args, 0)
	if first.Kind != vm.KindStr {
		return vm.Undef(), m.ThrowTypeError("Uint8Array.fromBase64 expects a string.")
	}
	url, _, lastMode, err := readBase64Options(m, vm.Arg(args, 1), "Uint8Array.fromBase64", false)
	if err != nil {
		return vm.Undef(), err
	}
	data, _, ok := decodeBase64Proposal(m.Text(first.Str), url, lastMode, -1)
	if !ok {
		return vm.Undef(), m.NewError(m.Realm.SyntaxErrorProto, "SyntaxError", "Uint8Array.fromBase64: the string is not valid base64.")
	}
	return NewBytes(m, data, false), nil
}

func uint8FromHex(m *vm.VM, _ vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	first := vm.Arg(args, 0)
	if first.Kind != vm.KindStr {
		return vm.Undef(), m.ThrowTypeError("Uint8Array.fromHex expects a string.")
	}
	s := m.Text(first.Str)
	if len(s)%2 != 0 {
		return vm.Undef(), m.NewError(m.Realm.SyntaxErrorProto, "SyntaxError", "Uint8Array.fromHex: the string must have an even length.")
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
	b, err := requireUint8(m, this, "Uint8Array.prototype.toBase64")
	if err != nil {
		return vm.Undef(), err
	}
	url, pad, _, err := readBase64Options(m, vm.Arg(args, 0), "Uint8Array.prototype.toBase64", true)
	if err != nil {
		return vm.Undef(), err
	}
	return m.StrVal(Base64Encode(b.Data(m), url, pad)), nil
}

func uint8ToHex(m *vm.VM, this vm.Value, _ []vm.Value, _ vm.ID) (vm.Value, error) {
	b, err := requireUint8(m, this, "Uint8Array.prototype.toHex")
	if err != nil {
		return vm.Undef(), err
	}
	return m.StrVal(HexEncode(b.Data(m))), nil
}

func makeReadWritten(m *vm.VM, read, written int) vm.Value {
	objID := m.NewPlain()
	m.Define(objID, m.Atoms.Intern("read"), vm.NumVal(float64(read)))
	m.Define(objID, m.Atoms.Intern("written"), vm.NumVal(float64(written)))
	return vm.ObjVal(objID)
}

func uint8SetFromBase64(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, err := requireUint8(m, this, "Uint8Array.prototype.setFromBase64")
	if err != nil {
		return vm.Undef(), err
	}
	first := vm.Arg(args, 0)
	if first.Kind != vm.KindStr {
		return vm.Undef(), m.ThrowTypeError("Uint8Array.prototype.setFromBase64 expects a string.")
	}
	url, _, lastMode, err := readBase64Options(m, vm.Arg(args, 1), "Uint8Array.prototype.setFromBase64", false)
	if err != nil {
		return vm.Undef(), err
	}
	data, read, ok := decodeBase64Proposal(m.Text(first.Str), url, lastMode, b.Len)
	if !ok {
		return vm.Undef(), m.NewError(m.Realm.SyntaxErrorProto, "SyntaxError", "Uint8Array.prototype.setFromBase64: the string is not valid base64.")
	}
	copy(b.DataMut(m), data)
	return makeReadWritten(m, read, len(data)), nil
}

func uint8SetFromHex(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
	b, err := requireUint8(m, this, "Uint8Array.prototype.setFromHex")
	if err != nil {
		return vm.Undef(), err
	}
	first := vm.Arg(args, 0)
	if first.Kind != vm.KindStr {
		return vm.Undef(), m.ThrowTypeError("Uint8Array.prototype.setFromHex expects a string.")
	}
	s := m.Text(first.Str)
	if len(s)%2 != 0 {
		return vm.Undef(), m.NewError(m.Realm.SyntaxErrorProto, "SyntaxError", "Uint8Array.prototype.setFromHex: the string must have an even length.")
	}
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
