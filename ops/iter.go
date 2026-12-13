package ops

import (
	"fmt"
	"math"
)

// SyncDelegateResult encodes the tri-state outcome of SyncDelegateStep:
// Handled=false means the iterator is not VM-driven; MethodMissing=true means
// the VM-driven iterator lacks the requested throw/return method.
type SyncDelegateResult struct {
	// Handled is set when the VM drives the iterator.
	Handled bool
	// MethodMissing is set when a VM-driven iterator lacks the requested
	// method.
	MethodMissing bool
	// Val is the value the step gave.
	Val Value
	// Done is set when the step finished the iterator.
	Done bool
}

// IterateToVec eagerly collects all items produced by iterating v into a slice.
func (vm *VM) IterateToVec(v Value) ([]Value, error) {
	// Fast paths for built-in arrays, sets, and suspended generators.
	if v.Tag == TagObj {
		id := v.ID
		o := vm.Heap.Get(id)
		switch o.Kind {
		case KindArray:
			if vm.arrayWalked(id) {
				if o.Flags&ObjSparse != 0 {
					if vm.ArrayLen(id) > MaxArrayLen {
						return nil, vm.rangeError("Invalid array length")
					}
					if err := vm.Densify(id); err != nil {
						return nil, err
					}
					return vm.IterateToVec(v)
				}
				return WithoutHoles(o.Items), nil
			}
		case KindSet:
			if o.MapData != nil {
				out := make([]Value, 0, o.MapData.Live)
				for _, e := range o.MapData.Entries {
					if !e.Deleted {
						out = append(out, e.RawKey)
					}
				}
				return out, nil
			}
		case KindGenerator:
			if o.GenState == GenSuspended && vm.Hooks.CollectGen != nil {
				return vm.Hooks.CollectGen(vm, id)
			}
		}
	}

	// A string iterates by Unicode code point without running the iterator
	// protocol, reusing the cached single-character strings for ASCII.
	if v.Tag == TagStr {
		// Split string by Unicode code points, reusing cached ASCII single-char strings.
		text := vm.Atoms.Get(v.Str)
		out := make([]Value, 0, len(text))
		for at := 0; at < len(text); {
			cp, ok := CodePointAt(text, at)
			if !ok {
				break
			}
			at += len(cp)
			if len(cp) == 1 && cp[0] < ASCIICacheLen {
				out = append(out, StrVal(vm.CharStrs[cp[0]]))
			} else {
				out = append(out, vm.NewString(cp))
			}
		}
		return out, nil
	}

	// Generic iterator protocol loop.
	it, err := vm.GetIterator(v)
	if err != nil {
		return nil, err
	}
	next, err := vm.recordNextOf(it)
	if err != nil {
		return nil, err
	}
	var out []Value
	for {
		val, ok, err := vm.IterStepWith(it, next)
		if err != nil {
			return nil, err
		}
		if !ok {
			return out, nil
		}
		if len(out) >= MaxArrayLen {
			return nil, vm.rangeError("Invalid array length")
		}
		out = append(out, val)
	}
}

func (vm *VM) openWith(fn, v Value) (Value, error) {
	// Call the iterator factory and validate that it returns an object.
	if !vm.IsCallable(fn) {
		return Value{}, vm.typeError("Iterator method must be a function.")
	}
	it, err := vm.call(fn, v, nil)
	if err != nil {
		return Value{}, err
	}
	if it.Tag != TagObj {
		return Value{}, vm.typeError("Iterator method result must be an object.")
	}

	// Cache the iterator's next method so callers do not invoke a getter twice.
	next, err := vm.getCalling(it.ID, vm.Names.Next)
	if err != nil {
		return Value{}, err
	}
	if !vm.IsCallable(next) {
		return Value{}, vm.typeError("Iterator next must be a function.")
	}
	vm.OpenedNextID = it.ID
	vm.OpenedNextFn = next
	vm.HasOpened = true
	return it, nil
}

func (vm *VM) recordNextOf(it Value) (Value, error) {
	if vm.HasOpened && it.Tag == TagObj && vm.OpenedNextID == it.ID {
		fn := vm.OpenedNextFn
		vm.HasOpened = false
		return fn, nil
	}
	return vm.RecordNext(it)
}

// GetIteratorIn opens a synchronous iterator for v, reporting context-specific errors if non-iterable.
func (vm *VM) GetIteratorIn(v Value, ctx uint8) (Value, error) {
	if !vm.IsIterable(v) {
		return Value{}, vm.notIterableErr(v, ctx)
	}
	return vm.GetIterator(v)
}

