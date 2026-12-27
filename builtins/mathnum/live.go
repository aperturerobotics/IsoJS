package builtins

import (
	"fmt"
	"math"
	"math/bits"
	"math/rand/v2"

	"github.com/aperturerobotics/isojs/builtins/date"
	"github.com/aperturerobotics/isojs/builtins/numfmt"
	jsvm "github.com/aperturerobotics/isojs/vm"
)

// live.go installs Math, Number, Number.prototype and the global number
// functions on the live VM (package vm). The rest of this package still
// targets its own object model in vm.go; the numeric helpers (MathRound,
// ParseInt, ToPrecision and the rest) are shared by both.

// Install installs Math, Number and the global number functions on v.
func Install(v *jsvm.Vm) {
	installLiveMath(v)
	installLiveNumber(v)
}

// lnums converts every argument with ToNumber, in order.
func lnums(v *jsvm.Vm, args []jsvm.Value) ([]float64, error) {
	xs := make([]float64, len(args))
	for i, a := range args {
		n, err := v.ToNumber(a)
		if err != nil {
			return nil, err
		}
		xs[i] = n
	}
	return xs, nil
}

// numberHint is the hint of a list of number conversions.
var numberHint = []jsvm.Hint{jsvm.HintNumber}

// withNumbers is psychoscript's math: the values a Math method reads are one
// list of conversions with the number hint (see jsvm.Conversions), then f
// runs on their numbers.
func withNumbers(v *jsvm.Vm, values []jsvm.Value, f func([]float64) float64) (jsvm.Value, error) {
	// Convert the list, read its numbers, and end the call's fuel.
	var c jsvm.Conversions
	vals, err := c.Converted(v, numberHint, values, false)
	var xs []float64
	if err == nil {
		xs, err = lnums(v, vals)
	}
	c.Finish(v, err)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	return jsvm.NumValue(f(xs)), nil
}

// lunary wraps f as a one-argument Math method; a missing argument is NaN.
// An object argument converts as a list of one.
//
//go:noinline
func lunary(f func(float64) float64) jsvm.HostFn {
	return func(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		if len(args) > 0 && args[0].Kind == jsvm.KindObj {
			return withNumbers(v, args[:1], func(xs []float64) float64 { return f(xs[0]) })
		}
		x, err := v.ToNumber(jsvm.Arg(args, 0))
		if err != nil {
			return jsvm.UndefVal(), err
		}
		return jsvm.NumValue(f(x)), nil
	}
}

// lbinary wraps f as a two-argument Math method, converting both first as
// one list.
//
//go:noinline
func lbinary(f func(float64, float64) float64) jsvm.HostFn {
	return func(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		two := []jsvm.Value{jsvm.Arg(args, 0), jsvm.Arg(args, 1)}
		return withNumbers(v, two, func(xs []float64) float64 { return f(xs[0], xs[1]) })
	}
}

// lunaryFast runs a unary Math method on a number, or on no argument as
// NaN, as lunary does when nothing converts; it calls nothing, as a
// jsvm.FastFn must, and declines every other argument.
//
//go:noinline
func lunaryFast(f func(float64) float64) jsvm.FastFn {
	return func(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
		// Read the number, or NaN for a missing argument.
		x := math.NaN()
		if len(args) > 0 {
			if args[0].Kind != jsvm.KindNum {
				return false
			}
			x = args[0].Num
		}
		*out = jsvm.NumValue(f(x))
		return true
	}
}

// lbinaryFast runs a binary Math method on two numbers, as lbinary does
// when nothing converts, and declines any other arguments.
//
//go:noinline
func lbinaryFast(f func(float64, float64) float64) jsvm.FastFn {
	return func(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
		// Both arguments must be present numbers.
		if len(args) < 2 || args[0].Kind != jsvm.KindNum || args[1].Kind != jsvm.KindNum {
			return false
		}
		*out = jsvm.NumValue(f(args[0].Num, args[1].Num))
		return true
	}
}

// allNums reports whether every argument is a number, so a fold that checks
// first declines having changed nothing.
func allNums(args []jsvm.Value) bool {
	for _, a := range args {
		if a.Kind != jsvm.KindNum {
			return false
		}
	}
	return true
}

// maxFold is Math.max over any count of number arguments, folding MathMax2
// in place as maxSlice does; it declines when any argument is not a number.
// Each of max and min has its own loop: one fold shared through a function
// value made an indirect call per argument, which cannot inline.
func maxFold(args []jsvm.Value, out *jsvm.Value) bool {
	// Decline before writing out when any argument needs conversion.
	if !allNums(args) {
		return false
	}
	r := math.Inf(-1)
	for _, a := range args {
		r = MathMax2(r, a.Num)
	}
	*out = jsvm.NumValue(r)
	return true
}

