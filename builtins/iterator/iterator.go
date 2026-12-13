// Package iterator implements live collection iterators and ECMAScript Iterator Helpers.
package iterator

import (
	"fmt"
	"math"

	"github.com/aperturerobotics/isojs/vm"
)

// HelperOp identifies the transformation performed by a lazy iterator helper.
type HelperOp uint8

const (
	// HelperWrap wraps an iterator without transforming its values.
	HelperWrap HelperOp = iota
	// HelperMap applies a mapper to each value.
	HelperMap
	// HelperFilter keeps values for which the predicate is truthy.
	HelperFilter
	// HelperTake stops after a limit of values.
	HelperTake
	// HelperDrop skips a limit of leading values.
	HelperDrop
	// HelperFlatMap flattens the iterables the mapper returns.
	HelperFlatMap
)

// HelperState tracks the lifecycle state of an iterator helper.
type HelperState uint8

const (
	// HelperStart marks a helper that has not produced a value yet.
	HelperStart HelperState = iota
	// HelperSuspended marks a helper paused at a yield.
	HelperSuspended
	// HelperRunning marks a helper that is executing a step.
	HelperRunning
	// HelperDone marks a helper that is exhausted or closed.
	HelperDone
)

// Helper stores the state of a lazy iterator helper over an underlying iterator record.
type Helper struct {
	// Iter is the underlying iterator object.
	Iter vm.Value
	// Next is the cached next method of the underlying iterator.
	Next vm.Value
	// Op selects the transformation applied to each value.
	Op HelperOp
	// Fn is the mapper or predicate callback, if the Op takes one.
	Fn vm.Value
	// Limit is the take or drop count.
	Limit float64
	// InnerIter is the active inner iterator while flat mapping.
	InnerIter vm.Value
	// InnerNext is the cached next method of the inner iterator.
	InnerNext vm.Value
	// HasInner reports whether an inner iterator is active.
	HasInner bool
	// Counter counts the values seen so far.
	Counter float64
	// State is the lifecycle state of the helper.
	State HelperState
	// Site is the helper object that owns this state.
	Site vm.Value
}

// Setup installs Iterator.prototype.next and @@iterator in v.
func Setup(v *vm.VM) {
	// Register next and self-returning @@iterator on Iterator.prototype.
	ip := v.Realm.IterProto
	v.Method(ip, "next", 0, iterNext)
	v.DefineHidden(ip, symIter(v), v.NativeFunction("[Symbol.iterator]", 0, iterSelf, vm.UndefVal()))
}

// symIter returns the property key under which @@iterator methods are stored.
func symIter(v *vm.VM) vm.Atom {
	return vm.SymIterator
}

func iterSelf(_ *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	return this, nil
}

// ExoticIter allocates a live iterator over the elements of target.
func ExoticIter(v *vm.VM, target vm.Id, kind vm.IterKind) vm.Value {
	return v.NewExoticIter(target, kind)
}

// exhausted marks an exotic iterator that has already reported done; once
// finished it stays finished even if its target later grows, as ECMAScript
// %ArrayIteratorPrototype%.next requires.
const exhausted = math.MaxInt

func exoticStep(v *vm.VM, id vm.Id) (vm.Value, bool) {
	// Advance an exotic iterator over Bytes or Array targets.
	obj := v.Obj(id)
	if obj == nil || obj.Kind != vm.ObjExoticIter || obj.Exotic == nil {
		return vm.UndefVal(), false
	}
	ed := obj.Exotic
	idx := ed.Pos
	if idx == exhausted {
		return vm.UndefVal(), false
	}

	// Read the element at the current position from a byte buffer or an array.
	var el vm.Value
	if bd, ok := v.AsBytes(ed.Target); ok {
		data := bd.Slice()
		if idx >= len(data) {
			ed.Pos = exhausted
			return vm.UndefVal(), false
		}
		el = vm.NumVal(float64(data[idx]))
	} else if v.IsArray(vm.ObjVal(ed.Target)) {
		items := v.Obj(ed.Target).Items
		if idx >= len(items) {
			ed.Pos = exhausted
			return vm.UndefVal(), false
		}
		el = items[idx]
		if el.IsUninit() {
			el = vm.UndefVal()
		}
	} else {
		return vm.UndefVal(), false
	}

	// Advance the position and shape the result by iteration kind.
	ed.Pos++
	switch ed.Kind {
	case vm.IterKeys:
		return vm.NumVal(float64(idx)), true
	case vm.IterValues:
		return el, true
	default:
		return v.NewArray([]vm.Value{vm.NumVal(float64(idx)), el}), true
	}
}

