// Package value implements program values, NaN-boxed VM slots, ECMAScript
// number formatting/parsing, and integer/array-index conversions.
package value

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Id is the index of an object in a run's heap.
type Id = uint32

// StrId is the index of an interned string.
type StrId = uint32

// Kind identifies the runtime tag of a Value.
type Kind uint8

const (
	// KindUndef is the undefined value kind.
	KindUndef Kind = iota
	// KindNull is the null value kind.
	KindNull
	// KindBool is the boolean value kind.
	KindBool
	// KindNum is the number value kind.
	KindNum
	// KindStr is the string value kind.
	KindStr
	// KindObj is the object value kind.
	KindObj
	// KindSym is the symbol value kind.
	KindSym
	// KindBig is the BigInt value kind.
	KindBig
	// KindUninit is the kind of a binding still in its temporal dead zone.
	KindUninit
)

// Value represents a program value. KindUninit marks a binding in its temporal
// dead zone and never escapes to user programs.
type Value struct {
	// Kind selects which payload field is meaningful.
	Kind Kind
	// Bool is the payload of a boolean value.
	Bool bool
	// Num is the payload of a number value.
	Num float64
	// Str is the string table id of a string value.
	Str StrId
	// Obj is the object id of an object value.
	Obj Id
	// Sym is the symbol atom of a symbol value.
	Sym uint32
	// Big is the object id of a BigInt value.
	Big Id
}

// Undef returns the undefined Value.
func Undef() Value { return Value{Kind: KindUndef} }

// Null returns the null Value.
func Null() Value { return Value{Kind: KindNull} }

