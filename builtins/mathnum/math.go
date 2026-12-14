package builtins

import (
	"math"
)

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

// SumPreciseForOf implements ForOfHandler for Math.sumPrecise.
type SumPreciseForOf struct{}
