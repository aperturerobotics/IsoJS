package strbuiltin

import (
	"fmt"
	"math"
)

// setupNumber installs the Number constructor, its constants and static methods, and Number.prototype.
func setupNumber(vm *VM) {
	// Create the Number constructor, define its constants, and install the static
	// and prototype methods.
	np := vm.Realm.NumberProto
	number := vm.Ctor("Number", 1, numberCtor, np)
	for _, c := range []struct {
		name string
		v    float64
	}{
		{"MAX_SAFE_INTEGER", maxSafeInteger},
		{"MIN_SAFE_INTEGER", -maxSafeInteger},
		{"MAX_VALUE", math.MaxFloat64},
		{"MIN_VALUE", minNumberValue},
		{"EPSILON", numberEpsilon},
		{"NaN", math.NaN()},
		{"POSITIVE_INFINITY", math.Inf(1)},
		{"NEGATIVE_INFINITY", math.Inf(-1)},
	} {
		vm.Constant(number, c.name, NumberValue(c.v))
	}
	vm.Methods(number, []MethodSpec{
		{"isInteger", 1, nIsInteger},
		{"isFinite", 1, nIsFinite},
		{"isNaN", 1, nIsNaN},
		{"isSafeInteger", 1, nIsSafeInteger},
		{"parseInt", 2, numberParseInt},
		{"parseFloat", 1, numberParseFloat},
	})
	vm.Methods(np, []MethodSpec{
		{"toFixed", 1, nToFixed},
		{"toLocaleString", 0, nToLocaleString},
		{"toExponential", 1, nToExponential},
		{"toPrecision", 1, nToPrecision},
		{"toString", 1, nToString},
		{"valueOf", 0, nValueOf},
	})
}

func numberCtor(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Reject construction with new, return 0 without arguments, and otherwise
	// convert the first argument, taking a BigInt to its nearest number.
	if this.Kind == KindUninit {
		return Undefined(), vm.TypeError("new Number(...) is not supported; call Number(...) without new instead.")
	}
	if len(args) == 0 {
		return NumberValue(0), nil
	}
	v, err := vm.ToPrimitive(args[0], HintNumber)
	if err != nil {
		return Undefined(), err
	}
	if v.Kind == KindBig {
		return NumberValue(bigToFloat(v.Big)), nil
	}
	n, err := vm.ToNumber(v)
	return NumberValue(n), err
}

// numArg returns the first argument when it is a number; the Number predicates answer false for anything else.
func numArg(args []Value) (float64, bool) {
	if len(args) > 0 && args[0].Kind == KindNum {
		return args[0].Num, true
	}
	return 0, false
}

func nIsInteger(_ *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	n, ok := numArg(args)
	return BoolValue(ok && !math.IsInf(n, 0) && n == math.Trunc(n)), nil
}

func nIsSafeInteger(_ *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	n, ok := numArg(args)
	return BoolValue(ok && n == math.Trunc(n) && math.Abs(n) <= maxSafeInteger), nil
}

func nIsFinite(_ *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	n, ok := numArg(args)
	return BoolValue(ok && !math.IsInf(n, 0) && !math.IsNaN(n)), nil
}

func nIsNaN(_ *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	n, ok := numArg(args)
	return BoolValue(ok && math.IsNaN(n)), nil
}

func numberParseInt(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	// Convert the string, read the radix as an int32 when it is given, and parse.
	s, err := vm.ToString(arg(args, 0))
	if err != nil {
		return Undefined(), err
	}
	radix := 0
	if r := arg(args, 1); !r.IsUndefined() {
		n, err := vm.ToNumber(r)
		if err != nil {
			return Undefined(), err
		}
		radix = int(int32(toUint32(n)))
	}
	return NumberValue(parseIntString(s, radix)), nil
}

func numberParseFloat(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	s, err := vm.ToString(arg(args, 0))
	if err != nil {
		return Undefined(), err
	}
	return NumberValue(parseFloatString(s)), nil
}

// thisNum returns the receiver of a Number.prototype method, which must be a number.
func thisNum(vm *VM, this Value, name string) (float64, error) {
	if this.Kind != KindNum {
		return 0, vm.TypeError(fmt.Sprintf("Number.prototype.%s requires that 'this' be a Number.", name))
	}
	return this.Num, nil
}

// formatArg converts the one argument of a formatting method with the number hint; it is undefined when absent.
func formatArg(vm *VM, args []Value) (Value, error) {
	converted, err := convertAll(vm, []Hint{HintNumber}, []Value{arg(args, 0)})
	if err != nil {
		return Undefined(), err
	}
	return converted[0], nil
}

// integerArg is ToIntegerOrInfinity of v.
func integerArg(vm *VM, v Value) (float64, error) {
	n, err := vm.ToNumber(v)
	return toInteger(n), err
}

