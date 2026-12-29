// Package array implements JavaScript Array and Array.prototype methods.
package array

import (
	"math"
	"slices"
	"strconv"
	"strings"

	jsbytes "github.com/aperturerobotics/isojs/builtins/bytes"
	"github.com/aperturerobotics/isojs/vm"
)

// Setup registers the Array constructor, static methods, and Array.prototype methods in v.
func Setup(v *vm.VM) {
	// Wire the Array constructor and static methods.
	ap := v.Realm.ArrayProto
	ctor := v.Ctor("Array", 1, arrayCtor, ap, vm.UndefVal())
	v.Methods(ctor.Obj(), []vm.MethodSpec{
		{Name: "isArray", Length: 1, Fn: arrayIsArray, BorrowsArgs: true, Fast: arrayIsArrayFast},
		{Name: "of", Length: 0, Fn: arrayOf, BorrowsArgs: true},
		{Name: "from", Length: 1, Fn: arrayFrom, BorrowsArgs: true},
	})

	// Register Array.prototype methods in psychoscript's array::setup order,
	// which fixes the prototype's key order.
	v.Methods(ap, []vm.MethodSpec{
		{Name: "join", Length: 1, Fn: aJoin, BorrowsArgs: true},
		{Name: "toString", Length: 0, Fn: aToString, BorrowsArgs: true},
		{Name: "includes", Length: 1, Fn: integers(aIncludes, 1), BorrowsArgs: true, Fast: searchFast(true)},
		{Name: "indexOf", Length: 1, Fn: integers(aIndexOf, 1), BorrowsArgs: true, Fast: searchFast(false)},
		{Name: "lastIndexOf", Length: 1, Fn: integers(aLastIndexOf, 1), BorrowsArgs: true, Fast: lastIndexFast},
		{Name: "at", Length: 1, Fn: integers(aAt, 0), BorrowsArgs: true, Fast: atFast},
		{Name: "slice", Length: 2, Fn: integers(aSlice, 0, 1), BorrowsArgs: true},
		{Name: "concat", Length: 1, Fn: aConcat, BorrowsArgs: true},
		{Name: "flat", Length: 0, Fn: integers(aFlat, 0), BorrowsArgs: true},
		{Name: "reverse", Length: 0, Fn: aReverse, BorrowsArgs: true},
		{Name: "sort", Length: 1, Fn: aSort, BorrowsArgs: true},
		{Name: "toSorted", Length: 1, Fn: aToSorted, BorrowsArgs: true},
		{Name: "toReversed", Length: 0, Fn: aToReversed, BorrowsArgs: true},
		{Name: "with", Length: 2, Fn: integers(aWith, 0), BorrowsArgs: true},
		{Name: "push", Length: 1, Fn: aPush, BorrowsArgs: true, Fast: aPushFast},
		{Name: "unshift", Length: 1, Fn: aUnshift, BorrowsArgs: true},
		{Name: "pop", Length: 0, Fn: aPop, BorrowsArgs: true, Fast: aPopFast},
		{Name: "shift", Length: 0, Fn: aShift, BorrowsArgs: true, Fast: aShiftFast},
		{Name: "splice", Length: 2, Fn: integers(aSplice, 0, 1), BorrowsArgs: true},
		{Name: "toSpliced", Length: 2, Fn: integers(aToSpliced, 0, 1), BorrowsArgs: true},
		{Name: "fill", Length: 1, Fn: integers(aFill, 1, 2), BorrowsArgs: true},
		{Name: "copyWithin", Length: 2, Fn: aCopyWithin},
		{Name: "keys", Length: 0, Fn: aKeys, BorrowsArgs: true},
		{Name: "values", Length: 0, Fn: aValues, BorrowsArgs: true},
		{Name: "entries", Length: 0, Fn: aEntries, BorrowsArgs: true},
		{Name: "map", Length: 1, Fn: aMap, BorrowsArgs: true},
		{Name: "filter", Length: 1, Fn: aFilter, BorrowsArgs: true},
		{Name: "forEach", Length: 1, Fn: aForEach, BorrowsArgs: true},
		{Name: "some", Length: 1, Fn: aSome, BorrowsArgs: true},
		{Name: "every", Length: 1, Fn: aEvery, BorrowsArgs: true},
		{Name: "find", Length: 1, Fn: aFind, BorrowsArgs: true},
		{Name: "findIndex", Length: 1, Fn: aFindIndex, BorrowsArgs: true},
		{Name: "findLast", Length: 1, Fn: aFindLast, BorrowsArgs: true},
		{Name: "findLastIndex", Length: 1, Fn: aFindLastIndex, BorrowsArgs: true},
		{Name: "reduce", Length: 1, Fn: aReduce, BorrowsArgs: true},
		{Name: "reduceRight", Length: 1, Fn: aReduceRight, BorrowsArgs: true},
		{Name: "flatMap", Length: 1, Fn: aFlatMap, BorrowsArgs: true},
		{Name: "toLocaleString", Length: 0, Fn: aToLocaleString, BorrowsArgs: true},
	})

	// Record the built-in join and toString, which an operator's conversion
	// looks through to the array's elements.
	if f := v.GetObj(ap, v.Names.Join); f.Kind == vm.KindObj {
		v.Realm.ArrayJoin = f.Obj()
	}
	if f := v.GetObj(ap, v.Names.ToString); f.Kind == vm.KindObj {
		v.Realm.ArrayToString = f.Obj()
	}

	// Alias Array.prototype[Symbol.iterator] to Array.prototype.values.
	if valuesFn, err := v.Get(ap, v.Atoms.Intern("values")); err == nil {
		v.DefineHidden(ap, vm.SymIterator, valuesFn)
		if valuesFn.Kind == vm.KindObj {
			v.Realm.ArrayValues = valuesFn.Obj()
		}
	}
}

func arrId(v *vm.VM, this vm.Value, method string) (vm.Id, error) {
	// Verify that the receiver is an Array object.
	if this.Kind == vm.KindObj {
		if v.IsArray(this) {
			return this.Obj(), nil
		}
	}
	return vm.InvalidId, v.ThrowTypeError("Array.prototype." + method + " called on incompatible receiver " + v.DescribeValue(this) + ".")
}

// checkMutable is psychoscript's check of what a mutating method's first
// write would hit on a frozen, sealed or non-extensible array. writesLength
// marks the methods that always write length, and growth is how many items
// they add, or remove when negative.
func checkMutable(v *vm.VM, id vm.Id, growth int, writesLength bool) error {
	// An unrestricted array accepts every write.
	obj := v.Obj(id)
	if obj == nil {
		return v.ThrowTypeError("Invalid array.")
	}
	flags := obj.Flags
	if flags&(vm.FlagNonExtensible|vm.FlagSealed|vm.FlagFrozen) == 0 {
		return nil
	}

	// Otherwise report the first write the method would make.
	n := v.ArrayLen(id)
	if growth > 0 && flags&vm.FlagNonExtensible != 0 {
		return v.ThrowTypeError("Cannot add property " + strconv.Itoa(n) + ", object is not extensible.")
	}
	if growth < 0 && n > 0 && flags&vm.FlagSealed != 0 {
		return v.ThrowTypeError("Cannot delete property '" + strconv.Itoa(n-1) + "'.")
	}
	if flags&vm.FlagFrozen != 0 && (n > 0 || writesLength) {
		k := "length"
		if n > 0 {
			k = "0"
		}
		return v.ThrowTypeError("Cannot assign to read only property '" + k + "'.")
	}
	return nil
}

// denseId is arrId for a method that walks every item, as psychoscript's
// dense_id: a sparse receiver is made dense first, or the method throws
// when its length is past v.MaxArrayLength().
func denseId(v *vm.VM, this vm.Value, method string) (vm.Id, error) {
	id, err := arrId(v, this, method)
	if err != nil {
		return vm.InvalidId, err
	}
	if err := v.Densify(id); err != nil {
		return vm.InvalidId, err
	}
	return id, nil
}

// item reads element i of array id, whose object is o (see present), as
// the array holds it: a hole or a missing far element reads as undefined,
// without looking at the prototypes.
func item(v *vm.VM, o *vm.Obj, id vm.Id, i int) vm.Value {
	if items := o.Items; i < len(items) {
		return undefHole(items[i])
	}
	el, _ := v.OwnFarElement(id, i)
	return undefHole(el)
}

// present reads element i of array id, whose object is o, when the array
// holds it as its own, as the callback methods test i in array; holes are
// absent. A walk looks o up once: the heap never moves an object, and a
// callback can neither reset the heap nor free the receiver it was given,
// so o stays the array's for the walk while present reads its items live.
func present(v *vm.VM, o *vm.Obj, id vm.Id, i int) (vm.Value, bool) {
	if items := o.Items; i < len(items) {
		return items[i], !items[i].IsUninit()
	}
	return v.OwnFarElement(id, i)
}

