package builtins

import (
	"math"
	"math/bits"
	"reflect"
)

// Xorshift64 PRNG parameters for the fallback Math.random implementation.
const (
	xorshiftA           = 13
	xorshiftB           = 7
	xorshiftC           = 17
	randomMantissaShift = 11
	randomMantissaScale = float64(uint64(1) << 53)
)

func setupMath(vm *VM) {
	// Create Math object and install standard mathematical constants.
	m := vm.NewObject()
	vm.Realm.MathObj = m
	constants := []struct {
		name string
		val  float64
	}{
		{"PI", math.Pi},
		{"E", math.E},
		{"LN2", math.Ln2},
		{"LN10", math.Ln10},
		{"LOG2E", math.Log2E},
		{"LOG10E", math.Log10E},
		{"SQRT2", math.Sqrt2},
		{"SQRT1_2", 1.0 / math.Sqrt2},
	}
	for _, c := range constants {
		vm.Constant(m, c.name, NumValue(c.val))
	}

	// Register all Math methods with their inline FastMath tags.
	methods := []MethodDef{
		{"random", 0, mRandom},
		{"max", 2, mMax},
		{"min", 2, mMin},
		{"hypot", 2, mHypot},
		{"abs", 1, mAbs},
		{"acos", 1, mAcos},
		{"acosh", 1, mAcosh},
		{"asin", 1, mAsin},
		{"asinh", 1, mAsinh},
		{"atan", 1, mAtan},
		{"atan2", 2, mAtan2},
		{"atanh", 1, mAtanh},
		{"floor", 1, mFloor},
		{"ceil", 1, mCeil},
		{"round", 1, mRound},
		{"trunc", 1, mTrunc},
		{"sign", 1, mSign},
		{"sqrt", 1, mSqrt},
		{"cbrt", 1, mCbrt},
		{"pow", 2, mPow},
		{"cos", 1, mCos},
		{"cosh", 1, mCosh},
		{"sin", 1, mSin},
		{"sinh", 1, mSinh},
		{"tan", 1, mTan},
		{"tanh", 1, mTanh},
		{"log", 1, mLog},
		{"log2", 1, mLog2},
		{"log10", 1, mLog10},
		{"log1p", 1, mLog1p},
		{"exp", 1, mExp},
		{"expm1", 1, mExpm1},
		{"f16round", 1, mF16round},
		{"fround", 1, mFround},
		{"clz32", 1, mClz32},
		{"imul", 2, mImul},
		{"sumPrecise", 1, mSumPrecise},
	}
	for _, def := range methods {
		vm.FastMethod(m, def.Name, def.Length, def.Fn, FastMathOf(def.Fn))
	}
	vm.Global("Math", ObjValue(m))
}

func n0(vm *VM, args []Value) (float64, error) {
	if len(args) == 0 {
		return math.NaN(), nil
	}
	if args[0].Kind == KindNum {
		return args[0].Num, nil
	}
	return vm.NumberOf(args[0])
}

func n1(vm *VM, args []Value) (float64, error) {
	if len(args) < 2 {
		return math.NaN(), nil
	}
	if args[1].Kind == KindNum {
		return args[1].Num, nil
	}
	return vm.NumberOf(args[1])
}

func mathMany(vm *VM, args []Value, f func([]float64) float64) (Value, error) {
	return WithPrimitives(vm, []Hint{HintNumber}, args, func(vm *VM, vals []Value) (Value, error) {
		// Convert every primitive argument to float64 before invoking f.
		xs := make([]float64, len(vals))
		for i, a := range vals {
			n, err := vm.NumberOf(a)
			if err != nil {
				return UndefValue(), err
			}
			xs[i] = n
		}
		return NumValue(f(xs)), nil
	})
}

func unaryMath(vm *VM, args []Value, f func(float64) float64) (Value, error) {
	// Delegate object arguments through mathMany to preserve ToPrimitive conversion order.
	if len(args) > 0 && args[0].Kind == KindObj {
		return mathMany(vm, args[:1], func(xs []float64) float64 { return f(xs[0]) })
	}
	x, err := n0(vm, args)
	if err != nil {
		return UndefValue(), err
	}
	return NumValue(f(x)), nil
}

func binaryMath(vm *VM, args []Value, f func(float64, float64) float64) (Value, error) {
	// Convert both arguments via mathMany if either of the first two is an object.
	if (len(args) > 0 && args[0].Kind == KindObj) || (len(args) > 1 && args[1].Kind == KindObj) {
		pair := []Value{Arg(args, 0), Arg(args, 1)}
		return mathMany(vm, pair, func(xs []float64) float64 { return f(xs[0], xs[1]) })
	}
	x, err := n0(vm, args)
	if err != nil {
		return UndefValue(), err
	}
	y, err := n1(vm, args)
	if err != nil {
		return UndefValue(), err
	}
	return NumValue(f(x, y)), nil
}

