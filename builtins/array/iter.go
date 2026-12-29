package array

import (
	"github.com/aperturerobotics/isojs/vm"
)

// The callback methods spend what psychoscript's prelude functions for them
// spend (builtins/fuel.rs): one unit to enter the method, its $Receiver check,
// fifty-one to enter the shared item loop, its $Callback check, fifty for that
// check's call, then one back-edge per index walked, a hole or a sparse
// array's skipped index included. A visit that ends the walk (some, every, a
// find) spends no back-edge. The method ends with BytecodeBuiltin, so its own
// call costs no NativeFuel.

// eachReceiver enters a callback method and checks its receiver.
func eachReceiver(v *vm.VM, this vm.Value, method string) (vm.Id, error) {
	v.Fuel(vm.FnFuel)
	return arrId(v, this, method)
}

// eachCallback enters the item loop and checks the callback.
func eachCallback(v *vm.VM, args []vm.Value, method string) (vm.Value, error) {
	// Enter the loop, check the callback, and pay for the check's call.
	v.Fuel(vm.NativeFuel + vm.FnFuel)
	cb := vm.Arg(args, 0)
	if err := v.RequireCallback(cb, "Array."+method); err != nil {
		return vm.UndefVal(), err
	}
	v.Fuel(vm.NativeFuel)
	return cb, nil
}

func prepareCallback(v *vm.VM, this vm.Value, args []vm.Value, method string) (vm.Id, vm.Value, vm.Value, error) {
	// Verify receiver is an Array and first argument is callable.
	id, err := eachReceiver(v, this, method)
	if err != nil {
		return vm.InvalidId, vm.UndefVal(), vm.UndefVal(), err
	}
	cb, err := eachCallback(v, args, method)
	if err != nil {
		return vm.InvalidId, vm.UndefVal(), vm.UndefVal(), err
	}
	return id, cb, vm.Arg(args, 1), nil
}

// eachWalk visits each index of array id below n the methods that skip holes
// visit, in order, calling visit on each element present. visit returns true
// to end the walk. Every index walked costs a back-edge, except the one whose
// visit ends it.
func eachWalk(v *vm.VM, id vm.Id, n int, visit func(el vm.Value, i int) (bool, error)) error {
	// Walk the indexes, or a sparse array's visit order, charging the holes
	// the order skips. A dense walk skips none, so it calls FuelSteps only
	// past a gap. The element is read as present reads it, written out
	// here since present is over the inlining budget.
	order := visitOrder(v, id, n)
	o := v.Obj(id)
	walked := 0
	for k := 0; ; k++ {
		i, ok := visitAt(order, n, k)
		if !ok {
			break
		}
		if i > walked {
			v.FuelSteps(i - walked)
		}
		walked = i + 1
		var el vm.Value
		var held bool
		if items := o.Items; uint(i) < uint(len(items)) {
			el = items[i]
			held = el.Kind != vm.KindUninit
		} else {
			el, held = v.OwnFarElement(id, i)
		}
		if held {
			stop, err := visit(el, i)
			if err != nil {
				return err
			}
			if stop {
				v.BytecodeBuiltin()
				return nil
			}
		}
		v.FuelStep()
	}

	// Charge the holes past the last index visited.
	v.FuelSteps(n - walked)
	v.BytecodeBuiltin()
	return nil
}

func aMap(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Map each element the array holds into a new array of the same length,
	// keeping holes; the length is checked before the callback.
	id, err := eachReceiver(v, this, "map")
	if err != nil {
		return vm.UndefVal(), err
	}
	if v.ArrayLen(id) > v.MaxArrayLength() {
		return vm.UndefVal(), v.ThrowRangeError("Invalid array length.")
	}
	cb, err := eachCallback(v, args, "map")
	if err != nil {
		return vm.UndefVal(), err
	}

	// Prepare the callback runner and output storage for the mapped elements.
	run := v.PrepareCallback(cb)
	defer run.Release()
	thisArg, n := vm.Arg(args, 1), v.ArrayLen(id)
	out := make([]vm.Value, n)

	// Allocate the result before the walk and hold it while the callbacks
	// run, as psychoscript's a_map keeps its out array in a frame slot, so a
	// heap measure inside a callback counts the results mapped so far. The
	// array aliases out, so each write below lands in it. No program sees it
	// until map returns, so a slot the walk has not reached may read as
	// undefined until then.
	arr := v.NewArray(out)
	defer v.Release(v.Hold(arr))

	// Visit each element directly without per-element closure indirection.
	order := visitOrder(v, id, n)
	o := v.Obj(id)
	walked, next := 0, 0
	for k := 0; ; k++ {
		i, ok := visitAt(order, n, k)
		if !ok {
			break
		}
		if i > walked {
			v.FuelSteps(i - walked)
		}
		walked = i + 1
		var el vm.Value
		var held bool
		if items := o.Items; uint(i) < uint(len(items)) {
			el = items[i]
			held = el.Kind != vm.KindUninit
		} else {
			el, held = v.OwnFarElement(id, i)
		}
		if held {
			if next < i {
				markHoles(out[next:i])
			}
			next = i + 1
			if err := run.CallElem(thisArg, el, i, this); err != nil {
				return vm.UndefVal(), err
			}
			run.ResultTo(&out[i])
			v.MarkContained(out[i])
		}
		v.FuelStep()
	}
	v.FuelSteps(n - walked)
	v.BytecodeBuiltin()
	if next < n {
		markHoles(out[next:])
	}
	return arr, nil
}

