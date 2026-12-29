// Package iterator implements live collection iterators and ECMAScript Iterator Helpers.
package iterator

import (
	"math"
	"slices"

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
	// HelperConcat yields each of several iterables' values in turn.
	HelperConcat
	// HelperZip yields one value from each of several iterators at a time.
	HelperZip
	// HelperChunks yields arrays of consecutive values.
	HelperChunks
	// HelperWindows yields arrays of neighbouring values, one step apart.
	HelperWindows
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
	// many holds what the ops from HelperConcat on need, and is nil for others.
	many *many
	// args holds the value and index a closure callback is called with;
	// the call copies them onto the stack, so one buffer serves every step.
	args [2]vm.Value
	// run caches the prepared CallbackRunner for Fn across steps; released
	// once the helper reaches HelperDone.
	run vm.CallbackRunner
	// runReady reports whether run has been prepared for Fn.
	runReady bool
	// srcKind caches the resolved built-in sibling kind of (Iter, Next).
	srcKind uint8
	// srcID caches Iter.Obj() when srcKind is helperSrcExotic or helperSrcMap.
	srcID vm.Id
	// srcHelper caches *Helper when srcKind is helperSrcHelper.
	srcHelper *Helper
}

// helperSrc kinds classify an immutable (Helper.Iter, Helper.Next) pair once.
const (
	helperSrcUnset uint8 = iota
	helperSrcGeneric
	helperSrcExotic
	helperSrcMap
	helperSrcHelper
)

