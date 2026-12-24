package vm

import (
	"bytes"
	"math"
	"math/bits"
	"strconv"
)

const (
	// int64Bound is 2^63, the first magnitude an int64 cannot hold.
	int64Bound float64 = 9_223_372_036_854_775_808.0
	// fastIndexLimit is 2^31, the exclusive upper bound for non-negative 31-bit array indices.
	fastIndexLimit float64 = 2_147_483_648.0
	// smallPowMax is the upper bound for square-and-multiply integer exponents in JsPow.
	smallPowMax float64 = 1000.0
	// int32Modulus is 2^32, used by ECMAScript ToInt32.
	int32Modulus float64 = 4_294_967_296.0
)

// JsRem computes the ECMAScript remainder operator (x % y) with a fast path for
// non-negative 32-bit integers and exact IEEE-754 semantics for all other values.
func JsRem(x, y float64) float64 {
	// Fast non-negative 32-bit integer path using bitmasking for powers of two.
	ai, bi := int32(x), int32(y)
	if ai >= 0 && bi > 0 && float64(ai) == x && float64(bi) == y {
		if ai == 0 {
			// Preserve -0.0 when x is -0.0 and +0.0 when x is +0.0.
			return x
		}
		au, bu := uint32(ai), uint32(bi)
		if bu&(bu-1) == 0 {
			return float64(au & (bu - 1))
		}
		return float64(au % bu)
	}
	return jsRemSlow(x, y)
}

// RemReciprocal returns ceil(2^64 / d), the multiplier remFast uses for the
// divisor d, which must be 2 or more.
func RemReciprocal(d uint32) uint64 {
	return ^uint64(0)/uint64(d) + 1
}

// remFast returns n % d for any 32 bit n and a divisor d of 2 or more given
// m = RemReciprocal(d): the low 64 bits of m*n are the fraction n/d scaled by
// 2^64, and multiplying that fraction by d leaves the remainder in the high
// word (Lemire, Kaser and Kurz, "Faster Remainder by Direct Computation",
// 2019). It replaces a 32 bit divide (about 26 cycles of latency on Haswell)
// with two multiplies.
func remFast(n, d uint32, m uint64) uint32 {
	hi, _ := bits.Mul64(m*uint64(n), uint64(d))
	return uint32(hi)
}

// jsRemSlow handles negative, large, fractional, and special IEEE-754 inputs for JsRem.
func jsRemSlow(x, y float64) float64 {
	// Integer path for integral operands of magnitude below 2^63. The bound
	// check comes first because converting an out of range float to int64 is
	// implementation defined. The remainder of two doubles is always a double,
	// so int64 % gives math.Mod's result exactly. A divisor whose magnitude
	// is a power of two masks instead of dividing, as JsRem does below 2^31:
	// a 64 bit divide costs 40 to 90 cycles on Haswell, and x % 2**k with x
	// past 32 bits is common in hashes and generators. The truncated
	// remainder of a negative a is its mask less the divisor.
	if x > -int64Bound && x < int64Bound && y > -int64Bound && y < int64Bound {
		a, b := int64(x), int64(y)
		if float64(a) != x || float64(b) != y || b == 0 {
			return jsRemSpecial(x, y)
		}
		var ri int64
		if m := max(b, -b); m&(m-1) == 0 {
			ri = a & (m - 1)
			if a < 0 && ri != 0 {
				ri -= m
			}
		} else {
			ri = a % b
		}
		r := float64(ri)
		if r == 0.0 && math.Signbit(x) {
			return math.Copysign(0.0, -1.0)
		}
		return r
	}
	return jsRemSpecial(x, y)
}

// jsRemSpecial handles a zero divisor, NaN, infinities and non integral or
// out of range operands for JsRem.
func jsRemSpecial(x, y float64) float64 {
	// Special IEEE-754 cases: zero divisor, NaN, and infinities.
	if y == 0.0 || math.IsInf(x, 0) || math.IsNaN(x) || math.IsNaN(y) {
		return math.NaN()
	}
	if math.IsInf(y, 0) {
		return x
	}
	return math.Mod(x, y)
}