// visitOrder lists the indexes below n a hole-skipping method visits on a
// sparse array: its dense items, then its far elements, so a huge length
// is not walked index by index. It is nil for a dense array, which visits
// every index below n.
func visitOrder(v *vm.VM, id vm.Id, n int) []int {
	// A dense array has no special order, so every index is visited.
	if !v.IsSparse(id) {
		return nil
	}
	order := make([]int, 0, min(len(denseItems(v, id)), n))
	for i := range min(len(denseItems(v, id)), n) {
		order = append(order, i)
	}
	for _, e := range v.SparseTail(id) {
		if e.Index < n {
			order = append(order, e.Index)
		}
	}
	return order
}

// visitAt is the kth index of a walk over n indexes in order, or false
// past its end.
func visitAt(order []int, n, k int) (int, bool) {
	if order == nil {
		return k, k < n
	}
	if k < len(order) {
		return order[k], true
	}
	return 0, false
}

func denseItems(v *vm.VM, id vm.Id) []vm.Value {
	return v.Obj(id).Items
}

// numAt returns the index of the first item at or after from that is the
// number x, or -1. A NaN x matches a NaN item only when nan is set, as
// SameValueZero does for includes; StrictEq for indexOf never matches it.
// Zeros of either sign match each other under both. A hole, undefined and
// every other kind differ from a number, so the scan reads only each item's
// kind and number instead of calling the generic equality per item.
func numAt(items []vm.Value, from int, x float64, nan bool) int {
	// A NaN target looks for a NaN item, if it may match one at all.
	if x != x {
		if !nan {
			return -1
		}
		for i := from; i < len(items); i++ {
			if items[i].Kind == vm.KindNum && items[i].Num != items[i].Num {
				return i
			}
		}
		return -1
	}

	// Any other number compares equal by value.
	for i := from; i < len(items); i++ {
		if items[i].Kind == vm.KindNum && items[i].Num == x {
			return i
		}
	}
	return -1
}

func undefHole(val vm.Value) vm.Value {
	if val.IsUninit() {
		return vm.UndefVal()
	}
	return val
}

func clampRelIndex(v *vm.VM, arg vm.Value, length int, def int) (int, error) {
	// Convert relative index argument per ECMAScript Clamp/RelativeIndex rules.
	if arg.IsUndef() {
		return def, nil
	}
	num, err := v.ToNumber(arg)
	if err != nil {
		return 0, err
	}
	idx := vm.ToInteger(num)

	// Resolve a negative offset from length and clamp to [0, length] in float64,
	// so an infinite or huge index never reaches the int conversion, whose result
	// Go leaves to the platform.
	if idx < 0 {
		return int(max(float64(length)+idx, 0)), nil
	}
	return int(min(idx, float64(length))), nil
}

func arrayCtor(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Single numeric argument creates a sparse array of that length; otherwise wrap args.
	if len(args) == 1 && args[0].Kind == vm.KindNum {
		n := args[0].Num
		// Items are stored densely, so the cap is the VM's item limit.
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 || n > float64(v.MaxArrayLength()) || math.Trunc(n) != n {
			return vm.UndefVal(), v.ThrowRangeError("Invalid array length.")
		}
		// Every element starts as a hole, admitted against the heap limit
		// before the backing is made.
		if err := v.AdmitHeap(int(n), true); err != nil {
			return vm.UndefVal(), err
		}
		holes := v.NewItems(int(n))
		for i := range holes {
			holes[i] = vm.Value{Kind: vm.KindUninit}
		}
		return v.NewArray(holes), nil
	}
	return vm.ObjVal(v.NewArrayCopy(args)), nil
}

// arrayIsArray is Array.isArray.
func arrayIsArray(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	x := vm.Arg(args, 0)
	if v.Revoked(x) {
		return vm.UndefVal(), v.ThrowTypeError("Cannot perform 'IsArray' on a proxy that has been revoked")
	}
	return vm.BoolVal(v.IsArray(v.Unproxied(x))), nil
}

// arrayIsArrayFast is Array.isArray's FastFn; it reads no conversion, so it
// answers every call but one on a Proxy, which may be revoked.
func arrayIsArrayFast(v *vm.VM, _ vm.Value, args []vm.Value, out *vm.Value) bool {
	// Leave a Proxy to the slow path, which can throw.
	x := vm.Arg(args, 0)
	if v.IsArray(x) {
		*out = vm.BoolVal(true)
		return true
	}
	if x.Kind == vm.KindObj && v.Heap.Get(x.Obj()).Kind == vm.ObjProxy {
		return false
	}
	*out = vm.BoolVal(false)
	return true
}

func arrayOf(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return vm.ObjVal(v.NewArrayCopy(args)), nil
}

func arrayFrom(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Validate the source and the optional mapping function.
	src := vm.Arg(args, 0)
	if src.IsNullish() {
		return vm.UndefVal(), v.ThrowTypeError("Cannot convert undefined or null to object.")
	}
	mapFn := vm.Arg(args, 1)
	thisArg := vm.Arg(args, 2)
	if !mapFn.IsUndef() {
		if err := v.RequireCallback(mapFn, "Array.from"); err != nil {
			return vm.UndefVal(), err
		}
	}

	// Read the source's elements, mapping each with its index as it is read
	// through a prepared callback, which takes the arguments in place.
	var each *fromMap
	if !mapFn.IsUndef() {
		each = &fromMap{run: v.PrepareCallback(mapFn), this: thisArg}
		defer each.run.Release()
	}
	out, err := collectArrayLike(v, src, each)
	if err != nil {
		return vm.UndefVal(), err
	}
	return v.NewArray(out), nil
}

// fromMap calls Array.from's mapping function through the VM's prepared
// callback frame, writing the value and its index straight into the
// callee's slots and leaving the result in run.Result, as iterCallback
// does for the array methods. An index past the callee's declared
// parameters has no slot and is never built.
type fromMap struct {
	run  vm.CallbackRunner
	this vm.Value
}

// call invokes the mapping function with (x, i).
func (m *fromMap) call(x vm.Value, i int) error {
	w := m.run.Args(2)
	switch len(w) {
	case 2:
		w[1] = vm.NumVal(float64(i))
		fallthrough
	case 1:
		w[0] = x
	}
	return m.run.Run(m.this)
}

// collectArrayLike reads src's elements as Array.from does, passing each
// with its index to each as it is read and keeping what each returns; a nil
// each keeps the elements as they are. An
// iterable is stepped one value at a time, so each sees the iterator's
// effects in order, and the iterator is closed when each fails.
//
// It spends what psychoscript's Array.from does: an iterable, or an
// array-like with each, hands its work on to a prelude loop, which costs a
// back-edge per value and ends with BytecodeBuiltin; an array-like without
// each is read by the native alone.
func collectArrayLike(v *vm.VM, src vm.Value, each *fromMap) ([]vm.Value, error) {
	// Support strings, arrays, byte views, and generic array-like objects with length.
	var out []vm.Value
	looped := false

	// Hold each kept value while the reads call the program, as
	// psychoscript pushes each onto its result array, so a measure in a
	// later read or mapping call counts it. The mark holds nothing.
	mark := v.Hold(vm.UndefVal())
	defer v.Release(mark)
	handoff := func() {
		looped = true
		v.Fuel(vm.NativeFuel + vm.FnFuel)
	}
	add := func(x vm.Value) error {
		// Keep x as it is, or what each makes of it, copied from the
		// runner's result straight into its slot.
		if each != nil {
			if err := each.call(x, len(out)); err != nil {
				return err
			}
			out = append(out, vm.Value{})
			each.run.ResultTo(&out[len(out)-1])
		} else {
			out = append(out, x)
		}
		if kept := out[len(out)-1]; kept.Kind == vm.KindObj || kept.Kind == vm.KindStr || kept.Kind == vm.KindBig {
			v.Hold(kept)
		}
		if looped {
			v.FuelStep()
		}
		return nil
	}

	// A string is iterated by code point.
	if src.Kind == vm.KindStr {
		handoff()
		for _, r := range v.Text(src.Str()) {
			if err := add(v.StrVal(string(r))); err != nil {
				return nil, err
			}
		}
		v.BytecodeBuiltin()
		return out, nil
	}
	if src.Kind != vm.KindObj || v.Obj(src.Obj()).Kind == vm.ObjPromise || v.IsNamespace(src) {
		// A promise iterates nothing and a namespace is not data, so neither
		// they nor a primitive is a source.
		if src.Kind != vm.KindObj || v.IsNamespace(src) || !v.IsIterable(src) {
			return nil, v.Throw(v.InvalidData("Array.from expects an iterable or array-like value, received " + v.DescribeValue(src) + "."))
		}
	}

	// An iterable follows the iterator protocol, which walks an array whose
	// Symbol.iterator is still the built-in one. Any method that is not
	// nullish makes src iterable, as psychoscript's is_iterable, so one that
	// is not a function throws when the walk opens it.
	iter, err := v.Get(src.Obj(), vm.SymIterator)
	if err != nil {
		return nil, err
	}
	if !iter.IsNullish() {
		// psychoscript pushes each value onto the result, which fails
		// once it passes the largest array.
		handoff()
		if v.IsArray(src) && v.ArrayLen(src.Obj()) > v.MaxArrayLength() {
			return nil, v.ThrowRangeError("Invalid array length.")
		}
		if n := v.SizeHint(src); n > 0 {
			out = make([]vm.Value, 0, n)
		}
		err := v.EachIterable(src, func(x vm.Value) error {
			if len(out) >= v.MaxArrayLength() {
				return v.ThrowRangeError("Invalid array length.")
			}
			return add(x)
		})
		if err != nil {
			return nil, err
		}
		if out == nil {
			out = []vm.Value{}
		}
		v.BytecodeBuiltin()
		return out, nil
	}

	// An array with no iterator method, in a realm without the builtins,
	// reads its elements, looping as an array-like does.
	if v.IsArray(src) {
		if each != nil {
			handoff()
		}
		if err := v.Densify(src.Obj()); err != nil {
			return nil, err
		}
		for _, item := range slices.Clone(denseItems(v, src.Obj())) {
			if err := add(undefHole(item)); err != nil {
				return nil, err
			}
		}
		return endLoop(v, out, looped), nil
	}
	if bd, ok := v.AsBytes(src.Obj()); ok {
		if each != nil {
			handoff()
		}
		for _, b := range slices.Clone(bd.Slice()) {
			if err := add(vm.NumVal(float64(b))); err != nil {
				return nil, err
			}
		}
		return endLoop(v, out, looped), nil
	}

	// Any other object is array-like: read its length as a number. As in
	// psychoscript, a program getter for it is not called: it fails, or with
	// a mapping function, reads as undefined.
	lenVal := vm.UndefVal()
	if v.ProgramGetter(src.Obj(), v.Names.Length) {
		if each == nil {
			return nil, v.UnreachableAccessor(v.Names.Length)
		}
	} else if lenVal, err = v.Get(src.Obj(), v.Names.Length); err != nil {
		return nil, err
	}
	num, err := v.ToNumber(lenVal)
	if err != nil {
		return nil, err
	}

	// An array-like longer than an array may be fails before any read.
	length := math.Max(0, vm.ToInteger(num))
	if length > float64(v.MaxArrayLength()) {
		return nil, v.ThrowRangeError("Invalid array length.")
	}
	if each != nil {
		handoff()
	}

	// Read each element when it is read: psychoscript reads none, giving
	// undefined, when the object has no own index property, and fails on a
	// program getter.
	n := int(length)
	indexed := v.HasOwnIndex(src.Obj())
	out = make([]vm.Value, 0, n)
	for i := 0; i < n; i++ {
		el := vm.UndefVal()
		if indexed {
			key := v.Atoms.Intern(strconv.Itoa(i))
			if v.ProgramGetter(src.Obj(), key) {
				return nil, v.UnreachableAccessor(key)
			}
			if el, err = v.Get(src.Obj(), key); err != nil {
				return nil, err
			}
		}
		if err := add(el); err != nil {
			return nil, err
		}
	}
	return endLoop(v, out, looped), nil
}