// IsIterable reports whether v supports synchronous iteration.
func (vm *VM) IsIterable(v Value) bool {
	switch v.Tag {
	case TagStr:
		return true
	case TagObj:
		o := vm.Heap.Get(v.ID)
		switch o.Kind {
		case KindArray, KindArguments, KindMap, KindSet, KindGenerator,
			KindArrayIter, KindMapIter, KindStrIter, KindListIter:
			return true
		default:
			if pair, ok := vm.accessorOnChain(v.ID, SymIterator); ok && pair.Tag == TagObj && vm.IsCallable(vm.Heap.Get(pair.ID).GetFn) {
				return true
			}
			return !vm.GetObj(v.ID, SymIterator).IsNullish()
		}
	default:
		return false
	}
}

// NotIterable constructs the runtime error Value for a non-iterable value in iteration context ctx.
func (vm *VM) NotIterable(v Value, ctx uint8) Value {
	return vm.notIterableErr(v, ctx).Val
}

func (vm *VM) notIterableErr(v Value, ctx uint8) *ThrownError {
	switch ctx {
	case IterDestructure:
		return vm.typeError("Array destructuring requires a supported iterable value.")
	case IterDelegate:
		return vm.typeError("yield* requires a compatible iterable value.")
	case IterSpread:
		return vm.typeError("Spread requires a synchronous iterable.")
	default:
		what := "for...of"
		if ctx == IterForAwait {
			what = "for await...of"
		}
		d := vm.DescribeData(v)
		return vm.invalidData(fmt.Sprintf("%s requires an iterable value, received %s.", what, d))
	}
}

// GetIterator implements ECMAScript GetIterator with fast paths for built-in iterables.
func (vm *VM) GetIterator(v Value) (Value, error) {
	proto := vm.Realm.IterProto
	switch v.Tag {
	case TagObj:
		id := v.ID
		o := vm.Heap.Get(id)
		if o.Kind == KindArguments && vm.ArraysWalked {
			entries := vm.OwnEntries(id)
			items := make([]Value, len(entries))
			for i, e := range entries {
				items[i] = e.Val
			}
			iterID := vm.Heap.Alloc(&Obj{
				Kind:  KindListIter,
				Proto: proto,
				Items: items,
			})
			return ObjVal(iterID), nil
		}

		// Built-in collection and iterator fast paths.
		switch o.Kind {
		case KindArray:
			if vm.arrayWalked(id) {
				iterID := vm.Heap.Alloc(&Obj{
					Kind:       KindArrayIter,
					Proto:      proto,
					IterTarget: id,
					IterKind:   IterValues,
				})
				return ObjVal(iterID), nil
			}
		case KindMap:
			iterID := vm.Heap.Alloc(&Obj{
				Kind:       KindMapIter,
				Proto:      proto,
				IterTarget: id,
				IterKind:   IterEntries,
			})
			return ObjVal(iterID), nil
		case KindSet:
			iterID := vm.Heap.Alloc(&Obj{
				Kind:       KindMapIter,
				Proto:      proto,
				IterTarget: id,
				IterKind:   IterValues,
			})
			return ObjVal(iterID), nil
		case KindGenerator, KindArrayIter, KindMapIter, KindStrIter, KindListIter:
			return v, nil
		}

		// Fall back to user-defined [Symbol.iterator] method.
		fn, err := vm.getCalling(id, SymIterator)
		if err != nil {
			return Value{}, err
		}
		if !fn.IsNullish() {
			return vm.openWith(fn, v)
		}

	case TagStr:
		iterID := vm.Heap.Alloc(&Obj{
			Kind:    KindStrIter,
			Proto:   proto,
			IterStr: v.Str,
		})
		return ObjVal(iterID), nil
	}
	return Value{}, vm.notIterableErr(v, IterForOf)
}

func (vm *VM) resumeGenerator(id ID, mode uint8, received Value) (Value, bool, error) {
	// Delegate to the VM generator hook when installed, else complete the generator.
	if vm.Hooks.ResumeGenerator != nil {
		return vm.Hooks.ResumeGenerator(vm, id, mode, received)
	}
	o := vm.Heap.Get(id)
	if mode == 1 {
		o.GenState = GenCompleted
		return received, true, nil
	}
	if mode == 2 {
		o.GenState = GenCompleted
		return Value{}, false, &ThrownError{Val: received}
	}
	o.GenState = GenCompleted
	return UndefVal(), true, nil
}