// minFold is Math.min over any count of number arguments, as maxFold is
// Math.max.
func minFold(args []jsvm.Value, out *jsvm.Value) bool {
	// Decline before writing out when any argument needs conversion.
	if !allNums(args) {
		return false
	}
	r := math.Inf(1)
	for _, a := range args {
		r = MathMin2(r, a.Num)
	}
	*out = jsvm.NumValue(r)
	return true
}

// unaryNum reads a unary Math method's argument for a fast path: the
// number, NaN for a missing argument, and false for any other argument.
func unaryNum(args []jsvm.Value) (float64, bool) {
	if len(args) == 0 {
		return math.NaN(), true
	}
	return args[0].Num, args[0].Kind == jsvm.KindNum
}

// The hot unary Math methods have their own fast paths, so each call runs
// its operation in place: lunaryFast's closure calls its operation through a
// second indirect call, which a zq_math profile put at 7 percent of a loop of
// Math calls. Each answers as lunaryFast(op) would.

// floorFast is Math.floor's fast path.
func floorFast(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	x, ok := unaryNum(args)
	if ok {
		*out = jsvm.NumValue(math.Floor(x))
	}
	return ok
}

// ceilFast is Math.ceil's fast path.
func ceilFast(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	x, ok := unaryNum(args)
	if ok {
		*out = jsvm.NumValue(math.Ceil(x))
	}
	return ok
}

// truncFast is Math.trunc's fast path.
func truncFast(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	x, ok := unaryNum(args)
	if ok {
		*out = jsvm.NumValue(math.Trunc(x))
	}
	return ok
}

// roundFast is Math.round's fast path.
func roundFast(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	x, ok := unaryNum(args)
	if ok {
		*out = jsvm.NumValue(MathRound(x))
	}
	return ok
}

// sqrtFast is Math.sqrt's fast path.
func sqrtFast(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	x, ok := unaryNum(args)
	if ok {
		*out = jsvm.NumValue(math.Sqrt(x))
	}
	return ok
}

// absFast is Math.abs's fast path.
func absFast(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	x, ok := unaryNum(args)
	if ok {
		*out = jsvm.NumValue(math.Abs(x))
	}
	return ok
}

// maxFast is Math.max's fast path: two numbers, the common call, compare in
// place, and any other count folds through maxFold.
func maxFast(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	if len(args) != 2 {
		return maxFold(args, out)
	}
	if args[0].Kind != jsvm.KindNum || args[1].Kind != jsvm.KindNum {
		return false
	}
	*out = jsvm.NumValue(MathMax2(args[0].Num, args[1].Num))
	return true
}

// minFast is Math.min's fast path, as maxFast is Math.max's.
func minFast(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	if len(args) != 2 {
		return minFold(args, out)
	}
	if args[0].Kind != jsvm.KindNum || args[1].Kind != jsvm.KindNum {
		return false
	}
	*out = jsvm.NumValue(MathMin2(args[0].Num, args[1].Num))
	return true
}

// hypotFast is Math.hypot for up to eight number arguments.
func hypotFast(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	// Only number arguments that fit the buffer skip the conversions.
	if !allNums(args) || len(args) > 8 {
		return false
	}

	// Collect the numbers on the stack.
	var buf [8]float64
	xs := buf[:len(args)]
	for i, a := range args {
		xs[i] = a.Num
	}
	*out = jsvm.NumValue(hypotSlice(xs))
	return true
}

// fround is Math.fround, x rounded to a float32.
func fround(x float64) float64 { return float64(float32(x)) }

// clz32 is Math.clz32, the leading zero bits of x as a uint32.
func clz32(x float64) float64 { return float64(bits.LeadingZeros32(ToUint32(x))) }

// lmany wraps f as a variadic Math method over all converted arguments, one
// list of conversions.
//
//go:noinline
func lmany(f func([]float64) float64) jsvm.HostFn {
	return func(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		return withNumbers(v, args, f)
	}
}

// maxSlice is Math.max: NaN wins, and +0 beats -0.
func maxSlice(xs []float64) float64 {
	r := math.Inf(-1)
	for _, x := range xs {
		r = MathMax2(r, x)
	}
	return r
}