// endLoop ends a collection that handed its work on to a prelude loop with
// BytecodeBuiltin, and returns out.
func endLoop(v *vm.VM, out []vm.Value, looped bool) []vm.Value {
	if looped {
		v.BytecodeBuiltin()
	}
	return out
}

// Join formats the elements of array id separated by sep, returning "" on cycles.
func Join(v *vm.VM, id vm.Id, sep string) (string, error) {
	b, err := appendJoin(v, nil, id, sep, nil)
	return string(b), err
}

// joinFrame is an array being joined and the frame of the join that
// reached it: a chain on the stack of the arrays a nested join is inside,
// which costs no allocation as a slice of them did.
type joinFrame struct {
	id vm.Id
	up *joinFrame
}

// joinHint is the text size a join of n elements by sep reserves: a
// separator and, for most elements, a character or two per element, up to
// 4 KiB, so a join of small numbers or characters fills its buffer once and
// one of many empty elements reserves no more than that before it grows.
func joinHint(n int, sep string) int {
	return min(n*(len(sep)+2), 4096)
}

// tryJoinPlainStrings joins a dense array whose elements are all strings,
// null, undefined, or holes in one exact-sized allocation. It preserves
// BudgetPoint and MaxStringLen checks and reports whether the joined bytes
// are all ASCII.
func tryJoinPlainStrings(v *vm.VM, dst []byte, items []vm.Value, sep string) (out []byte, ascii bool, handled bool, err error) {
	// Verify every element is a string or nullish before mutating or budgeting.
	n := len(items)
	for i := range n {
		if el := items[i]; el.Kind != vm.KindStr && !el.IsNullish() {
			return dst, false, false, nil
		}
	}

	// Measure exact output length while enforcing budget points and MaxStringLen in order.
	allASCII := vm.IsASCIIString(sep)
	total := 0
	for i := range n {
		if err := v.BudgetPoint(i, 1023); err != nil {
			return dst, false, true, err
		}
		if i > 0 {
			total += len(sep)
		}
		if el := items[i]; el.Kind == vm.KindStr {
			s, isASCII := v.TextAndASCII(el.Str())
			if !isASCII {
				allASCII = false
			}
			total += len(s)
		}
		if len(dst)+total > vm.MaxStringLen {
			return dst, false, true, v.ThrowRangeError("Invalid string length")
		}
	}

	// Copy every element into one exact-sized buffer.
	b := slices.Grow(dst, total)
	for i := range n {
		if i > 0 {
			b = append(b, sep...)
		}
		if el := items[i]; el.Kind == vm.KindStr {
			b = append(b, v.Text(el.Str())...)
		}
	}
	return b, allASCII, true, nil
}

// appendJoin appends the join of array id by sep to dst, inside the joins
// of up, and returns the extended buffer. Nested arrays append to the same
// buffer, so a join builds its text in one place.
func appendJoin(v *vm.VM, dst []byte, id vm.Id, sep string, up *joinFrame) ([]byte, error) {
	// Detect re-entrant cycles and append nothing per ECMAScript.
	for f := up; f != nil; f = f.up {
		if f.id == id {
			return dst, nil
		}
	}
	here := joinFrame{id: id, up: up}
	if err := v.Densify(id); err != nil {
		return dst, err
	}

	// Use the exact-sized fast path when every element is a string or nullish.
	items := denseItems(v, id)
	if b, _, ok, err := tryJoinPlainStrings(v, dst, items, sep); ok {
		return b, err
	}

	// Join the elements, reading the items afresh on each step since a conversion
	// can change the array. Null, undefined and holes join as nothing.
	n := len(items)
	b := slices.Grow(dst, joinHint(n, sep))
	for i := 0; i < n; i++ {
		var el vm.Value = vm.UndefVal()
		if err := v.BudgetPoint(i, 1023); err != nil {
			return b, err
		}
		if cur := denseItems(v, id); i < len(cur) {
			el = cur[i]
		}
		if i > 0 {
			b = append(b, sep...)
		}
		switch {
		case el.IsNullish():
			// null, undefined, and holes produce empty strings.
		case el.Kind == vm.KindStr:
			b = append(b, v.Text(el.Str())...)
		case el.Kind == vm.KindNum:
			b = vm.AppendNumber(b, el.Num)
		case el.Kind == vm.KindObj && v.IsArray(el):
			var err error
			if b, err = appendJoin(v, b, el.Obj(), ",", &here); err != nil {
				return b, err
			}
		default:
			s, err := v.ToString(el)
			if err != nil {
				return b, err
			}
			b = append(b, s...)
		}
		if len(b) > vm.MaxStringLen {
			return b, v.ThrowRangeError("Invalid string length")
		}
	}
	return b, nil
}

// joinVal returns the join of array id by sep as a string value. A short
// join is built on the stack and copied into the string table's text
// block; a longer one is built in a buffer of its own that becomes the
// string's text.
func joinVal(v *vm.VM, id vm.Id, sep string) (vm.Value, error) {
	// Fast path dense arrays of strings and nullish values with exact sizing.
	if err := v.Densify(id); err != nil {
		return vm.UndefVal(), err
	}
	items := denseItems(v, id)
	if joinHint(len(items), sep) > len(joinStack{}) {
		if b, ascii, ok, err := tryJoinPlainStrings(v, nil, items, sep); ok {
			if err != nil {
				return vm.UndefVal(), err
			}
			if ascii {
				return v.OwnedASCIIBytesVal(b), nil
			}
			return v.OwnedBytesVal(b), nil
		}
	}

	// Choose the buffer by the reserved size.
	if joinHint(len(items), sep) <= len(joinStack{}) {
		var stack joinStack
		b, err := appendJoin(v, stack[:0], id, sep, nil)
		if err != nil {
			return vm.UndefVal(), err
		}
		return v.BytesVal(b), nil
	}
	b, err := appendJoin(v, nil, id, sep, nil)
	if err != nil {
		return vm.UndefVal(), err
	}
	return v.OwnedBytesVal(b), nil
}

// joinStack is the stack buffer of a short join, the longest text the
// string table copies into its text block.
type joinStack [64]byte

func aJoin(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Standard JavaScript joins an array-like too.
	if v.GlobalObj != vm.NoID && !v.IsArray(this) {
		return runLike(v, this, args, "join", likeJoin)
	}

	// Default separator to "," when omitted or undefined.
	id, err := arrId(v, this, "join")
	if err != nil {
		return vm.UndefVal(), err
	}
	sep := vm.Arg(args, 0)
	if sep.IsUndef() {
		sep = v.StrVal(",")
	}
	return joined(v, id, sep)
}

