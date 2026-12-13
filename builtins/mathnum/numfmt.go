package builtins

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Numeric formatting and IEEE 754 constants.
const (
	// MaxSafeInteger is 2^53 - 1, the largest integer that Number represents
	// exactly and uniquely.
	MaxSafeInteger = 9007199254740991.0
	// MinSafeInteger is -(2^53 - 1), the smallest such integer.
	MinSafeInteger = -9007199254740991.0
	// MinPositiveFloat64 is the smallest positive double.
	MinPositiveFloat64 = math.SmallestNonzeroFloat64
	// MaxFloat64 is the largest finite double.
	MaxFloat64 = math.MaxFloat64
	// Float64Epsilon is 2^-52, the gap between 1 and the next double.
	Float64Epsilon = 2.220446049250313e-16

	// MinRadix is the smallest radix that toString accepts.
	MinRadix = 2
	// MaxRadix is the largest radix that toString accepts.
	MaxRadix = 36
	// DefaultRadix is the radix that toString uses when none is given.
	DefaultRadix = 10
	// MinFixedDigits is the smallest digit count that toFixed accepts.
	MinFixedDigits = 0
	// MaxFixedDigits is the largest digit count that toFixed accepts.
	MaxFixedDigits = 100
	// MinPrecisionDigits is the smallest digit count that toPrecision accepts.
	MinPrecisionDigits = 1
	// MaxPrecisionDigits is the largest digit count that toPrecision accepts.
	MaxPrecisionDigits = 100
	// FixedExpThreshold is the magnitude from which toFixed formats a number as if
	// by ToString.
	FixedExpThreshold = 1e21

	f64SignMask     = 1 << 63
	f64ExpShift     = 52
	f64ExpMask      = 0x7FF
	f64FracMask     = (1 << 52) - 1
	f64ExpBias      = 1023
	f16ExpBias      = 15
	f16MaxNormalExp = 30
	f16SubnormalMin = -24
	f16FracBits     = 10
	f16FracShift    = f64ExpShift - f16FracBits // 42
	f16QuietNaN     = 0x7E00
	uint32Modulus   = 4294967296.0
	radixDigits     = "0123456789abcdefghijklmnopqrstuvwxyz"
)

// ToInteger converts a float64 to an integral number per ECMA-262 ToIntegerOrInfinity.
func ToInteger(n float64) float64 {
	if math.IsNaN(n) || n == 0 {
		return 0
	}
	if math.IsInf(n, 0) {
		return n
	}
	return math.Trunc(n)
}

// ToUint32 converts a float64 to a uint32 per ECMA-262 ToUint32.
func ToUint32(n float64) uint32 {
	// Truncate and reduce modulo 2^32, returning 0 for non-finite values.
	if math.IsNaN(n) || n == 0 || math.IsInf(n, 0) {
		return 0
	}
	intVal := math.Trunc(n)
	rem := math.Mod(intVal, uint32Modulus)
	if rem < 0 {
		rem += uint32Modulus
	}
	return uint32(rem)
}

// BigToFloat64 converts a big integer to float64, returning ±Inf on overflow.
func BigToFloat64(b *big.Int) float64 {
	if b == nil {
		return 0
	}
	f, _ := new(big.Float).SetInt(b).Float64()
	return f
}

// NumToString formats a float64 according to ECMA-262 Number::toString(x, 10).
func NumToString(x float64) string {
	// Handle special IEEE 754 values first.
	if math.IsNaN(x) {
		return "NaN"
	}
	if x == 0 {
		return "0"
	}
	if math.IsInf(x, 1) {
		return "Infinity"
	}
	if math.IsInf(x, -1) {
		return "-Infinity"
	}
	if x < 0 {
		return "-" + NumToString(-x)
	}

	// Use Go's shortest decimal representation, then adjust exponent formatting to JS rules.
	s := strconv.FormatFloat(x, 'e', -1, 64)
	eIdx := strings.IndexByte(s, 'e')
	mant := s[:eIdx]
	exp, _ := strconv.Atoi(s[eIdx+1:])
	digits := strings.ReplaceAll(mant, ".", "")

	// Trim trailing zeros that may appear if mantissa had decimals.
	digits = strings.TrimRight(digits, "0")
	if digits == "" {
		digits = "0"
	}
	k := len(digits)
	n := exp + 1

	// Format in fixed notation for 1e-6 <= x < 1e21 per ECMA-262.
	if k <= n && n <= 21 {
		return digits + strings.Repeat("0", n-k)
	}
	if 0 < n && n <= 21 {
		return digits[:n] + "." + digits[n:]
	}
	if -6 < n && n <= 0 {
		return "0." + strings.Repeat("0", -n) + digits
	}

	// Scientific notation without leading zero in exponent.
	expSign := "+"
	expAbs := n - 1
	if expAbs < 0 {
		expSign = "-"
		expAbs = -expAbs
	}
	if k == 1 {
		return fmt.Sprintf("%se%s%d", digits, expSign, expAbs)
	}
	return fmt.Sprintf("%s.%se%s%d", digits[:1], digits[1:], expSign, expAbs)
}

