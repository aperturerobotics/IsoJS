package typed

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/aperturerobotics/isojs/builtins/object"
	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

// Setup registers ArrayBuffer, DataView, and all TypedArray constructors and prototypes on vm.
func Setup(vm *runtime.VM) {
	// Register ArrayBuffer constructor, static isView, and prototype.slice.
	op := vm.Realm.ObjectProto
	abProto := vm.Alloc(op, runtime.ObjPlain)
	vm.Realm.ArrayBufferProto = abProto
	abCtor := vm.DefineCtor("ArrayBuffer", 1, bufferCtor, abProto, runtime.UndefValue())
	vm.DefineMethod(abCtor, "isView", 1, bufferIsView)
	vm.DefineMethod(abProto, "slice", 2, bufferSlice)

	// Register DataView constructor and typed get/set methods.
	dvProto := vm.Alloc(op, runtime.ObjPlain)
	vm.Realm.DataViewProto = dvProto
	vm.DefineCtor("DataView", 1, viewCtor, dvProto, runtime.UndefValue())
	for i, spec := range viewSpecs {
		data := runtime.NumValue(float64(i))
		vm.Obj(dvProto).SetOwn("get"+spec.name, vm.NewNativeFn("get"+spec.name, 1, viewGet, data), runtime.PropHidden)
		vm.Obj(dvProto).SetOwn("set"+spec.name, vm.NewNativeFn("set"+spec.name, 2, viewSet, data), runtime.PropHidden)
	}

	// Register all 12 TypedArray constructors, constants, and prototype methods.
	for _, elem := range runtime.TypedElems {
		registerTypedArray(vm, op, elem)
	}
}

func registerTypedArray(vm *runtime.VM, objProto runtime.Id, elem runtime.Elem) {
	// Allocate prototype and constructor with BYTES_PER_ELEMENT, from, and of.
	proto := vm.Alloc(objProto, runtime.ObjPlain)
	vm.Realm.TypedProtos[elem] = proto
	data := runtime.NumValue(float64(elem))
	ctor := vm.DefineCtor(elem.Name(), 3, typedCtor, proto, data)

	// Define BYTES_PER_ELEMENT on both the constructor and the prototype, and add
	// the static from and of methods.
	size := runtime.NumValue(float64(elem.Size()))
	vm.DefineConstant(ctor, "BYTES_PER_ELEMENT", size)
	vm.DefineConstant(proto, "BYTES_PER_ELEMENT", size)
	vm.Obj(ctor).SetOwn("from", vm.NewNativeFn("from", 1, typedFrom, data), runtime.PropHidden)
	vm.Obj(ctor).SetOwn("of", vm.NewNativeFn("of", 0, typedOf, data), runtime.PropHidden)

	// Attach core prototype methods.
	methods := []struct {
		name string
		len  int
		fn   runtime.NativeFn
	}{
		{"at", 1, typedAt},
		{"slice", 2, typedSlice},
		{"subarray", 2, typedSubarray},
		{"set", 1, typedSet},
		{"fill", 1, typedFill},
		{"reverse", 0, typedReverse},
		{"sort", 1, typedSort},
		{"toSorted", 1, typedToSorted},
		{"toReversed", 0, typedToReversed},
		{"with", 2, typedWith},
		{"copyWithin", 2, typedCopyWithin},
		{"indexOf", 1, typedIndexOf},
		{"lastIndexOf", 1, typedLastIndexOf},
		{"includes", 1, typedIncludes},
		{"join", 1, typedJoin},
		{"toString", 0, typedToString},
		{"keys", 0, typedKeys},
		{"values", 0, typedValues},
		{"entries", 0, typedEntries},
		{"map", 1, typedMap},
		{"filter", 1, typedFilter},
		{"forEach", 1, typedForEach},
		{"some", 1, typedSome},
		{"every", 1, typedEvery},
		{"find", 1, typedFind},
		{"findIndex", 1, typedFindIndex},
		{"findLast", 1, typedFindLast},
		{"findLastIndex", 1, typedFindLastIndex},
		{"reduce", 1, typedReduce},
		{"reduceRight", 1, typedReduceRight},
	}
	for _, m := range methods {
		vm.Obj(proto).SetOwn(m.name, vm.NewNativeFn(m.name, m.len, m.fn, data), runtime.PropHidden)
	}
}

func elemOf(vm *runtime.VM, callee runtime.Id) runtime.Elem {
	return runtime.Elem(int(vm.Obj(callee).NativeData.Num))
}