// BoolVal returns a boolean Value.
func BoolVal(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// NumVal returns a numeric Value.
func NumVal(n float64) Value { return Value{Kind: KindNum, Num: n} }

// StrVal returns a string-id Value.
func StrVal(id StrId) Value { return Value{Kind: KindStr, Str: id} }

// ObjVal returns an object-id Value.
func ObjVal(id Id) Value { return Value{Kind: KindObj, Obj: id} }

// SymVal returns a well-known symbol Value.
func SymVal(id uint32) Value { return Value{Kind: KindSym, Sym: id} }

// BigVal returns a BigInt heap-id Value.
func BigVal(id Id) Value { return Value{Kind: KindBig, Big: id} }

// Uninit returns the uninitialized temporal-dead-zone sentinel Value.
func Uninit() Value { return Value{Kind: KindUninit} }

// IsNullish reports whether v is undefined or null.
func (v Value) IsNullish() bool {
	return v.Kind == KindUndef || v.Kind == KindNull
}

// AsNum returns the numeric payload if v is a number, or NaN otherwise.
func (v Value) AsNum() float64 {
	if v.Kind == KindNum {
		return v.Num
	}
	return math.NaN()
}

// AsObj returns the object id if v is an object, and whether it was one.
func (v Value) AsObj() (Id, bool) {
	if v.Kind == KindObj {
		return v.Obj, true
	}
	return 0, false
}

const (
	maxSafeIntFloat = 9_007_199_254_740_992.0 // 2^53
	fixedFastLimit  = 4_503_599_627_370_496.0 // 2^52
	fixedMinNormal  = 1e-250
	exactFracDigits = 1100
	twoPow32        = 4_294_967_296.0
	maxShortestLen  = 17
)

var pow10Float = [16]float64{
	1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7,
	1e8, 1e9, 1e10, 1e11, 1e12, 1e13, 1e14, 1e15,
}

var pow10Uint = [16]uint64{
	1, 10, 100, 1_000, 10_000, 100_000, 1_000_000, 10_000_000,
	100_000_000, 1_000_000_000, 10_000_000_000, 100_000_000_000,
	1_000_000_000_000, 10_000_000_000_000, 100_000_000_000_000,
	1_000_000_000_000_000,
}

// ShortestDigits returns the shortest decimal digits that round-trip a finite
// positive x, and the base-10 exponent of the first digit. When two candidates
// are equally close, JavaScript chooses the even last digit.
func ShortestDigits(x float64) (string, int) {
	// Format the shortest round-trip decimal and split it into mantissa and
	// exponent.
	formatted := strconv.FormatFloat(x, 'e', -1, 64)
	mantissa, expStr, found := strings.Cut(formatted, "e")
	exp := 0
	if found {
		exp, _ = strconv.Atoi(expStr)
	}
	digits := strings.ReplaceAll(mantissa, ".", "")
	last := digits[len(digits)-1] - '0'
	if last%2 == 0 || len(digits) > maxShortestLen {
		return digits, exp
	}

	// A tie means x is exactly halfway to a neighbour: equal to these digits
	// followed by a 5, either one step below or one step above.
	k := len(digits)
	below := digits[:k-1] + string('0'+last-1) + "5"
	above := digits + "5"
	var neighbour byte
	hasNeighbour := false
	if equalsDecimal(x, below, exp-k) {
		neighbour = last - 1
		hasNeighbour = true
	} else if last < 9 && equalsDecimal(x, above, exp-k) {
		neighbour = last + 1
		hasNeighbour = true
	}
	if hasNeighbour {
		candidate := digits[:k-1] + string('0'+neighbour)
		text := candidate[:1] + "." + candidate[1:] + "e" + strconv.Itoa(exp)
		if parsed, err := strconv.ParseFloat(text, 64); err == nil && parsed == x {
			return candidate, exp
		}
	}
	return digits, exp
}

// equalsDecimal reports whether finite positive x equals digits * 10^q exactly.
func equalsDecimal(x float64, digits string, q int) bool {
	// Parse the digits and pull apart the mantissa and exponent of x.
	d, ok := new(big.Int).SetString(digits, 10)
	if !ok {
		return false
	}
	bits := math.Float64bits(x)
	rawExp := int((bits >> 52) & 0x7ff)
	var m uint64
	var p int
	if rawExp == 0 {
		m = bits & ((1 << 52) - 1)
		p = -1074
	} else {
		m = (bits & ((1 << 52) - 1)) | (1 << 52)
		p = rawExp - 1075
	}

	// Strip trailing zero bits from the mantissa, raising the binary exponent to
	// match.
	for m != 0 && m&1 == 0 {
		m >>= 1
		p++
	}
	lhs := new(big.Int).SetUint64(m)
	rhs := d
	if p >= 0 {
		lhs.Lsh(lhs, uint(p))
	} else {
		rhs.Lsh(rhs, uint(-p))
	}
	ten := big.NewInt(10)
	if q >= 0 {
		scale := new(big.Int).Exp(ten, big.NewInt(int64(q)), nil)
		rhs.Mul(rhs, scale)
	} else {
		scale := new(big.Int).Exp(ten, big.NewInt(int64(-q)), nil)
		lhs.Mul(lhs, scale)
	}
	return lhs.Cmp(rhs) == 0
}

// WriteInt writes an integer's decimal digits directly into out.
func WriteInt(out *strings.Builder, n int64) {
	// Pick the magnitude of n and write its digits backward into a stack buffer.
	var buf [20]byte
	at := len(buf)
	var m uint64
	if n < 0 {
		m = uint64(-n)
	} else {
		m = uint64(n)
	}
	for {
		at--
		buf[at] = '0' + byte(m%10)
		m /= 10
		if m == 0 {
			break
		}
	}
	if n < 0 {
		out.WriteByte('-')
	}
	out.Write(buf[at:])
}

// NumToString formats x according to ECMAScript Number::toString (radix 10).
func NumToString(x float64) string {
	var out strings.Builder
	WriteNum(&out, x)
	return out.String()
}

// WriteNum appends ECMAScript Number::toString (radix 10) for x to out.
func WriteNum(out *strings.Builder, x float64) {
	// Write NaN, zero, the infinities and safe integers directly.
	if math.IsNaN(x) {
		out.WriteString("NaN")
		return
	}
	if x == 0 {
		out.WriteByte('0')
		return
	}
	if math.IsInf(x, 0) {
		if x > 0 {
			out.WriteString("Infinity")
		} else {
			out.WriteString("-Infinity")
		}
		return
	}
	if math.Trunc(x) == x && math.Abs(x) < maxSafeIntFloat {
		WriteInt(out, int64(x))
		return
	}

	// Write the sign, then lay out the shortest digits in integer, decimal or
	// exponent notation.
	if x < 0 {
		out.WriteByte('-')
	}
	digits, exp := ShortestDigits(math.Abs(x))
	k := len(digits)
	n := exp + 1
	switch {
	case k <= n && n <= 21:
		out.WriteString(digits)
		for i := 0; i < n-k; i++ {
			out.WriteByte('0')
		}
	case 0 < n && n <= 21:
		out.WriteString(digits[:n])
		out.WriteByte('.')
		out.WriteString(digits[n:])
	case -6 < n && n <= 0:
		out.WriteString("0.")
		for i := 0; i < -n; i++ {
			out.WriteByte('0')
		}
		out.WriteString(digits)
	default:
		e := n - 1
		out.WriteByte(digits[0])
		if k > 1 {
			out.WriteByte('.')
			out.WriteString(digits[1:])
		}
		out.WriteByte('e')
		if e < 0 {
			out.WriteByte('-')
			e = -e
		} else {
			out.WriteByte('+')
		}
		WriteInt(out, int64(e))
	}
}

// NumToFixed implements Number.prototype.toFixed, rounding the exact binary
// value half away from zero.
func NumToFixed(x float64, digits int) string {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return NumToString(x)
	}
	if out, ok := fixedFast(x, digits); ok {
		return out
	}
	return fixedExact(x, digits)
}

