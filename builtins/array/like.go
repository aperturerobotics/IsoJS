package array

import (
	"math"
	"strconv"
	"strings"

	"github.com/aperturerobotics/isojs/vm"
)

// This file runs the Array.prototype methods on receivers that are not
// arrays, which the language standard allows and psychoscript refuses. Only a
// session with standard JavaScript's globals installs it, over the methods
// Setup made, so an array receiver keeps the paths of array.go and iter.go.

// maxLikeLength is the largest length an array-like has, 2**53-1.
const maxLikeLength = 1<<53 - 1

// likeFn is a method on an array-like receiver.
type likeFn func(l *like, args []vm.Value) (vm.Value, error)

// likeMethods are the methods that take array-likes, but for join, whose
// built-in vm.IsHost must still recognize (see aJoin).
var likeMethods = map[string]likeFn{
	"at":         likeAt,
	"concat":     likeConcat,
	"copyWithin": likeCopyWithin,
	"every":      func(l *like, args []vm.Value) (vm.Value, error) { return likeSomeEvery(l, args, "every", false) },
	"fill":       likeFill,
	"filter":     likeFilter,
	"find":       func(l *like, args []vm.Value) (vm.Value, error) { return likeFind(l, args, "find", false, false) },
	"findIndex":  func(l *like, args []vm.Value) (vm.Value, error) { return likeFind(l, args, "findIndex", false, true) },
	"findLast":   func(l *like, args []vm.Value) (vm.Value, error) { return likeFind(l, args, "findLast", true, false) },
	"findLastIndex": func(l *like, args []vm.Value) (vm.Value, error) {
		return likeFind(l, args, "findLastIndex", true, true)
	},
	"flat":        onCopy(aFlat),
	"flatMap":     likeFlatMap,
	"forEach":     likeForEach,
	"includes":    likeIncludes,
	"indexOf":     likeIndexOf,
	"lastIndexOf": likeLastIndexOf,
	"map":         likeMap,
	"pop":         likePop,
	"push":        likePush,
	"reduce":      func(l *like, args []vm.Value) (vm.Value, error) { return likeReduce(l, args, "reduce", false) },
	"reduceRight": func(l *like, args []vm.Value) (vm.Value, error) { return likeReduce(l, args, "reduceRight", true) },
	"reverse":     likeReverse,
	"shift":       likeShift,
	"slice":       likeSlice,
	"some":        func(l *like, args []vm.Value) (vm.Value, error) { return likeSomeEvery(l, args, "some", true) },
	"sort":        likeSort,
	"splice":      likeSplice,
	"toReversed":  onCopy(aToReversed),
	"toSorted":    onCopy(aToSorted),
	"toSpliced":   onCopy(aToSpliced),
	"unshift":     likeUnshift,
	"with":        onCopy(aWith),
}

// SetupGeneric makes the Array.prototype methods of v take array-likes. It
// changes each built-in in place, so a snapshot finds it under its own name.
func SetupGeneric(v *vm.VM) {
	for name, fn := range likeMethods {
		f := v.GetObj(v.Realm.ArrayProto, v.Atoms.Intern(name))
		nd := v.Heap.OwnNative(f.Obj())
		host := nd.Host
		sorts := name == "sort" || name == "toSorted"
		nd.Host = func(v *vm.VM, this vm.Value, args []vm.Value, callee vm.Id) (vm.Value, error) {
			// An array takes the built-in's own path. A sort checks its
			// comparator before it reads anything of the receiver.
			if v.IsArray(this) {
				return host(v, this, args, callee)
			}
			if cmp := vm.Arg(args, 0); sorts && !cmp.IsUndef() && v.TypeOf(cmp) != "function" {
				return vm.UndefVal(), v.ThrowTypeError("Array.prototype." + name + " expects a comparator function or undefined.")
			}
			return runLike(v, this, args, name, fn)
		}
	}
}

// runLike runs method, which fn implements, on array-like this. Everything fn
// holds (see vm.Hold) is released when it returns, so a heap measure in
// program code fn calls counts what fn has only in Go locals.
func runLike(v *vm.VM, this vm.Value, args []vm.Value, method string, fn likeFn) (vm.Value, error) {
	// Reading the length may run program code, whose frames reuse the stack
	// borrowed arguments lie on, so take a copy first.
	args = v.OwnArgs(args)
	defer v.Release(v.Hold(this))
	l, err := openLike(v, this, method)
	if err != nil {
		return vm.UndefVal(), err
	}
	return fn(l, args)
}