// joined is psychoscript's joined: with no object among the separator and
// the elements, they join directly; otherwise they are one list of string
// conversions (vm.Conversions), holes and nullish elements as "", and an
// element that is an array converts through its own toString.
func joined(v *vm.VM, id vm.Id, sep vm.Value) (vm.Value, error) {
	// Join primitives directly.
	if err := v.Densify(id); err != nil {
		return vm.UndefVal(), err
	}
	items := denseItems(v, id)
	if sep.Kind != vm.KindObj && !slices.ContainsFunc(items, func(x vm.Value) bool { return x.Kind == vm.KindObj }) {
		text, err := v.ToString(sep)
		if err != nil {
			return vm.UndefVal(), err
		}
		return joinVal(v, id, text)
	}

	// List the separator and the elements, nullish ones as "".
	list := make([]vm.Value, 0, len(items)+1)
	list = append(list, sep)
	for _, x := range items {
		if x.IsNullish() || x.Kind == vm.KindUninit {
			x = v.StrVal("")
		}
		list = append(list, x)
	}

	// Convert the list, then join the primitives.
	var c vm.Conversions
	err := c.Convert(v, []vm.Hint{vm.HintString}, list, false)
	var out vm.Value
	if err == nil {
		out, err = joinList(v, list)
	}
	c.Finish(v, err)
	return out, err
}

// joinList joins list[1:] by the text of list[0], all primitives or opaque.
func joinList(v *vm.VM, list []vm.Value) (vm.Value, error) {
	// Read the separator, then append each element's text.
	sep, err := v.ToString(list[0])
	if err != nil {
		return vm.UndefVal(), err
	}
	var b strings.Builder
	for i, x := range list[1:] {
		if i > 0 {
			b.WriteString(sep)
		}
		t, err := v.ToString(x)
		if err != nil {
			return vm.UndefVal(), err
		}
		b.WriteString(t)
		if b.Len() > vm.MaxStringLen {
			return vm.UndefVal(), v.ThrowRangeError("Invalid string length")
		}
	}
	return v.StrVal(b.String()), nil
}

// aToString is psychoscript's a_to_string: it calls the receiver's join,
// as the generic toString does for any non-nullish value, and reports the
// receiver's Object.prototype.toString tag when join is not a function.
func aToString(v *vm.VM, this vm.Value, _ []vm.Value, callee vm.Id) (vm.Value, error) {
	// Read join from the receiver, or a primitive's prototype.
	if this.IsNullish() {
		return vm.UndefVal(), v.ThrowTypeError("Array.prototype.toString called on null or undefined.")
	}
	holder := v.ProtoOf(this)
	if this.Kind == vm.KindObj {
		holder = this.Obj()
	}
	join := vm.UndefVal()
	if holder != vm.NoID {
		var err error
		if join, err = v.Get(holder, v.Atoms.Intern("join")); err != nil {
			return vm.UndefVal(), err
		}
	}

	// Fall back to the class tag when join is not a function.
	if v.TypeOf(join) != "function" {
		return v.StrVal("[object " + v.ClassTag(this) + "]"), nil
	}

	// The built-in join runs here, costing a native call when this one is
	// counted; any other join costs a native call and then its own call from
	// bytecode, as psychoscript's invoke spends.
	if v.IsHost(join, aJoin) {
		if v.Counted() {
			v.Fuel(vm.NativeFuel)
		}
		return aJoin(v, this, nil, callee)
	}
	return v.InvokeAsBuiltin(join, this, nil)
}

func aToLocaleString(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Invoke each non-nullish element's toLocaleString with locales and options, joined by ",".
	id, err := denseId(v, this, "toLocaleString")
	if err != nil {
		return vm.UndefVal(), err
	}
	locales := vm.Arg(args, 0)
	options := vm.Arg(args, 1)
	var b strings.Builder
	for i := 0; i < len(denseItems(v, id)); i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		item := undefHole(denseItems(v, id)[i])
		if item.IsNullish() {
			continue
		}
		res, err := v.CallMethod(item, "toLocaleString", locales, options)
		if err != nil {
			return vm.UndefVal(), err
		}
		s, err := v.ToString(res)
		if err != nil {
			return vm.UndefVal(), err
		}

		// Each converted result is joined within the string limit, as
		// psychoscript's to_locale_string_step checks (array.rs 1443).
		if b.Len()+len(s) > vm.MaxStringLen {
			return vm.UndefVal(), v.ThrowRangeError("Invalid string length")
		}
		b.WriteString(s)
	}
	return v.StrVal(b.String()), nil
}

func aIncludes(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Search from optional relative fromIndex using SameValueZero; holes
	// read as undefined.
	id, err := arrId(v, this, "includes")
	if err != nil {
		return vm.UndefVal(), err
	}
	n := v.ArrayLen(id)
	target := vm.Arg(args, 0)
	from, err := clampRelIndex(v, vm.Arg(args, 1), n, 0)
	if err != nil {
		return vm.UndefVal(), err
	}

	// A number target in a dense array needs only the items' numbers.
	items := denseItems(v, id)
	if target.Kind == vm.KindNum && !v.IsSparse(id) {
		return vm.BoolVal(numAt(items, from, target.Num, true) >= 0), nil
	}

	// Scan the items, then a sparse array's far elements and its holes.
	held := 0

	// Scan elements from the clamped starting index.
	for i := from; i < len(items); i++ {
		if !items[i].IsUninit() {
			held++
		}
		if v.SameValueZero(undefHole(items[i]), target) {
			return vm.BoolVal(true), nil
		}
	}
	if !v.IsSparse(id) {
		return vm.BoolVal(false), nil
	}
	for _, e := range v.SparseTail(id) {
		if e.Index >= from && e.Index < n {
			held++
			if v.SameValueZero(e.Value, target) {
				return vm.BoolVal(true), nil
			}
		}
	}
	return vm.BoolVal(target.IsUndef() && held < n-from), nil
}

// integers wraps fn so the arguments at positions read as psychoscript's
// optNumber reads them: an object converts without consulting its own
// methods (builtin_number), so it is no number unless it is an array or a
// Date.
//
//go:noinline
func integers(fn vm.HostFn, positions ...int) vm.HostFn {
	return func(v *vm.VM, this vm.Value, args []vm.Value, callee vm.Id) (vm.Value, error) {
		// Copy the arguments on the first object, converting each object.
		conv := args
		for _, p := range positions {
			if p >= len(args) || args[p].Kind != vm.KindObj {
				continue
			}
			n, err := jsbytes.BuiltinNumber(v, args[p])
			if err != nil {
				return vm.UndefVal(), err
			}
			if &conv[0] == &args[0] {
				conv = slices.Clone(args)
			}
			conv[p] = vm.NumVal(n)
		}
		return fn(v, this, conv, callee)
	}
}

// fastIndex reads an index argument that converts without calling
// JavaScript: undefined reads as def and a number as its integer. Any
// other kind reports false, so the FastFn declines to the host function,
// which converts it.
func fastIndex(arg vm.Value, def float64) (float64, bool) {
	switch arg.Kind {
	case vm.KindUndef:
		return def, true
	case vm.KindNum:
		return vm.ToInteger(arg.Num), true
	}
	return 0, false
}

// denseArray returns the items of this when it is an array that is not
// sparse, whose length is then its item count, so no far element lies
// past them; ok is false for any other receiver, which the host function
// answers.
func denseArray(v *vm.VM, this vm.Value) ([]vm.Value, bool) {
	if this.Kind != vm.KindObj || !v.IsArray(this) || v.IsSparse(this.Obj()) {
		return nil, false
	}
	return denseItems(v, this.Obj()), true
}

// searchFast returns the FastFn for includes (nan set, SameValueZero with
// holes read as undefined) or indexOf (StrictEq, holes skipped) over a
// dense array with a fromIndex that converts without calling JavaScript.
// Neither comparison calls JavaScript or throws.
//
//go:noinline
func searchFast(nan bool) vm.FastFn {
	return func(v *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
		// Decline before reading anything the host function would convert.
		items, ok := denseArray(v, this)
		if !ok {
			return false
		}
		rel, ok := fastIndex(vm.Arg(args, 1), 0)
		if !ok {
			return false
		}

		// Resolve the start as clampRelIndex does, in float64.
		n := float64(len(items))
		from := int(min(rel, n))
		if rel < 0 {
			from = int(max(n+rel, 0))
		}

		// Scan as aIncludes and aIndexOf scan a dense array.
		target := vm.Arg(args, 0)
		at := -1
		switch {
		case target.Kind == vm.KindNum:
			at = numAt(items, from, target.Num, nan)
		case target.Kind == vm.KindStr:
			at = v.StrAt(items, from, target.Str())
		case nan:
			for i := from; i < len(items) && at < 0; i++ {
				if v.SameValueZero(undefHole(items[i]), target) {
					at = i
				}
			}
		default:
			for i := from; i < len(items) && at < 0; i++ {
				if !items[i].IsUninit() && v.StrictEq(items[i], target) {
					at = i
				}
			}
		}
		if nan {
			*out = vm.BoolVal(at >= 0)
		} else {
			*out = vm.NumVal(float64(at))
		}
		return true
	}
}

