// Package fuel accounts for interpreter fuel spent by built-in operations
// implemented via prelude bytecode so busy loops trigger queued host calls
// at deterministic checkpoints.
//
// Entering a bytecode function or taking a loop back-edge costs one unit (FN),
// while calling a native function or prelude helper costs fifty units (NATIVE).
// Because fuel refills happen wherever the budget runs out, both the amounts
// and the exact order of charges matter.
package fuel

import "fmt"

const (
	// FN is the fuel cost of entering a bytecode function.
	FN int32 = 1
	// NATIVE is the fuel cost of calling a native function or prelude helper.
	NATIVE int32 = 50
)

// IterKind identifies how an iterator is opened for fuel accounting.
type IterKind uint8

const (
	// IterForOf identifies iterator opening for a for...of loop.
	IterForOf IterKind = iota
)

// Hint selects the preferred primitive type during ToPrimitive conversion.
type Hint uint8

const (
	// HintDefault requests default primitive conversion.
	HintDefault Hint = iota
	// HintNumber requests numeric primitive conversion.
	HintNumber
	// HintString requests string primitive conversion.
	HintString
)

// ValueKind identifies the runtime type tag of a Value.
type ValueKind uint8

const (
	KindUndefined ValueKind = iota
	KindNull
	KindBool
	KindNumber
	KindString
	KindObject
	KindSymbol
)

// Value represents a runtime value passed through builtin conversions and loops.
type Value struct {
	Kind ValueKind
	Num  float64
	Str  string
	Bool bool
	Obj  any
}

// UndefinedValue returns an undefined Value.
func UndefinedValue() Value { return Value{Kind: KindUndefined} }

// NullValue returns a null Value.
func NullValue() Value { return Value{Kind: KindNull} }