func iterNext(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Step built-in and exotic iterators and wrap the result in { value, done }.
	if this.Kind != vm.KindObj {
		return vm.UndefVal(), nextIncompatible(v, this)
	}
	obj := v.Obj(this.Obj)
	if obj == nil {
		return vm.UndefVal(), nextIncompatible(v, this)
	}
	var val vm.Value
	var ok bool
	switch obj.Kind {
	case vm.ObjExoticIter:
		val, ok = exoticStep(v, this.Obj)
	case vm.ObjMapIter:
		val, ok = v.StepMapIter(this.Obj)
	default:
		return vm.UndefVal(), nextIncompatible(v, this)
	}
	if ok {
		return v.IterResult(val, false), nil
	}
	return v.IterResult(vm.UndefVal(), true), nil
}

// nextIncompatible is psychoscript's TypeError for Iterator.prototype.next
// called on a receiver that is not a built-in iterator.
func nextIncompatible(v *vm.VM, this vm.Value) error {
	return v.ThrowTypeError("Iterator.prototype.next called on incompatible receiver " + v.DescribeValue(this) + ".")
}

// SetupHelpers installs Iterator, Iterator.from, Iterator.prototype helper methods,
// and %IteratorHelperPrototype% in v.
func SetupHelpers(v *vm.VM) {
	// Register abstract Iterator constructor and static Iterator.from.
	ip := v.Realm.IterProto
	ctor := v.Ctor("Iterator", 0, iteratorCtor, ip, vm.UndefVal())
	v.Method(ctor.Obj, "from", 1, iteratorFrom)

	// Register lazy and eager helper methods on Iterator.prototype.
	v.Methods(ip, []vm.MethodSpec{
		{Name: "map", Length: 1, Fn: itMap},
		{Name: "filter", Length: 1, Fn: itFilter},
		{Name: "take", Length: 1, Fn: itTake},
		{Name: "drop", Length: 1, Fn: itDrop},
		{Name: "flatMap", Length: 1, Fn: itFlatMap},
		{Name: "toArray", Length: 0, Fn: itToArray},
		{Name: "reduce", Length: 1, Fn: itReduce},
		{Name: "forEach", Length: 1, Fn: itForEach},
		{Name: "some", Length: 1, Fn: itSome},
		{Name: "every", Length: 1, Fn: itEvery},
		{Name: "find", Length: 1, Fn: itFind},
	})

	// Create %IteratorHelperPrototype% inheriting from Iterator.prototype.
	hp := v.Plain(ip)
	v.Realm.IterHelperProto = hp
	v.Methods(hp, []vm.MethodSpec{
		{Name: "next", Length: 0, Fn: helperNext},
		{Name: "return", Length: 0, Fn: helperReturn},
	})
}

func iteratorCtor(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	if this.IsUninit() {
		return vm.UndefVal(), v.ThrowTypeError("Iterator is abstract; use Iterator.from(...) or a built-in iterator.")
	}
	return vm.UndefVal(), v.ThrowTypeError("Constructor Iterator requires 'new'.")
}

func getDirect(v *vm.VM, val vm.Value) (vm.Value, vm.Value, error) {
	// Read the iterator's next method once per ECMAScript GetIteratorDirect.
	if val.Kind != vm.KindObj {
		return vm.UndefVal(), vm.UndefVal(), v.ThrowTypeError("An iterator must be an object.")
	}
	next, err := v.Get(val.Obj, v.Names.Next)
	if err != nil {
		return vm.UndefVal(), vm.UndefVal(), err
	}
	return val, next, nil
}