// JsPow computes ECMAScript exponentiation (x ** y / Math.pow):
// square roots for +/-0.5, square-and-multiply for small non-negative integer exponents,
// and IEEE-754 pow otherwise.
func JsPow(x, y float64) float64 {
	// ECMAScript specifies NaN when |x| == 1 and y is +/-Infinity.
	if math.IsNaN(y) || ((x == 1.0 || x == -1.0) && math.IsInf(y, 0)) {
		return math.NaN()
	}

	// Handle +/-0.5 via sqrt to match JavaScript engine rounding and +/-0 handling.
	absX := math.Abs(x)
	if y == 0.5 {
		if absX == 0.0 {
			return 0.0
		}
		if math.IsInf(absX, 1) {
			return math.Inf(1)
		}
		return math.Sqrt(x)
	}
	if y == -0.5 {
		if absX == 0.0 {
			return math.Inf(1)
		}
		if math.IsInf(absX, 1) {
			return 0.0
		}
		return 1.0 / math.Sqrt(x)
	}

	// Square-and-multiply for small non-negative integer exponents.
	if y >= 0.0 && y <= smallPowMax && math.Trunc(y) == y {
		n := uint32(y)
		result := 1.0
		base := x
		for n != 0 {
			if n&1 == 1 {
				result *= base
			}
			base *= base
			n >>= 1
		}
		return result
	}
	return math.Pow(x, y)
}

// FastIndex converts a non-negative 31-bit integer float64 into a slice index.
// Indices outside [0, 2^31) or with fractional parts return (0, false).
func FastIndex(x float64) (int, bool) {
	if x >= 0.0 && x < fastIndexLimit {
		i := int32(x)
		if float64(i) == x {
			return int(i), true
		}
	}
	return 0, false
}

// twoTo63 is 2^63, the bound of exact float64 to int64 conversion.
const twoTo63 = 9223372036854775808.0

// ToInt32 implements ECMAScript ToInt32 conversion on a float64. It is small
// enough to inline into the bitwise operators; the rare out of range input
// takes toInt32Wide.
func ToInt32(x float64) int32 {
	// Inside (-2^63, 2^63) the int64 conversion truncates toward zero and
	// the int32 conversion keeps the low 32 bits, which is ToInt32's modulo;
	// NaN fails both comparisons.
	if x > -twoTo63 && x < twoTo63 {
		return int32(int64(x))
	}
	return toInt32Wide(x)
}

// toInt32Wide is ToInt32 for NaN, the infinities and magnitudes of 2^63 or
// more.
func toInt32Wide(x float64) int32 {
	// Zero, NaN, and infinities map to 0 per ECMAScript ToInt32.
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0.0 {
		return 0
	}
	n := math.Mod(math.Trunc(x), int32Modulus)
	if n < 0 {
		n += int32Modulus
	}
	return int32(uint32(n))
}

// arithNum evaluates a numeric binary arithmetic or comparison operation.
func arithNum(op ArithOp, x, y float64) Value {
	switch op {
	case ArithAdd:
		return NumValue(x + y)
	case ArithSub:
		return NumValue(x - y)
	case ArithMul:
		return NumValue(x * y)
	case ArithDiv:
		return NumValue(x / y)
	case ArithMod:
		return NumValue(JsRem(x, y))
	case ArithLt:
		return BoolValue(x < y)
	case ArithLe:
		return BoolValue(x <= y)
	case ArithGt:
		return BoolValue(x > y)
	case ArithGe:
		return BoolValue(x >= y)
	case ArithStrictEq:
		return BoolValue(x == y)
	case ArithStrictNe:
		return BoolValue(x != y)
	case ArithBitAnd, ArithBitOr, ArithBitXor, ArithShl, ArithShr, ArithUShr:
		return NumValue(bitNum(op, x, y))
	default:
		return UndefValue()
	}
}

