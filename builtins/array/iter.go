package array

import (
	"github.com/aperturerobotics/isojs/vm"
)

func prepareCallback(v *vm.VM, this vm.Value, args []vm.Value, method string) (vm.Id, vm.Value, vm.Value, error) {
	// Verify receiver is an Array and first argument is callable.
	id, err := arrId(v, this, method)
	if err != nil {
		return vm.InvalidId, vm.UndefVal(), vm.UndefVal(), err
	}
	cb := vm.Arg(args, 0)
	if err := v.RequireCallback(cb, "Array."+method); err != nil {
		return vm.InvalidId, vm.UndefVal(), vm.UndefVal(), err
	}
	return id, cb, vm.Arg(args, 1), nil
}

func aMap(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Map each element the array holds into a new array of the same length, keeping holes.
	id, cb, thisArg, err := prepareCallback(v, this, args, "map")
	if err != nil {
		return vm.UndefVal(), err
	}
	fn := newIterCallback(v, cb, thisArg, this)
	if v.ArrayLen(id) > vm.MaxArrayItems {
		return vm.UndefVal(), v.ThrowRangeError("Invalid array length.")
	}
	out := make([]vm.Value, v.ArrayLen(id))
	for i := range out {
		out[i] = vm.UninitVal()
	}

	// Visit each element the array holds, reading it live.
	n := v.ArrayLen(id)
	order := visitOrder(v, id, n)
	for k := 0; ; k++ {
		i, ok := visitAt(order, n, k)
		if !ok {
			break
		}
		el, ok := present(v, id, i)
		if !ok {
			continue
		}
		res, err := fn.call(el, i)
		if err != nil {
			return vm.UndefVal(), err
		}
		out[i] = res
	}
	return v.NewArray(out), nil
}

func aFilter(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Collect the elements for which the callback returns a truthy value.
	id, cb, thisArg, err := prepareCallback(v, this, args, "filter")
	if err != nil {
		return vm.UndefVal(), err
	}
	fn := newIterCallback(v, cb, thisArg, this)
	var out []vm.Value

	// Visit each element the array holds, reading it live.
	n := v.ArrayLen(id)
	order := visitOrder(v, id, n)
	for k := 0; ; k++ {
		i, ok := visitAt(order, n, k)
		if !ok {
			break
		}
		el, ok := present(v, id, i)
		if !ok {
			continue
		}
		res, err := fn.call(el, i)
		if err != nil {
			return vm.UndefVal(), err
		}
		if v.Truthy(res) {
			out = vm.AppendItems(out, el)
		}
	}
	return v.NewArray(out), nil
}

func aForEach(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Invoke callback for each element the array holds and return undefined.
	id, cb, thisArg, err := prepareCallback(v, this, args, "forEach")
	if err != nil {
		return vm.UndefVal(), err
	}
	fn := newIterCallback(v, cb, thisArg, this)

	// Visit each element the array holds, reading it live.
	n := v.ArrayLen(id)
	order := visitOrder(v, id, n)
	for k := 0; ; k++ {
		i, ok := visitAt(order, n, k)
		if !ok {
			break
		}
		el, ok := present(v, id, i)
		if !ok {
			continue
		}
		if _, err := fn.call(el, i); err != nil {
			return vm.UndefVal(), err
		}
	}
	return vm.UndefVal(), nil
}

func aSome(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return true as soon as callback returns truthy for any element.
	id, cb, thisArg, err := prepareCallback(v, this, args, "some")
	if err != nil {
		return vm.UndefVal(), err
	}
	fn := newIterCallback(v, cb, thisArg, this)

	// Visit each element the array holds, reading it live.
	n := v.ArrayLen(id)
	order := visitOrder(v, id, n)
	for k := 0; ; k++ {
		i, ok := visitAt(order, n, k)
		if !ok {
			break
		}
		el, ok := present(v, id, i)
		if !ok {
			continue
		}
		res, err := fn.call(el, i)
		if err != nil {
			return vm.UndefVal(), err
		}
		if v.Truthy(res) {
			return vm.BoolVal(true), nil
		}
	}
	return vm.BoolVal(false), nil
}

func aEvery(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return false as soon as callback returns falsy for any element.
	id, cb, thisArg, err := prepareCallback(v, this, args, "every")
	if err != nil {
		return vm.UndefVal(), err
	}
	fn := newIterCallback(v, cb, thisArg, this)

	// Visit each element the array holds, reading it live.
	n := v.ArrayLen(id)
	order := visitOrder(v, id, n)
	for k := 0; ; k++ {
		i, ok := visitAt(order, n, k)
		if !ok {
			break
		}
		el, ok := present(v, id, i)
		if !ok {
			continue
		}
		res, err := fn.call(el, i)
		if err != nil {
			return vm.UndefVal(), err
		}
		if !v.Truthy(res) {
			return vm.BoolVal(false), nil
		}
	}
	return vm.BoolVal(true), nil
}

func findScan(v *vm.VM, this vm.Value, args []vm.Value, method string, reverse, returnIndex bool) (vm.Value, error) {
	// Scan all indices (visiting holes as undefined) in forward or reverse order.
	id, cb, thisArg, err := prepareCallback(v, this, args, method)
	if err != nil {
		return vm.UndefVal(), err
	}
	fn := newIterCallback(v, cb, thisArg, this)

	// Take the length the scan runs up to.
	n := v.ArrayLen(id)
	start, end, step := 0, n, 1
	if reverse {
		start, end, step = n-1, -1, -1
	}
	for i := start; i != end; i += step {
		el := item(v, id, i)
		res, err := fn.call(el, i)
		if err != nil {
			return vm.UndefVal(), err
		}
		if v.Truthy(res) {
			if returnIndex {
				return vm.NumVal(float64(i)), nil
			}
			return el, nil
		}
	}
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

	// Use the initial value as the accumulator when one was given.
	hasAcc := len(args) >= 2
	var acc vm.Value
	if hasAcc {
		acc = args[1]
	}

	// Walk the indexes, or a sparse array's visit order, from either end.
	n := v.ArrayLen(id)
	order := visitOrder(v, id, n)
	steps := n
	if order != nil {
		steps = len(order)
	}
	for k := range steps {
		if reverse {
			k = steps - 1 - k
		}
		i, _ := visitAt(order, n, k)
		el, ok := present(v, id, i)
		if !ok {
			continue
		}
		if !hasAcc {
			acc = el
			hasAcc = true
			continue
		}
		acc, err = fn.reduce(acc, el, i)
		if err != nil {
			return vm.UndefVal(), err
		}
	}
	if !hasAcc {
		return vm.UndefVal(), v.ThrowTypeError("Array." + method + " of an empty array with no initial value.")
	}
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

// call invokes the callback with (element, index, array).
func (c *iterCallback) call(el vm.Value, i int) (vm.Value, error) {
	w := c.run.Args(3)
	switch len(w) {
	case 3:
		w[2] = c.arr
		fallthrough
	case 2:
		w[1] = vm.NumVal(float64(i))
		fallthrough
	case 1:
		w[0] = el
	}
	return c.run.Call(c.this)
}

// reduce invokes the callback with (accumulator, element, index, array).
func (c *iterCallback) reduce(acc, el vm.Value, i int) (vm.Value, error) {
	w := c.run.Args(4)
	switch len(w) {
	case 4:
		w[3] = c.arr
		fallthrough
	case 3:
		w[2] = vm.NumVal(float64(i))
		fallthrough
	case 2:
		w[1] = el
		fallthrough
	case 1:
		w[0] = acc
	}
	return c.run.Call(c.this)
}
