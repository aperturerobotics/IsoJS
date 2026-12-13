package strbuiltin

import (
	"math"
	"math/big"
	"strconv"

	"github.com/aperturerobotics/isojs/builtins/numfmt"
	"github.com/aperturerobotics/isojs/value"
)

// ECMAScript numeric limits and formatting ranges.
const (
	// maxSafeInteger is Number.MAX_SAFE_INTEGER, 2^53 - 1.
	maxSafeInteger = 9_007_199_254_740_991.0
	// minNumberValue is Number.MIN_VALUE, the smallest positive subnormal.
	minNumberValue = math.SmallestNonzeroFloat64
	// numberEpsilon is Number.EPSILON, 2^-52.
	numberEpsilon = 2.220446049250313e-16

	minRadix     = 2
	maxRadix     = 36
	decimalRadix = 10
	hexRadix     = 16

	// maxFractionDigits bounds the argument of toFixed and toExponential.
	maxFractionDigits = 100
	// minPrecision and maxPrecision bound the argument of toPrecision.
	minPrecision = 1
	maxPrecision = 100
	// fixedNotationLimit is the magnitude from which toFixed falls back to ToString.
	fixedNotationLimit = 1e21

	// exactIntDigits is the longest digit string a float64 accumulates without rounding in any radix.
	exactIntDigits = 10
)

// toInteger implements ToIntegerOrInfinity: NaN becomes 0 and other values truncate toward zero.
func toInteger(n float64) float64 {
	return value.ToInteger(n)
}

// toUint32 implements ECMAScript ToUint32.
func toUint32(n float64) uint32 {
	return value.ToUint32(n)
}

// numToFixed formats the non-negative finite x with exactly digits fraction digits, rounding the exact binary value
// half up as Number.prototype.toFixed specifies.
func numToFixed(x float64, digits int) string {
	return value.NumToFixed(x, digits)
}

// jsPow computes x ** y with the ECMAScript edge cases Go's math.Pow treats differently.
func jsPow(x, y float64) float64 {
	switch {
	case math.IsNaN(y):
		return math.NaN()
	case y == 0:
		return 1
	case math.IsNaN(x):
		return math.NaN()
	case math.Abs(x) == 1 && math.IsInf(y, 0):
		return math.NaN()
	}
	return math.Pow(x, y)
}

// parseIntString implements the text scan of parseInt. radix 0 selects 10, or 16 with a 0x prefix.
func parseIntString(s string, radix int) float64 {
	// Skip leading whitespace and read an optional sign.
	s = trimJS(s, true, false)
	negative := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		negative = s[0] == '-'
		s = s[1:]
	}

	// Choose the radix; 0 selects 10, and only radix 16 or an unspecified radix
	// allows a 0x prefix.
	stripPrefix := true
	switch {
	case radix == 0:
		radix = decimalRadix
	case radix < minRadix || radix > maxRadix:
		return math.NaN()
	case radix != hexRadix:
		stripPrefix = false
	}

	// Strip a 0x prefix, which selects radix 16.
	if stripPrefix && len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s = s[2:]
		radix = hexRadix
	}

	// Find the end of the longest prefix of valid digits.
	end := 0
	for end < len(s) {
		d := digitValue(s[end])
		if d < 0 || d >= radix {
			break
		}
		end++
	}

	// Fail when there are no digits; otherwise convert them and apply the sign.
	if end == 0 {
		return math.NaN()
	}
	n := digitsValue(s[:end], radix)
	if negative {
		return -n
	}
	return n
}

// digitsValue returns the number nearest the unsigned integer digits in radix.
func digitsValue(digits string, radix int) float64 {
	if len(digits) <= exactIntDigits {
		n := 0.0
		for i := 0; i < len(digits); i++ {
			n = n*float64(radix) + float64(digitValue(digits[i]))
		}
		return n
	}
	if radix == decimalRadix {
		f, _ := strconv.ParseFloat(digits, 64)
		return f
	}
	b, _ := new(big.Int).SetString(digits, radix)
	return bigToFloat(b)
}

// parseFloatString implements parseFloat: the longest StrDecimalLiteral prefix after leading whitespace.
func parseFloatString(s string) float64 {
	return value.ParseFloatPrefix(s)
}

// toExponential delegates Number.prototype.toExponential formatting to isojs/builtins/numfmt.
func toExponential(x float64, fraction int) string {
	return numfmt.ToExponential(x, fraction)
}

