package strbuiltin

import (
	"math"
	"math/bits"
)

// Constants of the fallback Math.random generator, a 64-bit xorshift.
const (
	xorshiftA = 13
	xorshiftB = 7
	xorshiftC = 17
	// randomMantissaShift keeps the top 53 bits of a generator state, the precision of a float64 in [0, 1).
	randomMantissaShift = 11
	// randomScale is 2^53, which maps those bits into [0, 1).
	randomScale = 1 << 53
	// fallbackRNGSeed replaces a zero state, which xorshift never leaves.
	fallbackRNGSeed = 0x9E3779B97F4A7C15
	// roundHalf is the fraction at or above which Math.round rounds up.
	roundHalf = 0.5
)

// mathFunc is a Math function of one number.
type mathFunc func(float64) float64

// setupMath installs the Math namespace with its constants and functions.
func setupMath(vm *VM) {
	// Create the Math object, define its constants, install its functions, and
	// bind it as a global.
	m := vm.NewObject()
	vm.Realm.Math = m
	for _, c := range []struct {
		name string
		v    float64
	}{
		{"PI", math.Pi},
		{"E", math.E},
		{"LN2", math.Ln2},
		{"LN10", math.Ln10},
		{"LOG2E", math.Log2E},
		{"LOG10E", math.Log10E},
		{"SQRT2", math.Sqrt2},
		{"SQRT1_2", math.Sqrt2 / 2},
	} {
		vm.Constant(m, c.name, NumberValue(c.v))
	}
	one := func(f mathFunc) NativeFunc { return math1(f) }
	for _, f := range []struct {
		name   string
		length int
		fn     NativeFunc
		fast   FastMath
	}{
		{"random", 0, mRandom, FastNone},
		{"max", 2, mMax, FastMax},
		{"min", 2, mMin, FastMin},
		{"hypot", 2, mHypot, FastNone},
		{"abs", 1, one(math.Abs), FastAbs},
		{"acos", 1, one(math.Acos), FastNone},
		{"acosh", 1, one(math.Acosh), FastNone},
		{"asin", 1, one(math.Asin), FastNone},
		{"asinh", 1, one(math.Asinh), FastNone},
		{"atan", 1, one(math.Atan), FastNone},
		{"atan2", 2, math2(math.Atan2), FastNone},
		{"atanh", 1, one(math.Atanh), FastNone},
		{"floor", 1, one(math.Floor), FastFloor},
		{"ceil", 1, one(math.Ceil), FastCeil},
		{"round", 1, one(mathRound), FastRound},
		{"trunc", 1, one(math.Trunc), FastTrunc},
		{"sign", 1, one(mathSign), FastNone},
		{"sqrt", 1, one(math.Sqrt), FastSqrt},
		{"cbrt", 1, one(math.Cbrt), FastNone},
		{"pow", 2, math2(jsPow), FastNone},
		{"cos", 1, one(math.Cos), FastCos},
		{"cosh", 1, one(math.Cosh), FastNone},
		{"sin", 1, one(math.Sin), FastSin},
		{"sinh", 1, one(math.Sinh), FastNone},
		{"tan", 1, one(math.Tan), FastNone},
		{"tanh", 1, one(math.Tanh), FastNone},
		{"log", 1, one(math.Log), FastLog},
		{"log2", 1, one(math.Log2), FastNone},
		{"log10", 1, one(math.Log10), FastNone},
		{"log1p", 1, one(math.Log1p), FastNone},
		{"exp", 1, one(math.Exp), FastNone},
		{"expm1", 1, one(math.Expm1), FastNone},
		{"f16round", 1, one(f16Round), FastNone},
		{"fround", 1, one(fround), FastFround},
		{"clz32", 1, one(clz32), FastNone},
		{"imul", 2, math2(imul), FastImul},
		{"sumPrecise", 1, mSumPrecise, FastNone},
	} {
		vm.FastMethod(m, f.name, f.length, f.fn, f.fast)
	}
	vm.Global("Math", ObjectValue(m))
}

// numberAt returns argument i as a number: NaN when absent, without a conversion when it is a number.
func numberAt(vm *VM, args []Value, i int) (float64, error) {
	if i >= len(args) {
		return math.NaN(), nil
	}
	if args[i].Kind == KindNum {
		return args[i].Num, nil
	}
	return vm.ToNumber(args[i])
}

// numbers converts values with the number hint as one list, then returns their numbers.
func numbers(vm *VM, values []Value) ([]float64, error) {
	// Convert all the values with the number hint as one list, then read each
	// converted value as a number.
	converted, err := convertAll(vm, []Hint{HintNumber}, values)
	if err != nil {
		return nil, err
	}
	xs := make([]float64, len(converted))
	for i, v := range converted {
		if xs[i], err = vm.ToNumber(v); err != nil {
			return nil, err
		}
	}
	return xs, nil
}

// math1 makes the Math method of one argument computing f.
func math1(f mathFunc) NativeFunc {
	return func(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
		if len(args) > 0 && args[0].Kind == KindObj {
			xs, err := numbers(vm, args[:1])
			if err != nil {
				return Undefined(), err
			}
			return NumberValue(f(xs[0])), nil
		}
		x, err := numberAt(vm, args, 0)
		return NumberValue(f(x)), err
	}
}