// markHoles marks each slot of s as a hole.
func markHoles(s []vm.Value) {
	for i := range s {
		s[i] = vm.UninitVal()
	}
}

func aFilter(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Collect the elements for which the callback returns a truthy value.
	id, cb, thisArg, err := prepareCallback(v, this, args, "filter")
	if err != nil {
		return vm.UndefVal(), err
	}
	run := v.PrepareCallback(cb)
	defer run.Release()

	// Allocate the result before the walk and hold it while the callbacks
	// run, as psychoscript's a_filter keeps its out array in a frame slot
	// and pushes to it uncharged, so a heap measure inside a callback
	// counts the elements kept so far.
	arr := v.NewArray(nil)
	defer v.Release(v.Hold(arr))

	// Walk the array in order, appending elements whose callback returns truthy.
	n := v.ArrayLen(id)
	order := visitOrder(v, id, n)
	o, dst := v.Obj(id), v.Heap.Get(arr.Obj())
	walked := 0
	for k := 0; ; k++ {
		i, ok := visitAt(order, n, k)
		if !ok {
			break
		}
		if i > walked {
			v.FuelSteps(i - walked)
		}
		walked = i + 1
		var el vm.Value
		var held bool
		if items := o.Items; uint(i) < uint(len(items)) {
			el = items[i]
			held = el.Kind != vm.KindUninit
		} else {
			el, held = v.OwnFarElement(id, i)
		}
		if held {
			if err := run.CallElem(thisArg, el, i, this); err != nil {
				return vm.UndefVal(), err
			}
			if run.Truthy() {
				dst.Items = v.Heap.AppendItems(dst.Items, el)
				v.MarkContained(el)
			}
		}
		v.FuelStep()
	}

	// Charge trailing holes and finish the builtin call.
	v.FuelSteps(n - walked)
	v.BytecodeBuiltin()
	return arr, nil
}

func aForEach(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Invoke callback for each element the array holds and return undefined.
	id, cb, thisArg, err := prepareCallback(v, this, args, "forEach")
	if err != nil {
		return vm.UndefVal(), err
	}
	fn := newIterCallback(v, cb, thisArg, this)
	defer fn.run.Release()

	// Visit each element the array holds, reading it live.
	err = eachWalk(v, id, v.ArrayLen(id), func(el vm.Value, i int) (bool, error) {
		return false, fn.call(el, i)
	})
	return vm.UndefVal(), err
}

// someEvery is some (want true) and every (want false): the walk ends at the
// first callback result whose truthiness is want, and the method returns want
// then, or !want after the whole walk.
func someEvery(v *vm.VM, this vm.Value, args []vm.Value, method string, want bool) (vm.Value, error) {
	// Prepare the callback, then walk until a result decides.
	id, cb, thisArg, err := prepareCallback(v, this, args, method)
	if err != nil {
		return vm.UndefVal(), err
	}
	fn := newIterCallback(v, cb, thisArg, this)
	defer fn.run.Release()
	found := false
	err = eachWalk(v, id, v.ArrayLen(id), func(el vm.Value, i int) (bool, error) {
		err := fn.call(el, i)
		found = err == nil && fn.run.Truthy() == want
		return found, err
	})
	if err != nil {
		return vm.UndefVal(), err
	}
	return vm.BoolVal(found == want), nil
}

func aSome(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return someEvery(v, this, args, "some", true)
}

func aEvery(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return someEvery(v, this, args, "every", false)
}