// minSlice is Math.min: NaN wins, and -0 beats +0.
func minSlice(xs []float64) float64 {
	r := math.Inf(1)
	for _, x := range xs {
		r = MathMin2(r, x)
	}
	return r
}

// signOf is Math.sign, keeping NaN and the sign of zero.
func signOf(x float64) float64 {
	if math.IsNaN(x) || x == 0 {
		return x
	}
	if x > 0 {
		return 1
	}
	return -1
}

func installLiveMath(v *jsvm.Vm) {
	// Create Math with its constants.
	m := v.NewObject()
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
	v.ReserveProps(m, len(constants))
	for _, c := range constants {
		v.DefineConst(m, v.Atoms.Intern(c.name), jsvm.NumValue(c.val))
	}

	// Install the methods psychoscript's Math has, in its order.
	v.Methods(m, []jsvm.MethodSpec{
		{Name: "random", Length: 0, Fn: func(*jsvm.Vm, jsvm.Value, []jsvm.Value, jsvm.Id) (jsvm.Value, error) {
			return jsvm.NumValue(rand.Float64()), nil
		}},
		{Name: "max", Length: 2, Fn: lmany(maxSlice), BorrowsArgs: true, Fast: maxFast},
		{Name: "min", Length: 2, Fn: lmany(minSlice), BorrowsArgs: true, Fast: minFast},
		{Name: "hypot", Length: 2, Fn: lmany(hypotSlice), BorrowsArgs: true, Fast: hypotFast},
		{Name: "abs", Length: 1, Fn: lunary(math.Abs), BorrowsArgs: true, Fast: absFast},
		{Name: "acos", Length: 1, Fn: lunary(math.Acos), BorrowsArgs: true, Fast: lunaryFast(math.Acos)},
		{Name: "acosh", Length: 1, Fn: lunary(math.Acosh), BorrowsArgs: true, Fast: lunaryFast(math.Acosh)},
		{Name: "asin", Length: 1, Fn: lunary(math.Asin), BorrowsArgs: true, Fast: lunaryFast(math.Asin)},
		{Name: "asinh", Length: 1, Fn: lunary(math.Asinh), BorrowsArgs: true, Fast: lunaryFast(math.Asinh)},
		{Name: "atan", Length: 1, Fn: lunary(math.Atan), BorrowsArgs: true, Fast: lunaryFast(math.Atan)},
		{Name: "atan2", Length: 2, Fn: lbinary(math.Atan2), BorrowsArgs: true, Fast: lbinaryFast(math.Atan2)},
		{Name: "atanh", Length: 1, Fn: lunary(math.Atanh), BorrowsArgs: true, Fast: lunaryFast(math.Atanh)},
		{Name: "floor", Length: 1, Fn: lunary(math.Floor), BorrowsArgs: true, Fast: floorFast},
		{Name: "ceil", Length: 1, Fn: lunary(math.Ceil), BorrowsArgs: true, Fast: ceilFast},
		{Name: "round", Length: 1, Fn: lunary(MathRound), BorrowsArgs: true, Fast: roundFast},
		{Name: "trunc", Length: 1, Fn: lunary(math.Trunc), BorrowsArgs: true, Fast: truncFast},
		{Name: "sign", Length: 1, Fn: lunary(signOf), BorrowsArgs: true, Fast: lunaryFast(signOf)},
		{Name: "sqrt", Length: 1, Fn: lunary(math.Sqrt), BorrowsArgs: true, Fast: sqrtFast},
		{Name: "cbrt", Length: 1, Fn: lunary(math.Cbrt), BorrowsArgs: true, Fast: lunaryFast(math.Cbrt)},
		{Name: "pow", Length: 2, Fn: lbinary(JSPow), BorrowsArgs: true, Fast: lbinaryFast(JSPow)},
		{Name: "cos", Length: 1, Fn: lunary(math.Cos), BorrowsArgs: true, Fast: lunaryFast(math.Cos)},
		{Name: "cosh", Length: 1, Fn: lunary(math.Cosh), BorrowsArgs: true, Fast: lunaryFast(math.Cosh)},
		{Name: "sin", Length: 1, Fn: lunary(math.Sin), BorrowsArgs: true, Fast: lunaryFast(math.Sin)},
		{Name: "sinh", Length: 1, Fn: lunary(math.Sinh), BorrowsArgs: true, Fast: lunaryFast(math.Sinh)},
		{Name: "tan", Length: 1, Fn: lunary(math.Tan), BorrowsArgs: true, Fast: lunaryFast(math.Tan)},
		{Name: "tanh", Length: 1, Fn: lunary(math.Tanh), BorrowsArgs: true, Fast: lunaryFast(math.Tanh)},
		{Name: "log", Length: 1, Fn: lunary(math.Log), BorrowsArgs: true, Fast: lunaryFast(math.Log)},
		{Name: "log2", Length: 1, Fn: lunary(math.Log2), BorrowsArgs: true, Fast: lunaryFast(math.Log2)},
		{Name: "log10", Length: 1, Fn: lunary(math.Log10), BorrowsArgs: true, Fast: lunaryFast(math.Log10)},
		{Name: "log1p", Length: 1, Fn: lunary(math.Log1p), BorrowsArgs: true, Fast: lunaryFast(math.Log1p)},
		{Name: "exp", Length: 1, Fn: lunary(math.Exp), BorrowsArgs: true, Fast: lunaryFast(math.Exp)},
		{Name: "expm1", Length: 1, Fn: lunary(math.Expm1), BorrowsArgs: true, Fast: lunaryFast(math.Expm1)},
		{Name: "f16round", Length: 1, Fn: lunary(F16Round), BorrowsArgs: true, Fast: lunaryFast(F16Round)},
		{Name: "fround", Length: 1, Fn: lunary(fround), BorrowsArgs: true, Fast: lunaryFast(fround)},
		{Name: "clz32", Length: 1, Fn: lunary(clz32), BorrowsArgs: true, Fast: lunaryFast(clz32)},
		{Name: "imul", Length: 2, Fn: lbinary(Imul), BorrowsArgs: true, Fast: lbinaryFast(Imul)},
		{Name: "sumPrecise", Length: 1, Fn: lSumPrecise},
	})
	v.Realm.MathObj = m
	v.Global("Math", jsvm.ObjValue(m))
}