func nToFixed(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Read the receiver and convert the digits argument.
	x, err := thisNum(vm, this, "toFixed")
	if err != nil {
		return Undefined(), err
	}
	v, err := formatArg(vm, args)
	if err != nil {
		return Undefined(), err
	}
	d, err := integerArg(vm, v)
	if err != nil {
		return Undefined(), err
	}

	// Reject digit counts outside 0 to 100, and print NaN and values past the
	// fixed-notation limit with the default conversion.
	if d < 0 || d > maxFractionDigits {
		return Undefined(), vm.RangeError("toFixed() argument must be between 0 and 100")
	}
	if math.Abs(x) >= fixedNotationLimit || math.IsNaN(x) {
		return StringValue(NumberToString(x)), nil
	}

	// The sign stays even when the digits round to zero: (-0.0001).toFixed(2) is "-0.00".
	sign := ""
	if x < 0 {
		sign = "-"
	}
	return StringValue(sign + numToFixed(math.Abs(x), int(d))), nil
}

func nToString(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Read the receiver and the radix argument, which is 10 when undefined.
	x, err := thisNum(vm, this, "toString")
	if err != nil {
		return Undefined(), err
	}
	v, err := formatArg(vm, args)
	if err != nil {
		return Undefined(), err
	}
	radix := float64(decimalRadix)
	if !v.IsUndefined() {
		if radix, err = integerArg(vm, v); err != nil {
			return Undefined(), err
		}
	}

	// Reject radixes outside 2 to 36, then format in decimal or in the requested
	// radix.
	if radix < minRadix || radix > maxRadix {
		return Undefined(), vm.RangeError("toString() radix argument must be between 2 and 36")
	}
	if radix == decimalRadix {
		return StringValue(NumberToString(x)), nil
	}
	return StringValue(toRadix(x, uint32(radix))), nil
}

func nToExponential(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Read the receiver and the fraction digits argument, which stays -1 when
	// undefined.
	x, err := thisNum(vm, this, "toExponential")
	if err != nil {
		return Undefined(), err
	}
	v, err := formatArg(vm, args)
	if err != nil {
		return Undefined(), err
	}
	digits := -1.0
	if !v.IsUndefined() {
		if digits, err = integerArg(vm, v); err != nil {
			return Undefined(), err
		}
	}

	// Print NaN and the infinities with the default conversion, reject digit
	// counts outside 0 to 100, then format.
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return StringValue(NumberToString(x)), nil
	}
	if !v.IsUndefined() && (digits < 0 || digits > maxFractionDigits) {
		return Undefined(), vm.RangeError("toExponential() argument must be between 0 and 100")
	}
	return StringValue(toExponential(x, int(digits))), nil
}

func nToPrecision(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Read the receiver and the precision argument.
	x, err := thisNum(vm, this, "toPrecision")
	if err != nil {
		return Undefined(), err
	}
	v, err := formatArg(vm, args)
	if err != nil {
		return Undefined(), err
	}

	// Without a precision, use the default conversion; otherwise convert it to an
	// integer.
	if v.IsUndefined() {
		return StringValue(NumberToString(x)), nil
	}
	p, err := integerArg(vm, v)
	if err != nil {
		return Undefined(), err
	}

	// Print NaN and the infinities with the default conversion, reject precisions
	// outside 1 to 100, then format.
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return StringValue(NumberToString(x)), nil
	}
	if p < minPrecision || p > maxPrecision {
		return Undefined(), vm.RangeError("toPrecision() argument must be between 1 and 100")
	}
	return StringValue(toPrecision(x, int(p))), nil
}

func nValueOf(vm *VM, this Value, _ []Value, _ ObjID) (Value, error) {
	x, err := thisNum(vm, this, "valueOf")
	return NumberValue(x), err
}

// nToLocaleString formats the receiver through the VM's locale provider for the locales argument (a tag or a list
// of tags); without a provider it is the receiver's ToString.
func nToLocaleString(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Read the receiver, then format it through the locale provider for the
	// requested tags when there is one.
	x, err := thisNum(vm, this, "toLocaleString")
	if err != nil {
		return Undefined(), err
	}
	if vm.Locale == nil {
		return StringValue(NumberToString(x)), nil
	}
	tags, err := localeTags(vm, arg(args, 0))
	if err != nil {
		return Undefined(), err
	}
	out, err := vm.Locale.FormatNumber(x, tags)
	if err != nil {
		return Undefined(), vm.RangeError(err.Error())
	}
	return StringValue(out), nil
}

// localeTags returns the tags of a locales argument: none for undefined, one for a string, and the elements, as
// strings, of a list.
func localeTags(vm *VM, locales Value) ([]string, error) {
	// Collect the locale values from the argument, convert them to strings, and
	// return them as tags.
	var values []Value
	switch {
	case locales.IsUndefined():
		return nil, nil
	case locales.Kind == KindObj && !vm.isNamespace(locales.Obj):
		read, err := readLocaleList(vm, locales)
		if err != nil {
			return nil, err
		}
		values = read
	default:
		values = []Value{locales}
	}
	values, err := convertAll(vm, []Hint{HintString}, values)
	if err != nil {
		return nil, err
	}
	tags := make([]string, len(values))
	for i, v := range values {
		if tags[i], err = vm.ToString(v); err != nil {
			return nil, err
		}
	}
	return tags, nil
}
