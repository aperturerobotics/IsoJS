package vm

import (
	"cmp"
	"math"
	"math/big"
)

// MaxBigIntBits bounds a BigInt's magnitude as psychoscript does: every value
// lies in [-2^MaxBigIntBits, 2^MaxBigIntBits). Past about a million bits one
// multiplication or decimal conversion takes too long to run on a request.
const MaxBigIntBits = (1 << 20) - 64

// bigTooBig is the RangeError message for a result past MaxBigIntBits.
const bigTooBig = "Maximum BigInt size exceeded"

// bigMix is the TypeError message for an operator mixing BigInt and Number.
const bigMix = "Cannot mix BigInt and other types, use explicit conversions."

// BigFits reports whether n lies within the MaxBigIntBits range.
func BigFits(n *big.Int) bool {
	bits := n.BitLen()
	if bits <= MaxBigIntBits {
		return true
	}
	// -2^MaxBigIntBits is the one value with MaxBigIntBits+1 bits in range.
	return n.Sign() < 0 && bits == MaxBigIntBits+1 && n.TrailingZeroBits() == MaxBigIntBits
}

// execBigBinary evaluates binary op code when either operand is a BigInt.
// It reports handled=false for operators BigInt does not change (equality,
// in, instanceof, string concatenation), which the caller evaluates as usual.
func (v *Vm) execBigBinary(code OpCode, a, b Value) (res Value, errVal *Value, handled bool) {
	// Comparisons accept any primitive; leave equality and concatenation to the caller.
	switch code {
	case OpStrictEq, OpStrictNe, OpEq, OpNe, OpIn, OpInstanceOf:
		return Value{}, nil, false
	case OpAdd:
		if a.Kind == KindStr || b.Kind == KindStr {
			return Value{}, nil, false
		}
	case OpLt, OpLe, OpGt, OpGe:
		ord, ok, errVal := v.bigCompare(a, b)
		if errVal != nil {
			return Value{}, errVal, true
		}
		if !ok {
			return BoolValue(false), nil, true
		}
		switch code {
		case OpLt:
			return BoolValue(ord < 0), nil, true
		case OpLe:
			return BoolValue(ord <= 0), nil, true
		case OpGt:
			return BoolValue(ord > 0), nil, true
		default:
			return BoolValue(ord >= 0), nil, true
		}
	}
	if a.Kind != KindBig || b.Kind != KindBig {
		e := v.TypeError(bigMix)
		return Value{}, &e, true
	}

	// Operands that fit an int64 compute without big.Int when the result
	// fits too.
	if x, ok := v.bigInt64Of(a); ok {
		if y, ok := v.bigInt64Of(b); ok {
			if r, ok := int64Arith(code, x, y); ok {
				return v.bigInt64(r), nil, true
			}
		}
	}

	// Anything else computes in big.Int.
	var x, y big.Int
	n, msg, rangeErr := bigArith(code, v.BigOf(a).read(&x), v.BigOf(b).read(&y))
	if msg != "" {
		var e Value
		if rangeErr {
			e = v.RangeError(msg)
		} else {
			e = v.TypeError(msg)
		}
		return Value{}, &e, true
	}
	return v.bigVal(n), nil, true
}

// bigInt64Of returns the value of BigInt val when it fits an int64: an
// inline value, or a heap object whose value does.
func (v *Vm) bigInt64Of(val Value) (int64, bool) {
	if n, ok := InlineBig(val); ok {
		return n, true
	}
	if o := v.Obj(val.Obj()); o != nil {
		if n := o.BigInt(); n != nil && n.IsInt64() {
			return n.Int64(), true
		}
	}
	return 0, false
}

// int64Arith computes x op y for BigInt operands that fit an int64. It
// reports false when the result would not fit, when op is one it leaves
// to bigArith (exponentiation, unsigned shift), and for division
// by zero, so bigArith makes the error. Go's / and % truncate toward zero
// as BigInt division does, and its &, | and ^ on two's complement int64s
// agree with BigInt's infinite two's complement.
func int64Arith(code OpCode, x, y int64) (int64, bool) {
	switch code {
	case OpAdd:
		r := x + y
		return r, (x^r)&(y^r) >= 0
	case OpSub:
		r := x - y
		return r, (x^y)&(x^r) >= 0
	case OpMul:
		if x == 0 || y == 0 {
			return 0, true
		}
		r := x * y
		return r, r/y == x && !(x == -1 && y == math.MinInt64) && !(y == -1 && x == math.MinInt64)
	case OpDiv:
		if y == 0 || (x == math.MinInt64 && y == -1) {
			return 0, false
		}
		return x / y, true
	case OpMod:
		if y == 0 {
			return 0, false
		}
		return x % y, true
	case OpBitAnd:
		return x & y, true
	case OpBitOr:
		return x | y, true
	case OpBitXor:
		return x ^ y, true
	case OpShl, OpShr:
		if (y < 0) == (code == OpShl) {
			return x >> uint64(max(y, -y)), true
		}
		n := uint64(max(y, -y))
		r := x << n
		return r, r>>n == x
	}
	return 0, false
}