// arithSet stores op(x, y) into dst, which must hold a number. A numeric
// result overwrites only dst.Num, leaving the kind and the zero payload in
// place. Returning a Value from arithNum built it in memory with narrow
// stores, and the caller's 16 byte copy of it could not forward from them:
// a quarter of runFrames' samples in loop_arith stalled on that copy. A
// comparison writes the kind, the flag and a zero Num in place for the same
// reason, and skips the call to arithNum that a cold loop's i < n test made.
// The bitwise operators repeat bitNum's cases here, since bitNum is too large
// to inline and a hot loop's i & 7 paid a second call for it.
//
//go:noinline
func arithSet(dst *Value, op ArithOp, x, y float64) {
	switch op {
	case ArithLt, ArithLe, ArithGt, ArithGe, ArithStrictEq, ArithStrictNe:
		dst.Kind, dst.Bool, dst.Num = KindBool, compareNum(op, x, y), 0
	case ArithAdd:
		dst.Num = x + y
	case ArithSub:
		dst.Num = x - y
	case ArithMul:
		dst.Num = x * y
	case ArithDiv:
		dst.Num = x / y
	case ArithMod:
		dst.Num = JsRem(x, y)
	case ArithBitAnd:
		dst.Num = float64(ToInt32(x) & ToInt32(y))
	case ArithBitOr:
		dst.Num = float64(ToInt32(x) | ToInt32(y))
	case ArithBitXor:
		dst.Num = float64(ToInt32(x) ^ ToInt32(y))
	case ArithShl:
		dst.Num = float64(ToInt32(x) << (uint32(ToInt32(y)) & 31))
	case ArithShr:
		dst.Num = float64(ToInt32(x) >> (uint32(ToInt32(y)) & 31))
	case ArithUShr:
		dst.Num = float64(uint32(ToInt32(x)) >> (uint32(ToInt32(y)) & 31))
	default:
		*dst = arithNum(op, x, y)
	}
}

// bitNum evaluates a bitwise or shift operator on two numbers: both convert
// with ToInt32, and a shift uses the low five bits of its count.
func bitNum(op ArithOp, x, y float64) float64 {
	a, b := ToInt32(x), ToInt32(y)
	switch op {
	case ArithBitAnd:
		return float64(a & b)
	case ArithBitOr:
		return float64(a | b)
	case ArithBitXor:
		return float64(a ^ b)
	case ArithShl:
		return float64(a << (uint32(b) & 31))
	case ArithShr:
		return float64(a >> (uint32(b) & 31))
	default:
		return float64(uint32(a) >> (uint32(b) & 31))
	}
}

// compareNum evaluates a numeric relational or strict equality comparison.
func compareNum(op ArithOp, x, y float64) bool {
	switch op {
	case ArithLt:
		return x < y
	case ArithLe:
		return x <= y
	case ArithGt:
		return x > y
	case ArithGe:
		return x >= y
	case ArithStrictEq:
		return x == y
	case ArithStrictNe:
		return x != y
	default:
		return false
	}
}

// truthy implements ECMAScript ToBoolean for a VM value.
func (v *Vm) truthy(val Value) bool {
	switch val.Kind {
	case KindUndef, KindNull, KindUninit:
		return false
	case KindBool:
		return val.Bool
	case KindNum:
		return val.Num != 0.0 && !math.IsNaN(val.Num)
	case KindStr:
		return len(v.Atoms.Get(val.Str())) > 0
	case KindBig:
		return v.BigOf(val).Sign() != 0
	default:
		return true
	}
}

// toNumber converts a Value to an IEEE-754 float64 using ECMAScript ToNumber rules.
func (v *Vm) toNumber(val Value) (float64, *Value) {
	switch val.Kind {
	case KindNum:
		return val.Num, nil
	case KindUndef:
		return math.NaN(), nil
	case KindNull:
		return 0.0, nil
	case KindBool:
		if val.Bool {
			return 1.0, nil
		}
		return 0.0, nil
	case KindStr:
		return parseJSNumber(v.Atoms.Get(val.Str())), nil
	case KindSym:
		errVal := v.TypeError("Cannot convert a symbol to a number.")
		return 0.0, &errVal
	case KindBig:
		errVal := v.TypeError("Cannot convert a BigInt value to a number.")
		return 0.0, &errVal
	case KindObj:
		// An opaque value converts without a call, to its text: never a number.
		if v.OpaqueOperand(val) {
			return math.NaN(), nil
		}
		prim, thrown := v.primitiveOf(val, HintNumber)
		if thrown != nil {
			return 0.0, thrown
		}
		return v.toNumber(prim)
	default:
		return math.NaN(), nil
	}
}