// NumToFixed formats a non-negative finite float64 with exactly digits decimal places.
func NumToFixed(x float64, digits int) string {
	// Format non-finite values by name; otherwise emit fixed decimal digits.
	if math.IsNaN(x) {
		return "NaN"
	}
	if math.IsInf(x, 1) {
		return "Infinity"
	}
	if math.IsInf(x, -1) {
		return "-Infinity"
	}
	return strconv.FormatFloat(x, 'f', digits, 64)
}

// ToRadix formats x in the given radix (2..36) per ECMA-262 Number.prototype.toString.
func ToRadix(x float64, radix int) string {
	// Handle non-finite and zero values before base conversion.
	if math.IsNaN(x) {
		return "NaN"
	}
	if x == 0 {
		return "0"
	}
	if math.IsInf(x, 1) {
		return "Infinity"
	}
	if math.IsInf(x, -1) {
		return "-Infinity"
	}
	if radix == DefaultRadix {
		return NumToString(x)
	}
	neg := x < 0
	if neg {
		x = -x
	}

	// Split into exact integer and fractional parts via big.Rat for accurate radix digits.
	intPart, fracPart := math.Modf(x)
	intBig, _ := new(big.Float).SetPrec(1024).SetFloat64(intPart).Int(nil)
	var out strings.Builder
	if neg {
		out.WriteByte('-')
	}
	out.WriteString(intBig.Text(radix))
	if fracPart > 0 {
		out.WriteByte('.')
		// Convert fractional part up to float64 precision bound.
		const maxFracDigits = 54
		rem := fracPart
		r := float64(radix)
		for i := 0; i < maxFracDigits && rem > 0; i++ {
			rem *= r
			d := int(math.Floor(rem))
			if d >= radix {
				d = radix - 1
			}
			out.WriteByte(radixDigits[d])
			rem -= float64(d)
		}
	}
	return out.String()
}

// ToExponential formats a finite float64 in exponential notation per ECMA-262.
func ToExponential(x float64, digits int, hasDigits bool) string {
	// Normalize -0.0 to +0.0 per ECMA-262 Number.prototype.toExponential.
	if x == 0 {
		x = 0
	}
	neg := math.Signbit(x)
	if neg {
		x = -x
	}

	// Format with the requested digits, and split the mantissa from the exponent.
	prec := -1
	if hasDigits {
		prec = digits
	}
	s := strconv.FormatFloat(x, 'e', prec, 64)
	eIdx := strings.IndexByte(s, 'e')
	mant := s[:eIdx]
	exp, _ := strconv.Atoi(s[eIdx+1:])

	// Write the exponent with an explicit sign, then the sign of a negative value.
	sign := ""
	if neg {
		sign = "-"
	}
	expSign := "+"
	if exp < 0 {
		expSign = "-"
		exp = -exp
	}
	return fmt.Sprintf("%s%se%s%d", sign, mant, expSign, exp)
}

// ToPrecision formats a finite float64 with p significant digits per ECMA-262.
func ToPrecision(x float64, p int) string {
	// Normalize -0.0 to +0.0 per ECMA-262 Number.prototype.toPrecision.
	if x == 0 {
		if p == 1 {
			return "0"
		}
		return "0." + strings.Repeat("0", p-1)
	}
	neg := math.Signbit(x)
	if neg {
		x = -x
	}

	// Format in scientific notation with p-1 fractional digits to get exact rounded digits.
	s := strconv.FormatFloat(x, 'e', p-1, 64)
	eIdx := strings.IndexByte(s, 'e')
	mant := s[:eIdx]
	exp, _ := strconv.Atoi(s[eIdx+1:])
	digits := strings.ReplaceAll(mant, ".", "")
	sign := ""
	if neg {
		sign = "-"
	}

	// Use exponential notation when exponent < -6 or exponent >= p.
	if exp < -6 || exp >= p {
		expSign := "+"
		expAbs := exp
		if expAbs < 0 {
			expSign = "-"
			expAbs = -expAbs
		}
		if p == 1 {
			return fmt.Sprintf("%s%se%s%d", sign, digits, expSign, expAbs)
		}
		return fmt.Sprintf("%s%s.%se%s%d", sign, digits[:1], digits[1:], expSign, expAbs)
	}

	// Fixed notation for -6 <= exp < p.
	if exp == p-1 {
		return sign + digits
	}
	if exp >= 0 {
		return sign + digits[:exp+1] + "." + digits[exp+1:]
	}
	return sign + "0." + strings.Repeat("0", -exp-1) + digits
}