// bigArith computes x op y into a new integer, leaving both as they are. On failure it returns the error message and
// whether the error is a RangeError (otherwise a TypeError).
func bigArith(code OpCode, x, y *big.Int) (*big.Int, string, bool) {
	z := new(big.Int)
	switch code {
	case OpAdd:
		z.Add(x, y)
	case OpSub:
		z.Sub(x, y)
	case OpMul:
		if x.BitLen()+y.BitLen() > MaxBigIntBits+2 {
			return nil, bigTooBig, true
		}
		z.Mul(x, y)
	case OpDiv, OpMod:
		if y.Sign() == 0 {
			return nil, "Division by zero", true
		}
		// Quo and Rem truncate toward zero, as BigInt division does.
		if code == OpDiv {
			z.Quo(x, y)
		} else {
			z.Rem(x, y)
		}
	case OpPow:
		if y.Sign() < 0 {
			return nil, "Exponent must be non-negative", true
		}
		absOne := x.CmpAbs(big.NewInt(1)) == 0
		if x.Sign() == 0 || absOne || y.Cmp(big.NewInt(1)) <= 0 {
			switch {
			case y.Sign() == 0:
				return big.NewInt(1), "", false
			case x.Sign() < 0 && absOne && y.Bit(0) == 0:
				return big.NewInt(1), "", false
			default:
				return new(big.Int).Set(x), "", false
			}
		}
		if !y.IsUint64() || y.Uint64() >= MaxBigIntBits ||
			uint64(x.BitLen()-1)*y.Uint64() >= MaxBigIntBits {
			return nil, bigTooBig, true
		}
		z.Exp(x, y, nil)
	case OpBitAnd:
		z.And(x, y)
	case OpBitOr:
		z.Or(x, y)
	case OpBitXor:
		z.Xor(x, y)
	case OpShl:
		return bigShiftLeft(x, y)
	case OpShr:
		return bigShiftLeft(x, new(big.Int).Neg(y))
	default:
		return nil, "BigInts have no unsigned right shift, use >> instead.", false
	}
	if !BigFits(z) {
		return nil, bigTooBig, true
	}
	return z, "", false
}

// bigShiftLeft shifts x left by `by` bits, or right (flooring) when by is negative.
func bigShiftLeft(x, by *big.Int) (*big.Int, string, bool) {
	// A right shift past the value's bits leaves only its sign.
	if x.Sign() == 0 || by.Sign() <= 0 {
		mag := new(big.Int).Abs(by)
		if mag.IsUint64() && mag.Uint64() <= uint64(x.BitLen()) {
			// Rsh on a negative big.Int rounds toward negative infinity.
			return new(big.Int).Rsh(x, uint(mag.Uint64())), "", false
		}
		if x.Sign() < 0 {
			return big.NewInt(-1), "", false
		}
		return new(big.Int), "", false
	}
	if !by.IsUint64() || by.Uint64() >= MaxBigIntBits {
		return nil, bigTooBig, true
	}
	z := new(big.Int).Lsh(x, uint(by.Uint64()))
	if !BigFits(z) {
		return nil, bigTooBig, true
	}
	return z, "", false
}

// bigCompare orders a against b when either is a BigInt. ok is false when
// the comparison is undefined (NaN, or a string that is not an integer).
func (v *Vm) bigCompare(a, b Value) (ord int, ok bool, errVal *Value) {
	if a.Kind == KindBig && b.Kind == KindBig {
		return v.BigOf(a).Cmp(v.BigOf(b)), true, nil
	}
	if a.Kind == KindBig {
		ord, ok, errVal = v.bigCompareOther(v.BigOf(a), b)
		return ord, ok, errVal
	}
	ord, ok, errVal = v.bigCompareOther(v.BigOf(b), a)
	return -ord, ok, errVal
}

// CompareNumeric orders numbers and BigInts by value for a default sort:
// -0, 0 and 0n are equal, an unordered pair (NaN) is equal, and a BigInt
// against a number compares exactly. Both values must be numbers or BigInts.
func (v *Vm) CompareNumeric(a, b Value) int {
	// Two numbers compare as floats; any BigInt compares exactly.
	if a.Kind == KindNum && b.Kind == KindNum {
		return cmp.Compare(a.Num, b.Num)
	}
	ord, ok, _ := v.bigCompare(a, b)
	if !ok {
		return 0
	}
	return ord
}