func inheritsIterator(v *vm.VM, val vm.Value) bool {
	// Walk the prototype chain to check whether val inherits from Iterator.prototype.
	if val.Kind != vm.KindObj {
		return false
	}
	cur := val.Obj
	for steps := 0; cur != vm.InvalidId && steps < 64; steps++ {
		obj := v.Obj(cur)
		if obj == nil {
			return false
		}
		if obj.Proto == v.Realm.IterProto {
			return true
		}
		cur = obj.Proto
	}
	return false
}

func getFlattenable(v *vm.VM, val vm.Value, allowStrings bool, name string) (vm.Value, vm.Value, error) {
	// Obtain an iterator record from an iterable, string (if allowed), or raw iterator object.
	if val.Kind == vm.KindStr {
		if !allowStrings {
			return vm.UndefVal(), vm.UndefVal(), v.ThrowTypeError(fmt.Sprintf("%s requires an object.", name))
		}
		// Strings iterate by code point.
		var chars []vm.Value
		for _, r := range v.Text(val.Str) {
			chars = append(chars, v.StrVal(string(r)))
		}
		iter := ExoticIter(v, v.NewArray(chars).Obj, vm.IterValues)
		next, err := v.Get(iter.Obj, v.Names.Next)
		return iter, next, err
	}
	if val.Kind != vm.KindObj {
		return vm.UndefVal(), vm.UndefVal(), v.ThrowTypeError(fmt.Sprintf("%s requires an object.", name))
	}

	// Prefer explicit @@iterator method if defined on the object or prototype chain.
	symMethod, err := v.Get(val.Obj, symIter(v))
	if err != nil {
		return vm.UndefVal(), vm.UndefVal(), err
	}
	if !symMethod.IsNullish() {
		if !v.IsCallable(symMethod) {
			return vm.UndefVal(), vm.UndefVal(), v.ThrowTypeError("@@iterator is not a function.")
		}
		iter, err := v.Invoke(symMethod, val, nil)
		if err != nil {
			return vm.UndefVal(), vm.UndefVal(), err
		}
		return getDirect(v, iter)
	}

	// Built-in arrays and byte views iterate natively even if @@iterator is not explicitly wired.
	if v.IsArray(val) {
		iter := ExoticIter(v, val.Obj, vm.IterValues)
		next, err := v.Get(iter.Obj, v.Names.Next)
		return iter, next, err
	}
	if _, ok := v.AsBytes(val.Obj); ok {
		iter := ExoticIter(v, val.Obj, vm.IterValues)
		next, err := v.Get(iter.Obj, v.Names.Next)
		return iter, next, err
	}
	return getDirect(v, val)
}

func stepRecord(v *vm.VM, iter, next vm.Value) (vm.Value, bool, error) {
	// Invoke next.call(iter) and inspect { done, value }.
	if !v.IsCallable(next) {
		return vm.UndefVal(), true, v.ThrowTypeError("Iterator next is not a function.")
	}
	res, err := v.Invoke(next, iter, nil)
	if err != nil {
		return vm.UndefVal(), true, err
	}
	if res.Kind != vm.KindObj {
		return vm.UndefVal(), true, v.ThrowTypeError("Iterator result is not an object.")
	}

	// Read done flag and yield value when not finished.
	doneVal, err := v.Get(res.Obj, v.Names.Done)
	if err != nil {
		return vm.UndefVal(), true, err
	}
	if v.Truthy(doneVal) {
		return vm.UndefVal(), true, nil
	}
	val, err := v.Get(res.Obj, v.Names.Value)
	if err != nil {
		return vm.UndefVal(), true, err
	}
	return val, false, nil
}

func closeIter(v *vm.VM, iter vm.Value) error {
	// Call iter.return() if present and non-nullish.
	if iter.Kind != vm.KindObj {
		return nil
	}
	retFn, err := v.Get(iter.Obj, v.Names.Return)
	if err != nil || retFn.IsNullish() {
		return err
	}
	if !v.IsCallable(retFn) {
		return v.ThrowTypeError("Iterator return is not a function.")
	}
	res, err := v.Invoke(retFn, iter, nil)
	if err != nil {
		return err
	}
	if res.Kind != vm.KindObj {
		return v.ThrowTypeError("Iterator return result is not an object.")
	}
	return nil
}

