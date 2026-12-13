package builtins

import (
	"fmt"
	"math"
)

func setupNumber(vm *VM) {
	// Register Number constructor, constants, static methods, and prototype methods.
	np := vm.Realm.NumberProto
	numCtor := vm.Ctor("Number", 1, numberCtor, np, UndefValue())
	constants := []struct {
		name string
		val  float64
	}{
		{"MAX_SAFE_INTEGER", MaxSafeInteger},
		{"MIN_SAFE_INTEGER", MinSafeInteger},
		{"MAX_VALUE", MaxFloat64},
		{"MIN_VALUE", MinPositiveFloat64},
		{"EPSILON", Float64Epsilon},
		{"NaN", math.NaN()},
		{"POSITIVE_INFINITY", math.Inf(1)},
		{"NEGATIVE_INFINITY", math.Inf(-1)},
	}
	for _, c := range constants {
		vm.Constant(numCtor, c.name, NumValue(c.val))
	}
	vm.Methods(numCtor, []MethodDef{
		{"isInteger", 1, nIsInteger},
		{"isFinite", 1, nIsFinite},
		{"isNaN", 1, nIsNaN},
		{"isSafeInteger", 1, nIsSafeInteger},
		{"parseInt", 2, globalParseInt},
		{"parseFloat", 1, globalParseFloat},
	})
	vm.Methods(np, []MethodDef{
		{"toFixed", 1, nToFixed},
		{"toLocaleString", 0, nToLocaleString},
		{"toExponential", 1, nToExponential},
		{"toPrecision", 1, nToPrecision},
		{"toString", 1, nToString},
		{"valueOf", 0, nValueOf},
	})
}

func numberCtor(vm *VM, this Value, args []Value, _ ObjectID) (Value, error) {
	// Reject "new Number(...)"; return 0 with no arguments, else convert via ToPrimitive.
	if this.Kind == KindUninit {
		return UndefValue(), vm.TypeError("new Number(...) is not supported; call Number(...) without new instead.")
	}
	if len(args) == 0 {
		return NumValue(0), nil
	}
	return WithPrimitives(vm, []Hint{HintNumber}, []Value{args[0]}, func(vm *VM, vals []Value) (Value, error) {
		// Handle BigInt explicitly since Number(BigInt) succeeds unlike ToNumber.
		v := vals[0]
		if v.Kind == KindBig {
			return NumValue(BigToFloat64(v.Big)), nil
		}
		n, err := vm.NumberOf(v)
		if err != nil {
			return UndefValue(), err
		}
		return NumValue(n), nil
	})
}

func numArg(args []Value) (float64, bool) {
	if len(args) > 0 && args[0].Kind == KindNum {
		return args[0].Num, true
	}
	return 0, false
}

func nIsInteger(_ *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	n, ok := numArg(args)
	return BoolValue(ok && !math.IsNaN(n) && !math.IsInf(n, 0) && math.Trunc(n) == n), nil
}

func nIsSafeInteger(_ *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	n, ok := numArg(args)
	return BoolValue(ok && !math.IsNaN(n) && !math.IsInf(n, 0) && math.Trunc(n) == n && math.Abs(n) <= MaxSafeInteger), nil
}

func nIsFinite(_ *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	n, ok := numArg(args)
	return BoolValue(ok && !math.IsNaN(n) && !math.IsInf(n, 0)), nil
}

func nIsNaN(_ *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	n, ok := numArg(args)
	return BoolValue(ok && math.IsNaN(n)), nil
}

func globalParseInt(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	// Convert input to string and optional radix to uint32.
	sID, err := vm.StringOf(Arg(args, 0))
	if err != nil {
		return UndefValue(), err
	}
	radixVal := Arg(args, 1)
	if radixVal.Kind == KindUndef {
		return NumValue(ParseInt(vm.Text(sID), 0, false)), nil
	}
	rn, err := vm.NumberOf(radixVal)
	if err != nil {
		return UndefValue(), err
	}
	return NumValue(ParseInt(vm.Text(sID), int(int32(ToUint32(rn))), true)), nil
}

func globalParseFloat(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	sID, err := vm.StringOf(Arg(args, 0))
	if err != nil {
		return UndefValue(), err
	}
	return NumValue(ParseFloat(vm.Text(sID))), nil
}

func thisNum(vm *VM, this Value, name string) (float64, error) {
	if this.Kind == KindNum {
		return this.Num, nil
	}
	return 0, vm.TypeError(fmt.Sprintf("Number.prototype.%s requires that 'this' be a Number.", name))
}

func formatting(vm *VM, args []Value, body func(*VM, []Value) (Value, error)) (Value, error) {
	return WithPrimitives(vm, []Hint{HintNumber}, []Value{Arg(args, 0)}, body)
}