// SyncDelegateStep advances a VM-managed iterator for yield* delegation.
func (vm *VM) SyncDelegateStep(it Value, kind uint8, received Value) (SyncDelegateResult, error) {
	if it.Tag != TagObj {
		return SyncDelegateResult{}, nil
	}
	id := it.ID
	o := vm.Heap.Get(id)
	switch o.Kind {
	case KindGenerator:
		var mode uint8
		switch kind {
		case ReqNext:
			mode = 0
		case ReqReturn:
			mode = 1
		default:
			mode = 2
		}
		charged := kind != ReqNext
		val, done, err := vm.resumeGenerator(id, mode, received)
		if err != nil {
			return SyncDelegateResult{}, err
		}
		if charged {
			vm.Fuel(NativeFuel)
		}
		return SyncDelegateResult{Handled: true, Val: val, Done: done}, nil

	case KindArrayIter:
		if !vm.ArraysWalked {
			return SyncDelegateResult{}, nil
		}
		if kind != ReqNext {
			return SyncDelegateResult{Handled: true, MethodMissing: true}, nil
		}
		val, ok, err := vm.IterStep(it)
		if err != nil {
			return SyncDelegateResult{}, err
		}
		if !ok {
			return SyncDelegateResult{Handled: true, Val: UndefVal(), Done: true}, nil
		}
		return SyncDelegateResult{Handled: true, Val: val, Done: false}, nil

	case KindMapIter, KindStrIter, KindListIter, KindExoticIter:
		if kind != ReqNext {
			return SyncDelegateResult{Handled: true, MethodMissing: true}, nil
		}
		val, ok, err := vm.IterStep(it)
		if err != nil {
			return SyncDelegateResult{}, err
		}
		if !ok {
			return SyncDelegateResult{Handled: true, Val: UndefVal(), Done: true}, nil
		}
		return SyncDelegateResult{Handled: true, Val: val, Done: false}, nil

	default:
		return SyncDelegateResult{}, nil
	}
}

func (vm *VM) requestName(kind uint8) Atom {
	switch kind {
	case ReqNext:
		return vm.Names.Next
	case ReqReturn:
		return vm.Names.Return
	default:
		return vm.Names.Throw
	}
}

// DelegateCall invokes an iterator's next, throw, or return method for yield* or for-await.
// It returns (result, true, nil) when invoked, or (Undef, false, nil) when throw/return is absent.
func (vm *VM) DelegateCall(it Value, kind uint8, arg *Value, cachedNext Value, _ uint32) (Value, bool, error) {
	// An async-from-sync wrapper answers the call itself, charging fuel for throw
	// and return.
	if it.Tag == TagObj {
		o := vm.Heap.Get(it.ID)
		if o.Kind == KindAsyncFromSync {
			if kind != ReqNext {
				vm.Fuel(NativeFuel)
			}
			res, err := vm.asyncFromSyncCall(o.AsyncSync, o.AsyncNext, kind, arg)
			if err != nil {
				return Value{}, false, err
			}
			return res, true, nil
		}
	}

	// Look up the method to call, using the cached next when the caller has one.
	var method Value
	if kind == ReqNext && !cachedNext.IsNullish() {
		method = cachedNext
	} else {
		var err error
		method, err = vm.getCallingValue(it, vm.requestName(kind))
		if err != nil {
			return Value{}, false, err
		}
	}

	// A missing throw or return is no call, and one that is not callable is a
	// type error.
	if kind != ReqNext && method.IsNullish() {
		return UndefVal(), false, nil
	}
	if kind != ReqNext && !vm.IsCallable(method) {
		name := vm.Atoms.Text(vm.requestName(kind))
		return Value{}, false, vm.typeError(fmt.Sprintf("Iterator %s must be a function.", name))
	}

	// Charge fuel for the native call and call the method with the optional
	// argument.
	if kind != ReqNext {
		vm.Fuel(NativeFuel)
	}
	var args []Value
	if arg != nil {
		args = []Value{*arg}
	}
	res, err := vm.call(method, it, args)
	if err != nil {
		return Value{}, false, err
	}
	return res, true, nil
}