// like is an array-like receiver a method runs on.
type like struct {
	v *vm.VM
	// this is the receiver as an object, which a callback gets, and id the
	// object read.
	this vm.Value
	id   vm.Id
	// n is the length the method read on entry.
	n int
	// text marks a string receiver, whose units its wrapper id has. Nothing
	// can write them. ascii is its text when that is all ASCII, and units its
	// code units otherwise, so no element exists until a method reads it.
	text  bool
	ascii string
	units []uint16
	// plain marks a receiver with nothing but ordinary objects on its
	// prototype chain, where an index no string names is no property.
	plain bool
}

// openLike converts this to an object for method and reads its length.
func openLike(v *vm.VM, this vm.Value, method string) (*like, error) {
	// Find the object to read.
	l := &like{v: v, this: this}
	switch {
	case this.IsNullish():
		return nil, v.ThrowTypeError("Array.prototype." + method + " called on null or undefined.")
	case this.Kind == vm.KindObj:
		l.id = this.Obj()
	default:
		l.this = v.Wrap(this)
		l.id = l.this.Obj()
		v.Hold(l.this)
	}

	// Note whether every element is an ordinary property.
	l.plain = true
	for cur := l.id; cur != vm.NoID && l.plain; cur = v.Obj(cur).Proto {
		switch v.Obj(cur).Kind {
		case vm.ObjOrdinary:
		case vm.ObjWrapper:
			// The units of a string receiver itself are read as text.
			prim := v.Unwrap(vm.ObjVal(cur))
			l.plain = cur == l.id && this.Kind != vm.KindObj || prim.Kind != vm.KindStr || v.Text(prim.Str()) == ""
		default:
			l.plain = false
		}
	}

	// A string has as many elements as units.
	if this.Kind == vm.KindStr {
		l.text = true
		if text, ok := v.Atoms.ASCIIText(this.Str()); ok {
			l.ascii, l.n = text, len(text)
		} else {
			l.units = v.Atoms.Units(this.Str())
			l.n = len(l.units)
		}
		return l, nil
	}

	// Read the length, clamped to what an index can be.
	length, err := v.Get(l.id, v.Names.Length)
	if err != nil {
		return nil, err
	}
	n, err := v.ToNumber(length)
	if err != nil {
		return nil, err
	}
	l.n = int(min(max(vm.ToInteger(n), 0), maxLikeLength, math.MaxInt))
	return l, nil
}

// key is the property key of index i.
func (l *like) key(i int) vm.Atom { return l.v.Atoms.Intern(strconv.Itoa(i)) }

// get reads element i, and reports whether the receiver has it.
func (l *like) get(i int) (vm.Value, bool, error) {
	// Make a string's unit on demand.
	v, o := l.v, l.v.Obj(l.id)
	switch {
	case i < len(l.ascii):
		return v.CharStr(uint16(l.ascii[i])), true, nil
	case i < len(l.units):
		return v.CharStr(l.units[i]), true, nil
	}

	// Read arguments and typed elements without naming the index.
	switch o.Kind {
	case vm.ObjArguments:
		if i < len(o.Items) && !o.Items[i].IsUninit() {
			return o.Items[i], true, nil
		}
	default:
		if b := o.Bytes(); b != nil && b.Elem != vm.BytesElemArrayBuffer && b.Elem != vm.BytesElemDataView && i < b.Len {
			return v.TypedGet(v, l.id, i), true, nil
		}
	}

	// Look the property up, then read it.
	key, ok := v.Atoms.LookupIndex(i)
	if !ok {
		if l.plain {
			return vm.UndefVal(), false, nil
		}
		key = l.key(i)
	}
	has, err := v.Has(l.id, key)
	if !has || err != nil {
		return vm.UndefVal(), false, err
	}
	el, err := v.Get(l.id, key)
	return el, true, err
}

// read reads element i without asking first whether the receiver has it.
func (l *like) read(i int) (vm.Value, error) {
	if l.v.Obj(l.id).Kind != vm.ObjProxy {
		el, _, err := l.get(i)
		return el, err
	}
	return l.v.Get(l.id, l.key(i))
}

// readOnly is the TypeError of a write to property name of a string.
func (l *like) readOnly(name string) error {
	return l.v.ThrowTypeError("Cannot assign to read only property '" + name + "'.")
}