// fixedFast formats x with digits fractional places using FMA when the scaled
// value fits in 52 bits and the rounding direction is unambiguous.
func fixedFast(x float64, digits int) (string, bool) {
	// Reject digit counts and magnitudes the fast path cannot round exactly.
	if digits < 0 || digits >= len(pow10Float) {
		return "", false
	}
	a := math.Abs(x)
	scale := pow10Float[digits]
	p := a * scale
	if p >= fixedFastLimit || (a != 0 && a < fixedMinNormal) {
		return "", false
	}

	// Measure the rounding error of the product with FMA and decide whether to
	// round up, giving up when the direction is ambiguous.
	lost := math.FMA(a, scale, -p)
	floor := math.Floor(p)
	past := (p - floor) - 0.5
	var up bool
	switch {
	case past == 0:
		up = lost >= 0
	case math.Abs(past) > math.Abs(lost):
		up = past > 0
	default:
		return "", false
	}

	// Apply the rounding to the scaled integer.
	n := uint64(floor)
	if up {
		n++
	}

	// Write the sign, the integer part and the zero padded fraction.
	unit := pow10Uint[digits]
	var out strings.Builder
	out.Grow(24)
	if x < 0 && n != 0 {
		out.WriteByte('-')
	}
	WriteInt(&out, int64(n/unit))
	if digits > 0 {
		out.WriteByte('.')
		frac := n % unit
		width := pow10Uint[digits-1]
		for width > 0 {
			out.WriteByte('0' + byte(frac/width%10))
			width /= 10
		}
	}
	return out.String(), true
}