func nToFixed(vm *VM, this Value, args []Value, _ ObjectID) (Value, error) {
	// Validate receiver is a Number and digits is in [0, 100].
	x, err := thisNum(vm, this, "toFixed")
	if err != nil {
		return UndefValue(), err
	}
	return formatting(vm, args, func(vm *VM, vals []Value) (Value, error) {
		// Check digit bounds and format fixed digits while keeping negative zero sign.
		n, err := vm.NumberOf(Arg(vals, 0))
		if err != nil {
			return UndefValue(), err
		}
		d := ToInteger(n)
		if d < MinFixedDigits || d > MaxFixedDigits {
			return UndefValue(), vm.RangeError("toFixed() argument must be between 0 and 100")
		}
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x) >= FixedExpThreshold {
			return vm.StringVal(NumToString(x)), nil
		}

		// Keep negative sign even when digits round to zero (e.g. (-0.0001).toFixed(2) -> "-0.00").
		sign := ""
		if x < 0 {
			sign = "-"
		}
		return vm.StringVal(sign + NumToFixed(math.Abs(x), int(d))), nil
	})
}

func nToString(vm *VM, this Value, args []Value, _ ObjectID) (Value, error) {
	// Validate receiver and radix in [2, 36] (defaulting to 10 when undefined).
	x, err := thisNum(vm, this, "toString")
	if err != nil {
		return UndefValue(), err
	}
	return formatting(vm, args, func(vm *VM, vals []Value) (Value, error) {
		// Validate radix range and format in base 10 or arbitrary radix.
		radix := float64(DefaultRadix)
		if v := Arg(vals, 0); v.Kind != KindUndef {
			n, err := vm.NumberOf(v)
			if err != nil {
				return UndefValue(), err
			}
			radix = ToInteger(n)
		}
		if radix < MinRadix || radix > MaxRadix {
			return UndefValue(), vm.RangeError("toString() radix argument must be between 2 and 36")
		}
		if radix == DefaultRadix {
			return vm.StringVal(NumToString(x)), nil
		}
		return vm.StringVal(ToRadix(x, int(radix))), nil
	})
}

func nToExponential(vm *VM, this Value, args []Value, _ ObjectID) (Value, error) {
	// Validate receiver, optional fractionDigits in [0, 100], and format.
	x, err := thisNum(vm, this, "toExponential")
	if err != nil {
		return UndefValue(), err
	}
	return formatting(vm, args, func(vm *VM, vals []Value) (Value, error) {
		// Read the optional digit count, remembering whether it was given.
		hasDigits := false
		digits := 0.0
		if v := Arg(vals, 0); v.Kind != KindUndef {
			n, err := vm.NumberOf(v)
			if err != nil {
				return UndefValue(), err
			}
			digits = ToInteger(n)
			hasDigits = true
		}
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return vm.StringVal(NumToString(x)), nil
		}
		if hasDigits && (digits < MinFixedDigits || digits > MaxFixedDigits) {
			return UndefValue(), vm.RangeError("toExponential() argument must be between 0 and 100")
		}
		return vm.StringVal(ToExponential(x, int(digits), hasDigits)), nil
	})
}

func nToPrecision(vm *VM, this Value, args []Value, _ ObjectID) (Value, error) {
	// Validate receiver, return default string if precision is undefined, else check [1, 100].
	x, err := thisNum(vm, this, "toPrecision")
	if err != nil {
		return UndefValue(), err
	}
	return formatting(vm, args, func(vm *VM, vals []Value) (Value, error) {
		// Return the default string without a precision, otherwise read the
		// precision, and return the default string for NaN and infinities, and
		// require the precision in range.
		if Arg(vals, 0).Kind == KindUndef {
			return vm.StringVal(NumToString(x)), nil
		}
		n, err := vm.NumberOf(Arg(vals, 0))
		if err != nil {
			return UndefValue(), err
		}
		p := ToInteger(n)
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return vm.StringVal(NumToString(x)), nil
		}
		if p < MinPrecisionDigits || p > MaxPrecisionDigits {
			return UndefValue(), vm.RangeError("toPrecision() argument must be between 1 and 100")
		}
		return vm.StringVal(ToPrecision(x, int(p))), nil
	})
}

func nValueOf(vm *VM, this Value, _ []Value, _ ObjectID) (Value, error) {
	x, err := thisNum(vm, this, "valueOf")
	if err != nil {
		return UndefValue(), err
	}
	return NumValue(x), nil
}

func nToLocaleString(vm *VM, this Value, args []Value, _ ObjectID) (Value, error) {
	// Delegate to host LocaleProvider if configured; otherwise fall back to NumToString.
	x, err := thisNum(vm, this, "toLocaleString")
	if err != nil {
		return UndefValue(), err
	}
	if vm.Locale != nil {
		formatted, err := vm.Locale.FormatNumber(x, args)
		if err != nil {
			return UndefValue(), vm.RangeError(err.Error())
		}
		return vm.StringVal(formatted), nil
	}
	return vm.StringVal(NumToString(x)), nil
}