// bigCompareOther orders BigInt x against non-BigInt primitive o.
func (v *Vm) bigCompareOther(x BigNum, o Value) (int, bool, *Value) {
	// A string compares as the integer it parses to, never as a float.
	if o.Kind == KindStr {
		y, ok := ParseBig(v.Atoms.Get(o.Str()))
		if !ok {
			return 0, false, nil
		}
		return x.Cmp(y), true, nil
	}
	n, errVal := v.toNumber(o)
	if errVal != nil {
		return 0, false, errVal
	}
	ord, ok := cmpBigNum(x, n)
	return ord, ok, nil
}

// cmpBigNum orders BigInt x against number n; ok is false for NaN.
func cmpBigNum(x BigNum, n float64) (int, bool) {
	// NaN is unordered and the infinities lie past every BigInt.
	if math.IsNaN(n) {
		return 0, false
	}
	if math.IsInf(n, 1) {
		return -1, true
	}
	if math.IsInf(n, -1) {
		return 1, true
	}
	t := math.Trunc(n)
	var c int
	if t >= -(1<<63) && t < 1<<63 {
		c = x.Cmp(BigSmall(int64(t)))
	} else {
		var scratch big.Int
		ti, _ := new(big.Float).SetFloat64(t).Int(nil)
		c = x.read(&scratch).Cmp(ti)
	}
	if c != 0 {
		return c, true
	}

	// Equal integer parts: the number's fraction decides.
	switch frac := n - t; {
	case frac > 0:
		return -1, true
	case frac < 0:
		return 1, true
	default:
		return 0, true
	}
}

// bigLooseEq implements == between a BigInt and a Number or String.
func (v *Vm) bigLooseEq(x BigNum, o Value) bool {
	switch o.Kind {
	case KindNum:
		ord, ok := cmpBigNum(x, o.Num)
		return ok && ord == 0
	case KindStr:
		y, ok := ParseBig(v.Atoms.Get(o.Str()))
		return ok && x.Cmp(y) == 0
	default:
		return false
	}
}

// execBigUnary applies unary -, ++, -- or ~ to BigInt operand a.
func (v *Vm) execBigUnary(code OpCode, a Value) (Value, *Value) {
	x := v.BigOf(a).Int()
	switch code {
	case OpNeg:
		x.Neg(x)
	case OpInc:
		x.Add(x, big.NewInt(1))
	case OpDec:
		x.Sub(x, big.NewInt(1))
	case OpBitNot:
		x.Not(x)
	default:
		e := v.TypeError(bigMix)
		return Value{}, &e
	}
	if !BigFits(x) {
		e := v.RangeError(bigTooBig)
		return Value{}, &e
	}
	return v.bigVal(x), nil
}

// relational evaluates <, <=, > or >= on a and b. Objects first become
// primitives with the number hint, left then right, so a fused compare of
// locals converts as the plain operator does. Then two strings compare by
// UTF-16 code units, a BigInt against anything compares exactly, and
// everything else compares as numbers. An undefined order (NaN) is false.
func (v *Vm) relational(code OpCode, a, b Value) (bool, *Value) {
	// Refuse an opaque operand before converting either.
	if e := v.dataOperands(a, b); e != nil {
		return false, e
	}
	if a.Kind == KindObj || b.Kind == KindObj {
		a0, b0 := a, b
		var thrown *Value
		if a, thrown = v.opPrimitive(a0, b0, HintNumber); thrown != nil {
			return false, thrown
		}
		if b, thrown = v.opPrimitive(b0, a0, HintNumber); thrown != nil {
			return false, thrown
		}
	}

	// Two strings compare as text and a BigInt operand compares exactly.
	if a.Kind == KindStr && b.Kind == KindStr {
		return compareStrings(code, v.Atoms.Get(a.Str()), v.Atoms.Get(b.Str())), nil
	}
	if a.Kind == KindBig || b.Kind == KindBig {
		ord, ok, errVal := v.bigCompare(a, b)
		if errVal != nil || !ok {
			return false, errVal
		}
		switch code {
		case OpLt:
			return ord < 0, nil
		case OpLe:
			return ord <= 0, nil
		case OpGt:
			return ord > 0, nil
		default:
			return ord >= 0, nil
		}
	}
	na, errVal := v.operandNumber(a)
	if errVal != nil {
		return false, errVal
	}
	nb, errVal := v.operandNumber(b)
	if errVal != nil {
		return false, errVal
	}
	return evalNumericBinary(code, na, nb).Bool, nil
}

// compareArith evaluates the comparison ArithOp ar on any two operands.
func (v *Vm) compareArith(ar ArithOp, a, b Value) (bool, *Value) {
	if a.Kind == KindNum && b.Kind == KindNum {
		return compareNum(ar, a.Num, b.Num), nil
	}
	switch ar {
	case ArithStrictEq:
		return v.StrictEq(a, b), nil
	case ArithStrictNe:
		return !v.StrictEq(a, b), nil
	}
	return v.relational(arithOpCodes[ar], a, b)
}