// lSumPrecise is Math.sumPrecise: it sums an iterable of numbers exactly and
// throws a TypeError for any other element. The numbers read so far are an
// array in psychoscript (string.rs SumPrecise), so the next one past the
// array limit throws a RangeError.
func lSumPrecise(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Require each item to be a number as the iterable yields it, then sum
	// them exactly.
	var xs []float64
	err := v.EachIterable(jsvm.Arg(args, 0), func(it jsvm.Value) error {
		if it.Kind != jsvm.KindNum {
			return v.ThrowTypeError("Math.sumPrecise expects an iterable of numbers.")
		}
		if len(xs) >= v.MaxArrayLength() {
			return v.ThrowRangeError("Invalid array length")
		}
		xs = append(xs, it.Num)
		return nil
	})
	if err != nil {
		return jsvm.UndefVal(), err
	}
	return jsvm.NumValue(SumPrecise(xs)), nil
}

func installLiveNumber(v *jsvm.Vm) {
	// Install the Number constructor, its constants and static methods.
	np := v.Realm.NumberProto
	ctor := v.BorrowArgs(v.Ctor("Number", 1, lNumberCtor, np, jsvm.UndefVal()))
	v.SetFast(ctor, lNumberFast)

	// List the Number constants, and define each on the constructor.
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
		v.DefineConst(ctor.Obj(), v.Atoms.Intern(c.name), jsvm.NumValue(c.val))
	}

	// Create parseInt and parseFloat, define the static predicates on the
	// constructor, and add the two functions to it. Both parse functions and
	// the constructor borrow their arguments: WithPrimitives copies its list
	// before a conversion can call JavaScript.
	parseInt := v.BorrowArgs(v.NativeFunction("parseInt", 2, lParseInt, jsvm.UndefVal()))
	parseFloat := v.BorrowArgs(v.NativeFunction("parseFloat", 1, lParseFloat, jsvm.UndefVal()))
	v.SetFast(parseInt, lParseIntFast)
	v.SetFast(parseFloat, lParseFloatFast)
	v.Methods(ctor.Obj(), []jsvm.MethodSpec{
		{Name: "isInteger", Length: 1, Fn: numPred(isIntegerNum), BorrowsArgs: true, Fast: numPredFast(isIntegerNum)},
		{Name: "isFinite", Length: 1, Fn: numPred(isFiniteNum), BorrowsArgs: true, Fast: numPredFast(isFiniteNum)},
		{Name: "isNaN", Length: 1, Fn: numPred(math.IsNaN), BorrowsArgs: true, Fast: numPredFast(math.IsNaN)},
		{Name: "isSafeInteger", Length: 1, Fn: numPred(isSafeIntegerNum), BorrowsArgs: true, Fast: numPredFast(isSafeIntegerNum)},
	})
	v.DefineHidden(ctor.Obj(), v.Atoms.Intern("parseInt"), parseInt)
	v.DefineHidden(ctor.Obj(), v.Atoms.Intern("parseFloat"), parseFloat)

	// Number.parseInt and parseFloat are the same objects as the globals.
	v.Global("parseInt", parseInt)
	v.Global("parseFloat", parseFloat)
	v.Global("isNaN", v.BorrowArgs(v.NativeFunction("isNaN", 1, coercedPred(math.IsNaN), jsvm.UndefVal())))
	v.Global("isFinite", v.BorrowArgs(v.NativeFunction("isFinite", 1, coercedPred(isFiniteNum), jsvm.UndefVal())))

	// Install Number.prototype. The numFormatting methods borrow their
	// arguments, as numFormatting documents.
	v.Methods(np, []jsvm.MethodSpec{
		{Name: "toFixed", Length: 1, Fn: lToFixed, BorrowsArgs: true, Fast: lToFixedFast},
		{Name: "toLocaleString", Length: 0, Fn: numFormat("toLocaleString", func(v *jsvm.Vm, x float64, args []jsvm.Value) (string, error) {
			return date.LiveNumberToLocaleString(v, date.NumericNumber(x), args, "Number.prototype.toLocaleString")
		})},
		{Name: "toExponential", Length: 1, Fn: lToExponential, BorrowsArgs: true},
		{Name: "toPrecision", Length: 1, Fn: lToPrecision, BorrowsArgs: true},
		{Name: "toString", Length: 1, Fn: lNumToString, BorrowsArgs: true, Fast: lNumToStringFast},
		{Name: "valueOf", Length: 0, Fn: func(v *jsvm.Vm, this jsvm.Value, _ []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
			x, err := lthisNum(v, this, "valueOf")
			return jsvm.NumValue(x), err
		}},
	})
}

