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
		if err := run.Run(UndefVal()); err != nil {
			return false, err
		}

		// Order by the result's sign, read in the runner, converting a
		// non-number.
		num := run.Result.Num
		if run.Result.Kind != KindNum {
			var err error
			if num, err = v.ToNumber(run.Result); err != nil {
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
// after right; merged runs after each merge. It stops at the first error,
// leaving vals partly merged.
//
// The merges alternate between vals and one copy of it, as a ping-pong
// merge sort does, instead of merging into a buffer and copying each merge
// back: split sorts each half of a range into the other slice, then merges
// the halves into its own, so every level moves each value once. The
// recursion, and so the pairs greater sees and their order, is that of the
// top-down sort the reference runs.
func mergeSortBy(vals []Value, merged func(), greater func(left, right *Value) (bool, error)) error {
	// split sorts src's elements in [low, high) into dst, where both slices
	// hold the same elements in that range on entry.
	var split func(src, dst []Value, low, high int) error
	split = func(src, dst []Value, low, high int) error {
		// Sort each half into src, then merge them into dst.
		if high-low <= 1 {
			return nil
		}
		middle := low + (high-low)/2
		if err := split(dst, src, low, middle); err != nil {
			return err
		}
		if err := split(dst, src, middle, high); err != nil {
			return err
		}
		left, right, at := low, middle, low
		for left < middle && right < high {
			after, err := greater(&src[left], &src[right])
			if err != nil {
				return err
			}
			if after {
				dst[at] = src[right]
				right++
			} else {
				dst[at] = src[left]
				left++
			}
			at++
		}

		// Append whichever half remains.
		at += copy(dst[at:], src[left:middle])
		copy(dst[at:], src[right:high])
		merged()
		return nil
	}
	return split(append([]Value(nil), vals...), vals, 0, len(vals))
}
