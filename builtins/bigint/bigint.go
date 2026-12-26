// Package bigint implements arbitrary-precision JavaScript BigInt values,
// conversions, wrapping, and the BigInt global.
package bigint

import (
	"fmt"
	"math"
	"math/big"
	"strings"

	"github.com/aperturerobotics/isojs/builtins/date"
	"github.com/aperturerobotics/isojs/vm"
)

const (
	// MaxBigIntBits is the VM's bound on a BigInt's magnitude.
	MaxBigIntBits = vm.MaxBigIntBits

	// TooBig is the RangeError message when a BigInt exceeds MaxBigIntBits.
	TooBig = "Maximum BigInt size exceeded"
)

var (
	bigOne = big.NewInt(1)
	// maxDecimalDigits is the digit count beyond which a decimal integer always exceeds MaxBigIntBits.
	maxDecimalDigits = int(math.Ceil(float64(MaxBigIntBits)*math.Log10(2))) + 1
)

// bigOf returns the *big.Int value of the BigInt val, whatever its representation.
func bigOf(v *vm.VM, val vm.Value) *big.Int {
	return v.BigOf(val).Int()
}

// BigSmall constructs the inline BigInt Value of a 64-bit signed integer,
// encoded as the VM encodes it.
func BigSmall(_ *vm.VM, n int64) vm.Value {
	return vm.BigInt64Value(n)
}

// BigVal constructs a BigInt Value from n without checking the size cap.
func BigVal(v *vm.VM, n *big.Int) vm.Value {
	return v.BigVal(vm.Big(n))
}

// CheckedBig constructs a BigInt Value from n, returning a RangeError if n exceeds MaxBigIntBits.
func CheckedBig(v *vm.VM, n *big.Int) (vm.Value, error) {
	if !vm.BigFits(n) {
		return vm.UndefVal(), v.ThrowRangeError(TooBig)
	}
	return BigVal(v, n), nil
}

// bigintSyntax validates trimmed text as a JavaScript StringToBigInt literal.
func bigintSyntax(t string) bool {
	// Empty text is 0n; accept 0x/0o/0b prefixed unsigned integers or signed decimal digits.
	if len(t) == 0 {
		return true
	}
	if len(t) > 1 && t[0] == '0' {
		rest := t[2:]
		switch t[1] {
		case 'x', 'X':
			return len(rest) > 0 && allBytes(rest, isHexDigit)
		case 'o', 'O':
			return len(rest) > 0 && allBytes(rest, isOctDigit)
		case 'b', 'B':
			return len(rest) > 0 && allBytes(rest, isBinDigit)
		}
	}
	digits := t
	if t[0] == '+' || t[0] == '-' {
		digits = t[1:]
	}
	return len(digits) > 0 && allBytes(digits, isDecDigit)
}

func allBytes(s string, pred func(byte) bool) bool {
	for i := 0; i < len(s); i++ {
		if !pred(s[i]) {
			return false
		}
	}
	return true
}

func isDecDigit(c byte) bool { return c >= '0' && c <= '9' }
func isOctDigit(c byte) bool { return c >= '0' && c <= '7' }
func isBinDigit(c byte) bool { return c == '0' || c == '1' }
func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func radixDigits(t string) (int, bool, string) {
	// Detect base prefix or optional decimal sign.
	if len(t) >= 2 && t[0] == '0' {
		switch t[1] {
		case 'x', 'X':
			return 16, false, t[2:]
		case 'o', 'O':
			return 8, false, t[2:]
		case 'b', 'B':
			return 2, false, t[2:]
		}
	}
	if len(t) > 0 && t[0] == '-' {
		return 10, true, t[1:]
	}
	if len(t) > 0 && t[0] == '+' {
		return 10, false, t[1:]
	}
	return 10, false, t
}

func parseInteger(t string) *big.Int {
	// Parse validated BigInt text in its detected radix.
	radix, neg, digits := radixDigits(t)
	if digits == "" {
		return big.NewInt(0)
	}
	n, ok := new(big.Int).SetString(digits, radix)
	if !ok {
		return big.NewInt(0)
	}
	if neg {
		n.Neg(n)
	}
	return n
}