// BoolValue returns a boolean Value.
func BoolValue(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// NumberValue returns a numeric Value.
func NumberValue(n float64) Value { return Value{Kind: KindNumber, Num: n} }

// StringValue returns a string Value.
func StringValue(s string) Value { return Value{Kind: KindString, Str: s} }

// ObjectValue returns an object Value wrapping obj.
func ObjectValue(obj any) Value { return Value{Kind: KindObject, Obj: obj} }

// SymbolValue returns a symbol Value wrapping sym.
func SymbolValue(sym any) Value { return Value{Kind: KindSymbol, Obj: sym} }

// ThrownError wraps a runtime Value thrown as an exception.
type ThrownError struct {
	Val Value
}

// Error formats the thrown runtime value.
func (e *ThrownError) Error() string {
	return fmt.Sprintf("thrown value (kind=%d)", e.Val.Kind)
}

// VM defines the virtual machine operations required for builtin fuel
// accounting, primitive conversion, and iterator traversal.
type VM interface {
	// Fuel charges amount units of execution fuel.
	Fuel(amount int32)
	// FuelStep charges one loop back-edge step of fuel.
	FuelStep()
	// IsConvertibleObj reports whether v is an object that requires ToPrimitive conversion.
	IsConvertibleObj(v Value) bool
	// IsMeterCounted reports whether the active call frame meters native fuel.
	IsMeterCounted() bool
	// RestartableList attempts to convert values in a restartable convert frame.
	// If handled is false, the caller falls back to direct per-element conversion.
	RestartableList(hints []Hint, values []Value, coerce bool) (list []Value, handled bool, err error)
	// PrimitiveOf runs ToPrimitive on v with the given hint.
	PrimitiveOf(v Value, hint Hint) (Value, error)
	// StringOf coerces a primitive value to a string.
	StringOf(v Value) (string, error)
	// NumberOf coerces a primitive value to a float64.
	NumberOf(v Value) (float64, error)
	// BytecodeBuiltin marks the current builtin return as already paid via bytecode fuel.
	BytecodeBuiltin()
	// OpenFuel returns the fuel cost of opening an iterator for source.
	OpenFuel(source Value, kind IterKind) int32
	// GetIterator obtains an iterator for source.
	GetIterator(source Value) (any, error)
	// RecordNextOf resolves the iterator's next method for source and iter.
	RecordNextOf(source Value, iter any) (any, error)
	// IterStepWith advances iter using next and returns the next value and whether one was produced.
	IterStepWith(iter any, next any) (val Value, ok bool, err error)
}

// Method charges fuel for entering a prelude prototype method (such as
// Array.prototype.forEach, map, filter, some, every, find, reduce, or
// reduceRight) up to its receiver check.
func Method(vm VM) {
	vm.Fuel(FN)
}

// ReceiverThenLoop charges fuel after a receiver check succeeds and the shared
// item loop is entered, up to its callback check.
func ReceiverThenLoop(vm VM) {
	vm.Fuel(NATIVE)
	vm.Fuel(FN)
}

// Native charges fuel for a completed prelude helper call (such as receiver,
// callback, table, or String helpers).
func Native(vm VM) {
	vm.Fuel(NATIVE)
}

// Step charges fuel for completing one loop iteration at its back-edge.
func Step(vm VM) {
	vm.FuelStep()
}

// Handoff charges fuel for a native builtin (such as Array.from or sort) that
// spends its own native call cost and then enters a prelude function.
func Handoff(vm VM) {
	vm.Fuel(NATIVE)
	vm.Fuel(FN)
}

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

// hasConvertibleObj reports whether any element in values requires object conversion.
func hasConvertibleObj(vm VM, values []Value) bool {
	for _, v := range values {
		if vm.IsConvertibleObj(v) {
			return true
		}
	}
	return false
}

// hintAt returns hints[i], clamping to the last hint when i exceeds len(hints)-1,
// or HintDefault when hints is empty.
func hintAt(hints []Hint, i int) Hint {
	if len(hints) == 0 {
		return HintDefault
	}
	if i >= len(hints) {
		return hints[len(hints)-1]
	}
	return hints[i]
}

// coerceValue converts a primitive value to a string or number according to hint.
func coerceValue(vm VM, v Value, hint Hint) (Value, error) {
	// Coerce to string when HintString is requested; otherwise coerce to number.
	if hint == HintString {
		s, err := vm.StringOf(v)
		if err != nil {
			return Value{}, err
		}
		return StringValue(s), nil
	}
	n, err := vm.NumberOf(v)
	if err != nil {
		return Value{}, err
	}
	return NumberValue(n), nil
}

// WithPrimitives runs body on values converted in place as a single conversion
// list and finalizes fuel accounting with Finish.
func WithPrimitives(
	vm VM,
	hints []Hint,
	values []Value,
	coerce bool,
	body func(VM, []Value) (Value, error),
) (Value, error) {
	// Convert the input slice in place, invoke body, and finalize fuel accounting.
	var c Conversions
	if err := c.Convert(vm, hints, values, coerce); err != nil {
		return Value{}, err
	}
	res, err := body(vm, values)
	return res, c.Finish(vm, err)
}

// WithPrimitiveList runs body on values converted copy-on-write as a single
// conversion list and finalizes fuel accounting with Finish.
func WithPrimitiveList(
	vm VM,
	hints []Hint,
	values []Value,
	coerce bool,
	body func(VM, []Value) (Value, error),
) (Value, error) {
	// Convert the input slice copy-on-write, invoke body, and finalize fuel accounting.
	var c Conversions
	converted, err := c.Converted(vm, hints, values, coerce)
	if err != nil {
		return Value{}, err
	}
	res, err := body(vm, converted)
	return res, c.Finish(vm, err)
}

// ForOf collects all values from source using for...of iteration fuel
// accounting: open fuel is charged once the iterator is acquired, and a
// back-edge step is charged after each yielded value.
func ForOf(vm VM, source Value) ([]Value, error) {
	// Compute open fuel before acquiring the iterator, then charge it once acquired.
	open := vm.OpenFuel(source, IterForOf)
	it, err := vm.GetIterator(source)
	if err != nil {
		return nil, err
	}
	vm.Fuel(open)
	next, err := vm.RecordNextOf(source, it)
	if err != nil {
		return nil, err
	}

	// Drain the iterator, charging one back-edge step after each yielded value.
	var values []Value
	for {
		x, ok, err := vm.IterStepWith(it, next)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		values = append(values, x)
		Step(vm)
	}
	return values, nil
}