// isFiniteNum reports whether n is neither NaN nor infinite.
func isFiniteNum(n float64) bool { return !math.IsNaN(n) && !math.IsInf(n, 0) }

// numPred wraps a Number.isX predicate: a non-number argument is false.
//
//go:noinline
func numPred(p func(float64) bool) jsvm.HostFn {
	return func(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		a := jsvm.Arg(args, 0)
		return jsvm.BoolValue(a.Kind == jsvm.KindNum && p(a.Num)), nil
	}
}

// numPredFast is numPred's FastFn: the predicate reads no conversion, so it
// answers every call.
//
//go:noinline
func numPredFast(p func(float64) bool) jsvm.FastFn {
	return func(_ *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
		a := jsvm.Arg(args, 0)
		*out = jsvm.BoolValue(a.Kind == jsvm.KindNum && p(a.Num))
		return true
	}
}

// isIntegerNum is Number.isInteger's test of a number.
func isIntegerNum(n float64) bool {
	return isFiniteNum(n) && math.Trunc(n) == n
}

// isSafeIntegerNum is Number.isSafeInteger's test of a number.
func isSafeIntegerNum(n float64) bool {
	return isIntegerNum(n) && math.Abs(n) <= MaxSafeInteger
}

// coercedPred wraps a global isX predicate, which converts its argument as a
// list of one conversion with the number hint.
//
//go:noinline
func coercedPred(p func(float64) bool) jsvm.HostFn {
	return func(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		return v.WithPrimitive(jsvm.HintNumber, jsvm.Arg(args, 0), false, func(conv jsvm.Value) (jsvm.Value, error) {
			n, err := v.ToNumber(conv)
			return jsvm.BoolValue(p(n)), err
		})
	}
}

// lNumberCtor is Number(value), or new Number(value), which makes a wrapper
// object in standard JavaScript and throws otherwise, as in psychoscript.
func lNumberCtor(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// A construct call leaves this uninitialized.
	if this.Kind != jsvm.KindUninit {
		return numberOf(v, args)
	}
	if !v.Standard() {
		return jsvm.UndefVal(), v.ThrowTypeError("new Number(...) is not supported; call Number(...) without new instead.")
	}
	n, err := numberOf(v, args)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	return v.Wrap(n), nil
}