// IterResultParts validates an iterator result object and extracts its (value, done) pair.
func (vm *VM) IterResultParts(r Value, kind uint8) (Value, bool, error) {
	// The result must be an object; read done before value, in the order the
	// protocol requires.
	if r.Tag != TagObj {
		name := vm.Atoms.Text(vm.requestName(kind))
		return Value{}, false, vm.typeError(fmt.Sprintf("Iterator %s() result must be an object.", name))
	}
	d, err := vm.getCalling(r.ID, vm.Names.Done)
	if err != nil {
		return Value{}, false, err
	}
	done := vm.Truthy(d)
	v, err := vm.getCalling(r.ID, vm.Names.Value)
	if err != nil {
		return Value{}, false, err
	}
	return v, done, nil
}

// GetAsyncIterator opens an async iterator for v, adapting a synchronous iterator when needed.
func (vm *VM) GetAsyncIterator(v Value, ctx uint8, _ uint32) (Value, error) {
	// Prefer the object's own async iterator method, charging fuel unless it is a
	// closure that costs its own.
	if v.Tag == TagObj {
		fn, err := vm.getCalling(v.ID, SymAsyncIterator)
		if err != nil {
			return Value{}, err
		}
		if !fn.IsNullish() {
			it, err := vm.openWith(fn, v)
			if err != nil {
				return Value{}, err
			}
			if !vm.callsClosure(fn) {
				vm.Fuel(NativeFuel)
			}
			return it, nil
		}
	}

	// Fall back to adapting a synchronous iterator.
	syncIt, err := vm.GetIteratorIn(v, ctx)
	if err != nil {
		return Value{}, err
	}
	if syncIt.Tag != TagObj {
		return Value{}, vm.typeError("Iterator method result must be an object.")
	}
	next, err := vm.recordNextOf(syncIt)
	if err != nil {
		return Value{}, err
	}
	adapterID := vm.Heap.Alloc(&Obj{
		Kind:      KindAsyncFromSync,
		Proto:     vm.Realm.AsyncFromSyncProto,
		AsyncSync: syncIt.ID,
		AsyncNext: next,
	})
	return ObjVal(adapterID), nil
}

func (vm *VM) resolvePromise(id ID, val Value) {
	if vm.Hooks.ResolvePromise != nil {
		vm.Hooks.ResolvePromise(vm, id, val)
	}
}

func (vm *VM) rejectPromise(id ID, reason Value) {
	if vm.Hooks.RejectPromise != nil {
		vm.Hooks.RejectPromise(vm, id, reason)
	}
}

func (vm *VM) asyncFromSyncCall(syncID ID, next Value, kind uint8, arg *Value) (Value, error) {
	// Create the promise the wrapped step settles, and keep the wrapped iterator
	// as a value.
	made := vm.NewPromise()
	sv := ObjVal(syncID)

	// A next call steps the wrapped iterator; a thrown error rejects the promise
	// and any other error aborts.
	if kind == ReqNext {
		val, done, err := vm.syncStep(syncID, arg, next)
		if err != nil {
			if te, ok := err.(*ThrownError); ok {
				vm.rejectPromise(made, te.Val)
				return ObjVal(made), nil
			}
			return Value{}, err
		}
		vm.resolvePromise(made, vm.iterResult(val, done))
		return ObjVal(made), nil
	}

	// Handle return() and throw() delegation on the wrapped sync iterator.
	method, err := vm.getCalling(syncID, vm.requestName(kind))
	if err != nil {
		return Value{}, err
	}
	if method.IsNullish() {
		if kind == ReqReturn {
			retVal := UndefVal()
			if arg != nil {
				retVal = *arg
			}
			vm.resolvePromise(made, vm.iterResult(retVal, true))
			return ObjVal(made), nil
		}
		if closeErr := vm.IterClose(sv); closeErr != nil {
			if te, ok := closeErr.(*ThrownError); ok {
				vm.rejectPromise(made, te.Val)
				return ObjVal(made), nil
			}
			return Value{}, closeErr
		}
		noThrow := vm.typeError("The delegated iterator does not provide a throw() method.")
		vm.rejectPromise(made, noThrow.Val)
		return ObjVal(made), nil
	}

	// Call the wrapped iterator's method with the optional argument and settle the
	// promise with its result, rejecting on a thrown error.
	var args []Value
	if arg != nil {
		args = []Value{*arg}
	}
	res, err := vm.callCounted(method, sv, args)
	if err != nil {
		if te, ok := err.(*ThrownError); ok {
			vm.rejectPromise(made, te.Val)
			return ObjVal(made), nil
		}
		return Value{}, err
	}
	val, done, err := vm.IterResultParts(res, kind)
	if err != nil {
		if te, ok := err.(*ThrownError); ok {
			vm.rejectPromise(made, te.Val)
			return ObjVal(made), nil
		}
		return Value{}, err
	}
	vm.resolvePromise(made, vm.iterResult(val, done))
	return ObjVal(made), nil
}