// MathRound implements ECMA-262 Math.round(x): ties toward +Infinity, preserving -0.0 on [-0.5, -0.0].
func MathRound(x float64) float64 {
	// Preserve NaN, ±Infinity, and ±0.0.
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
		return x
	}
	r := math.Floor(x)
	v := r
	if x-r >= 0.5 {
		v = r + 1
	}
	if v == 0 && x < 0 {
		return math.Copysign(0, -1)
	}
	return v
}

// MathMin2 implements ECMA-262 2-argument Math.min(x, y), propagating NaN and preferring -0.0.
func MathMin2(x, y float64) float64 {
	// Handle strict ordering, signed-zero tie-breaking, and NaN propagation.
	if x < y {
		return x
	}
	if y < x {
		return y
	}
	if x == y {
		if math.Signbit(x) {
			return x
		}
		return y
	}
	return math.NaN()
}

// MathMax2 implements ECMA-262 2-argument Math.max(x, y), propagating NaN and preferring +0.0.
func MathMax2(x, y float64) float64 {
	// Handle strict ordering, signed-zero tie-breaking, and NaN propagation.
	if x > y {
		return x
	}
	if y > x {
		return y
	}
	if x == y {
		if !math.Signbit(x) {
			return x
		}
		return y
	}
	return math.NaN()
}

// Imul computes ECMA-262 Math.imul(x, y) as 32-bit signed wrapping multiplication.
func Imul(x, y float64) float64 {
	return float64(int32(ToUint32(x)) * int32(ToUint32(y)))
}

// FastMathOf maps a built-in native function to its inline FastMath tag.
func FastMathOf(fn NativeFn) FastMath {
	// Compare function code pointers via reflection.
	if fn == nil {
		return FastMathNone
	}
	p := reflect.ValueOf(fn).Pointer()
	switch p {
	case reflect.ValueOf(sCharCodeAt).Pointer():
		return FastMathStrCharCodeAt
	case reflect.ValueOf(mFloor).Pointer():
		return FastMathFloor
	case reflect.ValueOf(mCeil).Pointer():
		return FastMathCeil
	case reflect.ValueOf(mTrunc).Pointer():
		return FastMathTrunc
	case reflect.ValueOf(mRound).Pointer():
		return FastMathRound
	case reflect.ValueOf(mAbs).Pointer():
		return FastMathAbs
	case reflect.ValueOf(mSqrt).Pointer():
		return FastMathSqrt
	case reflect.ValueOf(mSin).Pointer():
		return FastMathSin
	case reflect.ValueOf(mCos).Pointer():
		return FastMathCos
	case reflect.ValueOf(mLog).Pointer():
		return FastMathLog
	case reflect.ValueOf(mFround).Pointer():
		return FastMathFround
	case reflect.ValueOf(mMin).Pointer():
		return FastMathMin
	case reflect.ValueOf(mMax).Pointer():
		return FastMathMax
	case reflect.ValueOf(mImul).Pointer():
		return FastMathImul
	default:
		return FastMathNone
	}
}

func mFloor(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Floor)
}

func mCeil(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Ceil)
}

func mTrunc(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Trunc)
}

func mRound(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, MathRound)
}

func mAbs(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Abs)
}

func mSqrt(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Sqrt)
}

func mCbrt(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Cbrt)
}

func mExp(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Exp)
}

func mExpm1(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Expm1)
}

func mLog(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Log)
}

func mLog2(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Log2)
}

func mLog10(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Log10)
}

func mLog1p(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Log1p)
}

func mSin(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Sin)
}

func mCos(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Cos)
}

func mTan(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Tan)
}

func mAsin(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Asin)
}

func mAcos(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Acos)
}

func mAtan(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Atan)
}

func mSinh(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Sinh)
}

func mCosh(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Cosh)
}

func mTanh(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Tanh)
}

func mAsinh(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Asinh)
}

func mAcosh(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Acosh)
}

func mAtanh(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, math.Atanh)
}

func mFround(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, func(x float64) float64 { return float64(float32(x)) })
}

func mF16round(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, F16Round)
}

func mClz32(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, func(x float64) float64 {
		return float64(bits.LeadingZeros32(ToUint32(x)))
	})
}

func mSign(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return unaryMath(vm, args, func(x float64) float64 {
		if math.IsNaN(x) || x == 0 {
			return x
		}
		if x > 0 {
			return 1
		}
		return -1
	})
}

func mAtan2(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return binaryMath(vm, args, math.Atan2)
}

func mPow(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return binaryMath(vm, args, JSPow)
}

func mImul(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return binaryMath(vm, args, Imul)
}