// fixedExact formats x from its exact binary decimal expansion.
func fixedExact(x float64, digits int) string {
	// Format x with extra fractional digits so the exact decimal expansion is
	// available.
	prec := exactFracDigits
	if digits+1 > prec {
		prec = digits + 1
	}
	exact := strconv.FormatFloat(math.Abs(x), 'f', prec, 64)
	intPart, fracPart, _ := strings.Cut(exact, ".")

	// Copy the integer part and as many fractional digits as requested, padding
	// with zeros.
	buf := make([]byte, 0, len(intPart)+digits+1)
	buf = append(buf, intPart...)
	if digits <= len(fracPart) {
		buf = append(buf, fracPart[:digits]...)
	} else {
		buf = append(buf, fracPart...)
		for i := len(fracPart); i < digits; i++ {
			buf = append(buf, '0')
		}
	}

	// Round half up on the first dropped digit, propagating the carry.
	if digits < len(fracPart) && fracPart[digits] >= '5' {
		carry := true
		for i := len(buf) - 1; i >= 0 && carry; i-- {
			if buf[i] == '9' {
				buf[i] = '0'
			} else {
				buf[i]++
				carry = false
			}
		}
		if carry {
			buf = append([]byte{'1'}, buf...)
		}
	}

	// Check whether every kept digit is zero so negative zero loses its sign.
	split := len(buf) - digits
	nonZero := false
	for _, b := range buf {
		if b != '0' {
			nonZero = true
			break
		}
	}

	// Write the sign, the integer digits and the fraction.
	var out strings.Builder
	out.Grow(len(buf) + 2)
	if x < 0 && nonZero {
		out.WriteByte('-')
	}
	out.Write(buf[:split])
	if digits > 0 {
		out.WriteByte('.')
		out.Write(buf[split:])
	}
	return out.String()
}

// IsJSWhitespace reports whether r is an ECMAScript WhiteSpace or
// LineTerminator code point.
func IsJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ',
		0x00a0, 0x1680,
		0x2000, 0x2001, 0x2002, 0x2003, 0x2004,
		0x2005, 0x2006, 0x2007, 0x2008, 0x2009, 0x200a,
		0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	default:
		return false
	}
}

// StrToNum implements ECMAScript ToNumber applied to a string.
func StrToNum(s string) float64 {
	// Trim whitespace and split off the sign.
	t := strings.TrimFunc(s, IsJSWhitespace)
	if len(t) == 0 {
		return 0
	}
	sign := 1.0
	body := t
	switch t[0] {
	case '+':
		body = t[1:]
	case '-':
		sign = -1.0
		body = t[1:]
	}
	if body == "Infinity" {
		return sign * math.Inf(1)
	}

	// Parse a 0x, 0o or 0b integer literal when no sign precedes it.
	if len(t) > 2 && len(body) == len(t) {
		var radix int
		switch t[:2] {
		case "0x", "0X":
			radix = 16
		case "0o", "0O":
			radix = 8
		case "0b", "0B":
			radix = 2
		}
		if radix != 0 {
			v := 0.0
			for i := 2; i < len(t); i++ {
				d, ok := asciiDigit(t[i], radix)
				if !ok {
					return math.NaN()
				}
				v = v*float64(radix) + float64(d)
			}
			return v
		}
	}

	// Parse the decimal literal, accepting overflow to infinity.
	if !isDecimalLiteral(body) {
		return math.NaN()
	}
	v, err := strconv.ParseFloat(body, 64)
	if err != nil {
		// Overflow to +Inf is valid in JS; syntax errors were filtered above.
		if !math.IsInf(v, 0) {
			return math.NaN()
		}
	}
	return sign * v
}

func asciiDigit(b byte, radix int) (int, bool) {
	var d int
	switch {
	case b >= '0' && b <= '9':
		d = int(b - '0')
	case b >= 'a' && b <= 'f':
		d = int(b-'a') + 10
	case b >= 'A' && b <= 'F':
		d = int(b-'A') + 10
	default:
		return 0, false
	}
	if d >= radix {
		return 0, false
	}
	return d, true
}

func isDecimalLiteral(s string) bool {
	// Scan the integer digits.
	i := 0
	n := len(s)
	intStart := i
	for i < n && s[i] >= '0' && s[i] <= '9' {
		i++
	}

	// Scan an optional fraction, requiring at least one digit overall.
	hasDigits := i > intStart
	if i < n && s[i] == '.' {
		i++
		fracStart := i
		for i < n && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		hasDigits = hasDigits || i > fracStart
	}
	if !hasDigits {
		return false
	}

	// Scan an optional exponent, then require that it ends the string.
	if i < n && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < n && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expStart := i
		for i < n && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == expStart {
			return false
		}
	}
	return i == n
}