// FromBuffer creates a TypedArray view over an existing ArrayBuffer at byte offset and element length.
func FromBuffer(vm *runtime.VM, elem runtime.Elem, bufID runtime.Id, offsetVal, lengthVal runtime.Value) (runtime.Value, error) {
	// Validate offset alignment and buffer bounds.
	buf := vm.Obj(bufID).BytesData
	total := buf.Len
	size := elem.Size()
	name := elem.Name()

	// Convert the start offset, and reject one outside the buffer or not a
	// multiple of the element size.
	startF, ok, err := toIndex(offsetVal)
	if err != nil {
		return runtime.UndefValue(), err
	}
	if !ok {
		s, _ := runtime.StringOf(offsetVal)
		return runtime.UndefValue(), vm.RangeError("Start offset " + s + " is outside the bounds of the buffer")
	}
	start := int(startF)
	if start%size != 0 {
		return runtime.UndefValue(), vm.RangeError(fmt.Sprintf("start offset of %s should be a multiple of %d", name, size))
	}

	// Resolve element length from remaining bytes or explicit length argument.
	var elemLen int
	if lengthVal.IsUndef() {
		if total%size != 0 {
			return runtime.UndefValue(), vm.RangeError(fmt.Sprintf("byte length of %s should be a multiple of %d", name, size))
		}
		if start > total {
			return runtime.UndefValue(), vm.RangeError(fmt.Sprintf("Start offset %s is outside the bounds of the buffer", runtime.FormatNumber(startF)))
		}
		elemLen = (total - start) / size
	} else {
		lF, ok, err := toIndex(lengthVal)
		if err != nil {
			return runtime.UndefValue(), err
		}
		if !ok || lF > float64((total-start)/size) || start+int(lF)*size > total {
			s, _ := runtime.StringOf(lengthVal)
			return runtime.UndefValue(), vm.RangeError("Invalid typed array length: " + s)
		}
		elemLen = int(lF)
	}

	// Allocate the TypedArray view sharing buf's backing storage.
	proto := vm.Realm.TypedProto(elem)
	id := vm.Alloc(proto, runtime.ObjBytes)
	vm.Obj(id).BytesData = &runtime.Bytes{
		Store: buf.Store,
		Start: buf.Start + start,
		Len:   elemLen,
		Elem:  elem,
	}
	return runtime.ObjValue(id), nil
}

// FromHost wraps a host-provided typed array or ArrayBuffer without copying its backing bytes,
// reusing an existing storage handle when the same HostBuffer was previously lent.
func FromHost(vm *runtime.VM, t *runtime.HostTypedArray, label string) (runtime.Value, error) {
	// Look up an existing lent storage handle or take ownership of the host bytes.
	var store runtime.Id
	found := false
	for _, lend := range vm.Lends {
		if lend.Buf == t.Buf {
			store = lend.Store
			found = true
			break
		}
	}
	if !found {
		data := t.Buf.Take()
		store = vm.NewStorage(data)
		vm.Lends = append(vm.Lends, runtime.HostLend{Store: store, Buf: t.Buf})
	}

	// Verify the requested view fits inside the backing byte slice.
	view := &runtime.Bytes{
		Store:    store,
		Start:    t.Start,
		Len:      t.Len,
		IsBuffer: t.Kind == runtime.ElemArrayBuffer,
		Elem:     t.Kind,
	}
	if view.Start < 0 || view.Start+view.ByteLen() > len(vm.StorageBytes(store)) {
		return runtime.UndefValue(), vm.TypeError(fmt.Sprintf(
			"%s returned a %s whose bytes are gone: a typed array a host function gets is only valid during that call.",
			label, t.Kind.Name(),
		))
	}

	// Wrap the view in an object, and when it is an ArrayBuffer over storage
	// with no prototype yet, use that object as the storage prototype.
	proto := vm.Realm.TypedProto(t.Kind)
	id := vm.Alloc(proto, runtime.ObjBytes)
	vm.Obj(id).BytesData = view
	if t.Kind == runtime.ElemArrayBuffer && vm.Obj(store).Proto == 0 {
		vm.Obj(store).Proto = id
	}
	return runtime.ObjValue(id), nil
}