func mMax(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return WithPrimitives(vm, []Hint{HintNumber}, args, func(vm *VM, vals []Value) (Value, error) {
		// Propagate NaN and prefer +0.0 over -0.0 across all arguments.
		r := math.Inf(-1)
		for _, a := range vals {
			x, err := vm.NumberOf(a)
			if err != nil {
				return UndefValue(), err
			}
			if math.IsNaN(x) || math.IsNaN(r) {
				r = math.NaN()
			} else if x > r || (x == 0 && r == 0 && !math.Signbit(x)) {
				r = x
			}
		}
		return NumValue(r), nil
	})
}

func mMin(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return WithPrimitives(vm, []Hint{HintNumber}, args, func(vm *VM, vals []Value) (Value, error) {
		// Propagate NaN and prefer -0.0 over +0.0 across all arguments.
		r := math.Inf(1)
		for _, a := range vals {
			x, err := vm.NumberOf(a)
			if err != nil {
				return UndefValue(), err
			}
			if math.IsNaN(x) || math.IsNaN(r) {
				r = math.NaN()
			} else if x < r || (x == 0 && r == 0 && math.Signbit(x)) {
				r = x
			}
		}
		return NumValue(r), nil
	})
}

func mHypot(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	return mathMany(vm, args, hypotSlice)
}

func hypotSlice(xs []float64) float64 {
	// Infinity takes precedence over NaN per ECMA-262 Math.hypot.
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

	// Fast paths for 0, 1, 2, 3 arguments and running scaled FMA sum for 4+.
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
	default:
		maxVal, sum := 0.0, 0.0
		for _, x := range xs {
			a := math.Abs(x)
			if maxVal < a {
				s := maxVal / a
				sum = math.FMA(sum, s*s, 1.0)
				maxVal = a
			} else if maxVal != 0 {
				s := a / maxVal
				sum = math.FMA(s, s, sum)
			}
		}
		if maxVal == 0 {
			return 0
		}
		return math.Sqrt(sum) * maxVal
	}
}

func mRandom(vm *VM, _ Value, _ []Value, _ ObjectID) (Value, error) {
	// Delegate to host random provider when present.
	if vm.Host.Random != nil {
		n, err := vm.Host.Random.NextFloat64()
		if err != nil {
			return UndefValue(), vm.Error(err.Error())
		}
		return NumValue(n), nil
	}

	// Advance xorshift64 state and scale upper 53 bits into [0, 1).
	x := vm.RNG
	x ^= x << xorshiftA
	x ^= x >> xorshiftB
	x ^= x << xorshiftC
	vm.RNG = x
	return NumValue(float64(x>>randomMantissaShift) / randomMantissaScale), nil
}

func mSumPrecise(vm *VM, _ Value, args []Value, callee ObjectID) (Value, error) {
	// Validate iterable input and drive SumPreciseForOf over its elements.
	vm.FuelMethodCalls++
	source := Arg(args, 0)
	if !vm.IsIterable(source) {
		return UndefValue(), vm.NotIterableError(source)
	}
	values := vm.NewArray(nil)
	return vm.EnterForOf(SumPreciseForOf{}, callee, UndefValue(), source, []Value{values})
}

// SumPreciseForOf implements ForOfHandler for Math.sumPrecise.
type SumPreciseForOf struct{}

// Item validates each iterated value is a Number and appends it to the accumulator array.
func (SumPreciseForOf) Item(vm *VM, fr *NativeFrame, x Value) (ForOfFlow, error) {
	// Reject non-Number items immediately per TC39 Math.sumPrecise.
	if x.Kind != KindNum {
		return FlowBreak, vm.TypeError("Math.sumPrecise expects an iterable of numbers.")
	}
	arrVal := fr.Get(ForOfSlotOffset)
	if arrVal.Kind != KindObj || int(arrVal.Obj) >= len(vm.Heap) {
		return FlowNext, nil
	}
	obj := vm.Heap[arrVal.Obj]
	if obj.Kind != ObjArray {
		return FlowNext, nil
	}
	if len(obj.Items) >= vm.MaxArrayLen {
		return FlowBreak, vm.RangeError("Invalid array length")
	}
	obj.Items = append(obj.Items, x)
	return FlowNext, nil
}

// Finish computes the exact sum of collected numbers and records fuel accounting.
func (SumPreciseForOf) Finish(vm *VM, fr *NativeFrame) (Value, error) {
	// Extract collected numbers and compute exact rounded sum.
	var nums []float64
	arrVal := fr.Get(ForOfSlotOffset)
	if arrVal.Kind == KindObj && int(arrVal.Obj) < len(vm.Heap) && vm.Heap[arrVal.Obj].Kind == ObjArray {
		items := vm.Heap[arrVal.Obj].Items
		nums = make([]float64, len(items))
		for i, v := range items {
			nums[i] = v.Num
		}
	}
	vm.FuelNativeCalls++
	vm.BytecodeBuiltins++
	return NumValue(SumPrecise(nums)), nil
}
