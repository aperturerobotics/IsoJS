package fuel

// Conversions tracks primitive-conversion fuel accounting across one builtin
// invocation. A list containing only primitives costs nothing; once a list
// contains a convertible object, the builtin's native cost is paid up front
// (when metered) and subsequent lists pay a loop back-edge step. Call Finish
// when the builtin returns.
type Conversions struct {
	requested bool
	paid      bool
}

// Convert converts values in place in order, using hints[i] (or the last hint
// for indices past the end of hints). When coerce is true, each converted
// primitive is also coerced to a string (for HintString) or a number (for all
// other hints) before converting the next value.
func (c *Conversions) Convert(vm VM, hints []Hint, values []Value, coerce bool) error {
	if !hasConvertibleObj(vm, values) {
		return nil
	}
	return c.convertChecked(vm, hints, values, coerce)
}

// Converted returns values as Convert would leave them, allocating a copy only
// when at least one element is a convertible object.
func (c *Conversions) Converted(vm VM, hints []Hint, values []Value, coerce bool) ([]Value, error) {
	// Skip allocation when no element requires object conversion.
	if !hasConvertibleObj(vm, values) {
		return values, nil
	}

	// Clone values before running in-place conversion on the copy.
	owned := make([]Value, len(values))
	copy(owned, values)
	if err := c.convertChecked(vm, hints, owned, coerce); err != nil {
		return nil, err
	}
	return owned, nil
}

// Call charges the builtin's own native call cost unless an earlier conversion
// already paid it.
func (c *Conversions) Call(vm VM) {
	if !c.paid {
		vm.Fuel(NATIVE)
	}
}

// Handoff charges a native builtin's transition into a prelude function after
// conversions have run.
func (c *Conversions) Handoff(vm VM) {
	c.Call(vm)
	vm.Fuel(FN)
}

// Finish completes a builtin call with err. If conversions already paid the
// builtin's native cost and err is nil, the VM is notified so the call is not
// charged a second time on return.
func (c *Conversions) Finish(vm VM, err error) error {
	if c.paid && err == nil {
		vm.BytecodeBuiltin()
	}
	return err
}

// convertChecked executes conversion fuel accounting and element conversion
// assuming values contains at least one convertible object.
func (c *Conversions) convertChecked(vm VM, hints []Hint, values []Value, coerce bool) error {
	// Charge the builtin's native cost once on the first conversion list, or
	// charge a loop back-edge for each subsequent conversion list.
	if c.requested {
		Step(vm)
	} else {
		c.requested = true
		if vm.IsMeterCounted() {
			vm.Fuel(NATIVE)
			c.paid = true
		}
	}

	// Delegate to a restartable convert frame when objects may re-enter user code.
	if list, handled, err := vm.RestartableList(hints, values, coerce); handled {
		if err != nil {
			return err
		}
		copy(values, list)
		return nil
	}

	// Fall back to direct in-order conversion with a back-edge step after each item.
	for i := range values {
		hint := hintAt(hints, i)
		prim, err := vm.PrimitiveOf(values[i], hint)
		if err != nil {
			return err
		}
		values[i] = prim
		if coerce {
			coerced, err := coerceValue(vm, values[i], hint)
			if err != nil {
				return err
			}
			values[i] = coerced
		}
		Step(vm)
	}
	return nil
}