// set writes element i, which a string refuses.
func (l *like) set(i int, val vm.Value) error {
	if l.text {
		return l.readOnly(strconv.Itoa(i))
	}
	return l.v.SetProp(l.id, l.key(i), val)
}

// remove deletes element i, which a string refuses. An index no string names
// is no property of an ordinary object, so there is nothing to delete and no
// reason to name it.
func (l *like) remove(i int) error {
	if l.text {
		return l.readOnly(strconv.Itoa(i))
	}
	key, ok := l.v.Atoms.LookupIndex(i)
	if !ok {
		if l.plain {
			return nil
		}
		key = l.key(i)
	}
	return l.v.DeleteProp(l.id, key)
}

// setLength writes the length property, which a string refuses.
func (l *like) setLength(n int) error {
	if l.text {
		return l.readOnly("length")
	}
	return l.v.SetProp(l.id, l.v.Names.Length, vm.NumVal(float64(n)))
}

// fits refuses a length past the largest one.
func (l *like) fits(length int) error {
	if length > maxLikeLength {
		return l.v.ThrowTypeError("An array-like's length cannot pass 2**53-1.")
	}
	return nil
}

// move copies element from to index to, or deletes that when there is none.
func (l *like) move(from, to int) error {
	// Read the source, then write or delete the target.
	el, ok, err := l.get(from)
	if err != nil {
		return err
	}
	if !ok {
		err = l.remove(to)
	} else {
		err = l.set(to, el)
	}
	if err != nil {
		return err
	}
	return l.v.Step()
}

// shiftRange moves the elements [from, l.n) by delta, in the order that
// overwrites none before it is read.
func (l *like) shiftRange(from, delta int) error {
	i, end, step := from, l.n, 1
	if delta > 0 {
		i, end, step = l.n-1, from-1, -1
	}
	for ; i != end; i += step {
		if err := l.move(i, i+delta); err != nil {
			return err
		}
	}
	return nil
}

// relative resolves argument arg as an index counted from the end when
// negative, clamped to [0, n], and as def when undefined.
func (l *like) relative(arg vm.Value, def int) (int, error) {
	// Convert the argument, unless the default stands for it.
	if arg.IsUndef() {
		return def, nil
	}
	n, err := l.v.ToNumber(arg)
	if err != nil {
		return 0, err
	}

	// Count a negative index from the end, and clamp.
	n = vm.ToInteger(n)
	if n < 0 {
		return int(max(float64(l.n)+n, 0)), nil
	}
	return int(min(n, float64(l.n))), nil
}