// releaseRunner returns any cached CallbackRunner frame to the VM spare pool.
func (h *Helper) releaseRunner() {
	if h.runReady {
		h.run.Release()
		h.runReady = false
	}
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
	v.BorrowArgs(v.Method(ip, "next", 0, iterNext))
	if next := v.GetObj(ip, v.Names.Next); next.Kind == vm.KindObj {
		v.Realm.IterNext = next.Obj()
	}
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
	obj := v.Obj(this.Obj())
	if obj == nil {
		return vm.UndefVal(), nextIncompatible(v, this)
	}
	var val vm.Value
	var ok bool
	switch obj.Kind {
	case vm.ObjExoticIter:
		val, ok = v.StepExoticIter(this.Obj())
	case vm.ObjMapIter:
		val, ok = v.StepMapIter(this.Obj())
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
	v.Method(ctor.Obj(), "from", 1, iteratorFrom)

	// Register lazy and eager helper methods on Iterator.prototype.
	v.Methods(ip, []vm.MethodSpec{
		{Name: "map", Length: 1, Fn: itMap, BorrowsArgs: true},
		{Name: "filter", Length: 1, Fn: itFilter, BorrowsArgs: true},
		{Name: "take", Length: 1, Fn: itTake, BorrowsArgs: true},
		{Name: "drop", Length: 1, Fn: itDrop, BorrowsArgs: true},
		{Name: "flatMap", Length: 1, Fn: itFlatMap, BorrowsArgs: true},
		{Name: "toArray", Length: 0, Fn: itToArray, BorrowsArgs: true},
		{Name: "reduce", Length: 1, Fn: itReduce, BorrowsArgs: true},
		{Name: "forEach", Length: 1, Fn: itForEach, BorrowsArgs: true},
		{Name: "some", Length: 1, Fn: itSome, BorrowsArgs: true},
		{Name: "every", Length: 1, Fn: itEvery, BorrowsArgs: true},
		{Name: "find", Length: 1, Fn: itFind, BorrowsArgs: true},
	})

	// Create %IteratorHelperPrototype% inheriting from Iterator.prototype.
	hp := v.Plain(ip)
	v.Realm.IterHelperProto = hp
	v.Methods(hp, []vm.MethodSpec{
		{Name: "next", Length: 0, Fn: helperNext, BorrowsArgs: true},
		{Name: "return", Length: 0, Fn: helperReturn, BorrowsArgs: true},
	})
	if next := v.GetObj(hp, v.Names.Next); next.Kind == vm.KindObj {
		v.Realm.IterHelperNext = next.Obj()
	}
	v.RegisterHostSnapshot("iterator.Helper", restoreHelperSnapshot)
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
	next, err := v.Get(val.Obj(), v.Names.Next)
	if err != nil {
		return vm.UndefVal(), vm.UndefVal(), err
	}
	v.Fuel(vm.NativeFuel)
	return val, next, nil
}

func inheritsIterator(v *vm.VM, val vm.Value) bool {
	// Walk the prototype chain to check whether val inherits from Iterator.prototype.
	if val.Kind != vm.KindObj {
		return false
	}
	cur := val.Obj()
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
	// The check enters flattenable, calls $IsObject on anything but a string,
	// and $Describe when it fails.
	v.Fuel(vm.FnFuel)
	if val.Kind != vm.KindStr {
		v.Fuel(vm.NativeFuel)
	}
	ok := (val.Kind == vm.KindStr && allowStrings) ||
		(val.Kind == vm.KindObj && v.Obj(val.Obj()).Kind != vm.ObjNamespace)
	if !ok {
		v.Fuel(vm.NativeFuel)
		return vm.UndefVal(), vm.UndefVal(), false, v.ThrowTypeError(name + " expects an iterable or iterator, received " + v.DescribeValue(val) + ".")
	}

	// Read the @@iterator method: a string's through String.prototype, where
	// a program getter runs with the string as this (psychoscript's
	// get_calling_value), an object's from its own chain.
	var symMethod vm.Value
	if val.Kind == vm.KindStr {
		symMethod, err = v.GetCallingValue(val, symIter(v))
	} else {
		symMethod, err = v.Get(val.Obj(), symIter(v))
	}
	if err != nil {
		return vm.UndefVal(), vm.UndefVal(), true, err
	}
	if !symMethod.IsNullish() {
		if !v.IsCallable(symMethod) {
			return vm.UndefVal(), vm.UndefVal(), false, v.ThrowTypeError(site + " is not a function.")
		}
		iter, err := v.InvokeCounted(symMethod, val, nil)
		if err != nil {
			return vm.UndefVal(), vm.UndefVal(), false, err
		}
		return directRead(v, iter)
	}

	// A string without a method is no iterator; built-in arrays and byte
	// views iterate natively even if @@iterator is not explicitly wired.
	if val.Kind == vm.KindStr {
		return directRead(v, val)
	}
	if v.IsArray(val) {
		iter := ExoticIter(v, val.Obj(), vm.IterValues)
		next, err := v.Get(iter.Obj(), v.Names.Next)
		return iter, next, false, err
	}
	if _, ok := v.AsBytes(val.Obj()); ok {
		iter := ExoticIter(v, val.Obj(), vm.IterValues)
		next, err := v.Get(iter.Obj(), v.Names.Next)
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

// steppedDirectly reports whether psychoscript steps iter without counting
// a call of its next: a built-in iterator, a generator or a helper.
func steppedDirectly(v *vm.VM, iter vm.Value) bool {
	if iter.Kind != vm.KindObj {
		return false
	}
	switch v.Obj(iter.Obj()).Kind {
	case vm.ObjExoticIter, vm.ObjMapIter, vm.ObjGenerator, vm.ObjIterHelper:
		return true
	}
	return false
}

// stepRecord calls next on iter and reads { done, value }. A next that is
// not callable is a failed call named site. The call is counted unless the
// reference steps iter directly.
func stepRecord(v *vm.VM, iter, next vm.Value, site string) (vm.Value, bool, error) {
	// Invoke next.call(iter) and inspect { done, value }.
	if !v.IsCallable(next) {
		return vm.UndefVal(), true, v.ThrowTypeError(site + " is not a function.")
	}
	if val, done, ok, err := stepSibling(v, iter, next); ok {
		return val, done, err
	}
	call := v.InvokeCounted
	if steppedDirectly(v, iter) {
		call = v.Invoke
	}
	res, err := call(next, iter, nil)
	if err != nil {
		return vm.UndefVal(), true, err
	}
	if res.Kind != vm.KindObj {
		return vm.UndefVal(), true, v.ThrowTypeError("Iterator next() result must be an object.")
	}

	// Read done flag and yield value when not finished.
	doneVal, err := v.GetCalling(res.Obj(), v.Names.Done)
	if err != nil {
		return vm.UndefVal(), true, err
	}
	if v.Truthy(doneVal) {
		return vm.UndefVal(), true, nil
	}
	val, err := v.GetCalling(res.Obj(), v.Names.Value)
	if err != nil {
		return vm.UndefVal(), true, err
	}
	return val, false, nil
}

// stepSibling steps iter in Go when next is the built-in next a call would
// run on it, inside the frame Invoke runs that native uncounted in, so the
// step makes no result object to read back. A built-in next's result holds
// done and value as own data properties, so skipping their reads runs no
// program code. ok false leaves the call to the caller: another next, or
// the depth limit whose RangeError the call throws.
func stepSibling(v *vm.VM, iter, next vm.Value) (val vm.Value, done, ok bool, err error) {
	// Only an object source whose next is an object can be a sibling.
	if iter.Kind != vm.KindObj || next.Kind != vm.KindObj {
		return vm.UndefVal(), false, false, nil
	}
	obj := v.Obj(iter.Obj())

	// Step a built-in iterator as iterNext does, or a helper as helperNext.
	switch obj.Kind {
	case vm.ObjExoticIter, vm.ObjMapIter:
		if next.Obj() != v.Realm.IterNext || !v.EnterUncounted() {
			return vm.UndefVal(), false, false, nil
		}
		var more bool
		if obj.Kind == vm.ObjExoticIter {
			val, more = v.StepExoticIter(iter.Obj())
		} else {
			val, more = v.StepMapIter(iter.Obj())
		}
		v.LeaveUncounted()
		return val, !more, true, nil
	case vm.ObjIterHelper:
		h, isHelper := obj.Data().(*Helper)
		if !isHelper || !isHelperNext(v, next) || !v.EnterUncounted() {
			return vm.UndefVal(), false, false, nil
		}
		val, done, err = h.advance(v)
		v.LeaveUncounted()
		return val, done, true, err
	}
	return vm.UndefVal(), false, false, nil
}

// isHelperNext reports whether next is the built-in helperNext function,
// avoiding reflect.ValueOf in the common case where Realm.IterHelperNext is set.
func isHelperNext(v *vm.VM, next vm.Value) bool {
	if v.Realm.IterHelperNext != vm.NoID {
		return next.Kind == vm.KindObj && next.Obj() == v.Realm.IterHelperNext
	}
	return v.IsHost(next, helperNext)
}

// consumeStep steps the record of toArray, reduce, forEach, some, every or
// find as psychoscript's consume does: an iterator it steps directly keeps
// no next, so the VM steps it (a byte view's or host source's iterator
// reading its next again each step), and any other has its next called.
func consumeStep(v *vm.VM, iter, next vm.Value, site string) (vm.Value, bool, error) {
	// An iterator the reference does not step directly has its next called.
	if !steppedDirectly(v, iter) {
		return stepRecord(v, iter, next, site)
	}

	// The VM reads a helper's next each step and calls it uncounted; read it
	// here once, as the VM would, to step helperNext without its result.
	// Any other next is handed to the VM to call, a missing one as null,
	// which fails the same call as undefined without a second read.
	step := vm.UndefVal()
	if obj := v.Obj(iter.Obj()); obj.Kind == vm.ObjIterHelper {
		// Fast path: unmodified helper with no own properties inheriting the
		// untouched %IteratorHelperPrototype%.next.
		if len(obj.Props.List) == 0 && obj.Proto == v.Realm.IterHelperProto && v.Realm.IterHelperNext != vm.NoID {
			if hp := v.Obj(v.Realm.IterHelperProto); len(hp.Props.List) > 0 {
				p := &hp.Props.List[0]
				if p.Key == v.Names.Next && !p.IsAccessor() && p.Value.Kind == vm.KindObj && p.Value.Obj() == v.Realm.IterHelperNext {
					if h, ok := obj.Data().(*Helper); ok && v.EnterUncounted() {
						val, done, err := h.advance(v)
						v.LeaveUncounted()
						return val, done, err
					}
				}
			}
		}
		hn, err := v.Get(iter.Obj(), v.Names.Next)
		if err != nil {
			return vm.UndefVal(), true, err
		}
		if val, done, ok, err := stepSibling(v, iter, hn); ok {
			return val, done, err
		}
		step = hn
		if step.Kind == vm.KindUndef {
			step = vm.NullVal()
		}
	}
	val, ok, thrown := v.IterStep(iter, step)
	if thrown != nil {
		return vm.UndefVal(), true, v.Throw(*thrown)
	}
	return val, !ok, nil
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
	_, read, err = callReturn(v, iter, notObject)
	return read, err
}

// callReturn is closeIterRead, also giving the return method it called, or
// undefined when it called none.
func callReturn(v *vm.VM, iter vm.Value, notObject string) (retFn vm.Value, read bool, err error) {
	// The VM closes its own iterators without a return method: a suspended
	// generator returns, any other generator or built-in iterator needs
	// nothing. Look up any other's return(); a nullish one closes nothing.
	if iter.Kind != vm.KindObj {
		return vm.UndefVal(), false, nil
	}
	if own, err := v.CloseOwn(iter); own {
		return vm.UndefVal(), false, err
	}
	retFn, err = v.Get(iter.Obj(), v.Names.Return)
	if err != nil {
		return vm.UndefVal(), true, err
	}
	if retFn.IsNullish() {
		return vm.UndefVal(), false, nil
	}

	// Call it and check its result.
	if !v.IsCallable(retFn) {
		return vm.UndefVal(), false, v.ThrowTypeError("Iterator return must be a function.")
	}
	res, err := v.Invoke(retFn, iter, nil)
	if err != nil {
		return vm.UndefVal(), false, err
	}
	if res.Kind != vm.KindObj {
		return vm.UndefVal(), false, v.ThrowTypeError(notObject)
	}
	return retFn, false, nil
}

// closeRecord closes iter as a prelude loop left early does, spending the
// close's fuel once it succeeds.
func closeRecord(v *vm.VM, iter vm.Value) error {
	cost := v.CloseFuel(iter)
	if err := closeIter(v, iter); err != nil {
		return err
	}
	v.Fuel(cost)
	return nil
}

// closeSource is the prelude's closeIterator, which closes a helper before
// its first value, as psychoscript's close_source does: its entry, then the
// source's return read, where a nullish one closes nothing. The close then
// runs as any close does, so the VM's own iterators close without a call and
// any other has return read again and called, failing as a call made at the
// helper's site when it is not a function. Once closed it pays for the
// $IsObject check of the result, and for the first read's call when native.
func closeSource(v *vm.VM, iter vm.Value, site string) error {
	// Enter, then read return.
	v.Fuel(vm.FnFuel)
	if iter.Kind != vm.KindObj {
		return nil
	}
	first, err := v.Get(iter.Obj(), v.Names.Return)
	if err != nil || first.IsNullish() {
		return err
	}

	// Close, reading return again unless the VM closes the iterator itself.
	own, err := v.CloseOwn(iter)
	if err != nil {
		return err
	}
	if !own {
		retFn, err := v.Get(iter.Obj(), v.Names.Return)
		if err != nil {
			return err
		}
		if !retFn.IsNullish() {
			if !v.IsCallable(retFn) {
				return v.ThrowTypeError(site + " is not a function.")
			}
			res, err := v.Invoke(retFn, iter, nil)
			if err != nil {
				return err
			}
			if res.Kind != vm.KindObj {
				return v.ThrowTypeError("Iterator return() must return an object.")
			}
		}
	}

	// Pay for the check, and for a native method's call.
	if first.Kind != vm.KindObj || v.Obj(first.Obj()).Kind != vm.ObjClosure {
		v.Fuel(vm.NativeFuel)
	}
	v.Fuel(vm.NativeFuel)
	return nil
}

// closeOnError closes iter after a failure of the helper's loop and returns
// origErr, as psychoscript's close_throw does. A run already stopped by a
// limit runs no more program code, so it skips the close (iterator.rs
// 1055-1056).
func closeOnError(v *vm.VM, iter vm.Value, origErr error) error {
	// A limit already stopped the run.
	if v.Fatal != nil {
		return origErr
	}

	// Close iter ignoring any secondary error so origErr is preserved; the
	// close's fuel is spent however it went.
	cost := v.CloseFuel(iter)
	_ = closeIter(v, iter)
	v.Fuel(cost)
	return origErr
}

// primed makes a helper as psychoscript does: its prelude generator called,
// prime entered, and its first next run to the first yield. The maker ends
// as a bytecode built-in.
func primed(v *vm.VM, h *Helper) vm.Value {
	v.Fuel(2*vm.FnFuel + vm.NativeFuel)
	r := newHelper(v, h)
	v.BytecodeBuiltin()
	return r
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
	// Any other iterable's iterator is wrapped, even one that inherits. The
	// prelude's Iterator$from calls $IsObject, and $Inherits on an object.
	arg := vm.Arg(args, 0)
	v.Fuel(vm.FnFuel + vm.NativeFuel)
	if arg.Kind == vm.KindObj {
		v.Fuel(vm.NativeFuel)
	}
	if inheritsIterator(v, arg) {
		v.BytecodeBuiltin()
		return arg, nil
	}
	site := v.CalleeName()
	iter, next, _, err := getFlattenable(v, arg, true, "Iterator.from", site)
	if err != nil {
		return vm.UndefVal(), err
	}
	return primed(v, &Helper{
		Iter:  iter,
		Next:  next,
		Op:    HelperWrap,
		State: HelperStart,
		Site:  site,
	}), nil
}

func callbackHelper(v *vm.VM, this vm.Value, args []vm.Value, op HelperOp, name string) (vm.Value, error) {
	// Read next and check the callback.
	v.Fuel(vm.FnFuel)
	cb := vm.Arg(args, 0)
	iter, next, err := openChecked(v, this, func() error { return v.RequireCallback(cb, "Iterator.prototype."+name) })
	if err != nil {
		return vm.UndefVal(), err
	}
	v.Fuel(vm.NativeFuel)
	return primed(v, &Helper{
		Iter:  iter,
		Next:  next,
		Op:    op,
		Fn:    cb,
		State: HelperStart,
		Site:  v.CalleeName(),
	}), nil
}

func countHelper(v *vm.VM, this vm.Value, args []vm.Value, op HelperOp, name string) (vm.Value, error) {
	// Read next and convert the count.
	v.Fuel(vm.FnFuel)
	arg, limit := vm.Arg(args, 0), 0.0
	iter, next, err := openChecked(v, this, func() error {
		// The conversion may call the program.
		v.Fuel(vm.FnFuel)
		num, err := v.ToNumber(arg)
		if err != nil {
			return err
		}

		// NaN is rejected; values in (-1, 0) truncate to 0 and are accepted.
		limit = num
		if !math.IsInf(num, 0) {
			limit = math.Trunc(num)
		}
		if math.IsNaN(num) || limit < 0 || v.Standard() && limit > 1<<53-1 && !math.IsInf(limit, 1) {
			return v.ThrowRangeError("Iterator.prototype." + name + " expects a non-negative count, received " + vm.NumToString(num) + ".")
		}
		return nil
	})
	if err != nil {
		return vm.UndefVal(), err
	}
	return primed(v, &Helper{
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
		if obj := v.Obj(this.Obj()); obj != nil && obj.Kind == vm.ObjIterHelper {
			if h, ok := obj.Data().(*Helper); ok {
				return h, nil
			}
		}
	}
	return nil, v.ThrowTypeError("%IteratorHelper%." + method + " called on incompatible receiver " + v.DescribeValue(this) + ".")
}

func helperReturn(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Close any active inner iterator and underlying iterator.
	h, err := helperOf(v, this, "return")
	if err != nil {
		return vm.UndefVal(), err
	}
	if err := h.close(v); err != nil {
		return vm.UndefVal(), err
	}
	return v.IterResult(vm.UndefVal(), true), nil
}

// close runs return() on h, leaving it HelperDone: it closes the inner
// record of a flatMap, then the source.
func (h *Helper) close(v *vm.VM) error {
	// A running helper cannot be closed; a done one closes as a no-op.
	if h.State == HelperRunning {
		return v.ThrowTypeError("Iterator helper is already running.")
	}
	if h.State == HelperDone {
		return nil
	}

	// A helper closed before its first value closes only its source. In
	// standard JavaScript one closed later is running until it is closed.
	started := h.State == HelperSuspended
	h.State = HelperDone
	h.releaseRunner()
	if v.Standard() {
		if started {
			h.State = HelperRunning
			defer func() { h.State = HelperDone }()
		}
		if h.many != nil {
			return h.closeMany(v)
		}
		if !started {
			return closeRecord(v, h.Iter)
		}
	}
	if !started {
		return closeSource(v, h.Iter, h.siteName())
	}

	// Close flatMap's inner record first, then the source; each close that
	// succeeds spends its fuel.
	if h.HasInner {
		h.HasInner = false
		cost := v.CloseFuel(h.InnerIter)
		read, err := closeIterRead(v, h.InnerIter, "Iterator return() result must be an object.")
		if err != nil {
			if !read {
				_ = closeRecord(v, h.Iter)
			}
			return err
		}
		v.Fuel(cost)
	}
	return closeRecord(v, h.Iter)
}

func helperNext(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Advance the helper state machine one yielded value at a time.
	h, err := helperOf(v, this, "next")
	if err != nil {
		return vm.UndefVal(), err
	}
	val, done, err := h.advance(v)
	if err != nil {
		return vm.UndefVal(), err
	}
	return v.IterResult(val, done), nil
}

// advance runs one next() of h: the value it yields, or done once it has
// completed, undefined then.
func (h *Helper) advance(v *vm.VM) (vm.Value, bool, error) {
	// A running helper cannot be reentered; a done one stays done.
	if h.State == HelperRunning {
		return vm.UndefVal(), true, v.ThrowTypeError("Iterator helper is already running.")
	}
	if h.State == HelperDone {
		return vm.UndefVal(), true, nil
	}

	// A helper resumed at its yield owes its loop's back-edge.
	l := helperLoop{back: h.State == HelperSuspended}
	h.State = HelperRunning

	// Step the helper and mark it done when the underlying iterator throws.
	val, done, err := l.step(v, h)
	if err != nil {
		h.State = HelperDone
		h.releaseRunner()
		return vm.UndefVal(), true, err
	}
	if done {
		h.State = HelperDone
		h.releaseRunner()
		return vm.UndefVal(), true, nil
	}
	h.State = HelperSuspended
	return val, false, nil
}

// helperLoop is one next() of a helper as psychoscript's prelude generator
// runs it: back is the back-edge its loop owes, spent once before it steps
// again. A resume at the yield owes one, as do a value filter rejected and
// one drop skipped.
type helperLoop struct {
	back bool
}

// edge spends the back-edge the loop owes, once. It fails when the run is over,
// which a loop over a native next would otherwise never learn.
func (l *helperLoop) edge(v *vm.VM) error {
	if !l.back {
		return nil
	}
	l.back = false
	return v.Step()
}

// resolveSrc classifies h's immutable (Iter, Next) pair once so subsequent
// steps dispatch directly to built-in exotic, map, or sibling helper iterators.
func (h *Helper) resolveSrc(v *vm.VM) {
	// Default to generic stepping, then recognize built-in iterators and helpers.
	h.srcKind = helperSrcGeneric
	if h.Iter.Kind != vm.KindObj || h.Next.Kind != vm.KindObj || !v.IsCallable(h.Next) {
		return
	}
	id := h.Iter.Obj()
	obj := v.Obj(id)
	switch obj.Kind {
	case vm.ObjExoticIter:
		if h.Next.Obj() == v.Realm.IterNext {
			h.srcKind = helperSrcExotic
			h.srcID = id
		}
	case vm.ObjMapIter:
		if h.Next.Obj() == v.Realm.IterNext {
			h.srcKind = helperSrcMap
			h.srcID = id
		}
	case vm.ObjIterHelper:
		if sh, ok := obj.Data().(*Helper); ok && isHelperNext(v, h.Next) {
			h.srcKind = helperSrcHelper
			h.srcHelper = sh
		}
	}
}

// next spends the owed back-edge, then steps h's source.
func (l *helperLoop) next(v *vm.VM, h *Helper) (vm.Value, bool, error) {
	if err := l.edge(v); err != nil {
		return vm.UndefVal(), true, err
	}
	if h.srcKind == helperSrcUnset {
		h.resolveSrc(v)
	}
	switch h.srcKind {
	case helperSrcExotic:
		if v.EnterUncounted() {
			val, more := v.StepExoticIter(h.srcID)
			v.LeaveUncounted()
			return val, !more, nil
		}
	case helperSrcMap:
		if v.EnterUncounted() {
			val, more := v.StepMapIter(h.srcID)
			v.LeaveUncounted()
			return val, !more, nil
		}
	case helperSrcHelper:
		if v.EnterUncounted() {
			val, done, err := h.srcHelper.advance(v)
			v.LeaveUncounted()
			return val, done, err
		}
	}
	return stepRecord(v, h.Iter, h.Next, h.siteName())
}

// call calls h's callback with a value and its index, counted.
func (l *helperLoop) call(v *vm.VM, h *Helper, val vm.Value) (vm.Value, error) {
	// Take the value's index, counting it.
	idx := h.Counter
	h.Counter++

	// Reuse one prepared CallbackRunner across steps, refreshing its frame
	// depth on each step and releasing the frame once the helper finishes.
	if !h.runReady {
		h.run = v.PrepareCallback(h.Fn)
		h.runReady = true
	}
	if h.run.RefreshDepth() {
		if err := h.run.CallIter(vm.UndefVal(), val, idx); err != nil {
			return vm.UndefVal(), err
		}
		var out vm.Value
		h.run.ResultTo(&out)
		return out, nil
	}

	// A native callee may keep its args, so only a closure's share h.args.
	if fn := v.Obj(h.Fn.Obj()); fn != nil && fn.Kind == vm.ObjClosure {
		h.args = [2]vm.Value{val, vm.NumVal(idx)}
		return v.InvokeCounted(h.Fn, vm.UndefVal(), h.args[:])
	}
	return v.InvokeCounted(h.Fn, vm.UndefVal(), []vm.Value{val, vm.NumVal(idx)})
}

// callPredicate calls h's predicate callback and returns ToBoolean of its
// result in place, skipping a value copy on prepared callbacks.
func (l *helperLoop) callPredicate(v *vm.VM, h *Helper, val vm.Value) (bool, error) {
	// Advance the element counter and prepare the runner on first step.
	idx := h.Counter
	h.Counter++
	if !h.runReady {
		h.run = v.PrepareCallback(h.Fn)
		h.runReady = true
	}

	// Run prepared callbacks in place and inspect truthiness directly.
	if h.run.RefreshDepth() {
		if err := h.run.CallIter(vm.UndefVal(), val, idx); err != nil {
			return false, err
		}
		return h.run.Truthy(), nil
	}

	// Fall back to counted invocation for non-prepared callbacks.
	if fn := v.Obj(h.Fn.Obj()); fn != nil && fn.Kind == vm.ObjClosure {
		h.args = [2]vm.Value{val, vm.NumVal(idx)}
		keep, err := v.InvokeCounted(h.Fn, vm.UndefVal(), h.args[:])
		return v.Truthy(keep), err
	}
	keep, err := v.InvokeCounted(h.Fn, vm.UndefVal(), []vm.Value{val, vm.NumVal(idx)})
	return v.Truthy(keep), err
}

// step runs the helper's operation until it yields one value or completes.
func (l *helperLoop) step(v *vm.VM, h *Helper) (vm.Value, bool, error) {
	switch h.Op {
	case HelperWrap:
		return l.next(v, h)

	case HelperMap:
		val, done, err := l.next(v, h)
		if err != nil || done {
			return vm.UndefVal(), true, err
		}
		mapped, err := l.call(v, h, val)
		if err != nil {
			return vm.UndefVal(), true, closeOnError(v, h.Iter, err)
		}
		return mapped, false, nil

	case HelperFilter:
		for {
			val, done, err := l.next(v, h)
			if err != nil || done {
				return vm.UndefVal(), true, err
			}
			l.back = true
			keep, err := l.callPredicate(v, h, val)
			if err != nil {
				return vm.UndefVal(), true, closeOnError(v, h.Iter, err)
			}
			if keep {
				return val, false, nil
			}
		}

	case HelperTake:
		return l.take(v, h)

	case HelperDrop:
		for h.Limit > 0 {
			done, err := l.skip(v, h)
			if err != nil || done {
				return vm.UndefVal(), true, err
			}
			h.Limit--
			l.back = true
		}
		return l.next(v, h)

	case HelperFlatMap:
		return l.flatMap(v, h)

	case HelperConcat:
		return l.concat(v, h)

	case HelperZip:
		return l.zip(v, h)

	case HelperChunks, HelperWindows:
		return l.gathered(v, h)

	default:
		return vm.UndefVal(), true, nil
	}
}

// take yields the next value while the count lasts. Once it is spent the
// source closes: as a loop left early once the helper yielded, else with
// closeIterator.
func (l *helperLoop) take(v *vm.VM, h *Helper) (vm.Value, bool, error) {
	// Close the source once the count is spent.
	if h.Limit <= 0 {
		var err error
		if l.back {
			err = closeRecord(v, h.Iter)
		} else {
			err = closeSource(v, h.Iter, h.siteName())
		}
		return vm.UndefVal(), true, err
	}

	// Step the source, counting the value.
	h.Limit--
	return l.next(v, h)
}

// flatMap yields the inner record's next value, opening the next inner record
// from the source when one is done. A finished inner record costs its loop's
// back-edge; opening one costs flattenable's check and its $Direct.
func (l *helperLoop) flatMap(v *vm.VM, h *Helper) (vm.Value, bool, error) {
	for {
		// Step the inner record while there is one.
		if h.HasInner {
			if err := l.edge(v); err != nil {
				return vm.UndefVal(), true, err
			}
			val, done, err := stepRecord(v, h.InnerIter, h.InnerNext, "The called value")
			if err != nil {
				h.HasInner = false
				return vm.UndefVal(), true, closeOnError(v, h.Iter, err)
			}
			if !done {
				return val, false, nil
			}
			h.HasInner = false
			if err := v.Step(); err != nil {
				return vm.UndefVal(), true, err
			}
		}

		// Map the source's next value and open what the callback returned.
		outerVal, done, err := l.next(v, h)
		if err != nil || done {
			return vm.UndefVal(), true, err
		}
		mapped, err := l.call(v, h, outerVal)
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
}

// The consumers run as psychoscript's prelude loops over the iterator do: a
// prologue, then one back-edge per value the loop goes on from. A consumer
// that stops early closes the iterator and spends the close's fuel; one that
// finishes, or stops, ends as a bytecode built-in.

func itToArray(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	// Drain the iterator into a new Array.
	site := v.CalleeName()
	v.Fuel(vm.FnFuel)
	iter, next, err := getDirect(v, this)
	if err != nil {
		return vm.UndefVal(), err
	}

	// Allocate the result before the loop and hold it while the steps run,
	// as psychoscript's Consume keeps its out array in a frame slot and
	// pushes to it uncharged, so a heap measure inside a step counts the
	// values collected so far.
	arr := v.NewArray(nil)
	defer v.Release(v.Hold(arr))
	for {
		val, done, err := consumeStep(v, iter, next, site)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			v.BytecodeBuiltin()
			return arr, nil
		}
		// Past the array limit the loop throws, closing the iterator first
		// (iterator.rs 1216).
		obj := v.Heap.Get(arr.Obj())
		if len(obj.Items) >= v.MaxArrayLength() {
			return vm.UndefVal(), closeOnError(v, iter, v.ThrowRangeError("Invalid array length"))
		}
		obj.Items = append(obj.Items, val)
		v.MarkContained(val)
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
}

// testPrologue is iteratorTest's prologue for forEach, some, every and find:
// the method and iteratorTest entered, the record read, the callback checked.
func testPrologue(v *vm.VM, this vm.Value, args []vm.Value, name string) (iter, next, cb vm.Value, err error) {
	// Enter both, read next and check the callback.
	v.Fuel(2 * vm.FnFuel)
	cb = vm.Arg(args, 0)
	iter, next, err = openChecked(v, this, func() error { return v.RequireCallback(cb, "Iterator.prototype."+name) })
	if err != nil {
		return iter, next, cb, err
	}
	v.Fuel(vm.NativeFuel)
	return iter, next, cb, nil
}

func itForEach(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Invoke callback(value, counter) for every element of the iterator.
	site := v.CalleeName()
	iter, next, cb, err := testPrologue(v, this, args, "forEach")
	if err != nil {
		return vm.UndefVal(), err
	}
	run := v.PrepareCallback(cb)
	defer run.Release()
	var argv callArgs
	for counter := 0.0; ; counter++ {
		val, done, err := consumeStep(v, iter, next, site)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			v.BytecodeBuiltin()
			return vm.UndefVal(), nil
		}
		if _, err := run.Invoke(vm.UndefVal(), argv.set(val, vm.NumVal(counter))); err != nil {
			return vm.UndefVal(), closeOnError(v, iter, err)
		}
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}
}

func itPredicate(v *vm.VM, this vm.Value, args []vm.Value, mode string) (vm.Value, error) {
	// Shared loop for some, every, and find with early iterator closing.
	site := v.CalleeName()
	iter, next, cb, err := testPrologue(v, this, args, mode)
	if err != nil {
		return vm.UndefVal(), err
	}
	run := v.PrepareCallback(cb)
	defer run.Release()
	var argv callArgs
	for counter := 0.0; ; counter++ {
		// Step, ending with the method's answer once the iterator is done.
		val, done, err := consumeStep(v, iter, next, site)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			v.BytecodeBuiltin()
			if mode == "every" {
				return vm.BoolVal(true), nil
			}
			if mode == "some" {
				return vm.BoolVal(false), nil
			}
			return vm.UndefVal(), nil
		}

		// Decide on the value; a decision closes the iterator.
		res, err := run.Invoke(vm.UndefVal(), argv.set(val, vm.NumVal(counter)))
		if err != nil {
			return vm.UndefVal(), closeOnError(v, iter, err)
		}
		truthy := v.Truthy(res)
		if stop := mode == "every" && !truthy || mode != "every" && truthy; !stop {
			if err := v.Step(); err != nil {
				return vm.UndefVal(), err
			}
			continue
		}
		if err := closeRecord(v, iter); err != nil {
			return vm.UndefVal(), err
		}
		v.BytecodeBuiltin()
		if mode == "find" {
			return val, nil
		}
		return vm.BoolVal(mode == "some"), nil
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
	// Capture borrowed arguments before openChecked may run program code.
	site := v.CalleeName()
	v.Fuel(vm.FnFuel)
	cb := vm.Arg(args, 0)
	hasAcc := len(args) >= 2
	var acc vm.Value
	if hasAcc {
		acc = args[1]
	}
	iter, next, err := openChecked(v, this, func() error { return v.RequireCallback(cb, "Iterator.prototype.reduce") })
	if err != nil {
		return vm.UndefVal(), err
	}

	// Prepare the callback once for every element.
	v.Fuel(vm.NativeFuel)
	run := v.PrepareCallback(cb)
	defer run.Release()

	// Take the initial accumulator from the arguments, or else from the first
	// element, which costs the loop's back-edge.
	counter := 0.0
	if !hasAcc {
		first, done, err := consumeStep(v, iter, next, site)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			return vm.UndefVal(), v.ThrowTypeError("Iterator.prototype.reduce of an empty iterator with no initial value.")
		}
		acc = first
		counter = 1.0
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
		}
	}

	// Hold the accumulator while the steps call the program, as
	// psychoscript's Consume keeps it in a frame slot, so a measure in a
	// next() call counts it.
	accMark := v.Hold(acc)
	defer v.Release(accMark)

	// Fold each remaining element into the accumulator.
	for ; ; counter++ {
		val, done, err := consumeStep(v, iter, next, site)
		if err != nil {
			return vm.UndefVal(), err
		}
		if done {
			v.BytecodeBuiltin()
			return acc, nil
		}
		if err := run.CallIterReduce(vm.UndefVal(), acc, val, counter); err != nil {
			return vm.UndefVal(), closeOnError(v, iter, err)
		}
		run.ResultTo(&acc)
		v.SetHeld(accMark, acc)
		if err := v.Step(); err != nil {
			return vm.UndefVal(), err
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

// TraceRefs passes the collector the iterators and callback h holds.
func (h *Helper) TraceRefs(visit func(vm.Value)) {
	// The source iterator and its next, the callback, then the inner ones.
	visit(h.Iter)
	visit(h.Next)
	visit(h.Fn)
	visit(h.InnerIter)
	visit(h.InnerNext)
	if h.many != nil {
		h.many.traceRefs(visit)
	}
}

// JSHostSnapshot encodes the iterator helper state and any multi-source state.
func (h *Helper) JSHostSnapshot() vm.HostSnapshot {
	// Encode the fixed helper fields first.
	hs := vm.HostSnapshot{
		Kind:   "iterator.Helper",
		Vals:   []vm.Value{h.Iter, h.Next, h.Fn, h.InnerIter, h.InnerNext},
		Strs:   []string{h.Site},
		Ints:   []int64{int64(h.Op), int64(h.State)},
		Floats: []float64{h.Limit, h.Counter},
		Bools:  []bool{h.HasInner, h.many != nil},
	}
	if h.many == nil {
		return hs
	}

	// Append multi-source values and keys for concat, zip, chunks, and windows.
	m := h.many
	hs.Vals = append(hs.Vals, m.buf)
	hs.Vals = append(hs.Vals, m.iters...)
	hs.Vals = append(hs.Vals, m.nexts...)
	hs.Vals = append(hs.Vals, m.pad...)
	hs.Atoms = slices.Clone(m.keys)

	// Append multi-source counters and flags.
	hs.Ints = append(hs.Ints, int64(m.mode), int64(m.at), int64(m.size), int64(len(m.iters)), int64(len(m.nexts)), int64(len(m.pad)))
	hs.Bools = append(hs.Bools, m.keyed, m.partial, m.ended)
	hs.Bools = append(hs.Bools, m.open...)
	return hs
}

// restoreHelperSnapshot rebuilds a Helper payload from its validated HostSnapshot.
func restoreHelperSnapshot(hs vm.HostSnapshot) (any, error) {
	// Validate base field counts, enum ranges, and disallow running helpers.
	if len(hs.Vals) < 5 || len(hs.Strs) != 1 || len(hs.Ints) < 2 || len(hs.Floats) != 2 || len(hs.Bools) < 2 {
		return nil, vm.ErrSnapshotCorrupt
	}
	if hs.Ints[0] < 0 || hs.Ints[0] > int64(HelperWindows) || hs.Ints[1] < 0 || hs.Ints[1] > int64(HelperDone) {
		return nil, vm.ErrSnapshotCorrupt
	}
	op := HelperOp(hs.Ints[0])
	state := HelperState(hs.Ints[1])
	if state == HelperRunning {
		return nil, vm.ErrSnapshotCorrupt
	}

	// Require many state if and only if op is a multi-source or gathering op.
	isMulti := op == HelperConcat || op == HelperZip || op == HelperChunks || op == HelperWindows
	if hs.Bools[1] != isMulti {
		return nil, vm.ErrSnapshotCorrupt
	}
	h := &Helper{
		Iter:      hs.Vals[0],
		Next:      hs.Vals[1],
		Fn:        hs.Vals[2],
		InnerIter: hs.Vals[3],
		InnerNext: hs.Vals[4],
		Op:        op,
		State:     state,
		Limit:     hs.Floats[0],
		Counter:   hs.Floats[1],
		HasInner:  hs.Bools[0],
		Site:      hs.Strs[0],
	}
	if !isMulti {
		if len(hs.Vals) != 5 || len(hs.Ints) != 2 || len(hs.Bools) != 2 || len(hs.Atoms) != 0 {
			return nil, vm.ErrSnapshotCorrupt
		}
		return h, nil
	}

	// Restore and validate the multi-source state against op invariants.
	m, err := restoreHelperMany(op, hs)
	if err != nil {
		return nil, err
	}
	h.many = m
	return h, nil
}

// restoreHelperMany validates and reconstructs Helper.many for a multi-source or
// gathering op from hs.
func restoreHelperMany(op HelperOp, hs vm.HostSnapshot) (*many, error) {
	// Validate fixed multi-source field counts and non-negative slice lengths.
	if len(hs.Vals) < 6 || len(hs.Ints) != 8 || len(hs.Bools) < 5 {
		return nil, vm.ErrSnapshotCorrupt
	}
	mode, at, size := hs.Ints[2], hs.Ints[3], hs.Ints[4]
	nIters, nNexts, nPad := hs.Ints[5], hs.Ints[6], hs.Ints[7]
	if mode < 0 || mode > int64(zipStrict) || at < 0 || size < 0 || nIters < 0 || nNexts < 0 || nPad < 0 {
		return nil, vm.ErrSnapshotCorrupt
	}
	if nNexts != nIters || nIters > int64(math.MaxInt) || at > int64(math.MaxInt) || size > int64(math.MaxInt) {
		return nil, vm.ErrSnapshotCorrupt
	}
	if uint64(nIters)+uint64(nNexts)+uint64(nPad) != uint64(len(hs.Vals)-6) {
		return nil, vm.ErrSnapshotCorrupt
	}

	// Enforce per-op invariants on buf, open, pad, keys, at, and size.
	buf := hs.Vals[5]
	open := hs.Bools[5:]
	keyed, partial, ended := hs.Bools[2], hs.Bools[3], hs.Bools[4]
	switch op {
	case HelperConcat:
		if at > nIters || len(open) != 0 || nPad != 0 || len(hs.Atoms) != 0 || keyed || partial || size != 0 || buf.Kind != vm.KindUndef {
			return nil, vm.ErrSnapshotCorrupt
		}
	case HelperZip:
		if uint64(len(open)) != uint64(nIters) || at != 0 || size != 0 || partial || buf.Kind != vm.KindUndef {
			return nil, vm.ErrSnapshotCorrupt
		}
		if (zipMode(mode) == zipLongest && uint64(nPad) != uint64(nIters)) || (zipMode(mode) != zipLongest && nPad != 0) {
			return nil, vm.ErrSnapshotCorrupt
		}
		if (keyed && uint64(len(hs.Atoms)) != uint64(nIters)) || (!keyed && len(hs.Atoms) != 0) {
			return nil, vm.ErrSnapshotCorrupt
		}
	case HelperChunks, HelperWindows:
		if size < 1 || size > math.MaxUint32 || nIters != 0 || nPad != 0 || len(open) != 0 || len(hs.Atoms) != 0 || keyed || at != 0 {
			return nil, vm.ErrSnapshotCorrupt
		}
		if buf.Kind != vm.KindUndef && buf.Kind != vm.KindObj {
			return nil, vm.ErrSnapshotCorrupt
		}
	}

	// Copy slices out of hs into the restored many record.
	vs := hs.Vals[6:]
	iEnd := int(nIters)
	nEnd := iEnd + int(nNexts)
	return &many{
		buf:     buf,
		iters:   slices.Clone(vs[:iEnd]),
		nexts:   slices.Clone(vs[iEnd:nEnd]),
		pad:     slices.Clone(vs[nEnd:]),
		keys:    slices.Clone(hs.Atoms),
		open:    slices.Clone(open),
		keyed:   keyed,
		partial: partial,
		ended:   ended,
		mode:    zipMode(mode),
		at:      int(at),
		size:    int(size),
	}, nil
}

// _ is a type assertion.
var _ vm.HostSnapshotted = (*Helper)(nil)
