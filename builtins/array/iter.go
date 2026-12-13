package array

import (
	"fmt"

	"github.com/aperturerobotics/isojs/vm"
)

func prepareCallback(v *vm.VM, this vm.Value, args []vm.Value, method string) (vm.Id, vm.Value, vm.Value, error) {
	// Verify receiver is an Array and first argument is callable.
	id, err := arrId(v, this, method)
	if err != nil {
		return vm.InvalidId, vm.UndefVal(), vm.UndefVal(), err
	}
	cb := vm.Arg(args, 0)
	if !v.IsCallable(cb) {
		return vm.InvalidId, vm.UndefVal(), vm.UndefVal(), v.ThrowTypeError(fmt.Sprintf("Array.prototype.%s callback must be a function.", method))
	}
	return id, cb, vm.Arg(args, 1), nil
}

func aMap(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Map each non-hole element into a new array preserving length and holes.
	id, cb, thisArg, err := prepareCallback(v, this, args, "map")
	if err != nil {
		return vm.UndefVal(), err
	}

	n := len(denseItems(v, id))
	out := make([]vm.Value, n)
	for i := 0; i < n; i++ {
		cur := denseItems(v, id)
		if i >= len(cur) || cur[i].IsUninit() {
			out[i] = vm.UninitVal()
			continue
		}
		res, err := v.Invoke(cb, thisArg, []vm.Value{cur[i], vm.NumVal(float64(i)), this})
		if err != nil {
			return vm.UndefVal(), err
		}
		out[i] = res
	}
	return v.NewArray(out), nil
}

func aFilter(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Collect non-hole elements for which the callback returns a truthy value.
	id, cb, thisArg, err := prepareCallback(v, this, args, "filter")
	if err != nil {
		return vm.UndefVal(), err
	}

	n := len(denseItems(v, id))
	var out []vm.Value
	for i := 0; i < n; i++ {
		cur := denseItems(v, id)
		if i >= len(cur) || cur[i].IsUninit() {
			continue
		}
		el := cur[i]
		res, err := v.Invoke(cb, thisArg, []vm.Value{el, vm.NumVal(float64(i)), this})
		if err != nil {
			return vm.UndefVal(), err
		}
		if v.Truthy(res) {
			out = append(out, el)
		}
	}
	return v.NewArray(out), nil
}

func aForEach(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Invoke callback for each non-hole element and return undefined.
	id, cb, thisArg, err := prepareCallback(v, this, args, "forEach")
	if err != nil {
		return vm.UndefVal(), err
	}

	n := len(denseItems(v, id))
	for i := 0; i < n; i++ {
		cur := denseItems(v, id)
		if i >= len(cur) || cur[i].IsUninit() {
			continue
		}
		if _, err := v.Invoke(cb, thisArg, []vm.Value{cur[i], vm.NumVal(float64(i)), this}); err != nil {
			return vm.UndefVal(), err
		}
	}
	return vm.UndefVal(), nil
}

func aSome(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Return true as soon as callback returns truthy for any non-hole element.
	id, cb, thisArg, err := prepareCallback(v, this, args, "some")
	if err != nil {
		return vm.UndefVal(), err
	}

	n := len(denseItems(v, id))
	for i := 0; i < n; i++ {
		cur := denseItems(v, id)
		if i >= len(cur) || cur[i].IsUninit() {
			continue
		}
		res, err := v.Invoke(cb, thisArg, []vm.Value{cur[i], vm.NumVal(float64(i)), this})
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
	// Return false as soon as callback returns falsy for any non-hole element.
	id, cb, thisArg, err := prepareCallback(v, this, args, "every")
	if err != nil {
		return vm.UndefVal(), err
	}

	n := len(denseItems(v, id))
	for i := 0; i < n; i++ {
		cur := denseItems(v, id)
		if i >= len(cur) || cur[i].IsUninit() {
			continue
		}
		res, err := v.Invoke(cb, thisArg, []vm.Value{cur[i], vm.NumVal(float64(i)), this})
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

	n := len(denseItems(v, id))
	start, end, step := 0, n, 1
	if reverse {
		start, end, step = n-1, -1, -1
	}
	for i := start; i != end; i += step {
		var el vm.Value = vm.UndefVal()
		if cur := denseItems(v, id); i < len(cur) {
			el = undefHole(cur[i])
		}
		res, err := v.Invoke(cb, thisArg, []vm.Value{el, vm.NumVal(float64(i)), this})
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

	n := len(denseItems(v, id))
	hasAcc := len(args) >= 2
	var acc vm.Value
	if hasAcc {
		acc = args[1]
	}

	start, end, step := 0, n, 1
	if reverse {
		start, end, step = n-1, -1, -1
	}
	for i := start; i != end; i += step {
		cur := denseItems(v, id)
		if i >= len(cur) || cur[i].IsUninit() {
			continue
		}
		if !hasAcc {
			acc = cur[i]
			hasAcc = true
			continue
		}
		acc, err = v.Invoke(cb, vm.UndefVal(), []vm.Value{acc, cur[i], vm.NumVal(float64(i)), this})
		if err != nil {
			return vm.UndefVal(), err
		}
	}
	if !hasAcc {
		return vm.UndefVal(), v.ThrowTypeError("Reduce of empty array with no initial value.")
	}
	return acc, nil
}

func aReduce(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return reduceScan(v, this, args, "reduce", false)
}

func aReduceRight(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return reduceScan(v, this, args, "reduceRight", true)
}
