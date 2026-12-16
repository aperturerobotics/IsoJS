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
	// Site names the call that made the helper, for its failed calls.
	Site string
}

// siteName is the name a failed call made while stepping h reports.
func (h *Helper) siteName() string {
	if h.Site == "" {
		return "The called value"
	}
	return h.Site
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
		val, ok = v.StepExoticIter(this.Obj)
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

// getFlattenable opens an iterator record from an iterable, a string when
// allowStrings, or an iterator object, as psychoscript's flattenable does. A
// non-callable @@iterator is a failed call named site. read reports that
// err is what a program getter for @@iterator or next threw, which leaves a
// flatMap without closing its source, as psychoscript calls such a getter
// from the helper's frame.
func getFlattenable(v *vm.VM, val vm.Value, allowStrings bool, name, site string) (iter, next vm.Value, read bool, err error) {
	// Only an object other than a namespace, or an allowed string, flattens.
	ok := (val.Kind == vm.KindStr && allowStrings) ||
		(val.Kind == vm.KindObj && v.Obj(val.Obj).Kind != vm.ObjNamespace)
	if !ok {
		return vm.UndefVal(), vm.UndefVal(), false, v.ThrowTypeError(fmt.Sprintf("%s expects an iterable or iterator, received %s.", name, v.DescribeValue(val)))
	}
	if val.Kind == vm.KindStr {
		// Strings iterate by code point.
		var chars []vm.Value
		for _, r := range v.Text(val.Str) {
			chars = append(chars, v.StrVal(string(r)))
		}
		iter := ExoticIter(v, v.NewArray(chars).Obj, vm.IterValues)
		next, err := v.Get(iter.Obj, v.Names.Next)
		return iter, next, false, err
	}

	// Prefer explicit @@iterator method if defined on the object or prototype chain.
	symMethod, err := v.Get(val.Obj, symIter(v))
	if err != nil {
		return vm.UndefVal(), vm.UndefVal(), true, err
	}
	if !symMethod.IsNullish() {
		if !v.IsCallable(symMethod) {
			return vm.UndefVal(), vm.UndefVal(), false, v.ThrowTypeError(site + " is not a function.")
		}
		iter, err := v.Invoke(symMethod, val, nil)
		if err != nil {
			return vm.UndefVal(), vm.UndefVal(), false, err
		}
		return directRead(v, iter)
	}

	// Built-in arrays and byte views iterate natively even if @@iterator is not explicitly wired.
	if v.IsArray(val) {
		iter := ExoticIter(v, val.Obj, vm.IterValues)
		next, err := v.Get(iter.Obj, v.Names.Next)
		return iter, next, false, err
	}
	if _, ok := v.AsBytes(val.Obj); ok {
		iter := ExoticIter(v, val.Obj, vm.IterValues)
		next, err := v.Get(iter.Obj, v.Names.Next)
		return iter, next, false, err
	}
	return directRead(v, val)
}

// directRead is getDirect, reporting read when what failed was a program
// getter for next.
func directRead(v *vm.VM, val vm.Value) (iter, next vm.Value, read bool, err error) {
	iter, next, err = getDirect(v, val)
	return iter, next, err != nil && val.Kind == vm.KindObj, err
}

// stepRecord calls next on iter and reads { done, value }. A next that is
// not callable is a failed call named site.
func stepRecord(v *vm.VM, iter, next vm.Value, site string) (vm.Value, bool, error) {
	// Invoke next.call(iter) and inspect { done, value }.
	if !v.IsCallable(next) {
		return vm.UndefVal(), true, v.ThrowTypeError(site + " is not a function.")
	}
	res, err := v.Invoke(next, iter, nil)
	if err != nil {
		return vm.UndefVal(), true, err
	}
	if res.Kind != vm.KindObj {
		return vm.UndefVal(), true, v.ThrowTypeError("Iterator next() result must be an object.")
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
	return closeIterAs(v, iter, "Iterator return() result must be an object.")
}

// closeIterAs calls iter.return() if present and non-nullish, failing with
// notObject when it returns a non-object. A helper closed before its first
// value closes its source as psychoscript's prelude closeIterator does, with
// its own message.
func closeIterAs(v *vm.VM, iter vm.Value, notObject string) error {
	_, err := closeIterRead(v, iter, notObject)
	return err
}

// closeIterRead is closeIterAs, reporting read when what failed was a
// program getter for return.
func closeIterRead(v *vm.VM, iter vm.Value, notObject string) (read bool, err error) {
	// Look up return(); a missing or nullish one closes nothing.
	if iter.Kind != vm.KindObj {
		return false, nil
	}
	retFn, err := v.Get(iter.Obj, v.Names.Return)
	if err != nil {
		return true, err
	}
	if retFn.IsNullish() {
		return false, nil
	}

	// Call it and check its result.
	if !v.IsCallable(retFn) {
		return false, v.ThrowTypeError("Iterator return must be a function.")
	}
	res, err := v.Invoke(retFn, iter, nil)
	if err != nil {
		return false, err
	}
	if res.Kind != vm.KindObj {
		return false, v.ThrowTypeError(notObject)
	}
	return false, nil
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
	obj.SetData(h)
	return vm.ObjVal(v.Alloc(obj))
}

func iteratorFrom(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return the argument itself when it already inherits Iterator.prototype,
	// without reading its Symbol.iterator, as psychoscript's iterator_from.
	// Any other iterable's iterator is wrapped, even one that inherits.
	if arg := vm.Arg(args, 0); inheritsIterator(v, arg) {
		return arg, nil
	}
	site := v.CalleeName()
	iter, next, _, err := getFlattenable(v, vm.Arg(args, 0), true, "Iterator.from", site)
	if err != nil {
		return vm.UndefVal(), err
	}
	return newHelper(v, &Helper{
		Iter:  iter,
		Next:  next,
		Op:    HelperWrap,
		State: HelperStart,
		Site:  site,
	}), nil
}

func callbackHelper(v *vm.VM, this vm.Value, args []vm.Value, op HelperOp, name string) (vm.Value, error) {
	// Read next before checking the callback; neither failure closes.
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	cb := vm.Arg(args, 0)
	if err := v.RequireCallback(cb, "Iterator.prototype."+name); err != nil {
		return vm.UndefVal(), err
	}
	return newHelper(v, &Helper{
		Iter:  iter,
		Next:  next,
		Op:    op,
		Fn:    cb,
		State: HelperStart,
		Site:  v.CalleeName(),
	}), nil
}

func countHelper(v *vm.VM, this vm.Value, args []vm.Value, op HelperOp, name string) (vm.Value, error) {
	// Read next before converting the count; neither failure closes.
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	num, err := v.ToNumber(vm.Arg(args, 0))
	if err != nil {
		return vm.UndefVal(), err
	}

	// NaN is rejected; values in (-1, 0) truncate to 0 and are accepted.
	limit := num
	if !math.IsInf(num, 0) {
		limit = math.Trunc(num)
	}
	if math.IsNaN(num) || limit < 0 {
		return vm.UndefVal(), v.ThrowRangeError(fmt.Sprintf("Iterator.prototype.%s expects a non-negative count, received %s.", name, vm.NumToString(num)))
	}
	return newHelper(v, &Helper{
		Iter:  iter,
		Next:  next,
		Op:    op,
		Limit: limit,
		State: HelperStart,
		Site:  v.CalleeName(),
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
			if h, ok := obj.Data().(*Helper); ok {
				return h, nil
			}
		}
	}
	return nil, v.ThrowTypeError(fmt.Sprintf("%%IteratorHelper%%.%s called on incompatible receiver %s.", method, v.DescribeValue(this)))
}

func helperReturn(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Close any active inner iterator and underlying iterator, transitioning to HelperDone.
	h, err := helperOf(v, this, "return")
	if err != nil {
		return vm.UndefVal(), err
	}

	// A running helper cannot be closed; a done one closes as a no-op.
	if h.State == HelperRunning {
		return vm.UndefVal(), v.ThrowTypeError("Iterator helper is already running.")
	}
	if h.State == HelperDone {
		return v.IterResult(vm.UndefVal(), true), nil
	}

	// A helper closed before its first value closes only its source.
	started := h.State == HelperSuspended
	h.State = HelperDone
	if !started {
		if err := closeIterAs(v, h.Iter, "Iterator return() must return an object."); err != nil {
			return vm.UndefVal(), err
		}
		return v.IterResult(vm.UndefVal(), true), nil
	}
	if h.HasInner {
		h.HasInner = false
		if read, err := closeIterRead(v, h.InnerIter, "Iterator return() result must be an object."); err != nil {
			if !read {
				_ = closeIter(v, h.Iter)
			}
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
		return stepRecord(v, h.Iter, h.Next, h.siteName())

	case HelperMap:
		val, done, err := stepRecord(v, h.Iter, h.Next, h.siteName())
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
			val, done, err := stepRecord(v, h.Iter, h.Next, h.siteName())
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
		return stepRecord(v, h.Iter, h.Next, h.siteName())

	case HelperDrop:
		for h.Limit > 0 {
			h.Limit--
			_, done, err := stepRecord(v, h.Iter, h.Next, h.siteName())
			if err != nil || done {
				return vm.UndefVal(), true, err
			}
		}
		return stepRecord(v, h.Iter, h.Next, h.siteName())

	case HelperFlatMap:
		for {
			if h.HasInner {
				val, done, err := stepRecord(v, h.InnerIter, h.InnerNext, "The called value")
				if err != nil {
					h.HasInner = false
					return vm.UndefVal(), true, closeOnError(v, h.Iter, err)
				}
				if !done {
					return val, false, nil
				}
				h.HasInner = false
			}
			outerVal, done, err := stepRecord(v, h.Iter, h.Next, h.siteName())
			if err != nil || done {
				return vm.UndefVal(), true, err
			}
			idx := h.Counter
			h.Counter++
			mapped, err := v.Invoke(h.Fn, vm.UndefVal(), []vm.Value{outerVal, vm.NumVal(idx)})
			if err != nil {
				return vm.UndefVal(), true, closeOnError(v, h.Iter, err)
			}
			inIter, inNext, read, err := getFlattenable(v, mapped, false, "Iterator.prototype.flatMap", h.siteName())
			if read {
				return vm.UndefVal(), true, err
			}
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
	site := v.CalleeName()
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	var out []vm.Value
	for {
		val, done, err := stepRecord(v, iter, next, site)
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
	site := v.CalleeName()
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	cb := vm.Arg(args, 0)
	if err := v.RequireCallback(cb, "Iterator.prototype.forEach"); err != nil {
		return vm.UndefVal(), err
	}
	run := v.PrepareCallback(cb)
	var argv callArgs
	for counter := 0.0; ; counter++ {
		val, done, err := stepRecord(v, iter, next, site)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			return vm.UndefVal(), nil
		}
		if _, err := run.Invoke(vm.UndefVal(), argv.set(val, vm.NumVal(counter))); err != nil {
			return vm.UndefVal(), closeOnError(v, iter, err)
		}
	}
}

func itPredicate(v *vm.VM, this vm.Value, args []vm.Value, mode string) (vm.Value, error) {
	// Shared loop for some, every, and find with early iterator closing.
	site := v.CalleeName()
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}
	cb := vm.Arg(args, 0)
	if err := v.RequireCallback(cb, "Iterator.prototype."+mode); err != nil {
		return vm.UndefVal(), err
	}
	run := v.PrepareCallback(cb)
	var argv callArgs
	for counter := 0.0; ; counter++ {
		val, done, err := stepRecord(v, iter, next, site)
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
		res, err := run.Invoke(vm.UndefVal(), argv.set(val, vm.NumVal(counter)))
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
	site := v.CalleeName()
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}

	// Check that the callback can be called.
	cb := vm.Arg(args, 0)
	if err := v.RequireCallback(cb, "Iterator.prototype.reduce"); err != nil {
		return vm.UndefVal(), err
	}
	run := v.PrepareCallback(cb)
	var argv callArgs

	// Take the initial accumulator from the arguments, or else from the first
	// element.
	hasAcc := len(args) >= 2
	var acc vm.Value
	counter := 0.0
	if hasAcc {
		acc = args[1]
	} else {
		first, done, err := stepRecord(v, iter, next, site)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			return vm.UndefVal(), v.ThrowTypeError("Iterator.prototype.reduce of an empty iterator with no initial value.")
		}
		acc = first
		counter = 1.0
	}

	// Fold each remaining element into the accumulator.
	for ; ; counter++ {
		val, done, err := stepRecord(v, iter, next, site)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			return acc, nil
		}
		acc, err = run.Invoke(vm.UndefVal(), argv.set(acc, val, vm.NumVal(counter)))
		if err != nil {
			return vm.UndefVal(), closeOnError(v, iter, err)
		}
	}
}

// callArgs is an argument buffer reused across a helper's callback calls;
// CallbackRunner.Invoke copies what it needs before the next call.
type callArgs struct{ buf [3]vm.Value }

// set fills the buffer with vals and returns them as a slice.
func (a *callArgs) set(vals ...vm.Value) []vm.Value {
	n := copy(a.buf[:], vals)
	return a.buf[:n]
}