// numberOf converts Number's argument, a BigInt by value.
func numberOf(v *jsvm.Vm, args []jsvm.Value) (jsvm.Value, error) {
	// Return 0 without arguments, then convert a BigInt by value and any
	// other primitive with ToNumber.
	if len(args) == 0 {
		return jsvm.NumValue(0), nil
	}

	// A primitive other than a BigInt converts directly: WithPrimitives
	// would leave it unchanged and spend nothing, so skip its list and
	// closure.
	if a := args[0]; a.Kind != jsvm.KindObj && a.Kind != jsvm.KindBig {
		n, err := v.ToNumber(a)
		return jsvm.NumValue(n), err
	}

	// Convert an object or a BigInt through one conversion list.
	return v.WithPrimitives(numberHint, args[:1], false, func(conv []jsvm.Value) (jsvm.Value, error) {
		prim := conv[0]
		if prim.Kind == jsvm.KindBig {
			return jsvm.NumValue(BigToFloat64(v.BigOf(prim).Int())), nil
		}
		n, err := v.ToNumber(prim)
		return jsvm.NumValue(n), err
	})
}

// lNumberFast answers Number called on a number or string, writing the
// number to out as lNumberCtor would; a string parses without calling
// JavaScript or throwing. Every other call declines to lNumberCtor. Fast
// runs only from a call instruction, so new Number never reaches it.
func lNumberFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	// Convert only the kinds that need no call and cannot throw.
	switch a := jsvm.Arg(args, 0); a.Kind {
	case jsvm.KindNum:
		*out = a
	case jsvm.KindStr:
		n, err := v.ToNumber(a)
		if err != nil {
			return false
		}
		*out = jsvm.NumValue(n)
	default:
		return false
	}
	return true
}

// lParseInt is parseInt: the text and the radix are one list of
// conversions, with the string and number hints.
func lParseInt(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	// Primitives convert to themselves and spend nothing, so they parse
	// without the list, whose slice would escape through WithPrimitives.
	text, radix := jsvm.Arg(args, 0), jsvm.Arg(args, 1)
	if text.Kind != jsvm.KindObj && radix.Kind != jsvm.KindObj {
		return parseIntPrims(v, text, radix)
	}
	listed := []jsvm.Value{text, radix}
	return v.WithPrimitives(parseIntHints, listed, false, func(conv []jsvm.Value) (jsvm.Value, error) {
		return parseIntPrims(v, conv[0], conv[1])
	})
}

// parseIntPrims parses the primitive text with the primitive radix: the
// detected radix when none is given, otherwise the radix converted to an
// int32.
func parseIntPrims(v *jsvm.Vm, text, radix jsvm.Value) (jsvm.Value, error) {
	// Convert the text, then the radix when there is one.
	s, err := v.ToString(text)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	if radix.Kind == jsvm.KindUndef {
		return jsvm.NumValue(ParseInt(s, 0, false)), nil
	}
	rn, err := v.ToNumber(radix)
	if err != nil {
		return jsvm.UndefVal(), err
	}
	return jsvm.NumValue(ParseInt(s, int(int32(ToUint32(rn))), true)), nil
}

// lParseIntFast answers parseInt of a string with a missing, undefined or
// number radix, writing the number to out as parseIntPrims would; any other
// text or radix declines to lParseInt, which converts it.
func lParseIntFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	// Read the text and radix, declining anything that converts.
	text, radix := jsvm.Arg(args, 0), jsvm.Arg(args, 1)
	if text.Kind != jsvm.KindStr {
		return false
	}
	switch radix.Kind {
	case jsvm.KindUndef:
		*out = jsvm.NumValue(ParseInt(v.Text(text.Str()), 0, false))
	case jsvm.KindNum:
		*out = jsvm.NumValue(ParseInt(v.Text(text.Str()), int(int32(ToUint32(radix.Num))), true))
	default:
		return false
	}
	return true
}

// parseIntHints are parseInt's conversion hints: the text, then the radix.
var parseIntHints = []jsvm.Hint{jsvm.HintString, jsvm.HintNumber}

// lParseFloat is parseFloat: its text is a list of one conversion.
func lParseFloat(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
	return v.WithPrimitive(jsvm.HintString, jsvm.Arg(args, 0), false, func(conv jsvm.Value) (jsvm.Value, error) {
		s, err := v.ToString(conv)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		return jsvm.NumValue(ParseFloat(s)), nil
	})
}

// lParseFloatFast answers parseFloat of a string, writing the number to out
// as lParseFloat would; any other argument declines to lParseFloat, which
// converts it.
func lParseFloatFast(v *jsvm.Vm, _ jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	text := jsvm.Arg(args, 0)
	if text.Kind != jsvm.KindStr {
		return false
	}
	*out = jsvm.NumValue(ParseFloat(v.Text(text.Str())))
	return true
}