// ParseFloatPrefix parses the longest decimal prefix accepted by parseFloat.
func ParseFloatPrefix(s string) float64 {
	// Skip whitespace and an optional sign, answering an Infinity prefix directly.
	t := strings.TrimLeftFunc(s, IsJSWhitespace)
	n := len(t)
	i := 0
	if i < n && (t[i] == '+' || t[i] == '-') {
		i++
	}
	if strings.HasPrefix(t[i:], "Infinity") {
		if n > 0 && t[0] == '-' {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}

	// Scan the integer and fraction digits, giving NaN when there are none.
	start := i
	for i < n && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	if i < n && t[i] == '.' {
		i++
		for i < n && t[i] >= '0' && t[i] <= '9' {
			i++
		}
	}
	if i == start || t[start:i] == "." {
		return math.NaN()
	}

	// Extend the accepted prefix over a well-formed exponent.
	mantissaEnd := i
	if i < n && (t[i] == 'e' || t[i] == 'E') {
		j := i + 1
		if j < n && (t[j] == '+' || t[j] == '-') {
			j++
		}
		d := j
		for j < n && t[j] >= '0' && t[j] <= '9' {
			j++
		}
		if j > d {
			i = j
		}
	}

	// Parse the accepted prefix, failing only on syntax errors and not on
	// overflow.
	end := mantissaEnd
	if i > mantissaEnd {
		end = i
	}
	v, err := strconv.ParseFloat(t[:end], 64)
	if err != nil && !math.IsInf(v, 0) {
		return math.NaN()
	}
	return v
}

// ToInt32 implements ECMAScript ToInt32.
func ToInt32(x float64) int32 {
	if x >= -maxSafeIntFloat && x < maxSafeIntFloat {
		return int32(int64(x))
	}
	return toInt32Slow(x)
}

func toInt32Slow(x float64) int32 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0
	}
	m := math.Mod(math.Trunc(x), twoPow32)
	if m < 0 {
		m += twoPow32
	}
	return int32(uint32(m))
}

// ToUint32 implements ECMAScript ToUint32.
func ToUint32(x float64) uint32 {
	return uint32(ToInt32(x))
}

// ToInteger implements ECMAScript ToIntegerOrInfinity.
func ToInteger(x float64) float64 {
	if math.IsNaN(x) {
		return 0
	}
	return math.Trunc(x) + 0.0
}

// IndexOfKey returns the canonical array index for s ("0", "17", not "01"),
// or (0, false) if s is not a valid canonical array index (< 2^32 - 1).
func IndexOfKey(s string) (uint32, bool) {
	// Reject text that cannot be a canonical array index.
	n := len(s)
	if n == 0 || n > 10 || (n > 1 && s[0] == '0') {
		return 0, false
	}
	var v uint64
	for i := 0; i < n; i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + uint64(c-'0')
	}
	if v < math.MaxUint32 {
		return uint32(v), true
	}
	return 0, false
}

const (
	qnanBits   uint64 = 0x7ff8_0000_0000_0000
	taggedBits uint64 = 0xfff8_0000_0000_0000
	tagBig     uint64 = 0xfff8
	tagUndef   uint64 = 0xfff9
	tagNull    uint64 = 0xfffa
	tagBool    uint64 = 0xfffb
	tagStr     uint64 = 0xfffc
	tagObj     uint64 = 0xfffd
	tagSym     uint64 = 0xfffe
	tagUninit  uint64 = 0xffff
)

// Slot packs a Value into one 64-bit word via NaN-boxing. Numbers are stored
// as their IEEE-754 bits with NaNs canonicalized; non-numbers live in the
// negative quiet-NaN space with a 32-bit payload.
type Slot uint64