// BigIntOf converts a primitive value to BigInt per ECMAScript ToBigInt.
func BigIntOf(v *vm.VM, val vm.Value) (vm.Value, error) {
	// Accept BigInt, boolean, and valid integer strings; reject other types.
	switch val.Kind {
	case vm.KindBig:
		return val, nil
	case vm.KindBool:
		if val.Bool {
			return BigSmall(v, 1), nil
		}
		return BigSmall(v, 0), nil
	case vm.KindStr:
		return stringToBig(v, v.Text(val.Str()))
	default:
		return vm.UndefVal(), v.ThrowTypeError(fmt.Sprintf("Cannot convert %s to a BigInt.", v.DescribeValue(val)))
	}
}

func stringToBig(v *vm.VM, text string) (vm.Value, error) {
	// Validate syntax and digit length cap before parsing into a BigInt.
	trimmed := vm.TrimJSSpace(text)
	if !bigintSyntax(trimmed) {
		head := text
		if len(head) > 64 {
			head = head[:64]
		}
		return vm.UndefVal(), v.Throw(v.SyntaxError(fmt.Sprintf("Cannot convert %s to a BigInt.", vm.QuoteString(head))))
	}
	body := strings.TrimPrefix(strings.TrimPrefix(trimmed, "+"), "-")
	decimal := len(body) > 0 && isDecDigit(body[0]) && (len(body) < 2 || body[0] != '0' || isDecDigit(body[1]))
	if len(trimmed) > MaxBigIntBits+2 || (decimal && len(trimmed) > maxDecimalDigits) {
		return vm.UndefVal(), v.ThrowRangeError(TooBig)
	}
	return CheckedBig(v, parseInteger(trimmed))
}

// JSONError returns the error thrown when a BigInt reaches JSON serialization or the host boundary.
func JSONError(v *vm.VM, boundary bool) error {
	if boundary {
		return v.Throw(v.InvalidData("A BigInt cannot cross to the host; pass text instead, e.g. `String(n)`."))
	}
	return v.ThrowTypeError("Do not know how to serialize a BigInt; convert it first, e.g. `String(n)`.")
}

// HasToJSON reports whether BigInt.prototype has a user-defined toJSON property.
func HasToJSON(v *vm.VM) bool {
	if v.Realm.BigIntProto == vm.InvalidId {
		return false
	}
	_, ok := v.Obj(v.Realm.BigIntProto).Props.Get(v.Names.ToJSON)
	return ok
}

// Setup installs the BigInt global, its static methods, and BigInt.prototype in v.
func Setup(v *vm.VM) {
	// Allocate BigInt.prototype and the non-constructible BigInt function.
	proto := v.Plain(v.Realm.ObjectProto)
	v.Realm.BigIntProto = proto
	ctorVal := v.Ctor("BigInt", 1, bigintCall, proto, vm.UndefVal())
	ctorId := ctorVal.Obj()
	v.Heap.Get(ctorId).Flags &^= vm.FlagConstructor

	// Register static helpers and prototype methods.
	v.Methods(ctorId, []vm.MethodSpec{
		{Name: "asIntN", Length: 2, Fn: asIntN},
		{Name: "asUintN", Length: 2, Fn: asUintN},
	})
	v.Methods(proto, []vm.MethodSpec{
		{Name: "toLocaleString", Length: 0, Fn: toLocaleString},
		{Name: "toString", Length: 0, Fn: toStringMethod},
		{Name: "valueOf", Length: 0, Fn: valueOfMethod},
	})
}

// bigintCall is BigInt(value): its argument is psychoscript's one list of
// conversions, with the number hint.
func bigintCall(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return v.WithPrimitive(vm.HintNumber, vm.Arg(args, 0), false, func(prim vm.Value) (vm.Value, error) {
		// Convert exact integer numbers, or delegate to BigIntOf.
		if prim.Kind != vm.KindNum {
			return BigIntOf(v, prim)
		}
		n := prim.Num
		if !math.IsNaN(n) && !math.IsInf(n, 0) && math.Trunc(n) == n {
			if math.Abs(n) < 9223372036854775808.0 {
				return BigSmall(v, int64(n)), nil
			}
			bi, _ := new(big.Float).SetFloat64(n).Int(nil)
			return BigVal(v, bi), nil
		}
		return vm.UndefVal(), v.ThrowRangeError(fmt.Sprintf("The number %s cannot be converted to a BigInt because it is not an integer.", vm.NumToString(n)))
	})
}

