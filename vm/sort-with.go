package vm

// SortWith sorts vals stably in place by the comparator cmp, as
// psychoscript's sort_with runs it: a top-down merge sort whose merges
// compare the next left value with the next right one, in post-order, so
// cmp sees the pairs the reference's sortWith compares, in the same order.
// A result that is not above zero, or NaN, keeps the left value first. The
// fuel is the handoff, a back-edge after each comparison, fifty-one after
// each merge, fifty at the end and the bytecode built-in, with no native
// fee for the calls. A throw stops the sort and leaves vals partly merged;
// the caller writes nothing back then. It makes at most n log2 n calls.
func (v *Vm) SortWith(vals []Value, cmp Value) error {
	// Call the comparator through a prepared frame, writing the pair
	// straight into its argument slots.
	v.Fuel(NativeFuel + FnFuel)
	run := v.PrepareCallback(cmp)
	greater := func(left, right *Value) (bool, error) {
		// Fill the slots the comparator declares, then call it.
		w := run.Args(2)
		switch len(w) {
		case 2:
			w[1] = *right
			fallthrough
		case 1:
			w[0] = *left
		}
		res, err := run.Call(UndefVal())
		if err != nil {
			return false, err
		}

		// Order by the result's sign, converting a non-number.
		num := res.Num
		if res.Kind != KindNum {
			if num, err = v.ToNumber(res); err != nil {
				return false, err
			}
		}
		v.FuelStep()
		return num > 0, nil
	}

	// Merge, then spend the end's fee.
	if err := mergeSortBy(vals, func() { v.Fuel(NativeFuel + FnFuel) }, greater); err != nil {
		return err
	}
	v.Fuel(NativeFuel)
	v.BytecodeBuiltin()
	return nil
}

// mergeSortBy sorts vals stably by greater, which reports that left sorts
// after right; merged runs after each merge. It stops at the first error.
func mergeSortBy(vals []Value, merged func(), greater func(left, right *Value) (bool, error)) error {
	buf := make([]Value, len(vals))
	var sortRange func(low, high int) error
	sortRange = func(low, high int) error {
		// Sort each half, then merge them through buf.
		if high-low <= 1 {
			return nil
		}
		middle := low + (high-low)/2
		if err := sortRange(low, middle); err != nil {
			return err
		}
		if err := sortRange(middle, high); err != nil {
			return err
		}
		left, right, at := low, middle, low
		for left < middle && right < high {
			after, err := greater(&vals[left], &vals[right])
			if err != nil {
				return err
			}
			if after {
				buf[at] = vals[right]
				right++
			} else {
				buf[at] = vals[left]
				left++
			}
			at++
		}

		// Append whichever half remains and copy the merge back.
		at += copy(buf[at:], vals[left:middle])
		copy(buf[at:], vals[right:high])
		copy(vals[low:high], buf[low:high])
		merged()
		return nil
	}
	return sortRange(0, len(vals))
}
