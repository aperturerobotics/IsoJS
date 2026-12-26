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
	// Fast paths for 0, 1, 2, 3 arguments and single-pass scaled FMA sum for 4+.
	// Infinity takes precedence over NaN per ECMA-262 Math.hypot.
	switch len(xs) {
	case 0:
		return 0
	case 1:
		x := xs[0]
		if math.IsInf(x, 0) {
			return math.Inf(1)
		}
		return math.Abs(x)
	case 2:
		return math.Hypot(xs[0], xs[1])
	case 3:
		x0, x1, x2 := xs[0], xs[1], xs[2]
		if math.IsInf(x0, 0) || math.IsInf(x1, 0) || math.IsInf(x2, 0) {
			return math.Inf(1)
		}
		if math.IsNaN(x0) || math.IsNaN(x1) || math.IsNaN(x2) {
			return math.NaN()
		}
		x, y, z := math.Abs(x0), math.Abs(x1), math.Abs(x2)
		a := max(x, y, z)
		if a == 0 {
			return 0
		}
		x, y, z = x/a, y/a, z/a
		return a * math.Sqrt(x*x+y*y+z*z)
	default:
		maxVal, sum := 0.0, 0.0
		hasNaN := false
		for _, x := range xs {
			if math.IsInf(x, 0) {
				return math.Inf(1)
			}
			if x != x {
				hasNaN = true
				continue
			}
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
		if hasNaN {
			return math.NaN()
		}
		if maxVal == 0 {
			return 0
		}
		return math.Sqrt(sum) * maxVal
	}
}
