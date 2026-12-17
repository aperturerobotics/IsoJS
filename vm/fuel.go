package vm

// FnFuel is what psychoscript spends to enter one of its prelude functions:
// the frame of the bytecode function the reference writes the built-in in.
const FnFuel = 1

// Conversions is psychoscript's fuel::Conversions: a built-in lists the values
// it needs as primitives, and once a list holds an object the reference
// converts the list in its bytecode, then runs the built-in again on the
// primitives. A counted call has spent its NativeFuel by then, so the first
// list spends it and the call costs nothing more; a later list costs a step.
// Each listed value, a primitive too, costs a step after its ToPrimitive. A
// list of primitives costs nothing. Use one per built-in call, ended with
// Finish.
type Conversions struct {
	requested bool
	paid      bool
}

// convertible reports whether val is an object a conversion list converts: any
// object but a namespace.
func (v *Vm) convertible(val Value) bool {
	return val.Kind == KindObj && !v.IsNamespace(val)
}

// Convert converts values in place, in order, the value at i with hints[i] or
// the last hint past the end. With coerce, each is also made a number or a
// string by its hint before the next converts.
func (c *Conversions) Convert(v *Vm, hints []Hint, values []Value, coerce bool) error {
	// A list of primitives costs nothing.
	any := false
	for _, x := range values {
		if v.convertible(x) {
			any = true
			break
		}
	}
	if !any {
		return nil
	}

	// The first list spends a counted call's NativeFuel; a later one a step.
	if c.requested {
		v.FuelStep()
	} else {
		c.requested = true
		if v.Host.Meter.Counted {
			v.spend(NativeFuel)
			c.paid = true
		}
	}

	// Convert each value in order, a step after each.
	for i, x := range values {
		hint := hints[min(i, len(hints)-1)]
		p, err := v.toPrimitive(x, hint)
		if err != nil {
			return err
		}
		if coerce {
			if hint == HintString {
				s, err := v.ToString(p)
				if err != nil {
					return err
				}
				p = v.StrVal(s)
			} else {
				n, err := v.ToNumber(p)
				if err != nil {
					return err
				}
				p = NumValue(n)
			}
		}
		values[i] = p
		v.FuelStep()
	}
	return nil
}

// Converted is Convert on a copy of values, made only when one converts.
// It copies before any conversion runs and never reads values afterwards, so
// a borrowing native (NativeData.BorrowsArgs) may pass its arguments.
func (c *Conversions) Converted(v *Vm, hints []Hint, values []Value, coerce bool) ([]Value, error) {
	for _, x := range values {
		if v.convertible(x) {
			out := append([]Value(nil), values...)
			return out, c.Convert(v, hints, out, coerce)
		}
	}
	return values, nil
}

// Call spends the built-in's own NativeFuel where a built-in handing its work
// on spends it, unless its conversions spent it.
func (c *Conversions) Call(v *Vm) {
	if !c.paid {
		v.spend(NativeFuel)
	}
}

// Handoff is a native handing its work on to a prelude function after its
// conversions: its call, then the prelude function's entry.
func (c *Conversions) Handoff(v *Vm) {
	c.Call(v)
	v.spend(FnFuel)
}

// Finish ends the built-in with err: once its conversions spent the call's
// NativeFuel, a successful call costs nothing more.
func (c *Conversions) Finish(v *Vm, err error) {
	if c.paid && err == nil {
		v.BytecodeBuiltin()
	}
}

// WithPrimitive is WithPrimitives for a list of one value, taken and handed
// to body by value. WithPrimitives hands its slice to body, so a caller's
// slice literal escapes to the heap on every call; here a primitive, which
// converts to itself and spends nothing, needs no slice at all.
func (v *Vm) WithPrimitive(hint Hint, value Value, coerce bool, body func(Value) (Value, error)) (Value, error) {
	if value.Kind != KindObj {
		return body(value)
	}
	return v.WithPrimitives([]Hint{hint}, []Value{value}, coerce, func(p []Value) (Value, error) {
		return body(p[0])
	})
}

// WithPrimitives is psychoscript's with_primitive_list: values are the
// built-in's one list of conversions, and body runs on the primitives.
func (v *Vm) WithPrimitives(hints []Hint, values []Value, coerce bool, body func([]Value) (Value, error)) (Value, error) {
	// Convert, run body on the primitives, and end the call's fuel.
	var c Conversions
	vals, err := c.Converted(v, hints, values, coerce)
	r := UndefValue()
	if err == nil {
		r, err = body(vals)
	}
	c.Finish(v, err)
	return r, err
}