// operandNumber is ToNumber of a binary operator's operand. psychoscript
// refuses a symbol there without the full stop of its ToNumber message.
func (v *Vm) operandNumber(val Value) (float64, *Value) {
	if val.Kind == KindSym {
		errVal := v.TypeError("Cannot convert a symbol to a number")
		return 0.0, &errVal
	}
	return v.toNumber(val)
}

// SymbolText is a symbol's text, "Symbol(Symbol.iterator)" for
// Symbol.iterator, which String and templates give but + refuses.
func (v *Vm) SymbolText(sym Value) string {
	return "Symbol(" + v.Atoms.Text(Atom(sym.Sym())) + ")"
}

// primitiveOf is ToPrimitive for the interpreter: it returns a thrown value
// rather than a Go error. It runs the object's valueOf and toString, inline
// when they are all native (see inlineConvert).
func (v *Vm) primitiveOf(val Value, hint Hint) (Value, *Value) {
	return v.operandPrimitive(val, UndefValue(), hint)
}

// operandPrimitive is primitiveOf of an operator's operand val beside its
// other operand: psychoscript restarts the whole operation when either
// operand's conversion calls the program, so both run with convert_ok then.
func (v *Vm) operandPrimitive(val, other Value, hint Hint) (Value, *Value) {
	// Convert, inline unless either operand calls the program.
	inline := v.inlineConvert
	v.inlineConvert = val.Kind == KindObj && !v.operandCalls(val) && !v.operandCalls(other)
	prim, err := v.toPrimitive(val, hint)
	v.inlineConvert = inline
	if err != nil {
		thrown := v.ErrorValue(err)
		return UndefValue(), &thrown
	}
	return prim, nil
}

// exactPow10 holds the powers of ten a float64 represents exactly.
var exactPow10 = [...]float64{1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11, 1e12, 1e13, 1e14, 1e15}

// ExactDecimal returns the value of s when it is an optional sign and 1 to
// 15 ASCII decimal digits with at most one '.' among them, and reports
// whether it is. Those digits form an integer below 2^53 and the fraction
// length a power of ten up to 1e15, both exact in a float64, so one IEEE
// division rounds the quotient correctly, as Clinger's fast path does.
func ExactDecimal(s string) (float64, bool) {
	// Take the sign.
	neg := false
	if len(s) != 0 && (s[0] == '-' || s[0] == '+') {
		neg = s[0] == '-'
		s = s[1:]
	}
	if len(s) == 0 || len(s) > 16 {
		return 0, false
	}

	// Read the digits, noting where a single point falls.
	var n uint64
	digits, point := 0, -1
	for i := 0; i < len(s); i++ {
		d := s[i] - '0'
		if d > 9 {
			if s[i] != '.' || point >= 0 {
				return 0, false
			}
			point = i
			continue
		}
		n = n*10 + uint64(d)
		digits++
	}
	if digits == 0 || digits > 15 {
		return 0, false
	}

	// Scale by the fraction length and apply the sign, keeping -0.
	f := float64(n)
	if point >= 0 {
		f /= exactPow10[len(s)-1-point]
	}
	if neg {
		f = -f
	}
	return f, true
}

// parseJSNumber parses a trimmed JavaScript numeric string into float64.
func parseJSNumber(s string) float64 {
	// Trim JS whitespace; short plain decimal text then converts exactly
	// without ParseFloat.
	trimmed := TrimJSSpace(s)
	if n, ok := ExactDecimal(trimmed); ok {
		return n
	}

	// Empty strings and explicit Infinity tokens are handled before ParseFloat.
	if trimmed == "" {
		return 0.0
	}
	if trimmed == "Infinity" || trimmed == "+Infinity" {
		return math.Inf(1)
	}
	if trimmed == "-Infinity" {
		return math.Inf(-1)
	}

	// Integer literals with a radix prefix.
	if len(trimmed) > 2 && trimmed[0] == '0' {
		base := 0
		switch trimmed[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			return parseRadixDigits(trimmed[2:], base)
		}
	}

	// Decimal literals only: reject Go-only spellings such as "inf", "nan", hex floats, and underscores.
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		if (c < '0' || c > '9') && c != '.' && c != 'e' && c != 'E' && c != '+' && c != '-' {
			return math.NaN()
		}
	}
	f, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		// Overflow parses to an infinity, which ParseFloat reports alongside a range error.
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f
		}
		return math.NaN()
	}
	return f
}

