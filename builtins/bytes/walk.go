package bytes

import "github.com/aperturerobotics/isojs/vm"

// walkMode is the callback method a walk runs, in psychoscript's bytes.rs
// order: the modes from walkFindLast on visit from the end.
type walkMode uint8

const (
	walkForEach walkMode = iota
	walkMap
	walkFilter
	walkSome
	walkEvery
	walkFind
	walkFindIndex
	walkFindLast
	walkFindLastIndex
)

// walk is a typed array's callback method, psychoscript's bytes.rs walk.
//
// It spends what the reference's prelude method and its shared item loop
// do: a unit to enter, fifty for the receiver check and a unit for the loop,
// fifty for the callback check, then the callback called as bytecode calls
// it and a back-edge after each. The length is fixed at the start and each
// element is read live before its call. map and filter keep the callback's
// values and convert them into the receiver's kind once the walk ends, for
// fifty more. The walk ends as a bytecode built-in.
//
//go:noinline
func walk(e Elem, mode walkMode, name string) vm.HostFn {
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		// Enter the method, check the receiver and the callback.
		m.Fuel(vm.FnFuel)
		b, label, err := receiver(m, e, this, name, elementView)
		if err != nil {
			return vm.Undef(), err
		}
		m.Fuel(vm.NativeFuel + vm.FnFuel)
		fn := vm.Arg(args, 0)
		if err := m.RequireCallback(fn, label+"."+name); err != nil {
			return vm.Undef(), err
		}
		m.Fuel(vm.NativeFuel)

		// Call the callback on each index of the starting length.
		thisArg, n := vm.Arg(args, 1), b.Len
		var out []vm.Value
		run := m.PrepareCallback(fn)
		defer run.Release()
		for k := 0; k < n; k++ {
			// Read the element live, then call the callback on it.
			i := k
			if mode >= walkFindLast {
				i = n - 1 - k
			}
			v, _ := BytesRef(m, this.Obj()).Value(m, i)
			idx := vm.NumVal(float64(i))
			a := [3]vm.Value{v, idx, this}
			res, err := run.Invoke(thisArg, a[:])
			if err != nil {
				return vm.Undef(), err
			}

			// Keep map's and filter's values; stop where the result decides.
			if done, ok := walkVisit(m, mode, &out, res, v, idx); ok {
				m.BytecodeBuiltin()
				return done, nil
			}
			m.FuelStep()
		}
		return walkEnd(m, mode, b, out)
	}
}

// walkVisit applies the callback's result res for element v at idx: it
// keeps map's and filter's values, and returns the method's result when res
// stops the walk.
func walkVisit(m *vm.VM, mode walkMode, out *[]vm.Value, res, v, idx vm.Value) (vm.Value, bool) {
	switch mode {
	case walkMap:
		*out = append(*out, res)
	case walkFilter:
		if m.Truthy(res) {
			*out = append(*out, v)
		}
	case walkSome:
		return vm.BoolVal(true), m.Truthy(res)
	case walkEvery:
		return vm.BoolVal(false), !m.Truthy(res)
	case walkFind, walkFindLast:
		return v, m.Truthy(res)
	case walkFindIndex, walkFindLastIndex:
		return idx, m.Truthy(res)
	}
	return vm.Undef(), false
}

// walkEnd is the result of a walk that visited every index. map and filter
// convert their values in order into a new array of the receiver's kind,
// whose bytes, not just its elements, must be within the array limit.
func walkEnd(m *vm.VM, mode walkMode, b Bytes, out []vm.Value) (vm.Value, error) {
	// Check the new array's byte length, then convert the kept values into
	// its bytes.
	var made vm.Value
	if mode == walkMap || mode == walkFilter {
		size := b.Elem.Size()
		if len(out)*size > m.MaxArrayLength() {
			return vm.Undef(), m.ThrowRangeError("Invalid array length")
		}
		data := make([]byte, 0, len(out)*size)
		for _, v := range out {
			raw, err := ElementBytes(m, b.Elem, v)
			if err != nil {
				return vm.Undef(), err
			}
			data = append(data, raw[:size]...)
		}
		m.Fuel(vm.NativeFuel)
		made = NewLike(m, data, b)
	}

	// The walk ends as a bytecode built-in with its mode's result.
	m.BytecodeBuiltin()
	switch mode {
	case walkMap, walkFilter:
		return made, nil
	case walkSome:
		return vm.BoolVal(false), nil
	case walkEvery:
		return vm.BoolVal(true), nil
	case walkFindIndex, walkFindLastIndex:
		return vm.NumVal(-1), nil
	}
	return vm.Undef(), nil
}

// reduce is a typed array's reduce or reduceRight, psychoscript's bytes.rs
// reduce: walk's entry fuel, then the callback called as bytecode calls it
// with an undefined this and a back-edge after each, over the starting
// length with each element read live.
//
//go:noinline
func reduce(e Elem, right bool) vm.HostFn {
	name := "reduce"
	if right {
		name = "reduceRight"
	}
	return func(m *vm.VM, this vm.Value, args []vm.Value, _ vm.ID) (vm.Value, error) {
		// Enter the method, check the receiver and the callback.
		m.Fuel(vm.FnFuel)
		b, label, err := receiver(m, e, this, name, elementView)
		if err != nil {
			return vm.Undef(), err
		}
		m.Fuel(vm.NativeFuel + vm.FnFuel)
		fn := vm.Arg(args, 0)
		if err := m.RequireCallback(fn, label+"."+name); err != nil {
			return vm.Undef(), err
		}
		m.Fuel(vm.NativeFuel)

		// Seed from the argument, or else the first element; an empty
		// array needs a seed.
		n, k := b.Len, 0
		var acc vm.Value
		switch {
		case len(args) > 1:
			acc = args[1]
		case n == 0:
			return vm.Undef(), m.ThrowTypeError(label + "." + name + " of an empty array with no initial value.")
		default:
			acc, _ = b.Value(m, reduceAt(right, n, 0))
			k = 1
		}

		// Fold each remaining element into the accumulator.
		run := m.PrepareCallback(fn)
		defer run.Release()
		for ; k < n; k++ {
			i := reduceAt(right, n, k)
			v, _ := BytesRef(m, this.Obj()).Value(m, i)
			a := [4]vm.Value{acc, v, vm.NumVal(float64(i)), this}
			acc, err = run.Invoke(vm.Undef(), a[:])
			if err != nil {
				return vm.Undef(), err
			}
			m.FuelStep()
		}
		m.BytecodeBuiltin()
		return acc, nil
	}
}

// reduceAt is the index of reduce's kth visit of n elements.
func reduceAt(right bool, n, k int) int {
	if right {
		return n - 1 - k
	}
	return k
}
