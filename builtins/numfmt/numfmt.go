// Package numfmt implements ECMAScript number formatting, precise summation,
// and binary16 rounding.
package numfmt

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

const (
	exactDecimalPrecision = 1100
	maxSafeIntFloat       = 9_007_199_254_740_992.0 // 2^53
	maxSafeIntOdd         = 9_007_199_254_740_991.0 // 2^53 - 1
	fixedFracLimbs        = 34
	fixedTotalLimbs       = fixedFracLimbs + 2
	f16OverflowThreshold  = 65520.0
	f16MinNormalExp       = -14
	f16MantissaBits       = 10
)

func exactDigits(x float64) ([]byte, int) {
	// Format to 1100 fractional digits in scientific notation and strip trailing zeros.
	s := strconv.FormatFloat(x, 'e', exactDecimalPrecision, 64)
	mantissa, expStr, _ := strings.Cut(s, "e")
	digits := make([]byte, 0, len(mantissa))
	for i := range len(mantissa) {
		if mantissa[i] >= '0' && mantissa[i] <= '9' {
			digits = append(digits, mantissa[i]-'0')
		}
	}
	end := 1
	for i := len(digits) - 1; i >= 0; i-- {
		if digits[i] != 0 {
			end = i + 1
			break
		}
	}
	exp, _ := strconv.Atoi(expStr)
	return digits[:end], exp
}

func roundedDigits(x float64, n int) ([]byte, int) {
	// Round exact decimal digits half-up to n significant digits.
	digits, e := exactDigits(x)
	up := n < len(digits) && digits[n] >= 5
	out := make([]byte, n)
	copy(out, digits)
	if up {
		i := n
		for {
			if i == 0 {
				copy(out[1:], out[:n-1])
				out[0] = 1
				e++
				break
			}
			i--
			if out[i] == 9 {
				out[i] = 0
			} else {
				out[i]++
				break
			}
		}
	}
	return out, e
}

func shortestDigits(x float64) ([]byte, int) {
	// Extract shortest round-trip decimal digits and base-10 exponent from FormatFloat.
	s := strconv.FormatFloat(x, 'e', -1, 64)
	mantissa, expStr, _ := strings.Cut(s, "e")
	digits := make([]byte, 0, len(mantissa))
	for i := range len(mantissa) {
		if mantissa[i] >= '0' && mantissa[i] <= '9' {
			digits = append(digits, mantissa[i]-'0')
		}
	}
	exp, _ := strconv.Atoi(expStr)
	return digits, exp
}

func digitsToText(d []byte) string {
	b := make([]byte, len(d))
	for i, v := range d {
		b[i] = '0' + v
	}
	return string(b)
}

func formatExponential(sign string, digits []byte, e int) string {
	// Emit sign, leading digit, optional fractional digits, and signed exponent.
	var b strings.Builder
	b.WriteString(sign)
	b.WriteByte('0' + digits[0])
	if len(digits) > 1 {
		b.WriteByte('.')
		b.WriteString(digitsToText(digits[1:]))
	}
	b.WriteByte('e')
	if e < 0 {
		b.WriteByte('-')
		b.WriteString(strconv.Itoa(-e))
	} else {
		b.WriteByte('+')
		b.WriteString(strconv.Itoa(e))
	}
	return b.String()
}

// ToExponential formats a finite float64 according to Number.prototype.toExponential.
// Pass a negative fraction to use as many digits as needed for the shortest round-trip.
func ToExponential(x float64, fraction int) string {
	// Handle sign and zero before delegating to rounded or shortest digit generation.
	sign := ""
	if x < 0 {
		sign = "-"
	}
	x = math.Abs(x)
	if x == 0 {
		n := max(fraction, 0)
		return formatExponential("", make([]byte, n+1), 0)
	}
	var digits []byte
	var e int
	if fraction >= 0 {
		digits, e = roundedDigits(x, fraction+1)
	} else {
		digits, e = shortestDigits(x)
	}
	return formatExponential(sign, digits, e)
}

// ToPrecision formats a finite float64 according to Number.prototype.toPrecision (p in 1..100).
func ToPrecision(x float64, p int) string {
	// Obtain p rounded digits and select scientific or fixed notation based on exponent.
	sign := ""
	if x < 0 {
		sign = "-"
	}
	x = math.Abs(x)
	var digits []byte
	var e int
	if x == 0 {
		digits, e = make([]byte, p), 0
	} else {
		digits, e = roundedDigits(x, p)
	}
	if e < -6 || e >= p {
		return formatExponential(sign, digits, e)
	}

	// Format in fixed-point notation.
	var b strings.Builder
	b.WriteString(sign)
	if e >= 0 {
		intLen := e + 1
		b.WriteString(digitsToText(digits[:intLen]))
		if p > intLen {
			b.WriteByte('.')
			b.WriteString(digitsToText(digits[intLen:]))
		}
	} else {
		b.WriteString("0.")
		for range -e - 1 {
			b.WriteByte('0')
		}
		b.WriteString(digitsToText(digits))
	}
	return b.String()
}