// parseRadixDigits parses unsigned digits in base, returning NaN for any invalid digit.
func parseRadixDigits(s string, base int) float64 {
	n := 0.0
	for i := 0; i < len(s); i++ {
		d := digitValue(s[i])
		if d < 0 || d >= base {
			return math.NaN()
		}
		n = n*float64(base) + float64(d)
	}
	return n
}

// digitValue returns the numeric value of an ASCII digit or letter, or -1.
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

// toStringText is ECMAScript ToString: an object first becomes a primitive
// through its toString or valueOf, and an opaque one converts without them.
func (v *Vm) toStringText(val Value) (string, *Value) {
	// A primitive and an opaque value convert without running program code;
	// any other object converts through its methods first.
	if val.Kind != KindObj {
		return v.primitiveText(val)
	}
	if v.OpaqueOperand(val) {
		return v.opaqueString(val)
	}
	prim, thrown := v.primitiveOf(val, HintString)
	if thrown != nil {
		return "", thrown
	}
	return v.primitiveText(prim)
}

// primitiveText converts a value to text without running program code: an
// object is "[object Object]". Error descriptions use it.
func (v *Vm) primitiveText(val Value) (string, *Value) {
	switch val.Kind {
	case KindStr:
		return v.Atoms.Get(val.Str()), nil
	case KindUndef:
		return "undefined", nil
	case KindNull:
		return "null", nil
	case KindBool:
		if val.Bool {
			return "true", nil
		}
		return "false", nil
	case KindNum:
		return formatJSNumber(val.Num), nil
	case KindBig:
		return v.BigOf(val).String(), nil
	case KindSym:
		return v.SymbolText(val), nil
	default:
		return "[object Object]", nil
	}
}

// formatJSNumber formats a float64 following ECMAScript Number::toString
// conventions. A safe integer takes strconv's string, which needs no copy for
// the small ones; any other number allocates only its result.
func formatJSNumber(x float64) string {
	if x == math.Trunc(x) && math.Abs(x) <= MaxSafeInteger {
		return strconv.FormatInt(int64(x), 10)
	}
	var buf [32]byte
	return string(appendJSNumber(buf[:0], x))
}

// appendJSNumber appends x's Number::toString(10) text to dst, laying the
// digits out in place so that the only allocation is dst's growth.
func appendJSNumber(dst []byte, x float64) []byte {
	// Format special IEEE-754 values explicitly before general decimal formatting.
	switch {
	case math.IsNaN(x):
		return append(dst, "NaN"...)
	case x == 0:
		return append(dst, '0')
	case math.IsInf(x, 1):
		return append(dst, "Infinity"...)
	case math.IsInf(x, -1):
		return append(dst, "-Infinity"...)
	}

	// Safe integers print as their plain decimal digits, so skip the
	// scientific round trip for the common loop counter and index case.
	if x == math.Trunc(x) && math.Abs(x) <= MaxSafeInteger {
		return strconv.AppendInt(dst, int64(x), 10)
	}

	// A short decimal fraction prints from its scaled integer, without the
	// shortest digits search.
	if out, ok := appendShortFraction(dst, x); ok {
		return out
	}

	// The sign goes first; the rest formats the magnitude.
	if x < 0 {
		dst = append(dst, '-')
		x = -x
	}

	// Split the shortest round-tripping digits from the decimal exponent:
	// AppendFloat's 'e' form is d[.ddd]e(+|-)xx.
	var sciBuf, digitBuf [32]byte
	sci := strconv.AppendFloat(sciBuf[:0], x, 'e', -1, 64)
	e := bytes.IndexByte(sci, 'e')
	digits := append(digitBuf[:0], sci[0])
	if e > 2 {
		digits = append(digits, sci[2:e]...)
	}

	// Read the exponent's digits and sign.
	exp := 0
	for _, c := range sci[e+2:] {
		exp = exp*10 + int(c-'0')
	}
	if sci[e+1] == '-' {
		exp = -exp
	}
	k := len(digits)
	n := exp + 1

	// Lay the digits out as an integer, a fraction, or scientific notation per Number::toString.
	switch {
	case k <= n && n <= 21:
		dst = append(dst, digits...)
		return appendZeros(dst, n-k)
	case 0 < n && n <= 21:
		dst = append(dst, digits[:n]...)
		dst = append(dst, '.')
		return append(dst, digits[n:]...)
	case -6 < n && n <= 0:
		dst = appendZeros(append(dst, '0', '.'), -n)
		return append(dst, digits...)
	}
	dst = append(dst, digits[0])
	if k > 1 {
		dst = append(dst, '.')
		dst = append(dst, digits[1:]...)
	}
	if n-1 < 0 {
		dst = append(dst, 'e', '-')
	} else {
		dst = append(dst, 'e', '+')
	}
	return strconv.AppendInt(dst, int64(abs(n-1)), 10)
}