// wrapBits is asIntN and asUintN: both arguments are psychoscript's one
// list of conversions, with the number hint, before the width is checked.
func wrapBits(v *vm.VM, args []vm.Value, signed bool) (vm.Value, error) {
	// Primitives convert to themselves and spend nothing, so they wrap
	// without the list, whose slice would escape through WithPrimitives.
	bits, val := vm.Arg(args, 0), vm.Arg(args, 1)
	if bits.Kind != vm.KindObj && val.Kind != vm.KindObj {
		return wrapPrims(v, bits, val, signed)
	}
	return v.WithPrimitives([]vm.Hint{vm.HintNumber}, []vm.Value{bits, val}, false, func(p []vm.Value) (vm.Value, error) {
		return wrapPrims(v, p[0], p[1], signed)
	})
}

// wrapPrims wraps the primitive valPrim to bitsPrim bits.
func wrapPrims(v *vm.VM, bitsPrim, valPrim vm.Value, signed bool) (vm.Value, error) {
	// Read the optional bit width and require it to be a safe integer.
	var width float64
	if !bitsPrim.IsUndef() {
		num, err := v.ToNumber(bitsPrim)
		if err != nil {
			return vm.UndefVal(), err
		}
		width = vm.ToInteger(num)
	}
	if width < 0 || width > vm.MaxSafeInteger {
		return vm.UndefVal(), v.ThrowRangeError("Invalid value: not (convertible to) a safe integer.")
	}

	// Convert the value operand to a BigInt before wrapping it to the width.
	bigVal, err := BigIntOf(v, valPrim)
	if err != nil {
		return vm.UndefVal(), err
	}

	// Fast path widths past MaxBigIntBits and values that already fit without masking.
	n := bigOf(v, bigVal)
	if width > float64(MaxBigIntBits) {
		if !signed && n.Sign() < 0 {
			return vm.UndefVal(), v.ThrowRangeError(TooBig)
		}
		return bigVal, nil
	}
	w := uint(width)
	if w == 0 {
		return BigSmall(v, 0), nil
	}
	extra := uint(0)
	if signed {
		extra = 1
	}
	if n.Sign() >= 0 && uint(n.BitLen())+extra <= w {
		return bigVal, nil
	}

	// Mask to w bits in two's complement and sign-extend when signed.
	mod := new(big.Int).Lsh(bigOne, w)
	mask := new(big.Int).Sub(mod, bigOne)
	r := new(big.Int).And(n, mask)
	if signed && r.Bit(int(w-1)) == 1 {
		r.Sub(r, mod)
	}
	return BigVal(v, r), nil
}

func asIntN(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return wrapBits(v, args, true)
}

func asUintN(v *vm.VM, _ vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	return wrapBits(v, args, false)
}

func thisBig(v *vm.VM, this vm.Value, name string) (*big.Int, error) {
	if this = v.Unwrap(this); this.Kind == vm.KindBig {
		return bigOf(v, this), nil
	}
	return nil, v.ThrowTypeError(fmt.Sprintf("BigInt.prototype.%s requires that 'this' be a BigInt.", name))
}

// toLocaleString formats the receiver's digits as Intl.NumberFormat does for
// the locales and options.
func toLocaleString(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// The receiver must be a BigInt; its decimal digits are formatted.
	n, err := thisBig(v, this, "toLocaleString")
	if err != nil {
		return vm.UndefVal(), err
	}
	s, err := date.LiveNumberToLocaleString(v, date.NumericBigInt(n.Text(10)), args, "BigInt.prototype.toLocaleString")
	if err != nil {
		return vm.UndefVal(), err
	}
	return v.StrVal(s), nil
}

func toStringMethod(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	// Validate optional radix in [2, 36] and format the BigInt in that base.
	n, err := thisBig(v, this, "toString")
	if err != nil {
		return vm.UndefVal(), err
	}
	radixArg := vm.Arg(args, 0)
	base := 10.0
	if !radixArg.IsUndef() {
		num, err := v.ToNumber(radixArg)
		if err != nil {
			return vm.UndefVal(), err
		}
		base = vm.ToInteger(num)
	}
	if base < 2 || base > 36 {
		return vm.UndefVal(), v.ThrowRangeError("toString() radix must be between 2 and 36.")
	}
	return v.StrVal(n.Text(int(base))), nil
}

func valueOfMethod(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	if _, err := thisBig(v, this, "valueOf"); err != nil {
		return vm.UndefVal(), err
	}
	return v.Unwrap(this), nil
}