func integerDigits(x float64, radix uint32) []uint32 {
	// Fast path for exact uint64 integers; big.Int path for larger powers of two.
	if x < maxSafeIntFloat {
		n := uint64(x)
		var out []uint32
		r := uint64(radix)
		for {
			out = append(out, uint32(n%r))
			n /= r
			if n == 0 {
				break
			}
		}
		for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
			out[i], out[j] = out[j], out[i]
		}
		return out
	}

	// Large values beyond 2^53 use big.Int exact shifts and division.
	bits := math.Float64bits(x)
	exp := int((bits>>52)&0x7ff) - 1075
	mantissa := (bits & ((uint64(1) << 52) - 1)) | (uint64(1) << 52)
	val := new(big.Int).SetUint64(mantissa)
	val.Lsh(val, uint(exp))

	// Divide by the radix repeatedly to extract digits, least significant first.
	r := big.NewInt(int64(radix))
	rem := new(big.Int)
	var out []uint32
	for val.Sign() > 0 {
		val.QuoRem(val, r, rem)
		out = append(out, uint32(rem.Uint64()))
	}

	// Reverse the digits into most significant first order.
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

type fixedDyadic [fixedTotalLimbs]uint32

func newFixedDyadic(x float64, shift uint32) fixedDyadic {
	// Place the double's mantissa into fixed-point 32-bit limbs with fixedFracLimbs fractional words.
	bits := math.Float64bits(x)
	rawExp := int64((bits >> 52) & 0x7ff)
	var m uint64
	var e int64
	if rawExp == 0 {
		m = bits & ((uint64(1) << 52) - 1)
		e = -1074
	} else {
		m = (bits & ((uint64(1) << 52) - 1)) | (uint64(1) << 52)
		e = rawExp - 1075
	}

	// Shift the 53-bit significand into the target 32-bit limb slots.
	shiftTotal := e + int64(fixedFracLimbs)*32 - int64(shift)
	var out fixedDyadic
	if shiftTotal >= 0 {
		s := int(shiftTotal)
		word := s / 32
		bit := uint(s % 32)
		// Shift 53-bit mantissa left by bit (0..31) across up to 3 32-bit words.
		lo := m << bit
		hi := uint64(0)
		if bit > 0 {
			hi = m >> (64 - bit)
		}
		words := [3]uint32{uint32(lo), uint32(lo >> 32), uint32(hi)}
		for k := range 3 {
			if word+k < fixedTotalLimbs {
				out[word+k] = words[k]
			}
		}
	}
	return out
}

func (f *fixedDyadic) mulSmall(r uint32) {
	var carry uint64
	for i := range fixedTotalLimbs {
		v := uint64(f[i])*uint64(r) + carry
		f[i] = uint32(v)
		carry = v >> 32
	}
}

func (f *fixedDyadic) floorAndSubtract() uint32 {
	d := f[fixedFracLimbs]
	f[fixedFracLimbs] = 0
	f[fixedFracLimbs+1] = 0
	return d
}

func (f *fixedDyadic) cmpLimbs(other *fixedDyadic) int {
	for i := fixedTotalLimbs - 1; i >= 0; i-- {
		if f[i] < other[i] {
			return -1
		}
		if f[i] > other[i] {
			return 1
		}
	}
	return 0
}

func (f *fixedDyadic) cmpHalf() int {
	var half fixedDyadic
	half[fixedFracLimbs-1] = 1 << 31
	return f.cmpLimbs(&half)
}

func (f *fixedDyadic) sumGreaterThanOne(other *fixedDyadic) bool {
	// Add limbs and compare against 1.0 (limb fixedFracLimbs == 1).
	var sum fixedDyadic
	var carry uint64
	for i := range fixedTotalLimbs {
		v := uint64(f[i]) + uint64(other[i]) + carry
		sum[i] = uint32(v)
		carry = v >> 32
	}
	var one fixedDyadic
	one[fixedFracLimbs] = 1
	return sum.cmpLimbs(&one) > 0
}

func nextAfterPos(x float64, up bool) float64 {
	if up {
		return math.Float64frombits(math.Float64bits(x) + 1)
	}
	if x == 0 {
		return 0
	}
	return math.Float64frombits(math.Float64bits(x) - 1)
}

func digitChar(d uint32) byte {
	if d < 10 {
		return byte('0' + d)
	}
	return byte('a' + (d - 10))
}

