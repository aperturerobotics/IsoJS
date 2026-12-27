package vm

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

// BigNum is an immutable arbitrary-precision integer used for host-side BigInt
// values. Values that fit in an int64 are stored inline; larger magnitudes use
// a *big.Int that is never mutated after construction.
type BigNum struct {
	small int64
	large *big.Int // nil when the value fits in small
}

// BigSmall returns the BigNum for an int64.
func BigSmall(n int64) BigNum { return BigNum{small: n} }

// BigUnsigned returns the BigNum for a uint64.
func BigUnsigned(n uint64) BigNum {
	if n <= math.MaxInt64 {
		return BigNum{small: int64(n)}
	}
	return BigNum{large: new(big.Int).SetUint64(n)}
}

// Big returns the BigNum for n, copying it so later changes to n are not observed.
// A nil n is treated as zero.
func Big(n *big.Int) BigNum {
	if n == nil {
		return BigNum{}
	}
	if n.IsInt64() {
		return BigNum{small: n.Int64()}
	}
	return BigNum{large: new(big.Int).Set(n)}
}

// Int returns b as a newly allocated *big.Int the caller may modify.
func (b BigNum) Int() *big.Int {
	if b.large != nil {
		return new(big.Int).Set(b.large)
	}
	return big.NewInt(b.small)
}

// read returns b as a *big.Int the caller must not modify: b's own when it
// has one, and otherwise scratch set to b.
func (b BigNum) read(scratch *big.Int) *big.Int {
	if b.large != nil {
		return b.large
	}
	return scratch.SetInt64(b.small)
}

// Int64 returns b and whether it fits in an int64 exactly.
func (b BigNum) Int64() (int64, bool) {
	if b.large != nil {
		return 0, false
	}
	return b.small, true
}

// Sign returns -1, 0, or +1 according to the sign of b.
func (b BigNum) Sign() int {
	if b.large != nil {
		return b.large.Sign()
	}
	switch {
	case b.small < 0:
		return -1
	case b.small > 0:
		return 1
	default:
		return 0
	}
}

// Cmp compares b and o, returning -1, 0, or +1.
func (b BigNum) Cmp(o BigNum) int {
	if b.large == nil && o.large == nil {
		switch {
		case b.small < o.small:
			return -1
		case b.small > o.small:
			return 1
		default:
			return 0
		}
	}
	var x, y big.Int
	return b.read(&x).Cmp(o.read(&y))
}

// Low64 returns the low 64 bits of b in two's complement, as BigInt64Array and
// BigUint64Array store their elements.
func (b BigNum) Low64() uint64 {
	if b.large == nil {
		return uint64(b.small)
	}
	low := b.large.Uint64() // the low 64 bits of the magnitude
	if b.large.Sign() < 0 {
		low = -low
	}
	return low
}

// String returns the decimal text of b.
func (b BigNum) String() string { return BigText(b, 10) }

// BigText formats b in the given radix (2..36) using lowercase digits.
func BigText(b BigNum, radix int) string {
	if b.large != nil {
		return b.large.Text(radix)
	}
	return strconv.FormatInt(b.small, radix)
}

// BigToF64 converts b to the nearest float64, as Number(bigint) does.
func BigToF64(b BigNum) float64 {
	if b.large == nil {
		return float64(b.small)
	}
	f, _ := new(big.Float).SetInt(b.large).Float64()
	return f
}

// BigBytes returns the sign of b and its magnitude as minimal big-endian bytes.
// Zero has an empty magnitude.
func BigBytes(b BigNum) (neg bool, mag []byte) {
	if b.large == nil {
		u := uint64(b.small)
		if b.small < 0 {
			u = -u // two's complement negation also handles MinInt64
		}
		return b.small < 0, new(big.Int).SetUint64(u).Bytes()
	}
	return b.large.Sign() < 0, new(big.Int).Abs(b.large).Bytes()
}

// BigFromF64 converts an integral float64 to a BigNum; ok is false for NaN,
// infinities, and non-integers.
func BigFromF64(f float64) (BigNum, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return BigNum{}, false
	}
	if f >= -(1<<63) && f < 1<<63 {
		return BigSmall(int64(f)), true
	}
	n, _ := new(big.Float).SetFloat64(f).Int(nil)
	return Big(n), true
}

