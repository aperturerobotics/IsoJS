// Package numfmt implements ECMAScript number formatting, precise summation,
// and binary16 rounding.
package numfmt

import (
	"math"
	"math/big"
	"strconv"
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

func parseSciBytes(raw []byte, dst []byte) ([]byte, int) {
	eIdx := 0
	for eIdx < len(raw) && raw[eIdx] != 'e' {
		eIdx++
	}
	for i := 0; i < eIdx; i++ {
		if c := raw[i]; c >= '0' && c <= '9' {
			dst = append(dst, c-'0')
		}
	}
	exp := 0
	neg := false
	i := eIdx + 1
	if i < len(raw) {
		if raw[i] == '-' {
			neg = true
			i++
		} else if raw[i] == '+' {
			i++
		}
		for ; i < len(raw); i++ {
			exp = exp*10 + int(raw[i]-'0')
		}
		if neg {
			exp = -exp
		}
	}
	return dst, exp
}

func roundedDigitsInto(x float64, n int, out []byte) ([]byte, int) {
	// Format to 1100 fractional digits in a stack buffer, strip trailing zeros,
	// and round half-up into out.
	var rawBuf [exactDecimalPrecision + 16]byte
	raw := strconv.AppendFloat(rawBuf[:0], x, 'e', exactDecimalPrecision, 64)
	var digBuf [exactDecimalPrecision + 4]byte
	digits, e := parseSciBytes(raw, digBuf[:0])
	end := 1
	for i := len(digits) - 1; i >= 0; i-- {
		if digits[i] != 0 {
			end = i + 1
			break
		}
	}
	digits = digits[:end]
	up := n < len(digits) && digits[n] >= 5
	if cap(out) < n {
		out = make([]byte, n)
	} else {
		out = out[:n]
		clear(out)
	}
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

func shortestDigitsInto(x float64, dst []byte) ([]byte, int) {
	// Extract shortest round-trip decimal digits and base-10 exponent without string allocs.
	var rawBuf [32]byte
	raw := strconv.AppendFloat(rawBuf[:0], x, 'e', -1, 64)
	return parseSciBytes(raw, dst[:0])
}

func appendDigitBytes(dst, d []byte) []byte {
	for _, v := range d {
		dst = append(dst, '0'+v)
	}
	return dst
}

func formatExponential(sign string, digits []byte, e int) string {
	// Emit sign, leading digit, optional fractional digits, and signed exponent.
	var stack [64]byte
	b := stack[:0]
	if need := len(sign) + len(digits) + 8; need > cap(b) {
		b = make([]byte, 0, need)
	}
	b = append(b, sign...)
	b = append(b, '0'+digits[0])
	if len(digits) > 1 {
		b = append(b, '.')
		b = appendDigitBytes(b, digits[1:])
	}
	b = append(b, 'e')
	if e < 0 {
		b = append(b, '-')
		b = strconv.AppendInt(b, int64(-e), 10)
	} else {
		b = append(b, '+')
		b = strconv.AppendInt(b, int64(e), 10)
	}
	return string(b)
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
	var digBuf [128]byte
	if x == 0 {
		n := max(fraction, 0) + 1
		var zeros []byte
		if n <= len(digBuf) {
			zeros = digBuf[:n]
		} else {
			zeros = make([]byte, n)
		}
		return formatExponential("", zeros, 0)
	}
	var digits []byte
	var e int
	if fraction >= 0 {
		digits, e = roundedDigitsInto(x, fraction+1, digBuf[:0])
	} else {
		digits, e = shortestDigitsInto(x, digBuf[:0])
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
	var digBuf [128]byte
	var digits []byte
	var e int
	if x == 0 {
		if p <= len(digBuf) {
			digits = digBuf[:p]
		} else {
			digits = make([]byte, p)
		}
	} else {
		digits, e = roundedDigitsInto(x, p, digBuf[:0])
	}
	if e < -6 || e >= p {
		return formatExponential(sign, digits, e)
	}

	// Format in fixed-point notation in one stack buffer.
	var outBuf [128]byte
	b := outBuf[:0]
	need := len(sign) + p + 8
	if need > cap(b) {
		b = make([]byte, 0, need)
	}
	b = append(b, sign...)
	if e >= 0 {
		intLen := e + 1
		b = appendDigitBytes(b, digits[:intLen])
		if p > intLen {
			b = append(b, '.')
			b = appendDigitBytes(b, digits[intLen:])
		}
	} else {
		b = append(b, "0."...)
		for range -e - 1 {
			b = append(b, '0')
		}
		b = appendDigitBytes(b, digits)
	}
	return string(b)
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
	// Lay the digits out in a stack buffer, so the result string is the one
	// allocation.
	var buf [80]byte
	return string(AppendRadix(buf[:0], x, radix))
}

// AppendRadix appends ToRadix's text for x to dst, allocating only for dst's
// growth and a fraction's digits.
func AppendRadix(dst []byte, x float64, radix uint32) []byte {
	// A non-negative exact integer below 2^53, the common case, is strconv's
	// digits alone; negative zero prints as 0. NaN fails the comparison.
	if x >= 0 && x < maxSafeIntFloat && x == math.Trunc(x) {
		return strconv.AppendUint(dst, uint64(x), int(radix))
	}

	// Handle NaN and infinities next.
	if math.IsNaN(x) {
		return append(dst, "NaN"...)
	}
	if math.IsInf(x, 1) {
		return append(dst, "Infinity"...)
	}
	if math.IsInf(x, -1) {
		return append(dst, "-Infinity"...)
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

	// Append the sign, integer digits, and optional fractional digits. An
	// exact uint64 integer uses strconv, whose digits match digitChar.
	out := dst
	if negative {
		out = append(out, '-')
	}
	if integer < maxSafeIntFloat {
		out = strconv.AppendUint(out, uint64(integer), int(radix))
	} else {
		for _, d := range integerDigits(integer, radix) {
			out = append(out, digitChar(d))
		}
	}
	if len(frac) > 0 {
		out = append(out, '.')
		out = append(out, frac...)
	}
	return out
}