func charToDigit(c byte) uint32 {
	if c >= '0' && c <= '9' {
		return uint32(c - '0')
	}
	return uint32(c-'a') + 10
}

// ToRadix formats x in the given radix (2..36) using exact integer digits and the
// shortest fraction that uniquely identifies the IEEE-754 double.
func ToRadix(x float64, radix uint32) string {
	// Handle NaN and infinities first.
	if math.IsNaN(x) {
		return "NaN"
	}
	if math.IsInf(x, 1) {
		return "Infinity"
	}
	if math.IsInf(x, -1) {
		return "-Infinity"
	}

	// Split x into its sign, integer part and fractional part.
	negative := x < 0
	number := math.Abs(x)
	integer := math.Floor(number)
	fractionPart := number - integer
	var frac []byte

	// Generate minimal distinguishing fractional digits via fixed-point interval tracking.
	if fractionPart != 0 {
		integerOdd := integer <= maxSafeIntOdd && (int64(integer)&1) == 1
		oddInOddRadix := integerOdd
		var digit uint32
		if integerOdd {
			digit = 1
		}
		fraction := newFixedDyadic(fractionPart, 0)
		roundingUp := false
		halfNext := newFixedDyadic(nextAfterPos(number, true)-number, 1)
		halfLast := newFixedDyadic(number-nextAfterPos(number, false), 1)
		for {
			c := fraction.cmpHalf()
			odd := (digit & 1) == 1
			if radix&1 == 1 {
				odd = oddInOddRadix
			}
			if c > 0 || (c == 0 && odd) {
				if fraction.sumGreaterThanOne(&halfNext) {
					roundingUp = true
					break
				}
			} else if fraction.cmpLimbs(&halfLast) < 0 {
				break
			}
			fraction.mulSmall(radix)
			digit = fraction.floorAndSubtract()
			frac = append(frac, digitChar(digit))
			if digit&1 == 1 {
				oddInOddRadix = !oddInOddRadix
			}
			halfNext.mulSmall(radix)
			halfLast.mulSmall(radix)
		}

		// Apply carry propagation on round-up or trim trailing zeros otherwise.
		top := digitChar(radix - 1)
		if roundingUp {
			for len(frac) > 0 && frac[len(frac)-1] == top {
				frac = frac[:len(frac)-1]
			}
			if len(frac) > 0 {
				last := frac[len(frac)-1]
				frac[len(frac)-1] = digitChar(charToDigit(last) + 1)
			} else {
				integer += 1.0
			}
		} else {
			for len(frac) > 0 && frac[len(frac)-1] == '0' {
				frac = frac[:len(frac)-1]
			}
		}
	}

	// Assemble sign, integer digits, and optional fractional digits.
	var b strings.Builder
	if negative {
		b.WriteByte('-')
	}
	for _, d := range integerDigits(integer, radix) {
		b.WriteByte(digitChar(d))
	}
	if len(frac) > 0 {
		b.WriteByte('.')
		b.Write(frac)
	}
	return b.String()
}

// F16Round rounds x to the nearest IEEE-754 binary16 value (ties to even).
func F16Round(x float64) float64 {
	// Preserve NaN, infinities, and signed zeros.
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
		return x
	}
	sign := 1.0
	if x < 0 {
		sign = -1.0
	}
	a := math.Abs(x)
	if a >= f16OverflowThreshold {
		return sign * math.Inf(1)
	}

	// Compute binary16 ULP around a and apply round-half-to-even.
	e := int(math.Floor(math.Log2(a)))
	if e < f16MinNormalExp {
		e = f16MinNormalExp
	}
	if math.Ldexp(1, e) > a {
		e--
	}
	if e < f16MinNormalExp {
		e = f16MinNormalExp
	}

	// Round the scaled value to the nearest multiple of the ulp, ties to even.
	ulp := math.Ldexp(1, e-f16MantissaBits)
	q := a / ulp
	r := math.Round(q)
	if (q-math.Trunc(q)) == 0.5 && math.Mod(r, 2) != 0 {
		r -= 1.0
	}
	return sign * r * ulp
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

	// Decode the exponent and mantissa of value into a chunk index and shift.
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

	// Add or subtract the two chunk halves according to the sign of value.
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

	// Fold the lower chunks into the top bits, tracking the remainder in lower.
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

	// Define the probe that reports whether any chunk below idx is nonzero.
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
		}
		if lower == 0 && nonzeroBelow(j) {
			lower = 1
		}
		if lower == 0 {
			away = true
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

// SumPrecise computes the exact rounded sum of values (Math.sumPrecise).
func SumPrecise(values []float64) float64 {
	acc := newXsum()
	for _, v := range values {
		acc.add(v)
	}
	return acc.compute()
}
