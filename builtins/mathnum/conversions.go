package builtins

// Conversions coordinates ordered ToPrimitive conversions across receiver and arguments.
type Conversions struct {
	ran bool
}

// Convert converts each value in list using the corresponding hint (or the last hint if shorter).
func (c *Conversions) Convert(vm *VM, hints []Hint, list []Value) error {
	for i, v := range list {
		if v.Kind != KindObj {
			continue
		}
		hint := HintDefault
		if len(hints) > 0 {
			if i < len(hints) {
				hint = hints[i]
			} else {
				hint = hints[len(hints)-1]
			}
		}
		conv, err := vm.convertValue(v, hint)
		if err != nil {
			return err
		}
		list[i] = conv
		c.ran = true
	}
	return nil
}

// Converted converts a copy of src and returns the converted slice.
func (c *Conversions) Converted(vm *VM, hints []Hint, src []Value) ([]Value, error) {
	out := make([]Value, len(src))
	copy(out, src)
	if err := c.Convert(vm, hints, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Handoff accounts for fuel when handing off to a callback frame.
func (c *Conversions) Handoff(vm *VM) {
	if c.ran {
		vm.FuelSteps++
	}
}

// Finish completes a conversion scope and returns the result unchanged.
func (c *Conversions) Finish(vm *VM, res Value, err error) (Value, error) {
	if c.ran {
		vm.FuelSteps++
	}
	return res, err
}