// toPrecision delegates Number.prototype.toPrecision formatting to isojs/builtins/numfmt.
func toPrecision(x float64, p int) string {
	return numfmt.ToPrecision(x, p)
}

// toRadix delegates non-decimal Number.prototype.toString formatting to isojs/builtins/numfmt.
func toRadix(x float64, radix uint32) string {
	return numfmt.ToRadix(x, radix)
}

// f16Round delegates Math.f16round to isojs/builtins/numfmt.
func f16Round(x float64) float64 {
	return numfmt.F16Round(x)
}

// Exact superaccumulator constants for SumPrecise (small xsum).
const (
	xmBits      int64 = 52
	xeMask      int64 = (1 << 11) - 1
	xmMask      int64 = (1 << xmBits) - 1
	xeBias      int64 = (1 << 10) - 1
	xSign       int64 = math.MinInt64
	xLowExpBits int64 = 5
	xLowExpMask int64 = (1 << xLowExpBits) - 1
	xSChunks    int   = (1 << (11 - xLowExpBits)) + 3
	xLowMBits   int64 = 1 << xLowExpBits
	xLowMMask   int64 = (int64(1) << xLowMBits) - 1
	xCarryTerms int64 = (1 << (63 - xmBits)) - 1
)

type xsum struct {
	chunk              [xSChunks]int64
	addsUntilPropagate int64
	inf                int64
	nan                int64
	count              int
	hasPos             bool
}

func newXsum() xsum {
	return xsum{addsUntilPropagate: xCarryTerms}
}

func (x *xsum) addInfNaN(ivalue int64) {
	// Track infinities (opposite signs produce NaN) and NaN payload dominance.
	mantissa := ivalue & xmMask
	if mantissa == 0 {
		if x.inf == 0 {
			x.inf = ivalue
		} else if x.inf != ivalue {
			x.inf = int64(math.Float64bits(math.NaN()))
		}
	} else if (x.nan & xmMask) <= mantissa {
		x.nan = ivalue & ^xSign
	}
}

func (x *xsum) carryPropagate() int {
	// Find highest non-zero chunk and propagate carries upward.
	u := xSChunks - 1
	for u >= 0 && x.chunk[u] == 0 {
		if u == 0 {
			x.addsUntilPropagate = xCarryTerms - 1
			return 0
		}
		u--
	}
	i := 0
	uix := -1
	for {
		var cv int64
		for {
			cv = x.chunk[i]
			if cv != 0 {
				break
			}
			i++
			if i > u {
				break
			}
		}
		if i > u {
			break
		}
		chigh := cv >> xLowMBits
		if chigh == 0 {
			uix = i
			i++
			if i > u {
				break
			}
			continue
		}
		if u == i {
			if chigh == -1 {
				uix = i
				break
			}
			u = i + 1
		}
		clow := cv & xLowMMask
		if clow != 0 {
			uix = i
		}
		x.chunk[i] = clow
		if i+1 >= xSChunks {
			x.addInfNaN((xeMask << xmBits) | xmMask)
			u = i
		} else {
			x.chunk[i+1] += chigh
		}
		i++
		if i > u {
			break
		}
	}

	// Normalize negative sign-extension chunks at the top of the accumulator.
	if uix < 0 {
		x.addsUntilPropagate = xCarryTerms - 1
		return 0
	}
	for x.chunk[uix] == -1 && uix > 0 {
		x.chunk[uix-1] += -(int64(1) << xLowMBits)
		x.chunk[uix] = 0
		uix--
	}
	x.addsUntilPropagate = xCarryTerms - 1
	return uix
}

func (x *xsum) add(value float64) {
	// Split IEEE-754 double into chunk index and low/high mantissa parts.
	x.count++
	x.hasPos = x.hasPos || !math.Signbit(value)
	if x.addsUntilPropagate == 0 {
		x.carryPropagate()
	}

	// Decompose the double into exponent and mantissa; zeros only count the add,
	// infinities and NaN are tracked apart, and subnormals use the lowest
	// exponent.
	ivalue := int64(math.Float64bits(value))
	exp := (ivalue >> xmBits) & xeMask
	mantissa := ivalue & xmMask
	high := int(exp >> xLowExpBits)
	low := exp & xLowExpMask
	if exp == 0 {
		if mantissa == 0 {
			x.addsUntilPropagate--
			return
		}
		low = 1
	} else if exp == xeMask {
		x.addInfNaN(ivalue)
		x.addsUntilPropagate--
		return
	} else {
		mantissa |= 1 << xmBits
	}

	// Split the mantissa across two adjacent chunks and add it to them, or
	// subtract it for a negative value.
	lo := int64(uint64(mantissa)<<uint(low)) & xLowMMask
	hi := mantissa >> uint(xLowMBits-low)
	if ivalue < 0 {
		x.chunk[high] -= lo
		x.chunk[high+1] -= hi
	} else {
		x.chunk[high] += lo
		x.chunk[high+1] += hi
	}
	x.addsUntilPropagate--
}