// lthisNum returns the receiver of a Number.prototype method, which must be
// a number.
func lthisNum(v *jsvm.Vm, this jsvm.Value, name string) (float64, error) {
	if this = v.Unwrap(this); this.Kind == jsvm.KindNum {
		return this.Num, nil
	}
	return 0, v.ThrowTypeError(fmt.Sprintf("Number.prototype.%s requires that 'this' be a Number.", name))
}

// numFormat wraps a Number.prototype formatter that returns text.
//
//go:noinline
func numFormat(name string, body func(v *jsvm.Vm, x float64, args []jsvm.Value) (string, error)) jsvm.HostFn {
	return func(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		// Require a Number receiver, then format it with body.
		x, err := lthisNum(v, this, name)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		s, err := body(v, x, args)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		return v.StrVal(s), nil
	}
}

// stringHint is the hint of a list of string conversions.
var stringHint = []jsvm.Hint{jsvm.HintString}

// numFormatting is psychoscript's formatting: a numFormat whose one argument,
// after the receiver's check, is a list of conversions with the number hint.
// body reads only that argument, and WithPrimitives copies an object one
// before converting it, so the returned function may borrow its arguments.
//
//go:noinline
func numFormatting(name string, body func(v *jsvm.Vm, x float64, args []jsvm.Value) (string, error)) jsvm.HostFn {
	return func(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, _ jsvm.Id) (jsvm.Value, error) {
		// Require a Number receiver, then format it with body on the
		// converted argument.
		x, err := lthisNum(v, this, name)
		if err != nil {
			return jsvm.UndefVal(), err
		}
		// A primitive argument needs no conversion, so WithPrimitives would
		// call body on it unchanged and spend nothing; skip its list and
		// closure. Every format body writes only ASCII (digits, letters,
		// sign, point, exponent, NaN, Infinity), so the result records its
		// length now and a later length read does not scan it.
		if jsvm.Arg(args, 0).Kind != jsvm.KindObj {
			s, err := body(v, x, args)
			if err != nil {
				return jsvm.UndefVal(), err
			}
			return v.ASCIIStringVal(s), nil
		}
		return v.WithPrimitives(numberHint, []jsvm.Value{jsvm.Arg(args, 0)}, false, func(conv []jsvm.Value) (jsvm.Value, error) {
			s, err := body(v, x, conv)
			if err != nil {
				return jsvm.UndefVal(), err
			}
			return v.ASCIIStringVal(s), nil
		})
	}
}

var lToFixed = numFormatting("toFixed", func(v *jsvm.Vm, x float64, args []jsvm.Value) (string, error) {
	// Check the digit bounds, then format, keeping the sign of a value that
	// rounds to zero: (-0.0001).toFixed(2) is "-0.00".
	n, err := v.ToNumber(jsvm.Arg(args, 0))
	if err != nil {
		return "", err
	}
	d := ToInteger(n)
	if d < MinFixedDigits || d > MaxFixedDigits {
		return "", v.ThrowRangeError("toFixed() argument must be between 0 and 100")
	}
	return fixedText(x, int(d)), nil
})

// fixedText formats x with d fraction digits as toFixed does, keeping the
// sign of a value that rounds to zero. d lies in [MinFixedDigits,
// MaxFixedDigits].
func fixedText(x float64, d int) string {
	// A non-finite or very large value prints as toString would.
	if !isFiniteNum(x) || math.Abs(x) >= FixedExpThreshold {
		return NumToString(x)
	}
	if x < 0 {
		return "-" + NumToFixed(-x, d)
	}
	return NumToFixed(math.Abs(x), d)
}

// lToFixedFast answers toFixed on a primitive number with a missing,
// undefined or in range number of digits, writing the text to out as
// lToFixed would; any other receiver or argument declines to lToFixed,
// which converts or throws.
func lToFixedFast(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	// Read the receiver and digit count, declining anything that converts or throws.
	if this.Kind != jsvm.KindNum {
		return false
	}
	d := 0.0
	if a := jsvm.Arg(args, 0); a.Kind != jsvm.KindUndef {
		if a.Kind != jsvm.KindNum {
			return false
		}
		d = ToInteger(a.Num)
		if d < MinFixedDigits || d > MaxFixedDigits {
			return false
		}
	}
	*out = v.ASCIIStringVal(fixedText(this.Num, int(d)))
	return true
}

// lNumToStringConv is Number.prototype.toString for a radix argument that
// is an object and so converts through its methods first.
var lNumToStringConv = numFormatting("toString", func(v *jsvm.Vm, x float64, args []jsvm.Value) (string, error) {
	radix, err := numRadix(v, args)
	if err != nil {
		return "", err
	}
	return ToRadix(x, radix), nil
})