func aIndexOf(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Search forward skipping holes using strict equality (===).
	id, err := arrId(v, this, "indexOf")
	if err != nil {
		return vm.UndefVal(), err
	}
	n := v.ArrayLen(id)
	target := vm.Arg(args, 0)
	from, err := clampRelIndex(v, vm.Arg(args, 1), n, 0)
	if err != nil {
		return vm.UndefVal(), err
	}

	// A number target in a dense array needs only the items' numbers.
	items := denseItems(v, id)
	if target.Kind == vm.KindNum && !v.IsSparse(id) {
		return vm.NumVal(float64(numAt(items, from, target.Num, false))), nil
	}

	// Scan the items, then a sparse array's far elements.
	for i := from; i < len(items); i++ {
		if !items[i].IsUninit() && v.StrictEq(items[i], target) {
			return vm.NumVal(float64(i)), nil
		}
	}

	// A sparse array's far elements come after its items.
	if v.IsSparse(id) {
		for _, e := range v.SparseTail(id) {
			if e.Index >= from && e.Index < n && v.StrictEq(e.Value, target) {
				return vm.NumVal(float64(e.Index)), nil
			}
		}
	}
	return vm.NumVal(-1), nil
}

func aLastIndexOf(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Search backward skipping holes using strict equality (===).
	id, err := arrId(v, this, "lastIndexOf")
	if err != nil {
		return vm.UndefVal(), err
	}
	n := v.ArrayLen(id)
	if n == 0 {
		return vm.NumVal(-1), nil
	}
	target := vm.Arg(args, 0)
	from := n - 1
	if len(args) >= 2 {
		num, err := v.ToNumber(args[1])
		if err != nil {
			return vm.UndefVal(), err
		}
		idx := vm.ToInteger(num)
		if math.IsInf(idx, -1) {
			return vm.NumVal(-1), nil
		}
		if idx < 0 {
			from = int(max(float64(n)+idx, -1))
		} else if idx < float64(n) {
			from = int(idx)
		}
	}

	// A sparse array's far elements come after its items.
	if v.IsSparse(id) {
		tail := v.SparseTail(id)
		for k := len(tail) - 1; k >= 0; k-- {
			if e := tail[k]; e.Index <= from && v.StrictEq(e.Value, target) {
				return vm.NumVal(float64(e.Index)), nil
			}
		}
	}
	items := denseItems(v, id)
	for i := min(from, len(items)-1); i >= 0; i-- {
		if !items[i].IsUninit() && v.StrictEq(items[i], target) {
			return vm.NumVal(float64(i)), nil
		}
	}
	return vm.NumVal(-1), nil
}

// lastIndexFast is lastIndexOf's FastFn over a dense array with a
// fromIndex that is absent or a number. A fromIndex passed as anything
// else, undefined included (which converts to 0, not the end), declines to
// the host function. StrictEq neither calls JavaScript nor throws.
func lastIndexFast(v *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
	// Decline before reading anything the host function would convert.
	items, ok := denseArray(v, this)
	if !ok || len(args) >= 2 && args[1].Kind != vm.KindNum {
		return false
	}

	// Resolve the start as aLastIndexOf does, in float64.
	n := float64(len(items))
	from := len(items) - 1
	if len(args) >= 2 {
		switch idx := vm.ToInteger(args[1].Num); {
		case idx < 0:
			from = int(max(n+idx, -1))
		case idx < n:
			from = int(idx)
		}
	}

	// Scan backward, skipping holes, as aLastIndexOf scans the items.
	target := vm.Arg(args, 0)
	at := -1
	for i := from; i >= 0 && at < 0; i-- {
		if !items[i].IsUninit() && v.StrictEq(items[i], target) {
			at = i
		}
	}
	*out = vm.NumVal(float64(at))
	return true
}

// atFast is at's FastFn over an array receiver with an index that
// converts without calling JavaScript; item reads no accessor.
func atFast(v *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
	// Decline a receiver or index the host function would check or convert.
	if this.Kind != vm.KindObj || !v.IsArray(this) {
		return false
	}
	f, ok := fastIndex(vm.Arg(args, 0), 0)
	if !ok {
		return false
	}

	// Count a negative index from the end, in float64 as aAt does.
	id := this.Obj()
	n := float64(v.ArrayLen(id))
	if f < 0 {
		f += n
	}
	*out = vm.UndefVal()
	if f >= 0 && f < n {
		*out = item(v, v.Obj(id), id, int(f))
	}
	return true
}

func aAt(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return element at relative index or undefined when out of range.
	id, err := arrId(v, this, "at")
	if err != nil {
		return vm.UndefVal(), err
	}
	num, err := v.ToNumber(vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), err
	}
	f := vm.ToInteger(num)

	// Take the length the index is counted against.
	n := v.ArrayLen(id)

	// Count a negative index from the end, and return undefined outside the array.
	// The range check runs in float64 so an infinite or huge index is never
	// converted to int.
	if f < 0 {
		f += float64(n)
	}
	if f < 0 || f >= float64(n) {
		return vm.UndefVal(), nil
	}
	return item(v, v.Obj(id), id, int(f)), nil
}

func aWith(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return a shallow dense copy with element at relative index replaced.
	id, err := denseId(v, this, "with")
	if err != nil {
		return vm.UndefVal(), err
	}
	items := denseItems(v, id)
	num, err := v.ToNumber(vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), err
	}
	f := vm.ToInteger(num)

	// Count a negative index from the end, and refuse one outside the array. The
	// range check runs in float64 so an infinite or huge index is never converted
	// to int.
	if f < 0 {
		f += float64(len(items))
	}
	if f < 0 || f >= float64(len(items)) {
		return vm.UndefVal(), v.ThrowRangeError("Array.with index is out of range.")
	}

	// Copy the items with holes read as undefined, and replace the one at the
	// index.
	out := v.NewItems(len(items))
	for i, el := range items {
		out[i] = undefHole(el)
	}
	out[int(f)] = vm.Arg(args, 1)
	return v.NewArray(out), nil
}