// fracPow10 holds the powers of ten appendShortFraction scales by, each an
// exact float64.
var fracPow10 = [...]float64{1, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6}

// appendShortFraction appends x, which is finite and not an integer, as
// plain decimal digits when it is m/10^k for an integer m with
// 0 < |m| < 10^15 and k at most 6, and reports whether it did.
//
// The text is what Number::toString's shortest digits give. Dividing m by
// 10^k, both exact, rounds once, as parsing the decimal does, so the check
// m/10^k == x proves the text reads back as x. It is the shortest such text:
// below 10^15 one ulp of x is under 0.23 of 10^-k, so no other decimal of
// at most k fraction digits lies within the half ulp that rounds to x. The
// scaled product may round onto an integer for a k that is not the least,
// so trailing zeros are stripped. A value of at least 10^-6 below 10^15
// lies in the range Number::toString writes without an exponent.
func appendShortFraction(dst []byte, x float64) ([]byte, bool) {
	// Find the least scale that makes x an integer which reads back as x.
	for k := 1; k < len(fracPow10); k++ {
		m := x * fracPow10[k]
		if m != math.Trunc(m) || math.Abs(m) >= 1e15 || m/fracPow10[k] != x {
			continue
		}
		mi := int64(math.Abs(m))
		for mi%10 == 0 {
			mi /= 10
			k--
		}

		// Lay out the digits with the point k from the right, padding a
		// value below one with zeros after "0.".
		if x < 0 {
			dst = append(dst, '-')
		}
		var buf [20]byte
		digits := strconv.AppendInt(buf[:0], mi, 10)
		if n := len(digits) - k; n > 0 {
			dst = append(dst, digits[:n]...)
			dst = append(dst, '.')
			return append(dst, digits[n:]...), true
		}
		dst = appendZeros(append(dst, '0', '.'), k-len(digits))
		return append(dst, digits...), true
	}
	return dst, false
}

// appendZeros appends n zero digits to dst.
func appendZeros(dst []byte, n int) []byte {
	for range n {
		dst = append(dst, '0')
	}
	return dst
}

// abs returns the magnitude of n.
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// typeofKind numbers the results of typeof, indexing typeofNames.
type typeofKind uint8

const (
	typeofUndefined typeofKind = iota
	typeofObject
	typeofBoolean
	typeofNumber
	typeofString
	typeofSymbol
	typeofBigint
	typeofFunction
	typeofCount
)

// typeofNames holds the text of each typeofKind.
var typeofNames = [typeofCount]string{
	"undefined", "object", "boolean", "number", "string", "symbol", "bigint", "function",
}

// typeofStr returns the ECMAScript typeof string for val.
func (v *Vm) typeofStr(val Value) string {
	return typeofNames[v.typeofOf(val)]
}

// typeofValue returns typeof val as a string value. Each result is interned
// once per string table, so the operator skips Intern's scan and map lookup.
func (v *Vm) typeofValue(val Value) Value {
	// Classify val, then read its cached atom or intern it on first use.
	k := v.typeofOf(val)
	cache := v.Atoms.typeofCache()
	a := cache[k]
	if a == 0 {
		a = v.Atoms.Intern(typeofNames[k])
		cache[k] = a
	}
	return v.AtomVal(a)
}