func (vm *VM) syncStep(syncID ID, arg *Value, next Value) (Value, bool, error) {
	// Charge fuel when the wrapped iterator is a generator or iterator helper.
	it := ObjVal(syncID)
	o := vm.Heap.Get(syncID)
	isGen := o.Kind == KindGenerator || o.Kind == KindIterHelper
	if isGen {
		vm.Fuel(NativeFuel)
	}

	// Try the VM's own step first when no next method was cached, and use its
	// answer if it handled the step.
	if next.IsNullish() {
		rec := UndefVal()
		if arg != nil {
			rec = *arg
		}
		step, err := vm.SyncDelegateStep(it, ReqNext, rec)
		if err != nil {
			return Value{}, false, err
		}
		if step.Handled && !step.MethodMissing {
			return step.Val, step.Done, nil
		}
	}

	// Find the next method, reading it from the iterator when none was cached.
	method := next
	if method.IsNullish() {
		var err error
		method, err = vm.getCallingValue(it, vm.Names.Next)
		if err != nil {
			return Value{}, false, err
		}
	}

	// Call the method, counting the call unless the iterator is a generator, and
	// read the result object.
	var args []Value
	if arg != nil {
		args = []Value{*arg}
	}
	var res Value
	var err error
	if isGen {
		res, err = vm.call(method, it, args)
	} else {
		res, err = vm.callCounted(method, it, args)
	}
	if err != nil {
		return Value{}, false, err
	}
	return vm.IterResultParts(res, ReqNext)
}

// AsyncClose initiates closing an async iterator by invoking its return() method if present.
// It returns (result, true, nil) when return() was called, or (Undef, false, nil) if absent.
func (vm *VM) AsyncClose(it Value, _ uint32) (Value, bool, error) {
	if it.IsNullish() {
		return UndefVal(), false, nil
	}
	if it.Tag == TagObj && vm.Heap.Get(it.ID).Kind != KindAsyncFromSync {
		method, err := vm.getCallingValue(it, vm.Names.Return)
		if err != nil {
			return Value{}, false, err
		}
		if method.IsNullish() {
			return UndefVal(), false, nil
		}
		if !vm.IsCallable(method) {
			return Value{}, false, vm.typeError("Iterator return must be a function.")
		}
		res, err := vm.callCounted(method, it, nil)
		if err != nil {
			return Value{}, false, err
		}
		return res, true, nil
	}
	return vm.DelegateCall(it, ReqReturn, nil, UndefVal(), 0)
}

// IterStep advances iterator it by one step using its own next method.
func (vm *VM) IterStep(it Value) (Value, bool, error) {
	return vm.IterStepWith(it, UndefVal())
}

// RecordNext reads and returns the next method for custom iterators, or Undef for built-in ones.
func (vm *VM) RecordNext(it Value) (Value, error) {
	if it.Tag != TagObj {
		return UndefVal(), nil
	}
	switch vm.Heap.Get(it.ID).Kind {
	case KindArrayIter, KindMapIter, KindStrIter, KindListIter,
		KindExoticIter, KindGenerator, KindAsyncFromSync:
		return UndefVal(), nil
	default:
		return vm.getCallingValue(it, vm.Names.Next)
	}
}