func allocTyped(vm *runtime.VM, elem runtime.Elem, length int) (runtime.Id, error) {
	// Reject a length that exceeds the array or buffer limits, then allocate
	// zeroed storage and the typed array that views it.
	if length < 0 || length > runtime.MaxArrayLen || length*elem.Size() > MaxBufferBytes {
		return 0, vm.RangeError("Invalid typed array length")
	}
	store := vm.NewStorage(make([]byte, length*elem.Size()))
	id := vm.Alloc(vm.Realm.TypedProto(elem), runtime.ObjBytes)
	vm.Obj(id).BytesData = &runtime.Bytes{
		Store: store,
		Start: 0,
		Len:   length,
		Elem:  elem,
	}
	return id, nil
}

func typedCtor(vm *runtime.VM, this runtime.Value, args []runtime.Value, callee runtime.Id) (runtime.Value, error) {
	// Require new, then build the typed array from an ArrayBuffer, from another
	// object, or from a length.
	elem := elemOf(vm, callee)
	if err := requireNew(vm, this, elem.Name()); err != nil {
		return runtime.UndefValue(), err
	}
	first := runtime.Arg(args, 0)
	if bufID, ok := AsArrayBuffer(vm, first); ok {
		return FromBuffer(vm, elem, bufID, runtime.Arg(args, 1), runtime.Arg(args, 2))
	}
	if first.IsObj() {
		return constructFromSource(vm, elem, first)
	}

	// Construct a zero-initialized typed array of the specified element length.
	nF, ok, err := toIndex(first)
	if err != nil {
		return runtime.UndefValue(), err
	}
	if !ok {
		return runtime.UndefValue(), vm.RangeError("Invalid typed array length")
	}
	id, err := allocTyped(vm, elem, int(nF))
	if err != nil {
		return runtime.UndefValue(), err
	}
	return runtime.ObjValue(id), nil
}