// F16Round rounds x to the nearest IEEE 754 binary16 (half-precision) float,
// using round-to-nearest-ties-to-even, and returns the value as float64.
func F16Round(x float64) float64 {
	// Preserve NaN, ±Infinity, and ±0.0 directly.
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
		return x
	}
	bits := math.Float64bits(x)
	sign := bits & f64SignMask
	exp := int((bits>>f64ExpShift)&f64ExpMask) - f64ExpBias
	frac := bits & f64FracMask

	// Overflow to ±Infinity when exponent exceeds binary16 max normal exponent (15).
	if exp > f16MaxNormalExp-f16ExpBias {
		if sign != 0 {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}

	// Underflow below half of smallest binary16 subnormal (2^-25) rounds to ±0.0.
	if exp < f16SubnormalMin-1 {
		if sign != 0 {
			return math.Copysign(0, -1)
		}
		return 0
	}

	// Subnormal binary16 range: -25 <= exp <= -15.
	if exp < -f16ExpBias+1 {
		// Implicit leading 1 bit plus fraction bits, shifted into subnormal position.
		sig := (uint64(1) << f64ExpShift) | frac
		shift := uint(-f16ExpBias+1-exp) + f16FracShift
		mant := sig >> shift
		remMask := (uint64(1) << shift) - 1
		rem := sig & remMask
		half := uint64(1) << (shift - 1)
		if rem > half || (rem == half && (mant&1) != 0) {
			mant++
		}
		if mant == 0 {
			if sign != 0 {
				return math.Copysign(0, -1)
			}
			return 0
		}
		val := math.Ldexp(float64(mant), f16SubnormalMin)
		if sign != 0 {
			return -val
		}
		return val
	}

	// Normal binary16 range: -14 <= exp <= 15.
	mant := frac >> f16FracShift
	remMask := (uint64(1) << f16FracShift) - 1
	rem := frac & remMask
	half := uint64(1) << (f16FracShift - 1)
	if rem > half || (rem == half && (mant&1) != 0) {
		mant++
		if mant == (1 << f16FracBits) {
			mant = 0
			exp++
			if exp > f16MaxNormalExp-f16ExpBias {
				if sign != 0 {
					return math.Inf(-1)
				}
				return math.Inf(1)
			}
		}
	}
	outBits := sign | (uint64(exp+f64ExpBias) << f64ExpShift) | (mant << f16FracShift)
	return math.Float64frombits(outBits)
}

// SumPrecise computes the exact rounded sum of values per TC39 Math.sumPrecise,
// using Shewchuk's adaptive floating-point expansion.
func SumPrecise(values []float64) float64 {
	// Empty input returns -0.0 per TC39 Math.sumPrecise.
	if len(values) == 0 {
		return math.Copysign(0, -1)
	}
	hasPosInf := false
	hasNegInf := false
	hasNaN := false
	allNegZero := true
	var partials []float64

	// Accumulate non-zero finite values into an exact non-overlapping expansion.
	for _, x := range values {
		if math.IsNaN(x) {
			hasNaN = true
			continue
		}
		if math.IsInf(x, 1) {
			hasPosInf = true
			continue
		}
		if math.IsInf(x, -1) {
			hasNegInf = true
			continue
		}
		if x == 0 {
			if !math.Signbit(x) {
				allNegZero = false
			}
			continue
		}
		allNegZero = false
		partials = growExpansion(partials, x)
	}

	// Give NaN for NaN or opposite infinities, and the infinity for one of a
	// single sign, then sum the expansion, with a signed zero when it is empty.
	if hasNaN || (hasPosInf && hasNegInf) {
		return math.NaN()
	}
	if hasPosInf {
		return math.Inf(1)
	}
	if hasNegInf {
		return math.Inf(-1)
	}
	if len(partials) == 0 {
		if allNegZero {
			return math.Copysign(0, -1)
		}
		return 0
	}
	return sumExpansion(partials)
}