func closeOnError(v *vm.VM, iter vm.Value, origErr error) error {
	// Close iter ignoring any secondary error so origErr is preserved.
	_ = closeIter(v, iter)
	return origErr
}

func newHelper(v *vm.VM, h *Helper) vm.Value {
	// Allocate a helper object inheriting from %IteratorHelperPrototype%.
	proto := v.Realm.IterHelperProto
	if proto == vm.InvalidId {
		proto = v.Realm.IterProto
	}
	obj := vm.NewObj(proto, vm.ObjIterHelper)
	obj.Data = h
	return vm.ObjVal(v.Alloc(obj))
}

func iteratorFrom(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return iterator directly if it already inherits Iterator.prototype, else wrap it.
	iter, next, err := getFlattenable(v, vm.Arg(args, 0), true, "Iterator.from")
	if err != nil {
		return vm.UndefVal(), err
	}
	if inheritsIterator(v, iter) {
		return iter, nil
	}
	return newHelper(v, &Helper{
		Iter:  iter,
		Next:  next,
		Op:    HelperWrap,
		State: HelperStart,
		Site:  v.StrVal("Iterator.from"),
	}), nil
}

func callbackHelper(v *vm.VM, this vm.Value, args []vm.Value, op HelperOp, name string) (vm.Value, error) {
	// Validate receiver and callback, closing the iterator if callback is not callable.
	if this.Kind != vm.KindObj {
		return vm.UndefVal(), v.ThrowTypeError(fmt.Sprintf("Iterator.prototype.%s requires an object.", name))
	}
	cb := vm.Arg(args, 0)
	if !v.IsCallable(cb) {
		_ = closeIter(v, this)
		return vm.UndefVal(), v.ThrowTypeError(fmt.Sprintf("Iterator.prototype.%s callback must be a function.", name))
	}
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	return newHelper(v, &Helper{
		Iter:  iter,
		Next:  next,
		Op:    op,
		Fn:    cb,
		State: HelperStart,
	}), nil
}

func countHelper(v *vm.VM, this vm.Value, args []vm.Value, op HelperOp, name string) (vm.Value, error) {
	// Validate non-negative integer limit (or +Infinity), closing receiver on invalid limit.
	if this.Kind != vm.KindObj {
		return vm.UndefVal(), v.ThrowTypeError(fmt.Sprintf("Iterator.prototype.%s requires an object.", name))
	}
	num, err := v.ToNumber(vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), closeOnError(v, this, err)
	}

	// Per spec, NaN is rejected before truncation; negativity is checked after
	// ToIntegerOrInfinity so values in (-1, 0) truncate to 0 and are accepted.
	if math.IsNaN(num) {
		return vm.UndefVal(), closeOnError(v, this, v.ThrowRangeError(fmt.Sprintf("Iterator.prototype.%s limit must be non-negative.", name)))
	}
	limit := vm.ToInteger(num)
	if limit < 0 {
		return vm.UndefVal(), closeOnError(v, this, v.ThrowRangeError(fmt.Sprintf("Iterator.prototype.%s limit must be non-negative.", name)))
	}
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	return newHelper(v, &Helper{
		Iter:  iter,
		Next:  next,
		Op:    op,
		Limit: limit,
		State: HelperStart,
	}), nil
}

func itMap(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return callbackHelper(v, this, args, HelperMap, "map")
}

func itFilter(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return callbackHelper(v, this, args, HelperFilter, "filter")
}

func itFlatMap(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return callbackHelper(v, this, args, HelperFlatMap, "flatMap")
}

func itTake(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return countHelper(v, this, args, HelperTake, "take")
}

func itDrop(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return countHelper(v, this, args, HelperDrop, "drop")
}

func helperOf(v *vm.VM, this vm.Value, method string) (*Helper, error) {
	if this.Kind == vm.KindObj {
		if obj := v.Obj(this.Obj); obj != nil && obj.Kind == vm.ObjIterHelper {
			if h, ok := obj.Data.(*Helper); ok {
				return h, nil
			}
		}
	}
	return nil, v.ThrowTypeError(fmt.Sprintf("IteratorHelper.prototype.%s requires an iterator helper.", method))
}