const (
	// SlotUndef is the undefined slot encoding.
	SlotUndef Slot = Slot(tagUndef << 48)
	// SlotNull is the null slot encoding.
	SlotNull Slot = Slot(tagNull << 48)
	// SlotUninit is the uninitialized slot encoding.
	SlotUninit Slot = Slot(tagUninit << 48)
	// SlotFalse is the false slot encoding.
	SlotFalse Slot = Slot(tagBool << 48)
	// SlotTrue is the true slot encoding.
	SlotTrue Slot = Slot((tagBool << 48) | 1)
)

// SlotBool packs a boolean into a Slot.
func SlotBool(b bool) Slot {
	if b {
		return SlotTrue
	}
	return SlotFalse
}

// SlotNum packs a float64 into a Slot, canonicalizing NaN.
func SlotNum(f float64) Slot {
	if math.IsNaN(f) {
		return Slot(qnanBits)
	}
	return Slot(math.Float64bits(f))
}

// SlotFinite packs a non-NaN float64 into a Slot without a NaN check.
func SlotFinite(f float64) Slot {
	return Slot(math.Float64bits(f))
}

// SlotIndex packs a non-negative count or index into a Slot.
func SlotIndex(i int) Slot {
	return Slot(math.Float64bits(float64(i)))
}

// Pack encodes a Value into a NaN-boxed Slot.
func Pack(v Value) Slot {
	switch v.Kind {
	case KindNum:
		return SlotNum(v.Num)
	case KindUndef:
		return SlotUndef
	case KindNull:
		return SlotNull
	case KindBool:
		return SlotBool(v.Bool)
	case KindStr:
		return Slot((tagStr << 48) | uint64(v.Str))
	case KindObj:
		return Slot((tagObj << 48) | uint64(v.Obj))
	case KindSym:
		return Slot((tagSym << 48) | uint64(v.Sym))
	case KindBig:
		return Slot((tagBig << 48) | uint64(v.Big))
	default:
		return SlotUninit
	}
}

// IsNum reports whether s holds a number.
func (s Slot) IsNum() bool { return uint64(s) < taggedBits }

// F returns the float64 bits stored in s (valid when s.IsNum()).
func (s Slot) F() float64 { return math.Float64frombits(uint64(s)) }

// IsStr reports whether s holds a string id.
func (s Slot) IsStr() bool { return uint64(s)>>48 == tagStr }

// Obj returns the object id if s holds an object.
func (s Slot) Obj() (Id, bool) {
	if uint64(s)>>48 == tagObj {
		return uint32(s), true
	}
	return 0, false
}

// Payload returns the lower 32-bit payload of a tagged Slot.
func (s Slot) Payload() uint32 { return uint32(s) }

// Get decodes s back into a Value.
func (s Slot) Get() Value {
	if uint64(s) < taggedBits {
		return NumVal(math.Float64frombits(uint64(s)))
	}
	p := uint32(s)
	switch uint64(s) >> 48 {
	case tagUndef:
		return Undef()
	case tagNull:
		return Null()
	case tagBool:
		return BoolVal(p != 0)
	case tagStr:
		return StrVal(p)
	case tagObj:
		return ObjVal(p)
	case tagSym:
		return SymVal(p)
	case tagBig:
		return BigVal(p)
	default:
		return Uninit()
	}
}

// String formats a Value for diagnostics and testing.
func (v Value) String() string {
	switch v.Kind {
	case KindUndef:
		return "Undef"
	case KindNull:
		return "Null"
	case KindBool:
		return fmt.Sprintf("Bool(%t)", v.Bool)
	case KindNum:
		return fmt.Sprintf("Num(%v)", v.Num)
	case KindStr:
		return fmt.Sprintf("Str(%d)", v.Str)
	case KindObj:
		return fmt.Sprintf("Obj(%d)", v.Obj)
	case KindSym:
		return fmt.Sprintf("Sym(%d)", v.Sym)
	case KindBig:
		return fmt.Sprintf("Big(%d)", v.Big)
	default:
		return "Uninit"
	}
}