// typeofOf classifies val as the typeof operator does.
func (v *Vm) typeofOf(val Value) typeofKind {
	switch val.Kind {
	case KindNull:
		return typeofObject
	case KindBool:
		return typeofBoolean
	case KindNum:
		return typeofNumber
	case KindStr:
		return typeofString
	case KindSym:
		return typeofSymbol
	case KindBig:
		return typeofBigint
	case KindObj:
		k := v.Heap.Get(val.Obj()).Kind
		if k == ObjClosure || k == ObjNative || k == ObjBound {
			return typeofFunction
		}
		if k == ObjNamespace && !v.Heap.Get(val.Obj()).Ns().Root {
			return typeofFunction
		}
		if k == ObjProxy {
			return v.typeofOf(v.Unproxied(val))
		}
		return typeofObject
	}
	return typeofUndefined
}

// boolNum converts a boolean to its numeric value, as ToNumber does.
func boolNum(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// looseEqual is the == operator: a boolean becomes a number, and an object
// compared with a number, string, BigInt or symbol becomes a primitive with
// no hint, which may run its valueOf or toString.
func (v *Vm) looseEqual(a, b Value) (bool, *Value) {
	// Booleans first, as the conversion order puts them.
	if a.Kind == KindBool && b.Kind != KindBool {
		a = NumValue(boolNum(a.Bool))
	}
	if b.Kind == KindBool && a.Kind != KindBool {
		b = NumValue(boolNum(b.Bool))
	}

	// One object against a primitive other than null or undefined converts,
	// and the comparison costs one unit more: after the conversion when the
	// object is on the left, before it when on the right, as psychoscript's
	// loose_eq spends it.
	var thrown *Value
	if a.Kind == KindObj && comparesWithObject(b) {
		if a, thrown = v.primitiveOf(a, HintDefault); thrown != nil {
			return false, thrown
		}
		v.spend(1)
	} else if b.Kind == KindObj && comparesWithObject(a) {
		v.spend(1)
		if b, thrown = v.primitiveOf(b, HintDefault); thrown != nil {
			return false, thrown
		}
	}
	return v.abstractEq(a, b), nil
}

// comparesWithObject reports whether == converts an object compared with val.
func comparesWithObject(val Value) bool {
	switch val.Kind {
	case KindNum, KindStr, KindBig, KindSym:
		return true
	}
	return false
}

// abstractEq implements ECMAScript Abstract Equality Comparison (==).
func (v *Vm) abstractEq(a, b Value) bool {
	// Same-kind values use strict equality; null and undefined match each other.
	if a.Kind == b.Kind {
		return v.StrictEq(a, b)
	}
	if (a.Kind == KindNull && b.Kind == KindUndef) ||
		(a.Kind == KindUndef && b.Kind == KindNull) {
		return true
	}

	// Booleans compare as numbers against whatever the other operand is, so
	// true == Symbol() is false rather than a failed ToNumber(Symbol).
	if a.Kind == KindBool {
		return v.abstractEq(NumValue(boolNum(a.Bool)), b)
	}
	if b.Kind == KindBool {
		return v.abstractEq(a, NumValue(boolNum(b.Bool)))
	}

	// Compare a BigInt operand against the other side by BigInt loose equality.
	if a.Kind == KindBig {
		return v.bigLooseEq(v.BigOf(a), b)
	}
	if b.Kind == KindBig {
		return v.bigLooseEq(v.BigOf(b), a)
	}

	// Coerce strings and numbers to numeric comparison.
	if a.Kind == KindNum && b.Kind == KindStr {
		return a.Num == parseJSNumber(v.Atoms.Get(b.Str()))
	}
	if a.Kind == KindStr && b.Kind == KindNum {
		return parseJSNumber(v.Atoms.Get(a.Str())) == b.Num
	}
	return false
}

// toNumeric converts an object operand to its primitive with the number hint,
// as ToNumeric does before an update or unary operator, so a BigInt result
// keeps BigInt semantics. Other values return unchanged; the caller converts
// a non-BigInt result to a number.
func (v *VM) toNumeric(val Value) (Value, *Value) {
	if val.Kind != KindObj || v.OpaqueOperand(val) {
		return val, nil
	}
	return v.primitiveOf(val, HintNumber)
}