func (x *xsum) compute() float64 {
	// Return special values (NaN, Infinity, empty sum) before rounding the accumulator.
	if x.nan != 0 {
		return math.Float64frombits(uint64(x.nan))
	}
	if x.inf != 0 {
		return math.Float64frombits(uint64(x.inf))
	}
	if x.count == 0 {
		return math.Copysign(0, -1)
	}
	i := x.carryPropagate()
	c := x.chunk
	ivalue := c[i]
	if i <= 1 {
		if ivalue == 0 {
			if x.hasPos {
				return 0
			}
			return math.Copysign(0, -1)
		}
		if i == 0 {
			intv := ivalue
			if intv < 0 {
				intv = -intv
			}
			intv >>= 1
			if ivalue < 0 {
				intv |= xSign
			}
			return math.Float64frombits(uint64(intv))
		}
		intv := ivalue*(int64(1)<<(xLowMBits-1)) + (c[0] >> 1)
		if intv < 0 {
			if intv > -(int64(1) << xmBits) {
				return math.Float64frombits(uint64((-intv) | xSign))
			}
		} else if uint64(intv) < (uint64(1) << xmBits) {
			return math.Float64frombits(uint64(intv))
		}
	}

	// Align top chunks to 55 bits (53 mantissa + 2 guard bits) and round.
	fltv := float64(ivalue)
	intv := int64(math.Float64bits(fltv))
	e := (intv >> xmBits) & xeMask
	more := 2 + xmBits + xeBias - e
	ivalue <<= uint(more)

	// Fold the next lower chunks into the aligned value, leaving the remaining low
	// bits in lower.
	j := i - 1
	lower := c[j]
	if more >= xLowMBits {
		more -= xLowMBits
		ivalue += lower << uint(more)
		j--
		if j < 0 {
			lower = 0
		} else {
			lower = c[j]
		}
	}
	ivalue += lower >> uint(xLowMBits-more)
	lower &= (int64(1) << uint(xLowMBits-more)) - 1

	// Report whether any chunk below idx is nonzero.
	nonzeroBelow := func(idx int) bool {
		for idx > 0 {
			idx--
			if c[idx] != 0 {
				return true
			}
		}
		return false
	}

	// Determine rounding direction from guard/sticky bits.
	away := false
	if ivalue >= 0 {
		intv = 0
		if ivalue&2 == 0 {
			away = false
		} else if ivalue&1 != 0 || ivalue&4 != 0 {
			away = true
		} else {
			if lower == 0 && nonzeroBelow(j) {
				lower = 1
			}
			if lower != 0 {
				away = true
			}
		}
	} else {
		if (-ivalue)&(int64(1)<<(xmBits+2)) == 0 {
			pos := int64(1) << uint(xLowMBits-1-more)
			ivalue *= 2
			if lower&pos != 0 {
				ivalue++
				lower &= ^pos
			}
			e--
		}
		intv = xSign
		ivalue = -ivalue
		if ivalue&3 == 3 {
			away = true
		} else if ivalue&3 == 2 && ivalue&4 != 0 {
			if lower == 0 && nonzeroBelow(j) {
				lower = 1
			}
			if lower == 0 {
				away = true
			}
		}
	}
	if away {
		ivalue += 4
		if ivalue&(int64(1)<<(xmBits+3)) != 0 {
			ivalue >>= 1
			e++
		}
	}
	ivalue >>= 2
	e += (int64(i) << xLowExpBits) - xeBias - xmBits
	if e >= xeMask {
		intv |= xeMask << xmBits
		return math.Float64frombits(uint64(intv))
	}
	intv += (e << xmBits) + (ivalue & xmMask)
	return math.Float64frombits(uint64(intv))
}

// sumPrecise computes the exact rounded sum of values (Math.sumPrecise).
func sumPrecise(values []float64) float64 {
	acc := newXsum()
	for _, v := range values {
		acc.add(v)
	}
	return acc.compute()
}