func growExpansion(partials []float64, x float64) []float64 {
	// Fold x into each partial with an error-free two-sum, keeping the non-zero
	// error terms in order, then append the remaining sum.
	i := 0
	for _, y := range partials {
		if math.Abs(x) < math.Abs(y) {
			x, y = y, x
		}
		hi := x + y
		lo := y - (hi - x)
		if lo != 0 {
			partials[i] = lo
			i++
		}
		x = hi
	}
	partials = partials[:i]
	if x != 0 {
		partials = append(partials, x)
	}
	return partials
}

func sumExpansion(partials []float64) float64 {
	// Sum from largest to smallest and apply exact half-way rounding check.
	n := len(partials)
	hi := partials[n-1]
	if n == 1 {
		return hi
	}
	lo := partials[n-2]
	if n >= 3 {
		// Propagate sign of remaining tail into lo for exact tie breaking.
		tail := partials[n-3]
		if tail != 0 {
			if (hi+lo)-hi == lo {
				lo += tail
			} else if (tail > 0 && lo > 0) || (tail < 0 && lo < 0) {
				lo = math.Nextafter(lo, math.Copysign(math.Inf(1), tail))
			}
		}
	}
	return hi + lo
}

// JSPow computes x**y following ECMA-262 Math.pow edge cases.
func JSPow(x, y float64) float64 {
	// Return the ECMAScript results that differ from math.Pow: NaN for a NaN
	// exponent or base, 1 for a zero exponent, and NaN for a base of magnitude one
	// with an infinite exponent.
	if math.IsNaN(y) {
		return math.NaN()
	}
	if y == 0 {
		return 1
	}
	if math.IsNaN(x) {
		return math.NaN()
	}
	if math.Abs(x) == 1 && math.IsInf(y, 0) {
		return math.NaN()
	}
	return math.Pow(x, y)
}

// ParseInt implements ECMA-262 Number.parseInt(string, radix).
func ParseInt(s string, radix int, hasRadix bool) float64 {
	// Trim leading JS whitespace.
	s = strings.TrimLeftFunc(s, IsJSWhitespace)
	if s == "" {
		return math.NaN()
	}
	sign := 1.0
	switch s[0] {
	case '-':
		sign = -1.0
		s = s[1:]
	case '+':
		s = s[1:]
	}
	stripPrefix := true
	r := radix
	if !hasRadix || r == 0 {
		r = DefaultRadix
	} else {
		if r < MinRadix || r > MaxRadix {
			return math.NaN()
		}
		if r != 16 {
			stripPrefix = false
		}
	}
	if stripPrefix && len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s = s[2:]
		r = 16
	}

	// Parse maximal prefix of valid digits in radix r.
	acc := 0.0
	count := 0
	for i := 0; i < len(s); i++ {
		d := digitValue(s[i])
		if d < 0 || d >= r {
			break
		}
		acc = acc*float64(r) + float64(d)
		count++
	}
	if count == 0 {
		return math.NaN()
	}
	return sign * acc
}

func digitValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 10
	default:
		return -1
	}
}

// ParseFloat implements ECMA-262 Number.parseFloat(string).
func ParseFloat(s string) float64 {
	// Trim leading JS whitespace and check signed Infinity prefixes.
	s = strings.TrimLeftFunc(s, IsJSWhitespace)
	if s == "" {
		return math.NaN()
	}
	if strings.HasPrefix(s, "Infinity") || strings.HasPrefix(s, "+Infinity") {
		return math.Inf(1)
	}
	if strings.HasPrefix(s, "-Infinity") {
		return math.Inf(-1)
	}

	// Scan maximal valid decimal literal prefix.
	end := scanFloatPrefix(s)
	if end == 0 {
		return math.NaN()
	}
	v, err := strconv.ParseFloat(s[:end], 64)
	if err != nil {
		if numErr, ok := err.(*strconv.NumError); ok && numErr.Err == strconv.ErrRange {
			return v
		}
		return math.NaN()
	}
	return v
}

func scanFloatPrefix(s string) int {
	// Skip an optional sign, then count the integer digits.
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}

	// Read the fraction digits, and require at least one digit overall.
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
			digits++
		}
	}
	if digits == 0 {
		return 0
	}

	// Take the exponent into the match only when it has digits.
	validEnd := i
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		expDigits := 0
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
			expDigits++
		}
		if expDigits > 0 {
			validEnd = j
		}
	}
	return validEnd
}