// math2 makes the Math method of two arguments computing f; when either is an object both convert as one list.
func math2(f func(x, y float64) float64) NativeFunc {
	return func(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
		// When either argument is an object, convert both as one list; otherwise
		// convert them one at a time.
		if (len(args) > 0 && args[0].Kind == KindObj) || (len(args) > 1 && args[1].Kind == KindObj) {
			xs, err := numbers(vm, []Value{arg(args, 0), arg(args, 1)})
			if err != nil {
				return Undefined(), err
			}
			return NumberValue(f(xs[0], xs[1])), nil
		}
		x, err := numberAt(vm, args, 0)
		if err != nil {
			return Undefined(), err
		}
		y, err := numberAt(vm, args, 1)
		return NumberValue(f(x, y)), err
	}
}

// mathRound is Math.round: ties round toward +Infinity, and [-0.5, -0] rounds to -0.
func mathRound(x float64) float64 {
	// Return NaN, the infinities, and zero unchanged; otherwise round half up and
	// keep the sign of a negative that rounds to zero.
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
		return x
	}
	r := math.Floor(x)
	v := r
	if x-r >= roundHalf {
		v = r + 1
	}
	if v == 0 && x < 0 {
		return math.Copysign(0, -1)
	}
	return v
}

// mathSign is Math.sign: NaN and both zeros are their own sign.
func mathSign(x float64) float64 {
	if math.IsNaN(x) || x == 0 {
		return x
	}
	if x < 0 {
		return -1
	}
	return 1
}

// fround rounds x to the nearest float32.
func fround(x float64) float64 { return float64(float32(x)) }

// clz32 counts the leading zero bits of ToUint32(x).
func clz32(x float64) float64 { return float64(bits.LeadingZeros32(toUint32(x))) }

// imul multiplies ToInt32(x) and ToInt32(y) modulo 2^32.
func imul(x, y float64) float64 { return float64(int32(toUint32(x)) * int32(toUint32(y))) }

func mMax(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	// Convert every argument first, then take the largest, where NaN wins and +0
	// is larger than -0.
	xs, err := numbers(vm, args)
	if err != nil {
		return Undefined(), err
	}
	r := math.Inf(-1)
	for _, x := range xs {
		switch {
		case math.IsNaN(x) || math.IsNaN(r):
			r = math.NaN()
		case x > r || (x == 0 && r == 0 && !math.Signbit(x)):
			r = x
		}
	}
	return NumberValue(r), nil
}

func mMin(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	// Convert every argument first, then take the smallest, where NaN wins and -0
	// is smaller than +0.
	xs, err := numbers(vm, args)
	if err != nil {
		return Undefined(), err
	}
	r := math.Inf(1)
	for _, x := range xs {
		switch {
		case math.IsNaN(x) || math.IsNaN(r):
			r = math.NaN()
		case x < r || (x == 0 && r == 0 && math.Signbit(x)):
			r = x
		}
	}
	return NumberValue(r), nil
}

// mHypot converts every argument before examining any, so a later conversion's error is not skipped.
func mHypot(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	xs, err := numbers(vm, args)
	if err != nil {
		return Undefined(), err
	}
	return NumberValue(hypot(xs)), nil
}

// hypot computes Math.hypot: libm for two values, a scaled sum for three, and a running scaled fused sum beyond.
func hypot(xs []float64) float64 {
	// Infinity wins over NaN, so look for an infinity before looking for a NaN.
	for _, x := range xs {
		if math.IsInf(x, 0) {
			return math.Inf(1)
		}
	}
	for _, x := range xs {
		if math.IsNaN(x) {
			return math.NaN()
		}
	}
	switch len(xs) {
	case 0:
		return 0
	case 1:
		return math.Abs(xs[0])
	case 2:
		return math.Hypot(xs[0], xs[1])
	case 3:
		x, y, z := math.Abs(xs[0]), math.Abs(xs[1]), math.Abs(xs[2])
		a := math.Max(math.Max(x, y), z)
		if a == 0 {
			return 0
		}
		x, y, z = x/a, y/a, z/a
		return a * math.Sqrt(x*x+y*y+z*z)
	}
	largest, sum := 0.0, 0.0
	for _, x := range xs {
		a := math.Abs(x)
		if largest < a {
			s := largest / a
			sum = math.FMA(sum, s*s, 1)
			largest = a
		} else if largest != 0 {
			s := a / largest
			sum = math.FMA(s, s, sum)
		}
	}
	if largest == 0 {
		return 0
	}
	return math.Sqrt(sum) * largest
}

func mRandom(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
	// Use the host random source when one is configured.
	if vm.Random != nil {
		n, err := vm.Random.NextFloat64()
		if err != nil {
			return Undefined(), vm.Error(err.Error())
		}
		return NumberValue(n), nil
	}

	// Otherwise advance the xorshift state and scale its top 53 bits into [0, 1).
	x := vm.RNG
	if x == 0 {
		x = fallbackRNGSeed
	}
	x ^= x << xorshiftA
	x ^= x >> xorshiftB
	x ^= x << xorshiftC
	vm.RNG = x
	return NumberValue(float64(x>>randomMantissaShift) / randomScale), nil
}

func mSumPrecise(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	// Collect the numbers of the iterable, rejecting anything that is not a number
	// or exceeds the array limit, then sum them exactly.
	source := arg(args, 0)
	if !vm.IsIterable(source) {
		return Undefined(), vm.notIterable(source)
	}
	var values []float64
	err := vm.Iterate(source, func(v Value) error {
		if v.Kind != KindNum {
			return vm.TypeError("Math.sumPrecise expects an iterable of numbers.")
		}
		if len(values) >= vm.MaxArrayLength {
			return vm.errArrayLength()
		}
		values = append(values, v.Num)
		return nil
	})
	if err != nil {
		return Undefined(), err
	}
	return NumberValue(sumPrecise(values)), nil
}