func helperReturn(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Close any active inner iterator and underlying iterator, transitioning to HelperDone.
	h, err := helperOf(v, this, "return")
	if err != nil {
		return vm.UndefVal(), err
	}
	if h.State == HelperRunning {
		return vm.UndefVal(), v.ThrowTypeError("Iterator helper is already running.")
	}
	if h.State == HelperDone {
		return v.IterResult(vm.UndefVal(), true), nil
	}
	h.State = HelperDone
	if h.HasInner {
		h.HasInner = false
		if err := closeIter(v, h.InnerIter); err != nil {
			_ = closeIter(v, h.Iter)
			return vm.UndefVal(), err
		}
	}
	if err := closeIter(v, h.Iter); err != nil {
		return vm.UndefVal(), err
	}
	return v.IterResult(vm.UndefVal(), true), nil
}

func helperNext(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Advance the helper state machine one yielded value at a time.
	h, err := helperOf(v, this, "next")
	if err != nil {
		return vm.UndefVal(), err
	}
	if h.State == HelperRunning {
		return vm.UndefVal(), v.ThrowTypeError("Iterator helper is already running.")
	}
	if h.State == HelperDone {
		return v.IterResult(vm.UndefVal(), true), nil
	}
	h.State = HelperRunning

	// Step the helper and mark it done when the underlying iterator throws.
	val, done, err := stepHelper(v, h)
	if err != nil {
		h.State = HelperDone
		return vm.UndefVal(), err
	}
	if done {
		h.State = HelperDone
		return v.IterResult(vm.UndefVal(), true), nil
	}
	h.State = HelperSuspended
	return v.IterResult(val, false), nil
}

func stepHelper(v *vm.VM, h *Helper) (vm.Value, bool, error) {
	// Execute the helper's operation until it yields one value or completes.
	switch h.Op {
	case HelperWrap:
		return stepRecord(v, h.Iter, h.Next)

	case HelperMap:
		val, done, err := stepRecord(v, h.Iter, h.Next)
		if err != nil || done {
			return vm.UndefVal(), true, err
		}
		idx := h.Counter
		h.Counter++
		mapped, err := v.Invoke(h.Fn, vm.UndefVal(), []vm.Value{val, vm.NumVal(idx)})
		if err != nil {
			return vm.UndefVal(), true, closeOnError(v, h.Iter, err)
		}
		return mapped, false, nil

	case HelperFilter:
		for {
			val, done, err := stepRecord(v, h.Iter, h.Next)
			if err != nil || done {
				return vm.UndefVal(), true, err
			}
			idx := h.Counter
			h.Counter++
			keep, err := v.Invoke(h.Fn, vm.UndefVal(), []vm.Value{val, vm.NumVal(idx)})
			if err != nil {
				return vm.UndefVal(), true, closeOnError(v, h.Iter, err)
			}
			if v.Truthy(keep) {
				return val, false, nil
			}
		}

	case HelperTake:
		if h.Limit <= 0 {
			if err := closeIter(v, h.Iter); err != nil {
				return vm.UndefVal(), true, err
			}
			return vm.UndefVal(), true, nil
		}
		h.Limit--
		return stepRecord(v, h.Iter, h.Next)

	case HelperDrop:
		for h.Limit > 0 {
			h.Limit--
			_, done, err := stepRecord(v, h.Iter, h.Next)
			if err != nil || done {
				return vm.UndefVal(), true, err
			}
		}
		return stepRecord(v, h.Iter, h.Next)

	case HelperFlatMap:
		for {
			if h.HasInner {
				val, done, err := stepRecord(v, h.InnerIter, h.InnerNext)
				if err != nil {
					h.HasInner = false
					return vm.UndefVal(), true, closeOnError(v, h.Iter, err)
				}
				if !done {
					return val, false, nil
				}
				h.HasInner = false
			}
			outerVal, done, err := stepRecord(v, h.Iter, h.Next)
			if err != nil || done {
				return vm.UndefVal(), true, err
			}
			idx := h.Counter
			h.Counter++
			mapped, err := v.Invoke(h.Fn, vm.UndefVal(), []vm.Value{outerVal, vm.NumVal(idx)})
			if err != nil {
				return vm.UndefVal(), true, closeOnError(v, h.Iter, err)
			}
			inIter, inNext, err := getFlattenable(v, mapped, false, "Iterator.prototype.flatMap")
			if err != nil {
				return vm.UndefVal(), true, closeOnError(v, h.Iter, err)
			}
			h.InnerIter = inIter
			h.InnerNext = inNext
			h.HasInner = true
		}

	default:
		return vm.UndefVal(), true, nil
	}
}