func findScan(v *vm.VM, this vm.Value, args []vm.Value, method string, reverse, returnIndex bool) (vm.Value, error) {
	// Scan all indices (visiting holes as undefined) in forward or reverse
	// order, a back-edge after each callback that does not end the scan.
	id, cb, thisArg, err := prepareCallback(v, this, args, method)
	if err != nil {
		return vm.UndefVal(), err
	}
	fn := newIterCallback(v, cb, thisArg, this)
	defer fn.run.Release()

	// Take the length the scan runs up to.
	n := v.ArrayLen(id)
	start, end, step := 0, n, 1
	if reverse {
		start, end, step = n-1, -1, -1
	}
	o := v.Obj(id)
	for i := start; i != end; i += step {
		el := item(v, o, id, i)
		if err := fn.call(el, i); err != nil {
			return vm.UndefVal(), err
		}
		if fn.run.Truthy() {
			v.BytecodeBuiltin()
			if returnIndex {
				return vm.NumVal(float64(i)), nil
			}
			return el, nil
		}
		v.FuelStep()
	}
	v.BytecodeBuiltin()
	if returnIndex {
		return vm.NumVal(-1), nil
	}
	return vm.UndefVal(), nil
}

func aFind(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return findScan(v, this, args, "find", false, false)
}

func aFindIndex(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return findScan(v, this, args, "findIndex", false, true)
}

func aFindLast(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return findScan(v, this, args, "findLast", true, false)
}

func aFindLastIndex(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return findScan(v, this, args, "findLastIndex", true, true)
}

func reduceScan(v *vm.VM, this vm.Value, args []vm.Value, method string, reverse bool) (vm.Value, error) {
	// Fold non-hole elements left-to-right or right-to-left with optional initial value.
	id, cb, _, err := prepareCallback(v, this, args, method)
	if err != nil {
		return vm.UndefVal(), err
	}
	fn := newIterCallback(v, cb, vm.UndefVal(), this)
	defer fn.run.Release()

	// Use the initial value as the accumulator when one was given.
	hasAcc := len(args) >= 2
	var acc vm.Value
	if hasAcc {
		acc = args[1]
	}

	// Hold the accumulator while the walk calls the program, as
	// psychoscript keeps it in a frame slot, so a measure in a getter the
	// walk reads counts it.
	accMark := v.Hold(acc)
	defer v.Release(accMark)

	// Walk the indexes, or a sparse array's visit order, from either end. A
	// sparse walk charges the holes its order skips, counted from the end it
	// starts at. Each index costs a back-edge but the one that seeds the
	// accumulator.
	n := v.ArrayLen(id)
	order := visitOrder(v, id, n)
	o := v.Obj(id)
	steps := n
	if order != nil {
		steps = len(order)
	}

	// Fold, charging each index.
	walked := 0
	for k := range steps {
		if reverse {
			k = steps - 1 - k
		}
		i, _ := visitAt(order, n, k)
		if order != nil {
			at := i
			if reverse {
				at = n - 1 - i
			}
			v.FuelSteps(at - walked)
			walked = at + 1
		}
		el, ok := present(v, o, id, i)
		if !ok {
			v.FuelStep()
			continue
		}
		if !hasAcc {
			acc = el
			v.SetHeld(accMark, acc)
			hasAcc = true
			continue
		}
		if err := fn.reduce(acc, el, i); err != nil {
			return vm.UndefVal(), err
		}
		fn.run.ResultTo(&acc)
		v.SetHeld(accMark, acc)
		v.FuelStep()
	}
	if order != nil {
		v.FuelSteps(n - walked)
	}
	if !hasAcc {
		return vm.UndefVal(), v.ThrowTypeError("Array." + method + " of an empty array with no initial value.")
	}
	v.BytecodeBuiltin()
	return acc, nil
}

func aReduce(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return reduceScan(v, this, args, "reduce", false)
}

func aReduceRight(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return reduceScan(v, this, args, "reduceRight", true)
}

// iterCallback calls an array method's callback through the VM's prepared
// callback frame, writing each argument straight into the callee's slots, so
// a plain closure callback costs no allocation per element. An argument past
// the callee's declared parameters has no slot and is never built.
type iterCallback struct {
	run  vm.CallbackRunner
	this vm.Value
	arr  vm.Value
}

// newIterCallback prepares cb for calls with receiver this over array arr.
func newIterCallback(v *vm.VM, cb, this, arr vm.Value) *iterCallback {
	return &iterCallback{run: v.PrepareCallback(cb), this: this, arr: arr}
}

// call invokes the callback with (element, index, array), leaving its result
// in c.run.Result.
func (c *iterCallback) call(el vm.Value, i int) error {
	return c.run.CallElem(c.this, el, i, c.arr)
}

// reduce invokes the callback with (accumulator, element, index, array),
// leaving its result in c.run.Result.
func (c *iterCallback) reduce(acc, el vm.Value, i int) error {
	return c.run.CallReduce(c.this, acc, el, i, c.arr)
}