func constructFromSource(vm *runtime.VM, elem runtime.Elem, src runtime.Value) (runtime.Value, error) {
	// Copy elements from another TypedArray or an array-like object.
	if srcView, ok := AsView(vm, src); ok && srcView.Elem != runtime.ElemDataView {
		id, err := allocTyped(vm, elem, srcView.Len)
		if err != nil {
			return runtime.UndefValue(), err
		}
		for i := 0; i < srcView.Len; i++ {
			v := getElem(vm, &srcView, i)
			if err := setElem(vm, vm.Obj(id).BytesData, i, v); err != nil {
				return runtime.UndefValue(), err
			}
		}
		return runtime.ObjValue(id), nil
	}
	items, err := object.ArrayLike(vm, src)
	if err != nil {
		return runtime.UndefValue(), err
	}
	id, err := allocTyped(vm, elem, len(items))
	if err != nil {
		return runtime.UndefValue(), err
	}
	for i, item := range items {
		if err := setElem(vm, vm.Obj(id).BytesData, i, item); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return runtime.ObjValue(id), nil
}

func typedFrom(vm *runtime.VM, _ runtime.Value, args []runtime.Value, callee runtime.Id) (runtime.Value, error) {
	// Collect the source items.
	elem := elemOf(vm, callee)
	items, err := object.ArrayLike(vm, runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}

	// Allocate the result, and store each item, mapped first when a map function
	// is given.
	mapFn := runtime.Arg(args, 1)
	thisArg := runtime.Arg(args, 2)
	id, err := allocTyped(vm, elem, len(items))
	if err != nil {
		return runtime.UndefValue(), err
	}
	for i, item := range items {
		val := item
		if !mapFn.IsUndef() {
			val, err = vm.Call(mapFn, thisArg, []runtime.Value{item, runtime.NumValue(float64(i))})
			if err != nil {
				return runtime.UndefValue(), err
			}
		}
		if err := setElem(vm, vm.Obj(id).BytesData, i, val); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return runtime.ObjValue(id), nil
}

func typedOf(vm *runtime.VM, _ runtime.Value, args []runtime.Value, callee runtime.Id) (runtime.Value, error) {
	// Allocate the result and store each argument in it.
	elem := elemOf(vm, callee)
	id, err := allocTyped(vm, elem, len(args))
	if err != nil {
		return runtime.UndefValue(), err
	}
	for i, a := range args {
		if err := setElem(vm, vm.Obj(id).BytesData, i, a); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return runtime.ObjValue(id), nil
}

func requireTyped(vm *runtime.VM, this runtime.Value, name string) (runtime.Id, *runtime.Bytes, error) {
	if !this.IsObj() {
		return 0, nil, vm.TypeError("Method " + name + " called on incompatible receiver")
	}
	o := vm.Obj(this.Obj)
	if o == nil || o.Kind != runtime.ObjBytes || o.BytesData == nil ||
		o.BytesData.Elem == runtime.ElemArrayBuffer || o.BytesData.Elem == runtime.ElemDataView {
		return 0, nil, vm.TypeError("Method " + name + " called on incompatible receiver")
	}
	return this.Obj, o.BytesData, nil
}

// GetElement reads element i from a TypedArray view in little-endian host byte order.
func getElem(vm *runtime.VM, b *runtime.Bytes, i int) runtime.Value {
	sz := b.Elem.Size()
	off := b.Start + i*sz
	return readBytes(b.Elem, vm.StorageBytes(b.Store)[off:off+sz], true)
}

func setElem(vm *runtime.VM, b *runtime.Bytes, i int, v runtime.Value) error {
	sz := b.Elem.Size()
	off := b.Start + i*sz
	return writeBytes(vm, b.Elem, vm.StorageBytes(b.Store)[off:off+sz], v, true)
}

func typedAt(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Convert the index to an integer, counting a negative one from the end, and
	// return undefined when it is out of range. The range check runs in float64
	// so an infinite or huge index is never converted to int.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.at")
	if err != nil {
		return runtime.UndefValue(), err
	}
	n, err := runtime.NumberOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	k := runtime.ToInteger(n)
	if k < 0 {
		k += float64(b.Len)
	}
	if k < 0 || k >= float64(b.Len) {
		return runtime.UndefValue(), nil
	}
	return getElem(vm, b, int(k)), nil
}

func typedSlice(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver and clamp the range.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.slice")
	if err != nil {
		return runtime.UndefValue(), err
	}
	start, end, err := clampRange(b.Len, runtime.Arg(args, 0), runtime.Arg(args, 1))
	if err != nil {
		return runtime.UndefValue(), err
	}

	// Allocate the result and copy the bytes of the range into it.
	id, err := allocTyped(vm, b.Elem, end-start)
	if err != nil {
		return runtime.UndefValue(), err
	}
	sz := b.Elem.Size()
	copy(vm.StorageBytes(vm.Obj(id).BytesData.Store), vm.StorageBytes(b.Store)[b.Start+start*sz:b.Start+end*sz])
	return runtime.ObjValue(id), nil
}

func typedSubarray(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver and clamp the range, then return a new view
	// over the same storage.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.subarray")
	if err != nil {
		return runtime.UndefValue(), err
	}
	start, end, err := clampRange(b.Len, runtime.Arg(args, 0), runtime.Arg(args, 1))
	if err != nil {
		return runtime.UndefValue(), err
	}
	id := vm.Alloc(vm.Realm.TypedProto(b.Elem), runtime.ObjBytes)
	vm.Obj(id).BytesData = &runtime.Bytes{
		Store: b.Store,
		Start: b.Start + start*b.Elem.Size(),
		Len:   end - start,
		Elem:  b.Elem,
	}
	return runtime.ObjValue(id), nil
}

func typedSet(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver and convert the offset.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.set")
	if err != nil {
		return runtime.UndefValue(), err
	}
	offF, ok, err := toIndex(runtime.Arg(args, 1))
	if err != nil {
		return runtime.UndefValue(), err
	}
	if !ok {
		return runtime.UndefValue(), vm.RangeError("offset is out of bounds")
	}

	// Copy from another typed array, through a snapshot so that overlapping ranges
	// behave like memmove.
	offset := int(offF)
	src := runtime.Arg(args, 0)
	if srcView, ok := AsView(vm, src); ok && srcView.Elem != runtime.ElemDataView {
		if offset+srcView.Len > b.Len {
			return runtime.UndefValue(), vm.RangeError("offset is out of bounds")
		}
		// Copy via snapshot slice so overlapping subarrays behave like memmove.
		vals := make([]runtime.Value, srcView.Len)
		for i := 0; i < srcView.Len; i++ {
			vals[i] = getElem(vm, &srcView, i)
		}
		for i, v := range vals {
			if err := setElem(vm, b, offset+i, v); err != nil {
				return runtime.UndefValue(), err
			}
		}
		return runtime.UndefValue(), nil
	}

	// Otherwise copy from an array-like source.
	items, err := object.ArrayLike(vm, src)
	if err != nil {
		return runtime.UndefValue(), err
	}
	if offset+len(items) > b.Len {
		return runtime.UndefValue(), vm.RangeError("offset is out of bounds")
	}
	for i, v := range items {
		if err := setElem(vm, b, offset+i, v); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return runtime.UndefValue(), nil
}

func typedFill(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver, clamp the range, and store the value in
	// every element of it.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.fill")
	if err != nil {
		return runtime.UndefValue(), err
	}
	start, end, err := clampRange(b.Len, runtime.Arg(args, 1), runtime.Arg(args, 2))
	if err != nil {
		return runtime.UndefValue(), err
	}
	val := runtime.Arg(args, 0)
	for i := start; i < end; i++ {
		if err := setElem(vm, b, i, val); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return this, nil
}

func typedReverse(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.reverse")
	if err != nil {
		return runtime.UndefValue(), err
	}
	reverseInPlace(vm, b)
	return this, nil
}

func reverseInPlace(vm *runtime.VM, b *runtime.Bytes) {
	sz := b.Elem.Size()
	raw := vm.StorageBytes(b.Store)[b.Start : b.Start+b.ByteLen()]
	tmp := make([]byte, sz)
	for i, j := 0, b.Len-1; i < j; i, j = i+1, j-1 {
		copy(tmp, raw[i*sz:(i+1)*sz])
		copy(raw[i*sz:(i+1)*sz], raw[j*sz:(j+1)*sz])
		copy(raw[j*sz:(j+1)*sz], tmp)
	}
}

func typedToReversed(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	copied, err := typedSlice(vm, this, nil, 0)
	if err != nil {
		return runtime.UndefValue(), err
	}
	reverseInPlace(vm, vm.Obj(copied.Obj).BytesData)
	return copied, nil
}

func typedSort(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.sort")
	if err != nil {
		return runtime.UndefValue(), err
	}
	if err := sortInPlace(vm, b, runtime.Arg(args, 0)); err != nil {
		return runtime.UndefValue(), err
	}
	return this, nil
}

func typedToSorted(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	copied, err := typedSlice(vm, this, nil, 0)
	if err != nil {
		return runtime.UndefValue(), err
	}
	if err := sortInPlace(vm, vm.Obj(copied.Obj).BytesData, runtime.Arg(args, 0)); err != nil {
		return runtime.UndefValue(), err
	}
	return copied, nil
}

func sortInPlace(vm *runtime.VM, b *runtime.Bytes, cmp runtime.Value) error {
	// Extract elements, sort stably using numeric order or comparator, and write back.
	vals := make([]runtime.Value, b.Len)
	for i := 0; i < b.Len; i++ {
		vals[i] = getElem(vm, b, i)
	}
	var sortErr error
	sort.SliceStable(vals, func(i, j int) bool {
		if sortErr != nil {
			return false
		}
		if !cmp.IsUndef() {
			res, err := vm.Call(cmp, runtime.UndefValue(), []runtime.Value{vals[i], vals[j]})
			if err != nil {
				sortErr = err
				return false
			}
			n, err := runtime.NumberOf(res)
			if err != nil {
				sortErr = err
				return false
			}
			return n < 0
		}
		return numericLess(vals[i], vals[j])
	})
	if sortErr != nil {
		return sortErr
	}
	for i, v := range vals {
		if err := setElem(vm, b, i, v); err != nil {
			return err
		}
	}
	return nil
}

func numericLess(a, b runtime.Value) bool {
	// Order BigInts by value, put NaN last, and put negative zero before positive
	// zero.
	if a.Kind == runtime.KindBig && b.Kind == runtime.KindBig {
		return a.Big.Value.Cmp(b.Big.Value) < 0
	}
	if math.IsNaN(a.Num) {
		return false
	}
	if math.IsNaN(b.Num) {
		return true
	}
	if a.Num == 0 && b.Num == 0 {
		return math.Signbit(a.Num) && !math.Signbit(b.Num)
	}
	return a.Num < b.Num
}

func typedWith(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.with")
	if err != nil {
		return runtime.UndefValue(), err
	}
	idxF, err := runtime.NumberOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}

	// Resolve the index, counting a negative one from the end, and reject one out
	// of range. The range check runs in float64 so an infinite or huge index is
	// never converted to int.
	rel := runtime.ToInteger(idxF)
	if rel < 0 {
		rel += float64(b.Len)
	}
	if rel < 0 || rel >= float64(b.Len) {
		return runtime.UndefValue(), vm.RangeError("Invalid typed array index")
	}
	idx := int(rel)

	// Copy the array and replace the element.
	copied, err := typedSlice(vm, this, nil, 0)
	if err != nil {
		return runtime.UndefValue(), err
	}
	if err := setElem(vm, vm.Obj(copied.Obj).BytesData, idx, runtime.Arg(args, 1)); err != nil {
		return runtime.UndefValue(), err
	}
	return copied, nil
}

func typedCopyWithin(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Shift a subrange within the same backing storage using overlapping-safe copy.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.copyWithin")
	if err != nil {
		return runtime.UndefValue(), err
	}
	tF, err := runtime.NumberOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	to := clampIndex(runtime.ToInteger(tF), b.Len)

	// Clamp the source range, and limit the count to what fits after the
	// destination.
	from, final, err := clampRange(b.Len, runtime.Arg(args, 1), runtime.Arg(args, 2))
	if err != nil {
		return runtime.UndefValue(), err
	}
	count := final - from
	if to+count > b.Len {
		count = b.Len - to
	}
	if count > 0 {
		sz := b.Elem.Size()
		raw := vm.StorageBytes(b.Store)[b.Start : b.Start+b.ByteLen()]
		copy(raw[to*sz:(to+count)*sz], raw[from*sz:(from+count)*sz])
	}
	return this, nil
}

func typedIndexOf(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver and resolve the start index, then return the
	// first element strictly equal to the search value.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.indexOf")
	if err != nil {
		return runtime.UndefValue(), err
	}
	search := runtime.Arg(args, 0)
	from := 0
	if fromArg := runtime.Arg(args, 1); !fromArg.IsUndef() {
		n, err := runtime.NumberOf(fromArg)
		if err != nil {
			return runtime.UndefValue(), err
		}
		from = clampIndex(runtime.ToInteger(n), b.Len)
	}
	for i := from; i < b.Len; i++ {
		el := getElem(vm, b, i)
		if el.Kind == search.Kind && el.Kind == runtime.KindNum && !math.IsNaN(el.Num) && el.Num == search.Num {
			return runtime.NumValue(float64(i)), nil
		}
		if el.Kind == runtime.KindBig && search.Kind == runtime.KindBig && el.Big.Value.Cmp(search.Big.Value) == 0 {
			return runtime.NumValue(float64(i)), nil
		}
	}
	return runtime.NumValue(-1), nil
}

func typedLastIndexOf(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver and resolve the start index, then return the
	// last element strictly equal to the search value.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.lastIndexOf")
	if err != nil {
		return runtime.UndefValue(), err
	}
	if b.Len == 0 {
		return runtime.NumValue(-1), nil
	}
	search := runtime.Arg(args, 0)
	from := b.Len - 1
	if len(args) >= 2 {
		n, err := runtime.NumberOf(args[1])
		if err != nil {
			return runtime.UndefValue(), err
		}
		// Clamp in float64 so an infinite or huge index is never converted to int;
		// a start below -length leaves no element to search.
		k := runtime.ToInteger(n)
		if k < 0 {
			k = max(float64(b.Len)+k, -1)
		}
		from = int(min(k, float64(b.Len-1)))
	}
	for i := from; i >= 0; i-- {
		el := getElem(vm, b, i)
		if el.Kind == search.Kind && el.Kind == runtime.KindNum && !math.IsNaN(el.Num) && el.Num == search.Num {
			return runtime.NumValue(float64(i)), nil
		}
		if el.Kind == runtime.KindBig && search.Kind == runtime.KindBig && el.Big.Value.Cmp(search.Big.Value) == 0 {
			return runtime.NumValue(float64(i)), nil
		}
	}
	return runtime.NumValue(-1), nil
}

func typedIncludes(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver and resolve the start index, then report
	// whether an element equals the search value, treating NaN as equal to itself.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.includes")
	if err != nil {
		return runtime.UndefValue(), err
	}
	search := runtime.Arg(args, 0)
	from := 0
	if fromArg := runtime.Arg(args, 1); !fromArg.IsUndef() {
		n, err := runtime.NumberOf(fromArg)
		if err != nil {
			return runtime.UndefValue(), err
		}
		from = clampIndex(runtime.ToInteger(n), b.Len)
	}
	for i := from; i < b.Len; i++ {
		if runtime.SameValueZero(getElem(vm, b, i), search) {
			return runtime.BoolValue(true), nil
		}
	}
	return runtime.BoolValue(false), nil
}

func typedJoin(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver and take the separator, then join the
	// elements as strings.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.join")
	if err != nil {
		return runtime.UndefValue(), err
	}
	sep := ","
	if sepArg := runtime.Arg(args, 0); !sepArg.IsUndef() {
		sep, err = runtime.StringOf(sepArg)
		if err != nil {
			return runtime.UndefValue(), err
		}
	}
	parts := make([]string, b.Len)
	for i := 0; i < b.Len; i++ {
		s, err := runtime.StringOf(getElem(vm, b, i))
		if err != nil {
			return runtime.UndefValue(), err
		}
		parts[i] = s
	}
	return runtime.StrValue(strings.Join(parts, sep)), nil
}

func typedToString(vm *runtime.VM, this runtime.Value, _ []runtime.Value, callee runtime.Id) (runtime.Value, error) {
	return typedJoin(vm, this, nil, callee)
}

func typedIter(vm *runtime.VM, this runtime.Value, name string, kind runtime.IterKind) (runtime.Value, error) {
	// Require a typed array receiver and allocate an iterator over it.
	id, _, err := requireTyped(vm, this, name)
	if err != nil {
		return runtime.UndefValue(), err
	}
	iterID := vm.Alloc(vm.Realm.IterProto, runtime.ObjExoticIter)
	it := vm.Obj(iterID)
	it.IterTarget = id
	it.IterKind = kind
	return runtime.ObjValue(iterID), nil
}

func typedKeys(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return typedIter(vm, this, "TypedArray.prototype.keys", runtime.IterKeys)
}

func typedValues(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return typedIter(vm, this, "TypedArray.prototype.values", runtime.IterValues)
}

func typedEntries(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return typedIter(vm, this, "TypedArray.prototype.entries", runtime.IterEntries)
}

func typedMap(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver, then store the callback result for each
	// element in a new typed array of the same type.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.map")
	if err != nil {
		return runtime.UndefValue(), err
	}
	cb, thisArg := runtime.Arg(args, 0), runtime.Arg(args, 1)
	outID, err := allocTyped(vm, b.Elem, b.Len)
	if err != nil {
		return runtime.UndefValue(), err
	}
	for i := 0; i < b.Len; i++ {
		res, err := vm.Call(cb, thisArg, []runtime.Value{getElem(vm, b, i), runtime.NumValue(float64(i)), this})
		if err != nil {
			return runtime.UndefValue(), err
		}
		if err := setElem(vm, vm.Obj(outID).BytesData, i, res); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return runtime.ObjValue(outID), nil
}

func typedFilter(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.filter")
	if err != nil {
		return runtime.UndefValue(), err
	}

	// Keep the elements the callback accepts.
	cb, thisArg := runtime.Arg(args, 0), runtime.Arg(args, 1)
	var kept []runtime.Value
	for i := 0; i < b.Len; i++ {
		el := getElem(vm, b, i)
		res, err := vm.Call(cb, thisArg, []runtime.Value{el, runtime.NumValue(float64(i)), this})
		if err != nil {
			return runtime.UndefValue(), err
		}
		if res.Truthy() {
			kept = append(kept, el)
		}
	}

	// Copy the kept elements into a new typed array of the same type.
	outID, err := allocTyped(vm, b.Elem, len(kept))
	if err != nil {
		return runtime.UndefValue(), err
	}
	for i, v := range kept {
		if err := setElem(vm, vm.Obj(outID).BytesData, i, v); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return runtime.ObjValue(outID), nil
}

func typedForEach(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver and call the callback on each element.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.forEach")
	if err != nil {
		return runtime.UndefValue(), err
	}
	cb, thisArg := runtime.Arg(args, 0), runtime.Arg(args, 1)
	for i := 0; i < b.Len; i++ {
		if _, err := vm.Call(cb, thisArg, []runtime.Value{getElem(vm, b, i), runtime.NumValue(float64(i)), this}); err != nil {
			return runtime.UndefValue(), err
		}
	}
	return runtime.UndefValue(), nil
}

func typedSome(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver, then return true at the first element the
	// callback accepts.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.some")
	if err != nil {
		return runtime.UndefValue(), err
	}
	cb, thisArg := runtime.Arg(args, 0), runtime.Arg(args, 1)
	for i := 0; i < b.Len; i++ {
		res, err := vm.Call(cb, thisArg, []runtime.Value{getElem(vm, b, i), runtime.NumValue(float64(i)), this})
		if err != nil {
			return runtime.UndefValue(), err
		}
		if res.Truthy() {
			return runtime.BoolValue(true), nil
		}
	}
	return runtime.BoolValue(false), nil
}

func typedEvery(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver, then return false at the first element the
	// callback rejects.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.every")
	if err != nil {
		return runtime.UndefValue(), err
	}
	cb, thisArg := runtime.Arg(args, 0), runtime.Arg(args, 1)
	for i := 0; i < b.Len; i++ {
		res, err := vm.Call(cb, thisArg, []runtime.Value{getElem(vm, b, i), runtime.NumValue(float64(i)), this})
		if err != nil {
			return runtime.UndefValue(), err
		}
		if !res.Truthy() {
			return runtime.BoolValue(false), nil
		}
	}
	return runtime.BoolValue(true), nil
}

func typedFind(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver, then return the first element the callback
	// accepts.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.find")
	if err != nil {
		return runtime.UndefValue(), err
	}
	cb, thisArg := runtime.Arg(args, 0), runtime.Arg(args, 1)
	for i := 0; i < b.Len; i++ {
		el := getElem(vm, b, i)
		res, err := vm.Call(cb, thisArg, []runtime.Value{el, runtime.NumValue(float64(i)), this})
		if err != nil {
			return runtime.UndefValue(), err
		}
		if res.Truthy() {
			return el, nil
		}
	}
	return runtime.UndefValue(), nil
}

func typedFindIndex(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver, then return the index of the first element
	// the callback accepts.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.findIndex")
	if err != nil {
		return runtime.UndefValue(), err
	}
	cb, thisArg := runtime.Arg(args, 0), runtime.Arg(args, 1)
	for i := 0; i < b.Len; i++ {
		res, err := vm.Call(cb, thisArg, []runtime.Value{getElem(vm, b, i), runtime.NumValue(float64(i)), this})
		if err != nil {
			return runtime.UndefValue(), err
		}
		if res.Truthy() {
			return runtime.NumValue(float64(i)), nil
		}
	}
	return runtime.NumValue(-1), nil
}

func typedFindLast(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver, then return the last element the callback
	// accepts.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.findLast")
	if err != nil {
		return runtime.UndefValue(), err
	}
	cb, thisArg := runtime.Arg(args, 0), runtime.Arg(args, 1)
	for i := b.Len - 1; i >= 0; i-- {
		el := getElem(vm, b, i)
		res, err := vm.Call(cb, thisArg, []runtime.Value{el, runtime.NumValue(float64(i)), this})
		if err != nil {
			return runtime.UndefValue(), err
		}
		if res.Truthy() {
			return el, nil
		}
	}
	return runtime.UndefValue(), nil
}

func typedFindLastIndex(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a typed array receiver, then return the index of the last element
	// the callback accepts.
	_, b, err := requireTyped(vm, this, "TypedArray.prototype.findLastIndex")
	if err != nil {
		return runtime.UndefValue(), err
	}
	cb, thisArg := runtime.Arg(args, 0), runtime.Arg(args, 1)
	for i := b.Len - 1; i >= 0; i-- {
		res, err := vm.Call(cb, thisArg, []runtime.Value{getElem(vm, b, i), runtime.NumValue(float64(i)), this})
		if err != nil {
			return runtime.UndefValue(), err
		}
		if res.Truthy() {
			return runtime.NumValue(float64(i)), nil
		}
	}
	return runtime.NumValue(-1), nil
}

func typedReduceImpl(vm *runtime.VM, this runtime.Value, args []runtime.Value, right bool) (runtime.Value, error) {
	// Pick the method name, require a typed array receiver, and reject an empty
	// array with no initial value.
	name := "TypedArray.prototype.reduce"
	if right {
		name = "TypedArray.prototype.reduceRight"
	}
	_, b, err := requireTyped(vm, this, name)
	if err != nil {
		return runtime.UndefValue(), err
	}
	cb := runtime.Arg(args, 0)
	hasInit := len(args) >= 2
	if b.Len == 0 && !hasInit {
		return runtime.UndefValue(), vm.TypeError("Reduce of empty array with no initial value")
	}

	// Fold elements left-to-right or right-to-left.
	var acc runtime.Value
	startIdx := 0
	step := 1
	endIdx := b.Len
	if right {
		startIdx = b.Len - 1
		step = -1
		endIdx = -1
	}
	if hasInit {
		acc = args[1]
	} else {
		acc = getElem(vm, b, startIdx)
		startIdx += step
	}
	for i := startIdx; i != endIdx; i += step {
		acc, err = vm.Call(cb, runtime.UndefValue(), []runtime.Value{acc, getElem(vm, b, i), runtime.NumValue(float64(i)), this})
		if err != nil {
			return runtime.UndefValue(), err
		}
	}
	return acc, nil
}

func typedReduce(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return typedReduceImpl(vm, this, args, false)
}

func typedReduceRight(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	return typedReduceImpl(vm, this, args, true)
}