func itToArray(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Drain the iterator into a new Array.
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	var out []vm.Value
	for {
		val, done, err := stepRecord(v, iter, next)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			return v.NewArray(out), nil
		}
		out = append(out, val)
	}
}

func itForEach(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Invoke callback(value, counter) for every element of the iterator.
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	cb := vm.Arg(args, 0)
	if !v.IsCallable(cb) {
		return vm.UndefVal(), closeOnError(v, iter, v.ThrowTypeError("Iterator.prototype.forEach callback must be a function."))
	}
	for counter := 0.0; ; counter++ {
		val, done, err := stepRecord(v, iter, next)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			return vm.UndefVal(), nil
		}
		if _, err := v.Invoke(cb, vm.UndefVal(), []vm.Value{val, vm.NumVal(counter)}); err != nil {
			return vm.UndefVal(), closeOnError(v, iter, err)
		}
	}
}

func itPredicate(v *vm.VM, this vm.Value, args []vm.Value, mode string) (vm.Value, error) {
	// Shared loop for some, every, and find with early iterator closing.
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	cb := vm.Arg(args, 0)
	if !v.IsCallable(cb) {
		return vm.UndefVal(), closeOnError(v, iter, v.ThrowTypeError(fmt.Sprintf("Iterator.prototype.%s callback must be a function.", mode)))
	}
	for counter := 0.0; ; counter++ {
		val, done, err := stepRecord(v, iter, next)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			if mode == "every" {
				return vm.BoolVal(true), nil
			}
			if mode == "some" {
				return vm.BoolVal(false), nil
			}
			return vm.UndefVal(), nil
		}
		res, err := v.Invoke(cb, vm.UndefVal(), []vm.Value{val, vm.NumVal(counter)})
		if err != nil {
			return vm.UndefVal(), closeOnError(v, iter, err)
		}
		truthy := v.Truthy(res)
		if mode == "some" && truthy {
			if err := closeIter(v, iter); err != nil {
				return vm.UndefVal(), err
			}
			return vm.BoolVal(true), nil
		}
		if mode == "every" && !truthy {
			if err := closeIter(v, iter); err != nil {
				return vm.UndefVal(), err
			}
			return vm.BoolVal(false), nil
		}
		if mode == "find" && truthy {
			if err := closeIter(v, iter); err != nil {
				return vm.UndefVal(), err
			}
			return val, nil
		}
	}
}

func itSome(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return itPredicate(v, this, args, "some")
}

func itEvery(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return itPredicate(v, this, args, "every")
}

func itFind(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return itPredicate(v, this, args, "find")
}

func itReduce(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Fold iterator elements left-to-right with optional initial accumulator.
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	cb := vm.Arg(args, 0)
	if !v.IsCallable(cb) {
		return vm.UndefVal(), closeOnError(v, iter, v.ThrowTypeError("Iterator.prototype.reduce callback must be a function."))
	}
	hasAcc := len(args) >= 2
	var acc vm.Value
	counter := 0.0
	if hasAcc {
		acc = args[1]
	} else {
		first, done, err := stepRecord(v, iter, next)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			return vm.UndefVal(), v.ThrowTypeError("Reduce of empty iterator with no initial value.")
		}
		acc = first
		counter = 1.0
	}

	// Fold each remaining element into the accumulator.
	for ; ; counter++ {
		val, done, err := stepRecord(v, iter, next)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			return acc, nil
		}
		acc, err = v.Invoke(cb, vm.UndefVal(), []vm.Value{acc, val, vm.NumVal(counter)})
		if err != nil {
			return vm.UndefVal(), closeOnError(v, iter, err)
		}
	}
}