// ParseBig parses a BigInt literal text as StringToBigInt does: optional
// surrounding whitespace, an optional sign for decimal, and 0x/0o/0b prefixes.
// The empty string parses as zero.
func ParseBig(s string) (BigNum, bool) {
	// Trim JS whitespace, with an empty string parsing as zero.
	s = TrimJSSpace(s)
	if s == "" {
		return BigNum{}, true
	}

	// Detect a 0x, 0o or 0b prefix and strip it.
	base := 10
	if len(s) > 2 && s[0] == '0' {
		switch s[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 10 {
			s = s[2:]
		}
	}

	// Reject a sign after a non-decimal prefix and any numeric separator.
	if base != 10 && (s[0] == '+' || s[0] == '-') {
		return BigNum{}, false
	}
	if strings.ContainsRune(s, '_') {
		return BigNum{}, false
	}

	// Parse the digits in the chosen base, in an int64 when they are few enough
	// to fit.
	if len(s) <= 18 {
		if n, err := strconv.ParseInt(s, base, 64); err == nil {
			return BigSmall(n), true
		}
	}
	n, ok := new(big.Int).SetString(s, base)
	if !ok {
		return BigNum{}, false
	}
	return Big(n), true
}

// ---------- numeric conversions shared with the byte built-ins ----------

// Float64ToFloat16 rounds f to the nearest IEEE-754 binary16 value (ties to
// even) and returns its bit pattern. NaN maps to the canonical quiet NaN 0x7E00.
func Float64ToFloat16(f float64) uint16 {
	// Map NaN to the canonical quiet NaN.
	if math.IsNaN(f) {
		return 0x7E00
	}
	var sign uint16
	if math.Signbit(f) {
		sign = 0x8000
	}
	a := math.Abs(f)

	// Subnormal range: the value is a multiple of 2^-24.
	if a < math.Ldexp(1, -14) {
		return sign | uint16(math.RoundToEven(a*math.Ldexp(1, 24)))
	}

	// Normal range: round the 10-bit significand; carrying may bump the exponent.
	e := int((math.Float64bits(a)>>52)&0x7FF) - 1023
	if e > 15 {
		return sign | 0x7C00
	}
	m := math.RoundToEven(a * math.Ldexp(1, 10-e))
	if m == 2048 {
		m = 1024
		e++
	}
	if e > 15 {
		return sign | 0x7C00
	}
	return sign | uint16(e+15)<<10 | (uint16(m) - 1024)
}

// Float16ToFloat64 converts an IEEE-754 binary16 bit pattern to float64.
func Float16ToFloat64(h uint16) float64 {
	// Split the sign, exponent and mantissa fields of the half float.
	sign := 1.0
	if h&0x8000 != 0 {
		sign = -1
	}
	exp := int(h>>10) & 0x1F
	frac := float64(h & 0x3FF)
	switch exp {
	case 0:
		return sign * frac * math.Ldexp(1, -24)
	case 0x1F:
		if frac == 0 {
			return sign * math.Inf(1)
		}
		return math.NaN()
	default:
		return sign * (1 + frac/1024) * math.Ldexp(1, exp-15)
	}
}

// ToUint8Clamp implements ECMAScript ToUint8Clamp: NaN becomes 0, values are
// clamped to 0..255, and halves round to even.
func ToUint8Clamp(n float64) uint8 {
	switch {
	case math.IsNaN(n) || n <= 0:
		return 0
	case n >= 255:
		return 255
	default:
		return uint8(math.RoundToEven(n))
	}
}

// ToUint32 implements ECMAScript ToUint32 (modulo 2^32; NaN and infinities become 0).
func ToUint32(n float64) uint32 {
	return uint32(ToInt32(n))
}

// ParseFloatPrefix implements the global parseFloat: it skips leading
// whitespace and parses the longest prefix that forms a decimal literal or
// Infinity, returning NaN when there is none.
func ParseFloatPrefix(s string) float64 {
	// Skip leading whitespace, then scan the longest decimal prefix.
	s = TrimLeftJSSpace(s)
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	if strings.HasPrefix(s[i:], "Infinity") {
		if s[0] == '-' {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}

	// Integer digits, optional fraction, then an exponent only if it has digits.
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
	}
	if i == start || (i == start+1 && s[start] == '.') {
		return math.NaN()
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}
		if k > j {
			i = k
		}
	}
	f, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		// Out-of-range literals saturate to the infinity ParseFloat returns.
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f
		}
		return math.NaN()
	}
	return f
}