// copyRange copies the elements [start, end) to a new array, keeping holes.
// It holds the array until the method returns.
func (l *like) copyRange(start, end int) (vm.Value, error) {
	// Refuse a copy no array can hold.
	size := max(end-start, 0)
	if size > l.v.MaxArrayLength() {
		return vm.UndefVal(), l.v.ThrowRangeError("Invalid array length.")
	}
	arr := l.v.NewArray(l.v.NewItems(size))
	l.v.Hold(arr)

	// Copy each element, marking what the receiver lacks as a hole.
	for i := range size {
		el, ok, err := l.get(start + i)
		if err != nil {
			return vm.UndefVal(), err
		}
		if !ok {
			el = vm.UninitVal()
		}
		l.put(arr, i, el)
		if err := l.v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
	return arr, nil
}

// put writes slot i of arr, an array the program has not seen.
func (l *like) put(arr vm.Value, i int, el vm.Value) {
	l.v.Obj(arr.Obj()).Items[i] = el
	l.v.MarkContained(el)
}

// push appends el to arr, an array the program has not seen.
func (l *like) push(arr, el vm.Value) {
	o := l.v.Obj(arr.Obj())
	o.Items = l.v.Heap.AppendItems(o.Items, el)
	l.v.MarkContained(el)
}

// onCopy runs an array method that returns a new array on a copy of the
// receiver's elements.
//
//go:noinline
func onCopy(fn vm.HostFn) likeFn {
	return func(l *like, args []vm.Value) (vm.Value, error) {
		arr, err := l.copyRange(0, l.n)
		if err != nil {
			return vm.UndefVal(), err
		}
		return fn(l.v, arr, args, vm.InvalidId)
	}
}

// callback checks the callback in args for method and prepares its calls
// with receiver this. The caller releases it.
func (l *like) callback(args []vm.Value, method string, this vm.Value) (*iterCallback, error) {
	cb := vm.Arg(args, 0)
	if err := l.v.RequireCallback(cb, "Array."+method); err != nil {
		return nil, err
	}
	return newIterCallback(l.v, cb, this, l.this), nil
}

// each calls visit on each element the receiver has, from either end, until
// visit returns true.
func (l *like) each(reverse bool, visit func(el vm.Value, i int) (bool, error)) error {
	for k := range l.n {
		// Read the element live, and skip one that is absent.
		i := k
		if reverse {
			i = l.n - 1 - k
		}
		el, ok, err := l.get(i)
		if err != nil {
			return err
		}
		if ok {
			if stop, err := visit(el, i); stop || err != nil {
				return err
			}
		}
		if err := l.v.Step(); err != nil {
			return err
		}
	}
	return nil
}

func likeForEach(l *like, args []vm.Value) (vm.Value, error) {
	fn, err := l.callback(args, "forEach", vm.Arg(args, 1))
	if err != nil {
		return vm.UndefVal(), err
	}
	defer fn.run.Release()
	return vm.UndefVal(), l.each(false, func(el vm.Value, i int) (bool, error) {
		return false, fn.call(el, i)
	})
}

func likeMap(l *like, args []vm.Value) (vm.Value, error) {
	// Prepare the callback, then a result of holes.
	fn, err := l.callback(args, "map", vm.Arg(args, 1))
	if err != nil {
		return vm.UndefVal(), err
	}
	defer fn.run.Release()
	if l.n > l.v.MaxArrayLength() {
		return vm.UndefVal(), l.v.ThrowRangeError("Invalid array length.")
	}
	out := l.v.NewItems(l.n)
	markHoles(out)
	arr := l.v.NewArray(out)
	l.v.Hold(arr)

	// Fill in what the callback gives.
	err = l.each(false, func(el vm.Value, i int) (bool, error) {
		err := fn.call(el, i)
		if err == nil {
			var res vm.Value
			fn.run.ResultTo(&res)
			l.put(arr, i, res)
		}
		return false, err
	})
	return arr, err
}

func likeFilter(l *like, args []vm.Value) (vm.Value, error) {
	// Keep each element the callback answers with a truthy value.
	fn, err := l.callback(args, "filter", vm.Arg(args, 1))
	if err != nil {
		return vm.UndefVal(), err
	}
	defer fn.run.Release()
	arr := l.v.NewArray(nil)
	l.v.Hold(arr)
	err = l.each(false, func(el vm.Value, i int) (bool, error) {
		err := fn.call(el, i)
		if err == nil && fn.run.Truthy() {
			l.push(arr, el)
		}
		return false, err
	})
	return arr, err
}

// likeFlatMap is aFlatMap on an array-like.
func likeFlatMap(l *like, args []vm.Value) (vm.Value, error) {
	// Collect what the callback gives, an array's elements one level deep,
	// and hold each result while later callbacks run.
	fn, err := l.callback(args, "flatMap", vm.Arg(args, 1))
	if err != nil {
		return vm.UndefVal(), err
	}
	defer fn.run.Release()
	out := vm.TakeValues()
	err = l.each(false, func(el vm.Value, i int) (bool, error) {
		// Call the callback on the element.
		if err := fn.call(el, i); err != nil {
			return false, err
		}

		// Hold the result and flatten it.
		var res vm.Value
		fn.run.ResultTo(&res)
		l.v.Hold(res)
		if !flattenElem(l.v, res, 1, l.v.MaxArrayLength(), out) {
			return false, l.v.ThrowRangeError("Invalid array length")
		}
		return false, nil
	})
	if err != nil {
		vm.PutValues(out)
		return vm.UndefVal(), err
	}
	return l.v.ArrayOfValues(out), nil
}

// likeSomeEvery is someEvery on an array-like.
func likeSomeEvery(l *like, args []vm.Value, method string, want bool) (vm.Value, error) {
	// Walk until a callback's result decides.
	fn, err := l.callback(args, method, vm.Arg(args, 1))
	if err != nil {
		return vm.UndefVal(), err
	}
	defer fn.run.Release()
	found := false
	err = l.each(false, func(el vm.Value, i int) (bool, error) {
		err := fn.call(el, i)
		found = err == nil && fn.run.Truthy() == want
		return found, err
	})
	return vm.BoolVal(found == want), err
}

// likeFind is findScan on an array-like: it visits absent elements too, as
// undefined.
func likeFind(l *like, args []vm.Value, method string, reverse, returnIndex bool) (vm.Value, error) {
	// Prepare the callback.
	fn, err := l.callback(args, method, vm.Arg(args, 1))
	if err != nil {
		return vm.UndefVal(), err
	}
	defer fn.run.Release()

	// Scan until it accepts an element.
	for k := range l.n {
		i := k
		if reverse {
			i = l.n - 1 - k
		}
		el, err := l.read(i)
		if err == nil {
			err = fn.call(el, i)
		}
		if err != nil {
			return vm.UndefVal(), err
		}
		if fn.run.Truthy() {
			if returnIndex {
				return vm.NumVal(float64(i)), nil
			}
			return el, nil
		}
		if err := l.v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
	if returnIndex {
		return vm.NumVal(-1), nil
	}
	return vm.UndefVal(), nil
}

// likeReduce is reduceScan on an array-like.
func likeReduce(l *like, args []vm.Value, method string, reverse bool) (vm.Value, error) {
	// Prepare the callback, and the accumulator when one was given.
	fn, err := l.callback(args, method, vm.UndefVal())
	if err != nil {
		return vm.UndefVal(), err
	}
	defer fn.run.Release()
	acc, hasAcc := vm.Arg(args, 1), len(args) >= 2
	mark := l.v.Hold(acc)

	// Fold; without an initial value the first element is the accumulator.
	err = l.each(reverse, func(el vm.Value, i int) (bool, error) {
		if !hasAcc {
			acc, hasAcc = el, true
		} else {
			if err := fn.reduce(acc, el, i); err != nil {
				return false, err
			}
			fn.run.ResultTo(&acc)
		}
		l.v.SetHeld(mark, acc)
		return false, nil
	})
	if err == nil && !hasAcc {
		err = l.v.ThrowTypeError("Array." + method + " of an empty array with no initial value.")
	}
	return acc, err
}

func likeIndexOf(l *like, args []vm.Value) (vm.Value, error) {
	// Search the elements present from fromIndex on.
	if l.n == 0 {
		return vm.NumVal(-1), nil
	}
	from, err := l.relative(vm.Arg(args, 1), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	return l.search(args, from, l.n, 1)
}

func likeLastIndexOf(l *like, args []vm.Value) (vm.Value, error) {
	// Search back from fromIndex, which undefined gives as 0 when passed.
	if l.n == 0 {
		return vm.NumVal(-1), nil
	}
	from := l.n - 1
	if len(args) > 1 {
		n, err := l.v.ToNumber(args[1])
		if err != nil {
			return vm.UndefVal(), err
		}
		n = vm.ToInteger(n)
		if n < 0 {
			n += float64(l.n)
		}
		from = int(max(min(n, float64(from)), -1))
	}
	return l.search(args, from, -1, -1)
}

// search is the index of the first element strictly equal to args[0] from
// index from to end by step, or -1.
func (l *like) search(args []vm.Value, from, end, step int) (vm.Value, error) {
	want := vm.Arg(args, 0)
	for i := from; i != end; i += step {
		el, ok, err := l.get(i)
		if err != nil {
			return vm.UndefVal(), err
		}
		if ok && l.v.StrictEq(el, want) {
			return vm.NumVal(float64(i)), nil
		}
		if err := l.v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
	return vm.NumVal(-1), nil
}

func likeIncludes(l *like, args []vm.Value) (vm.Value, error) {
	// Search from fromIndex on; an absent element reads as undefined.
	if l.n == 0 {
		return vm.BoolVal(false), nil
	}
	from, err := l.relative(vm.Arg(args, 1), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	want := vm.Arg(args, 0)
	for i := from; i < l.n; i++ {
		el, err := l.read(i)
		if err != nil {
			return vm.UndefVal(), err
		}
		if l.v.SameValueZero(el, want) {
			return vm.BoolVal(true), nil
		}
		if err := l.v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
	return vm.BoolVal(false), nil
}

func likeAt(l *like, args []vm.Value) (vm.Value, error) {
	// Resolve the index, which may count from the end.
	n, err := l.v.ToNumber(vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), err
	}
	n = vm.ToInteger(n)
	if n < 0 {
		n += float64(l.n)
	}
	if n < 0 || n >= float64(l.n) {
		return vm.UndefVal(), nil
	}
	return l.read(int(n))
}

func likeSlice(l *like, args []vm.Value) (vm.Value, error) {
	// Resolve the range and copy it.
	start, err := l.relative(vm.Arg(args, 0), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	end, err := l.relative(vm.Arg(args, 1), l.n)
	if err != nil {
		return vm.UndefVal(), err
	}
	return l.copyRange(start, end)
}

// likeConcat makes the receiver the first item of the result, since only an
// array spreads.
func likeConcat(l *like, args []vm.Value) (vm.Value, error) {
	// Start from an empty array.
	arr := l.v.NewArray(nil)
	l.v.Hold(arr)
	return aConcat(l.v, arr, append([]vm.Value{l.this}, args...), vm.InvalidId)
}

// likeJoin is join on an array-like.
func likeJoin(l *like, args []vm.Value) (vm.Value, error) {
	// Convert the separator, then each element that is not nullish.
	sep := ","
	if arg := vm.Arg(args, 0); !arg.IsUndef() {
		text, err := l.v.ToString(arg)
		if err != nil {
			return vm.UndefVal(), err
		}
		sep = text
	}
	var b strings.Builder
	for i := range l.n {
		if i > 0 {
			b.WriteString(sep)
		}
		el, err := l.read(i)
		if err != nil {
			return vm.UndefVal(), err
		}
		if !el.IsNullish() {
			text, err := l.v.ToString(el)
			if err != nil {
				return vm.UndefVal(), err
			}
			b.WriteString(text)
		}
		if b.Len() > vm.MaxStringLen {
			return vm.UndefVal(), l.v.ThrowRangeError("Invalid string length")
		}
		if err := l.v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
	return l.v.StrVal(b.String()), nil
}

func likePush(l *like, args []vm.Value) (vm.Value, error) {
	// Write each value past the end, then the length.
	n := l.n + len(args)
	if err := l.fits(n); err != nil {
		return vm.UndefVal(), err
	}
	for i, x := range args {
		if err := l.set(l.n+i, x); err != nil {
			return vm.UndefVal(), err
		}
	}
	return vm.NumVal(float64(n)), l.setLength(n)
}

func likePop(l *like, _ []vm.Value) (vm.Value, error) {
	// An empty receiver only gets its length written.
	if l.n == 0 {
		return vm.UndefVal(), l.setLength(0)
	}

	// Take the last element off, held while a trap or a setter runs.
	el, err := l.read(l.n - 1)
	if err == nil {
		l.v.Hold(el)
		err = l.remove(l.n - 1)
	}
	if err == nil {
		err = l.setLength(l.n - 1)
	}
	return el, err
}

func likeShift(l *like, _ []vm.Value) (vm.Value, error) {
	// An empty receiver only gets its length written.
	if l.n == 0 {
		return vm.UndefVal(), l.setLength(0)
	}

	// Take the first element off, held while a trap or a setter runs, and
	// move the rest down.
	el, err := l.read(0)
	if err == nil {
		l.v.Hold(el)
		err = l.shiftRange(1, -1)
	}
	if err == nil {
		err = l.remove(l.n - 1)
	}
	if err == nil {
		err = l.setLength(l.n - 1)
	}
	return el, err
}

func likeUnshift(l *like, args []vm.Value) (vm.Value, error) {
	// Move the elements up, then write the new ones below them.
	n := l.n + len(args)
	if err := l.fits(n); err != nil {
		return vm.UndefVal(), err
	}
	if len(args) > 0 {
		if err := l.shiftRange(0, len(args)); err != nil {
			return vm.UndefVal(), err
		}
		for i, x := range args {
			if err := l.set(i, x); err != nil {
				return vm.UndefVal(), err
			}
		}
	}
	return vm.NumVal(float64(n)), l.setLength(n)
}

func likeSplice(l *like, args []vm.Value) (vm.Value, error) {
	// Resolve the range to replace.
	start, err := l.relative(vm.Arg(args, 0), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	count := 0
	var ins []vm.Value
	switch len(args) {
	case 0:
	case 1:
		count = l.n - start
	default:
		n, err := l.v.ToNumber(args[1])
		if err != nil {
			return vm.UndefVal(), err
		}
		count = int(min(max(vm.ToInteger(n), 0), float64(l.n-start)))
		ins = args[2:]
	}
	n := l.n - count + len(ins)
	if err := l.fits(n); err != nil {
		return vm.UndefVal(), err
	}

	// Copy what goes, then close or open the gap.
	gone, err := l.copyRange(start, start+count)
	if err != nil {
		return vm.UndefVal(), err
	}
	if delta := len(ins) - count; delta != 0 {
		if err := l.shiftRange(start+count, delta); err != nil {
			return vm.UndefVal(), err
		}
	}
	for i := l.n - 1; i >= n; i-- {
		if err := l.remove(i); err != nil {
			return vm.UndefVal(), err
		}
		if err := l.v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}

	// Write the new elements and the length.
	for i, x := range ins {
		if err := l.set(start+i, x); err != nil {
			return vm.UndefVal(), err
		}
	}
	return gone, l.setLength(n)
}

func likeReverse(l *like, _ []vm.Value) (vm.Value, error) {
	// Swap each pair, moving a hole as a deletion.
	for lo := range l.n / 2 {
		// Read both before writing either, held while a trap or a setter runs.
		hi := l.n - 1 - lo
		a, hasA, err := l.get(lo)
		if err != nil {
			return vm.UndefVal(), err
		}
		mark := l.v.Hold(a)
		b, hasB, err := l.get(hi)
		if err != nil {
			return vm.UndefVal(), err
		}
		l.v.Hold(b)

		// Write each where the other was.
		if hasB {
			err = l.set(lo, b)
		} else if hasA {
			err = l.remove(lo)
		}
		if err == nil {
			if hasA {
				err = l.set(hi, a)
			} else if hasB {
				err = l.remove(hi)
			}
		}
		l.v.Release(mark)
		if err == nil {
			err = l.v.Step()
		}
		if err != nil {
			return vm.UndefVal(), err
		}
	}
	return l.this, nil
}

func likeFill(l *like, args []vm.Value) (vm.Value, error) {
	// Resolve the range, then write each index of it.
	start, err := l.relative(vm.Arg(args, 1), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	end, err := l.relative(vm.Arg(args, 2), l.n)
	if err != nil {
		return vm.UndefVal(), err
	}
	for i := start; i < end; i++ {
		if err := l.set(i, vm.Arg(args, 0)); err != nil {
			return vm.UndefVal(), err
		}
		if err := l.v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
	return l.this, nil
}

func likeCopyWithin(l *like, args []vm.Value) (vm.Value, error) {
	// Resolve the target and the range to copy.
	to, err := l.relative(vm.Arg(args, 0), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	from, err := l.relative(vm.Arg(args, 1), 0)
	if err != nil {
		return vm.UndefVal(), err
	}
	end, err := l.relative(vm.Arg(args, 2), l.n)
	if err != nil {
		return vm.UndefVal(), err
	}

	// Copy from the end when the ranges overlap the other way.
	count := min(end-from, l.n-to)
	for k := range max(count, 0) {
		if from < to && to < from+count {
			k = count - 1 - k
		}
		if err := l.move(from+k, to+k); err != nil {
			return vm.UndefVal(), err
		}
	}
	return l.this, nil
}

func likeSort(l *like, args []vm.Value) (vm.Value, error) {
	// Sort the elements present as an array. A string refuses the first
	// write, so there is no use in sorting its units.
	if l.text && l.n > 0 {
		return vm.UndefVal(), l.readOnly("0")
	}
	arr := l.v.NewArray(nil)
	l.v.Hold(arr)
	err := l.each(false, func(el vm.Value, _ int) (bool, error) {
		l.push(arr, el)
		return false, nil
	})
	if err == nil {
		_, err = aSort(l.v, arr, args, vm.InvalidId)
	}
	if err != nil {
		return vm.UndefVal(), err
	}

	// Write them back in order, with the holes at the end.
	items := l.v.Obj(arr.Obj()).Items
	for i, el := range items {
		if err := l.set(i, el); err != nil {
			return vm.UndefVal(), err
		}
		if err := l.v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
	for i := len(items); i < l.n; i++ {
		if _, ok, err := l.get(i); err != nil {
			return vm.UndefVal(), err
		} else if ok {
			if err := l.remove(i); err != nil {
				return vm.UndefVal(), err
			}
		}
		if err := l.v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
	return l.this, nil
}
