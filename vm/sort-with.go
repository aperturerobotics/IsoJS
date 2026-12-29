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
	defer run.Release()
	sign := run.subtractSign()
	greater := func(left, right *Value) (bool, error) {
		// Subtract a numeric pair in place for a comparator that only
		// subtracts its parameters, charging the step its frame would.
		if sign != 0 && left.Kind == KindNum && right.Kind == KindNum {
			if v.tickDue() {
				if errVal := v.tick(); errVal != nil {
					return false, v.Throw(*errVal)
				}
			}
			diff := left.Num - right.Num
			if sign < 0 {
				diff = right.Num - left.Num
			}
			v.FuelStep()
			return diff > 0, nil
		}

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

	// Direct numeric merge sort when the comparator subtracts its parameters
	// and every element is a number, avoiding per-comparison closure dispatch.
	if sign != 0 && allNumbers(vals) {
		if err := v.mergeSortNums(vals, sign); err != nil {
			return err
		}
		v.Fuel(NativeFuel)
		v.BytecodeBuiltin()
		return nil
	}

	// Merge, then spend the end's fee.
	if err := mergeSortBy(vals, func() { v.Fuel(NativeFuel + FnFuel) }, greater); err != nil {
		return err
	}
	v.Fuel(NativeFuel)
	v.BytecodeBuiltin()
	return nil
}

// allNumbers reports whether every element of vals is a KindNum value.
func allNumbers(vals []Value) bool {
	for i := range vals {
		if vals[i].Kind != KindNum {
			return false
		}
	}
	return true
}

// mergeSortNums runs the same ping-pong top-down merge sort as mergeSortBy for
// all-number slices with a plain subtraction comparator, preserving IEEE-754
// subtraction ordering (including NaN and Infinity) and per-comparison fuel.
func (v *Vm) mergeSortNums(vals []Value, sign int) error {
	// Skip trivial slices without borrowing scratch storage.
	if len(vals) <= 1 {
		return nil
	}

	// Borrow a ping-pong copy from the value slice pool.
	scratch := TakeValues()
	buf := *scratch
	if cap(buf) < len(vals) {
		buf = make([]Value, len(vals))
	} else {
		buf = buf[:len(vals)]
	}
	copy(buf, vals)
	*scratch = buf
	defer PutValues(scratch)

	// Recurse top-down, splitting ascending and descending inner merge loops.
	var err error
	if sign > 0 {
		err = v.splitNumsAsc(buf, vals, 0, len(vals))
	} else {
		err = v.splitNumsDesc(buf, vals, 0, len(vals))
	}
	return err
}

// splitNumsAsc sorts src[low:high] into dst[low:high] for (a, b) => a - b.
func (v *Vm) splitNumsAsc(src, dst []Value, low, high int) error {
	// Sort both halves into src before merging into dst.
	if high-low <= 1 {
		return nil
	}
	middle := low + (high-low)/2
	if err := v.splitNumsAsc(dst, src, low, middle); err != nil {
		return err
	}
	if err := v.splitNumsAsc(dst, src, middle, high); err != nil {
		return err
	}

	// Merge pairs directly, charging the frame tick and back-edge per compare.
	left, right, at := low, middle, low
	for left < middle && right < high {
		if v.tickDue() {
			if errVal := v.tick(); errVal != nil {
				return v.Throw(*errVal)
			}
		}
		v.FuelStep()
		if src[left].Num-src[right].Num > 0 {
			dst[at] = src[right]
			right++
		} else {
			dst[at] = src[left]
			left++
		}
		at++
	}

	// Append the remaining half and charge the merge fee.
	at += copy(dst[at:], src[left:middle])
	copy(dst[at:], src[right:high])
	v.Fuel(NativeFuel + FnFuel)
	return nil
}

// splitNumsDesc sorts src[low:high] into dst[low:high] for (a, b) => b - a.
func (v *Vm) splitNumsDesc(src, dst []Value, low, high int) error {
	// Sort both halves into src before merging into dst.
	if high-low <= 1 {
		return nil
	}
	middle := low + (high-low)/2
	if err := v.splitNumsDesc(dst, src, low, middle); err != nil {
		return err
	}
	if err := v.splitNumsDesc(dst, src, middle, high); err != nil {
		return err
	}

	// Merge pairs directly, charging the frame tick and back-edge per compare.
	left, right, at := low, middle, low
	for left < middle && right < high {
		if v.tickDue() {
			if errVal := v.tick(); errVal != nil {
				return v.Throw(*errVal)
			}
		}
		v.FuelStep()
		if src[right].Num-src[left].Num > 0 {
			dst[at] = src[right]
			right++
		} else {
			dst[at] = src[left]
			left++
		}
		at++
	}

	// Append the remaining half and charge the merge fee.
	at += copy(dst[at:], src[left:middle])
	copy(dst[at:], src[right:high])
	v.Fuel(NativeFuel + FnFuel)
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
	// Skip trivial slices without borrowing scratch storage.
	if len(vals) <= 1 {
		return nil
	}

	// Borrow a ping-pong copy from the value slice pool.
	scratch := TakeValues()
	buf := *scratch
	if cap(buf) < len(vals) {
		buf = make([]Value, len(vals))
	} else {
		buf = buf[:len(vals)]
	}
	copy(buf, vals)
	*scratch = buf
	defer PutValues(scratch)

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
	return split(buf, vals, 0, len(vals))
}

// subtractSign reports a prepared comparator whose whole body returns the
// difference of its two parameters: 1 for (a, b) => a - b, -1 for
// (a, b) => b - a, else 0. Such a call has no effect but its frame's step
// and returns a number when both arguments are numbers, so SortWith can
// subtract them itself; any other pair still takes the call.
func (r *CallbackRunner) subtractSign() int {
	// Match ArithLocals(Sub) on the two parameter slots, then Return.
	if !r.fast || r.params != 2 || len(r.proto.Code) < 2 {
		return 0
	}
	sub, ret := r.proto.Code[0], r.proto.Code[1]
	if sub.Code != OpArithLocals || sub.Arith != ArithSub || sub.Flags != 0 || ret.Code != OpReturn {
		return 0
	}
	switch {
	case sub.A == 0 && sub.B == 1:
		return 1
	case sub.A == 1 && sub.B == 0:
		return -1
	}
	return 0
}