// lNumToString is Number.prototype.toString. A primitive radix needs no
// conversion, so the digits are laid out in a stack buffer that the string
// table copies into its text block, and the call allocates nothing of its
// own; numFormatting's ASCII reasoning holds for every radix.
func lNumToString(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, id jsvm.Id) (jsvm.Value, error) {
	// An object radix takes the converting path.
	if jsvm.Arg(args, 0).Kind == jsvm.KindObj {
		return lNumToStringConv(v, this, args, id)
	}

	// Check the receiver and radix in numFormatting's order.
	x, err := lthisNum(v, this, "toString")
	if err != nil {
		return jsvm.UndefVal(), err
	}
	radix, err := numRadix(v, args)
	if err != nil {
		return jsvm.UndefVal(), err
	}

	// Format into the stack buffer.
	if radix == DefaultRadix {
		return v.NumberStringVal(x), nil
	}
	var buf [80]byte
	return v.ASCIIBytesVal(numfmt.AppendRadix(buf[:0], x, uint32(radix))), nil
}

// lNumToStringFast answers Number.prototype.toString on a primitive number
// with a missing, undefined or in range number radix, writing the text to
// out as lNumToString would; a wrapper receiver, another radix kind or one
// outside [2, 36] declines and runs lNumToString, which converts or throws.
func lNumToStringFast(v *jsvm.Vm, this jsvm.Value, args []jsvm.Value, out *jsvm.Value) bool {
	// Read the receiver and radix, declining anything that converts or throws.
	if this.Kind != jsvm.KindNum {
		return false
	}
	radix := float64(DefaultRadix)
	if a := jsvm.Arg(args, 0); a.Kind != jsvm.KindUndef {
		if a.Kind != jsvm.KindNum {
			return false
		}
		radix = ToInteger(a.Num)
		if radix < MinRadix || radix > MaxRadix {
			return false
		}
	}

	// Format as lNumToString does.
	if radix == DefaultRadix {
		*out = v.NumberStringVal(this.Num)
		return true
	}
	var buf [80]byte
	*out = v.ASCIIBytesVal(numfmt.AppendRadix(buf[:0], this.Num, uint32(radix)))
	return true
}

// numRadix reads toString's radix argument, defaulting to 10, and throws a
// RangeError when it lies outside [2, 36].
func numRadix(v *jsvm.Vm, args []jsvm.Value) (int, error) {
	// Default the radix to 10, then convert and check a given one.
	radix := float64(DefaultRadix)
	if a := jsvm.Arg(args, 0); a.Kind != jsvm.KindUndef {
		n, err := v.ToNumber(a)
		if err != nil {
			return 0, err
		}
		radix = ToInteger(n)
	}
	if radix < MinRadix || radix > MaxRadix {
		return 0, v.ThrowRangeError("toString() radix argument must be between 2 and 36")
	}
	return int(radix), nil
}

var lToExponential = numFormatting("toExponential", func(v *jsvm.Vm, x float64, args []jsvm.Value) (string, error) {
	// Read the optional digit count before checking for non-finite values.
	hasDigits := false
	digits := 0.0
	if a := jsvm.Arg(args, 0); a.Kind != jsvm.KindUndef {
		n, err := v.ToNumber(a)
		if err != nil {
			return "", err
		}
		digits = ToInteger(n)
		hasDigits = true
	}
	if !isFiniteNum(x) {
		return NumToString(x), nil
	}
	if hasDigits && (digits < MinFixedDigits || digits > MaxFixedDigits) {
		return "", v.ThrowRangeError("toExponential() argument must be between 0 and 100")
	}
	return ToExponential(x, int(digits), hasDigits), nil
})

var lToPrecision = numFormatting("toPrecision", func(v *jsvm.Vm, x float64, args []jsvm.Value) (string, error) {
	// An undefined precision formats like toString.
	a := jsvm.Arg(args, 0)
	if a.Kind == jsvm.KindUndef {
		return NumToString(x), nil
	}
	n, err := v.ToNumber(a)
	if err != nil {
		return "", err
	}
	p := ToInteger(n)
	if !isFiniteNum(x) {
		return NumToString(x), nil
	}
	if p < MinPrecisionDigits || p > MaxPrecisionDigits {
		return "", v.ThrowRangeError("toPrecision() argument must be between 1 and 100")
	}
	return ToPrecision(x, int(p)), nil
})