func aSlice(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Copy elements in [start, end) preserving holes.
	id, err := arrId(v, this, "slice")
	if err != nil {
		return vm.UndefVal(), err
	}
	n := v.ArrayLen(id)
	start, err := clampRelIndex(v, vm.Arg(args, 0), n, 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	end, err := clampRelIndex(v, vm.Arg(args, 1), n, n)
	if err != nil {
		return vm.UndefVal(), err
	}

	// Return an empty array for an empty range, and otherwise copy the range.
	if end <= start {
		return v.NewArray([]vm.Value{}), nil
	}
	if end-start > v.MaxArrayLength() {
		return vm.UndefVal(), v.ThrowRangeError("Invalid array length.")
	}

	// Copy the items in range, then a sparse array's far elements, with
	// holes between them; a sparse array's range is admitted against the
	// heap limit first, as psychoscript's slice_sparse does.
	if v.IsSparse(id) {
		if err := v.AdmitHeap(end-start, true); err != nil {
			return vm.UndefVal(), err
		}
	}
	out := v.NewItems(end - start)
	items := denseItems(v, id)
	copied := 0
	if start < len(items) {
		copied = copy(out, items[start:min(end, len(items))])
	}
	markHoles(out[copied:])
	if v.IsSparse(id) {
		for _, e := range v.SparseTail(id) {
			if e.Index >= start && e.Index < end {
				out[e.Index-start] = e.Value
			}
		}
	}
	return v.NewArray(out), nil
}

func aConcat(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Concatenate this array with each argument, flattening Array arguments
	// one level: densify the array arguments and count the result first,
	// refusing one past the maximum array length.
	id, err := denseId(v, this, "concat")
	if err != nil {
		return vm.UndefVal(), err
	}
	total := len(denseItems(v, id))
	for _, arg := range args {
		if arg.Kind == vm.KindObj && v.IsArray(arg) {
			if err := v.Densify(arg.Obj()); err != nil {
				return vm.UndefVal(), err
			}
			total += len(denseItems(v, arg.Obj()))
		} else {
			total++
		}
		if total > v.MaxArrayLength() {
			return vm.UndefVal(), v.ThrowRangeError("Invalid array length.")
		}
	}

	// Fill storage of the final length with this array's items and each
	// argument's; densifying an argument changes no other array's items.
	out := v.NewItems(total)
	n := copy(out, denseItems(v, id))
	for _, arg := range args {
		if arg.Kind == vm.KindObj && v.IsArray(arg) {
			n += copy(out[n:], denseItems(v, arg.Obj()))
		} else {
			out[n] = arg
			n++
		}
	}
	return v.NewArray(out), nil
}

func aFlat(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Flatten nested arrays up to depth (default 1), skipping holes.
	id, err := denseId(v, this, "flat")
	if err != nil {
		return vm.UndefVal(), err
	}
	depth := 1.0
	if d := vm.Arg(args, 0); !d.IsUndef() {
		num, err := v.ToNumber(d)
		if err != nil {
			return vm.UndefVal(), err
		}
		depth = vm.ToInteger(num)
	}

	// Collect the result in a scratch list, then copy it into storage of its
	// final length.
	out := vm.TakeValues()
	if !flattenInto(v, id, depth, v.MaxArrayLength(), out) {
		vm.PutValues(out)
		return vm.UndefVal(), v.ThrowRangeError("Invalid array length")
	}
	return v.ArrayOfValues(out), nil
}

// flattenInto appends the non-hole elements of id to out, its items and then
// a sparse array's far elements, descending into nested arrays while
// depth > 0. It reports false, leaving out partial, as soon as out would hold
// more than maxLen elements.
func flattenInto(v *vm.VM, id vm.Id, depth float64, maxLen int, out *[]vm.Value) bool {
	for _, el := range denseItems(v, id) {
		if !flattenElem(v, el, depth, maxLen, out) {
			return false
		}
	}
	if !v.IsSparse(id) {
		return true
	}
	for _, e := range v.SparseTail(id) {
		if !flattenElem(v, e.Value, depth, maxLen, out) {
			return false
		}
	}
	return true
}

// flattenElem appends one element as flattenInto does.
func flattenElem(v *vm.VM, el vm.Value, depth float64, maxLen int, out *[]vm.Value) bool {
	// A hole adds nothing, and a nested array within depth adds its own.
	if el.IsUninit() {
		return true
	}
	if depth > 0 && el.Kind == vm.KindObj && v.IsArray(el) {
		return flattenInto(v, el.Obj(), depth-1, maxLen, out)
	}
	if len(*out) >= maxLen {
		return false
	}
	*out = append(*out, el)
	return true
}

func aFlatMap(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Map each non-hole element with callback and flatten array results by one level.
	id, err := arrId(v, this, "flatMap")
	if err != nil {
		return vm.UndefVal(), err
	}
	cb := vm.Arg(args, 0)
	if err := v.RequireCallback(cb, "Array.flatMap"); err != nil {
		return vm.UndefVal(), err
	}

	// Walk the live items, since the callback may change the array, flattening
	// each array result by one level.
	fn := newIterCallback(v, cb, vm.Arg(args, 1), this)
	defer fn.run.Release()
	n := v.ArrayLen(id)
	order := visitOrder(v, id, n)
	o := v.Obj(id)

	// Collect the result in a scratch list, copied at the end into storage of
	// its final length.
	out := vm.TakeValues()

	// Hold each callback result while later callbacks run, as psychoscript
	// keeps its result array in a frame slot, so a measure in one counts
	// what earlier ones returned. The mark holds nothing.
	mark := v.Hold(vm.UndefVal())
	defer v.Release(mark)
	for k := 0; ; k++ {
		i, ok := visitAt(order, n, k)
		if !ok {
			break
		}
		el, ok := present(v, o, id, i)
		if !ok {
			continue
		}
		if err := fn.call(el, i); err != nil {
			return vm.UndefVal(), err
		}
		var res vm.Value
		fn.run.ResultTo(&res)
		v.Hold(res)
		if res.Kind == vm.KindObj && v.IsArray(res) {
			if !flattenInto(v, res.Obj(), 0, v.MaxArrayLength(), out) {
				return vm.UndefVal(), v.ThrowRangeError("Invalid array length")
			}
			continue
		}
		if len(*out) >= v.MaxArrayLength() {
			return vm.UndefVal(), v.ThrowRangeError("Invalid array length")
		}
		*out = append(*out, res)
	}
	return v.ArrayOfValues(out), nil
}

func aReverse(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Reverse elements in place and return this.
	id, err := denseId(v, this, "reverse")
	if err != nil {
		return vm.UndefVal(), err
	}

	// Fewer than two items means no writes, so a frozen one item array
	// reverses fine.
	items := denseItems(v, id)
	if len(items) < 2 {
		return this, nil
	}
	if err := checkMutable(v, id, 0, false); err != nil {
		return vm.UndefVal(), err
	}
	for l, r := 0, len(items)-1; l < r; l, r = l+1, r-1 {
		items[l], items[r] = items[r], items[l]
	}
	return this, nil
}

func aToReversed(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return a reversed dense copy with holes converted to undefined.
	id, err := denseId(v, this, "toReversed")
	if err != nil {
		return vm.UndefVal(), err
	}
	items := denseItems(v, id)
	n := len(items)
	out := v.NewItems(n)
	for i := 0; i < n; i++ {
		out[i] = undefHole(items[n-1-i])
	}
	return v.NewArray(out), nil
}

func sortItems(v *vm.VM, src []vm.Value, cmp vm.Value, method string) ([]vm.Value, error) {
	// Refuse a comparator that cannot be called.
	if !cmp.IsUndef() {
		if err := v.RequireCallback(cmp, "Array."+method); err != nil {
			return nil, err
		}
	}

	// Partition the defined values into the front of one output slice sized
	// for every element, counting the undefined values; the rest are holes.
	out := make([]vm.Value, len(src))
	undefCount := 0
	n := 0
	for _, el := range src {
		if el.IsUninit() {
			continue
		}
		if el.IsUndef() {
			undefCount++
			continue
		}
		out[n] = el
		n++
	}
	defined := out[:n]

	// Sort the defined prefix of out in place.
	if cmp.IsUndef() {
		sorted, err := sortDefault(v, defined, method)
		if err != nil {
			return nil, err
		}
		copy(defined, sorted)
	} else {
		// The comparator sort is the vm's, shared with typed arrays.
		if err := v.SortWith(defined, cmp); err != nil {
			return nil, err
		}
	}

	// Follow the defined values with the undefined ones, then the holes.
	for i := n; i < n+undefCount; i++ {
		out[i] = vm.UndefVal()
	}
	for i := n + undefCount; i < len(out); i++ {
		out[i] = vm.UninitVal()
	}
	return out, nil
}

// sortDefault orders the defined values of a sort without a comparator, as
// psychoscript's sort_default: all numbers, or numbers and BigInts, sort by
// value with -0, 0 and 0n equal and NaN last (a deliberate difference from
// JavaScript); anything else sorts by its string in UTF-16 code unit order.
// An object without a text form throws before any conversion. The sort is
// stable, and objects convert to primitives with the string hint first.
func sortDefault(v *vm.VM, defined []vm.Value, method string) ([]vm.Value, error) {
	// Refuse objects with no order before converting any value.
	if len(defined) > 1 && slices.ContainsFunc(defined, func(el vm.Value) bool { return unsortable(v, el) }) {
		return nil, v.ThrowTypeError(method + " without a comparator needs numbers or strings; " +
			"pass a comparator for objects, e.g. (a, b) => a.age - b.age")
	}

	// Convert the objects to strings as String would, in one conversion
	// list, as psychoscript's sort_default does.
	var objects []vm.Value
	for _, el := range defined {
		if el.Kind == vm.KindObj {
			objects = append(objects, el)
		}
	}
	var c vm.Conversions
	if err := c.Convert(v, sortHints, objects, true); err != nil {
		return nil, err
	}

	// Classify the primitives.
	prims := make([]vm.Value, len(defined))
	allNum, allNumeric := len(defined) > 0, len(defined) > 0
	for i, el := range defined {
		p := el
		if el.Kind == vm.KindObj {
			p, objects = objects[0], objects[1:]
		}
		prims[i] = p
		allNum = allNum && p.Kind == vm.KindNum
		allNumeric = allNumeric && (p.Kind == vm.KindNum || p.Kind == vm.KindBig)
	}

	// Sort a permutation of indexes, not the values: the sort moves a
	// word per swap and no pointers, so it needs no write barrier. Ties
	// break by index, which keeps the order stable under an unstable sort.
	order := make([]int, len(defined))
	for i := range order {
		order[i] = i
	}
	values := func() []vm.Value {
		sorted := make([]vm.Value, len(order))
		for i, j := range order {
			sorted[i] = defined[j]
		}
		return sorted
	}

	// Numbers and BigInts sort by value, NaN last.
	if allNum || allNumeric {
		sortDefaultFuel(v, &c, len(order))
		isNaN := func(p vm.Value) bool { return p.Kind == vm.KindNum && math.IsNaN(p.Num) }
		slices.SortFunc(order, func(a, b int) int {
			// Order by value with NaN last, then by index.
			pa, pb := prims[a], prims[b]
			switch an, bn := isNaN(pa), isNaN(pb); {
			case an && bn:
				return a - b
			case an:
				return 1
			case bn:
				return -1
			}
			if c := v.CompareNumeric(pa, pb); c != 0 {
				return c
			}
			return a - b
		})
		return values(), nil
	}

	// Anything else sorts by its string's UTF-16 code units, which differs
	// from UTF-8 byte order for supplementary-plane characters.
	keys := make([]string, len(prims))
	for i, p := range prims {
		s, err := v.ToString(p)
		if err != nil {
			return nil, err
		}
		keys[i] = s
	}
	sortDefaultFuel(v, &c, len(order))
	slices.SortFunc(order, func(a, b int) int {
		if c := vm.CompareUnits(keys[a], keys[b]); c != 0 {
			return c
		}
		return a - b
	})
	return values(), nil
}

// sortHints converts a default sort's objects as String does.
var sortHints = []vm.Hint{vm.HintString}

// The most values psychoscript's default sort sorts in one native call, and
// how many values a merge step of its bounded sort past that merges.
const (
	sortRun   = 4096
	mergeStep = 65536
)

// sortDefaultFuel spends the fuel of psychoscript's default sort of n values
// once its conversions c are done: past sortRun values, the handoff to its
// prelude, a native step per run and per mergeStep values of each merge
// pass with a back-edge between steps, and its result's two calls; then the
// conversions' end.
func sortDefaultFuel(v *vm.VM, c *vm.Conversions, n int) {
	// Count the bounded sort's steps, then spend them.
	if n > sortRun {
		c.Handoff(v)
		v.Fuel(vm.NativeFuel)
		steps := (n + sortRun - 1) / sortRun
		for width := sortRun; width < n; width *= 2 {
			steps += (n + mergeStep - 1) / mergeStep
		}
		v.Fuel(int32(steps) * vm.NativeFuel)
		v.FuelSteps(steps - 1)
		v.Fuel(2 * vm.NativeFuel)
		v.BytecodeBuiltin()
	}
	c.Finish(v, nil)
}

// unsortable reports an object a default sort has no order for, as
// psychoscript's unsortable: any object but an array, a Date, a RegExp, an
// Error, or a Uint8Array or Buffer, which sort by their strings. Namespace
// objects are not convertible and so are never refused.
func unsortable(v *vm.VM, el vm.Value) bool {
	// Primitives and namespaces always have an order.
	if el.Kind != vm.KindObj || v.Obj(el.Obj()).Kind == vm.ObjNamespace {
		return false
	}
	if _, ok := v.AsBytes(el.Obj()); ok {
		return false
	}

	// A host object with text of its own (URL, URLSearchParams) sorts by it.
	if _, ok := v.Obj(el.Obj()).Data().(vm.Texted); ok {
		return false
	}
	switch v.TagOf(el) {
	case "Array", "Date", "RegExp", "Error":
		return false
	}
	return true
}

// sortId is denseId for a sort, as psychoscript's sort_id: a length past
// v.MaxArrayLength() fails as its host does when it cannot copy the items.
func sortId(v *vm.VM, this vm.Value, method string) (vm.Id, error) {
	// Check the length before copying the items to make them dense.
	id, err := arrId(v, this, method)
	if err != nil {
		return vm.InvalidId, err
	}
	if v.ArrayLen(id) > v.MaxArrayLength() {
		return vm.InvalidId, v.ThrowRangeError("Out of memory")
	}
	if err := v.Densify(id); err != nil {
		return vm.InvalidId, err
	}
	return id, nil
}

func aSort(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Stably sort the array in place and return this.
	id, err := sortId(v, this, "sort")
	if err != nil {
		return vm.UndefVal(), err
	}
	if err := checkMutable(v, id, 0, false); err != nil {
		return vm.UndefVal(), err
	}
	items := denseItems(v, id)
	sorted, err := sortItems(v, items, vm.Arg(args, 0), "sort")
	if err != nil {
		return vm.UndefVal(), err
	}
	v.Obj(id).Items = sorted
	return this, nil
}

func aToSorted(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return a stably sorted dense copy with holes converted to undefined.
	id, err := sortId(v, this, "toSorted")
	if err != nil {
		return vm.UndefVal(), err
	}
	items := denseItems(v, id)
	dense := make([]vm.Value, len(items))
	for i, el := range items {
		dense[i] = undefHole(el)
	}
	sorted, err := sortItems(v, dense, vm.Arg(args, 0), "toSorted")
	if err != nil {
		return vm.UndefVal(), err
	}
	return v.NewArray(sorted), nil
}

func spliceBounds(v *vm.VM, args []vm.Value, length int) (int, int, []vm.Value, error) {
	// Compute clamped start index, deleteCount, and inserted items.
	if len(args) == 0 {
		return 0, 0, nil, nil
	}
	start, err := clampRelIndex(v, args[0], length, 0)
	if err != nil {
		return 0, 0, nil, err
	}
	var delCount int
	if len(args) == 1 {
		delCount = length - start
	} else {
		num, err := v.ToNumber(args[1])
		if err != nil {
			return 0, 0, nil, err
		}
		d := vm.ToInteger(num)
		if d < 0 {
			d = 0
		}
		if d > float64(length-start) {
			d = float64(length - start)
		}
		delCount = int(d)
	}
	var insert []vm.Value
	if len(args) > 2 {
		insert = args[2:]
	}
	return start, delCount, insert, nil
}

func aSplice(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Mutate array in place by removing delCount elements and inserting new ones.
	id, err := denseId(v, this, "splice")
	if err != nil {
		return vm.UndefVal(), err
	}
	items := denseItems(v, id)
	start, delCount, insert, err := spliceBounds(v, args, len(items))
	if err != nil {
		return vm.UndefVal(), err
	}
	if len(items)-delCount+len(insert) > v.MaxArrayLength() {
		return vm.UndefVal(), v.ThrowRangeError("Invalid array length")
	}

	// Refuse a splice that would make the array circular or that it cannot make.
	if err := checkCircular(v, id, insert, "Array.splice result"); err != nil {
		return vm.UndefVal(), err
	}
	if err := checkMutable(v, id, len(insert)-delCount, true); err != nil {
		return vm.UndefVal(), err
	}

	// Keep the removed items in storage of their own.
	removed := v.NewItems(delCount)
	copy(removed, items[start:start+delCount])

	// Rearrange the list in place: lengthen it first when the splice grows it,
	// which allocates only past its room and then at least doubles it, as push
	// does; move the items after the range to follow the inserted ones; copy
	// those in; and clear the slots a shrinking splice frees. Charge the heap
	// for the elements gained, as push does.
	n := len(items)
	size := n - delCount + len(insert)
	if size > n {
		items = v.Heap.AppendItems(items, insert[:size-n]...)
		v.ChargeElements(size - n)
	}
	copy(items[start+len(insert):], items[start+delCount:n])
	copy(items[start:], insert)
	if size < n {
		clear(items[size:n])
	}
	v.Obj(id).Items = items[:size]
	return v.NewArray(removed), nil
}

func aToSpliced(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return a dense copy with elements removed/inserted without mutating this.
	id, err := denseId(v, this, "toSpliced")
	if err != nil {
		return vm.UndefVal(), err
	}
	items := denseItems(v, id)
	start, delCount, insert, err := spliceBounds(v, args, len(items))
	if err != nil {
		return vm.UndefVal(), err
	}
	if len(items)-delCount+len(insert) > v.MaxArrayLength() {
		return vm.UndefVal(), v.ThrowRangeError("Invalid array length")
	}

	// Copy the items before the range, the inserted items and the items after it,
	// reading holes as undefined.
	out := make([]vm.Value, 0, len(items)-delCount+len(insert))
	for _, el := range items[:start] {
		out = append(out, undefHole(el))
	}
	out = append(out, insert...)
	for _, el := range items[start+delCount:] {
		out = append(out, undefHole(el))
	}
	return v.NewArray(out), nil
}

// checkCircular rejects storing any of vals into array id when that would
// make id reachable from itself, as psychoscript's reject_circular does,
// and marks each as stored.
func checkCircular(v *vm.VM, id vm.Id, vals []vm.Value, label string) error {
	for _, val := range vals {
		if err := v.RejectCircular(id, val, label); err != nil {
			return err
		}
		v.MarkContained(val)
	}
	return nil
}

// aPushFast appends primitive values to a dense array with no write
// restriction in one heap lookup: they cannot close a cycle and need no
// containment mark. It calls nothing, as a vm.FastFn must.
func aPushFast(v *vm.VM, this vm.Value, args []vm.Value, out *vm.Value) bool {
	// Decline anything but a dense, unrestricted array of primitives.
	if this.Kind != vm.KindObj {
		return false
	}
	o := v.Obj(this.Obj())
	if o == nil || o.Kind != vm.ObjArray || o.Flags&pushSlowFlags != 0 ||
		len(o.Items)+len(args) > v.MaxArrayLength() || !allPrimitive(args) {
		return false
	}

	// Extend the list in place when it has room: reslicing the field over
	// itself stores no pointer, so it skips the garbage collector's write
	// barrier a new slice header pays.
	if n := len(o.Items); n+len(args) <= cap(o.Items) {
		o.Items = o.Items[:n+len(args)]
		copy(o.Items[n:], args)
	} else {
		o.Items = v.Heap.AppendItems(o.Items, args...)
	}
	v.ChargeElements(len(args))
	*out = vm.NumVal(float64(len(o.Items)))
	return true
}

func aPush(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// A call that skipped aPushFast, such as through Function.prototype.call,
	// takes its fast case here.
	var out vm.Value
	if aPushFast(v, this, args, &out) {
		return out, nil
	}

	// Append args to the end of the array and return the new length.
	id, err := arrId(v, this, "push")
	if err != nil {
		return vm.UndefVal(), err
	}
	if err := checkMutable(v, id, len(args), true); err != nil {
		return vm.UndefVal(), err
	}
	if err := checkCircular(v, id, args, "Array.push result"); err != nil {
		return vm.UndefVal(), err
	}

	// A sparse array takes the values as far elements; a dense one stays
	// within the largest array.
	if v.IsSparse(id) {
		n, err := v.SparsePush(id, args)
		if err != nil {
			return vm.UndefVal(), err
		}
		return vm.NumVal(float64(n)), nil
	}
	if len(denseItems(v, id))+len(args) > v.MaxArrayLength() {
		return vm.UndefVal(), v.ThrowRangeError("Invalid array length.")
	}
	items := v.Heap.AppendItems(denseItems(v, id), args...)
	v.Obj(id).Items = items
	v.ChargeElements(len(args))
	return vm.NumVal(float64(len(v.Obj(id).Items))), nil
}

// pushSlowFlags are the array flags that send push down its checked path.
const pushSlowFlags = vm.FlagNonExtensible | vm.FlagSealed | vm.FlagFrozen | vm.FlagSparse

// allPrimitive reports whether no value of vals is an object.
func allPrimitive(vals []vm.Value) bool {
	for _, val := range vals {
		if val.Kind == vm.KindObj {
			return false
		}
	}
	return true
}

// fastEnds returns the object of this when it is a dense array with no
// write restriction, so pop and shift remove an item without the checks
// checkMutable and Densify make; nil sends the call to the host function.
func fastEnds(v *vm.VM, this vm.Value) *vm.Obj {
	if this.Kind != vm.KindObj {
		return nil
	}
	o := v.Obj(this.Obj())
	if o == nil || o.Kind != vm.ObjArray || o.Flags&pushSlowFlags != 0 {
		return nil
	}
	return o
}

// aPopFast removes and returns the last item of an array fastEnds
// accepts, as aPop does once checkMutable passes; it calls nothing, as a
// vm.FastFn must. Any other receiver declines to aPop.
func aPopFast(v *vm.VM, this vm.Value, _ []vm.Value, out *vm.Value) bool {
	// Shorten the list in place; an empty array answers undefined.
	o := fastEnds(v, this)
	if o == nil {
		return false
	}
	*out = vm.UndefVal()
	if n := len(o.Items) - 1; n >= 0 {
		*out = undefHole(o.Items[n])
		o.Items = o.Items[:n]
	}
	return true
}

// aShiftFast removes and returns the first item of an array fastEnds
// accepts, as aShift does once checkMutable passes. Any other receiver
// declines to aShift.
func aShiftFast(v *vm.VM, this vm.Value, _ []vm.Value, out *vm.Value) bool {
	// Drop the first item from the list; an empty array answers undefined.
	o := fastEnds(v, this)
	if o == nil {
		return false
	}
	*out = vm.UndefVal()
	if len(o.Items) == 1 {
		*out = undefHole(o.Items[0])
		o.Items[0] = vm.Value{}
		o.Items = o.Items[:0]
	} else if len(o.Items) > 1 {
		*out = undefHole(o.Items[0])
		o.Items = o.Items[1:]
	}
	return true
}

func aPop(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Remove and return the last element, or undefined if empty.
	id, err := arrId(v, this, "pop")
	if err != nil {
		return vm.UndefVal(), err
	}
	if v.IsSparse(id) {
		if err := checkMutable(v, id, -1, true); err != nil {
			return vm.UndefVal(), err
		}
		return v.SparsePop(id), nil
	}

	// A dense array pops its last item after checking that it may shrink.
	items := denseItems(v, id)
	if len(items) == 0 {
		if err := checkMutable(v, id, -1, true); err != nil {
			return vm.UndefVal(), err
		}
		return vm.UndefVal(), nil
	}
	if err := checkMutable(v, id, -1, true); err != nil {
		return vm.UndefVal(), err
	}
	last := undefHole(items[len(items)-1])
	v.Obj(id).Items = items[:len(items)-1]
	return last, nil
}

func aShift(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Remove and return the first element, shifting remaining elements left.
	id, err := denseId(v, this, "shift")
	if err != nil {
		return vm.UndefVal(), err
	}
	items := denseItems(v, id)
	if len(items) == 0 {
		if err := checkMutable(v, id, -1, true); err != nil {
			return vm.UndefVal(), err
		}
		return vm.UndefVal(), nil
	}
	if err := checkMutable(v, id, -1, true); err != nil {
		return vm.UndefVal(), err
	}
	first := undefHole(items[0])
	v.Obj(id).Items = items[1:]
	return first, nil
}

func aUnshift(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Prepend args to the front of the array and return the new length.
	id, err := denseId(v, this, "unshift")
	if err != nil {
		return vm.UndefVal(), err
	}
	if err := checkMutable(v, id, len(args), true); err != nil {
		return vm.UndefVal(), err
	}
	if len(denseItems(v, id))+len(args) > v.MaxArrayLength() {
		return vm.UndefVal(), v.ThrowRangeError("Invalid array length")
	}
	if err := checkCircular(v, id, args, "Array.unshift result"); err != nil {
		return vm.UndefVal(), err
	}

	// Lengthen the list in place, which allocates only past its room and then
	// at least doubles it as push does, so a run of unshifts allocates as the
	// list doubles rather than at every call. Move the old items up behind the
	// new ones, copy those in front, charge the heap for them as push does
	// and return the new length.
	o := v.Obj(id)
	n := len(o.Items)
	items := v.Heap.AppendItems(o.Items, args...)
	copy(items[len(args):], items[:n])
	copy(items, args)
	o.Items = items
	v.ChargeElements(len(args))
	return vm.NumVal(float64(len(items))), nil
}

func aFill(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Fill elements in [start, end) with val in place and return this.
	id, err := denseId(v, this, "fill")
	if err != nil {
		return vm.UndefVal(), err
	}
	if err := checkMutable(v, id, 0, false); err != nil {
		return vm.UndefVal(), err
	}

	// Read the items and the fill value, and clamp the range.
	items := denseItems(v, id)
	val := vm.Arg(args, 0)
	start, err := clampRelIndex(v, vm.Arg(args, 1), len(items), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	end, err := clampRelIndex(v, vm.Arg(args, 2), len(items), len(items))
	if err != nil {
		return vm.UndefVal(), err
	}

	// Check that the value cannot make the array circular, then fill the range.
	if err := checkCircular(v, id, []vm.Value{val}, "Array.fill result"); err != nil {
		return vm.UndefVal(), err
	}
	for i := start; i < end; i++ {
		items[i] = val
	}
	return this, nil
}

func aCopyWithin(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Shallow-copy [start, end) to target within the same array.
	id, err := denseId(v, this, "copyWithin")
	if err != nil {
		return vm.UndefVal(), err
	}

	// Read the length once, before a conversion can shrink the array, and
	// clamp the target index.
	n := len(denseItems(v, id))
	to, err := clampRelIndex(v, vm.Arg(args, 0), n, 0)
	if err != nil {
		return vm.UndefVal(), err
	}

	// Clamp the source range.
	from, err := clampRelIndex(v, vm.Arg(args, 1), n, 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	final, err := clampRelIndex(v, vm.Arg(args, 2), n, n)
	if err != nil {
		return vm.UndefVal(), err
	}

	// Refuse a write to a frozen or sealed array after the conversions.
	if err := checkMutable(v, id, 0, false); err != nil {
		return vm.UndefVal(), err
	}

	// Copy as many items as fit between the source and the target: in one
	// slice when the length held and the source range has no holes.
	count := min(final-from, n-to)
	if count <= 0 {
		return this, nil
	}
	items := denseItems(v, id)
	if !v.IsSparse(id) && len(items) == n && !slices.ContainsFunc(items[from:from+count], vm.Value.IsUninit) {
		copy(items[to:to+count], items[from:from+count])
		return this, nil
	}
	return this, copyWithinEach(v, id, from, to, count)
}

// copyWithinEach is copyWithin's per index walk, as psychoscript's: each
// source index present on the array or its prototypes is written to its
// target, and each absent one deletes its target, which a sealed array
// refuses. An overlapping move toward the end walks backward.
func copyWithinEach(v *vm.VM, id vm.Id, from, to, count int) error {
	dir := 1
	if from < to && to < from+count {
		from, to, dir = from+count-1, to+count-1, -1
	}
	for range count {
		src, dst := v.Atoms.Intern(strconv.Itoa(from)), v.Atoms.Intern(strconv.Itoa(to))
		if v.HasProperty(id, src) {
			val, err := v.Get(id, src)
			if err != nil {
				return err
			}
			if err := v.SetProp(id, dst, val); err != nil {
				return err
			}
		} else if err := v.DeleteProp(id, dst); err != nil {
			return err
		}
		from += dir
		to += dir
	}
	return nil
}

func makeArrayIter(v *vm.VM, this vm.Value, kind vm.IterKind, method string) (vm.Value, error) {
	id, err := arrId(v, this, method)
	if err != nil {
		return vm.UndefVal(), err
	}
	return v.NewExoticIter(id, kind), nil
}

func aKeys(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	return makeArrayIter(v, this, vm.IterKeys, "keys")
}

func aValues(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	return makeArrayIter(v, this, vm.IterValues, "values")
}

func aEntries(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	return makeArrayIter(v, this, vm.IterEntries, "entries")
}