// IterStepWith advances iterator it by one step, using cached next when non-nullish.
// It returns (value, true, nil) for a yielded item or (Undef, false, nil) when exhausted.
func (vm *VM) IterStepWith(it, next Value) (Value, bool, error) {
	// An iterator that is not an object is exhausted; otherwise remember whether
	// the cached next may be skipped.
	if it.Tag != TagObj {
		return UndefVal(), false, nil
	}
	id := it.ID
	direct := next.IsNullish()
	o := vm.Heap.Get(id)

	// Step the built-in iterators directly when no custom next was cached, and
	// fall back to the generic protocol for the rest.
	switch {
	case o.Kind == KindArrayIter && direct:
		targetID := o.IterTarget
		pos := int(o.IterPos)
		iterKind := o.IterKind
		target := vm.Heap.Get(targetID)

		var item Value
		hasItem := false
		if target.Kind == KindArray || target.Kind == KindArguments {
			if pos < len(target.Items) {
				item = target.Items[pos]
				if item.Tag == TagUninit {
					item = UndefVal()
				}
				hasItem = true
			}
		}
		if !hasItem && target.Flags&ObjSparse != 0 && pos < vm.ArrayLen(targetID) {
			if v, ok := vm.inheritedElem(targetID, pos); ok {
				item = v
			} else {
				item = UndefVal()
			}
			hasItem = true
		}
		if hasItem {
			o.IterPos++
		} else {
			o.IterPos = math.MaxUint32
			return UndefVal(), false, nil
		}
		switch iterKind {
		case IterKeys:
			return NumVal(float64(pos)), true, nil
		case IterEntries:
			pair := vm.NewArray([]Value{NumVal(float64(pos)), item})
			return ObjVal(pair), true, nil
		default:
			return item, true, nil
		}

	case o.Kind == KindMapIter && direct:
		targetID := o.IterTarget
		iterKind := o.IterKind
		target := vm.Heap.Get(targetID)
		isSet := target.Kind == KindSet
		if target.MapData == nil {
			o.IterPos = math.MaxUint64
			return UndefVal(), false, nil
		}
		pos := o.IterPos
		k, v, ok := target.MapData.NextEntry(&pos)
		if !ok {
			o.IterPos = math.MaxUint64
			return UndefVal(), false, nil
		}
		o.IterPos = pos
		if isSet {
			v = k
		}
		switch iterKind {
		case IterKeys:
			return k, true, nil
		case IterValues:
			return v, true, nil
		default:
			pair := vm.NewArray([]Value{k, v})
			return ObjVal(pair), true, nil
		}

	case o.Kind == KindStrIter && direct:
		text := vm.Atoms.Get(o.IterStr)
		cp, ok := CodePointAt(text, int(o.IterPos))
		if !ok {
			return UndefVal(), false, nil
		}
		o.IterPos += uint64(len(cp))
		if len(cp) == 1 && cp[0] < ASCIICacheLen {
			return vm.charStr(uint16(cp[0])), true, nil
		}
		return vm.NewString(cp), true, nil

	case o.Kind == KindListIter && direct:
		pos := int(o.IterPos)
		if pos >= len(o.Items) {
			return UndefVal(), false, nil
		}
		o.IterPos++
		return o.Items[pos], true, nil

	case o.Kind == KindGenerator:
		val, done, err := vm.resumeGenerator(id, 0, UndefVal())
		if err != nil {
			return Value{}, false, err
		}
		if done {
			return UndefVal(), false, nil
		}
		return val, true, nil

	default:
		// Call custom iterator's next() method and decode { value, done }.
		fn := next
		if fn.IsNullish() {
			var err error
			fn, err = vm.getCalling(id, vm.Names.Next)
			if err != nil {
				return Value{}, false, err
			}
		}
		var res Value
		var err error
		if o.Kind == KindIterHelper || (o.Kind == KindExoticIter && direct) {
			res, err = vm.call(fn, it, nil)
		} else {
			res, err = vm.callCounted(fn, it, nil)
		}
		if err != nil {
			return Value{}, false, err
		}
		if res.Tag != TagObj {
			return Value{}, false, vm.typeError("Iterator next() result must be an object.")
		}
		d, err := vm.getCalling(res.ID, vm.Names.Done)
		if err != nil {
			return Value{}, false, err
		}
		if vm.Truthy(d) {
			return UndefVal(), false, nil
		}
		val, err := vm.getCalling(res.ID, vm.Names.Value)
		if err != nil {
			return Value{}, false, err
		}
		return val, true, nil
	}
}

// IterClose closes iterator it by resuming a suspended generator with return or calling return().
func (vm *VM) IterClose(it Value) error {
	if it.Tag != TagObj {
		return nil
	}
	id := it.ID
	o := vm.Heap.Get(id)
	switch o.Kind {
	case KindGenerator:
		if o.GenState == GenSuspended {
			_, _, err := vm.resumeGenerator(id, 1, UndefVal())
			return err
		}
		return nil
	case KindArrayIter, KindMapIter, KindStrIter, KindListIter:
		return nil
	default:
		fn, err := vm.getCalling(id, vm.Names.Return)
		if err != nil {
			return err
		}
		if fn.IsNullish() {
			return nil
		}
		if !vm.IsCallable(fn) {
			return vm.typeError("Iterator return must be a function.")
		}
		res, err := vm.call(fn, it, nil)
		if err != nil {
			return err
		}
		if res.Tag != TagObj {
			return vm.typeError("Iterator return() result must be an object.")
		}
		return nil
	}
}
