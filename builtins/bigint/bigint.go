// Package bigint implements arbitrary-precision JavaScript BigInt values,
// inline/heap interning, operators, comparisons, and the BigInt global.
package bigint

import (
	"fmt"
	"hash/fnv"
	"math"
	"math/big"
	"strings"

	"github.com/aperturerobotics/isojs/vm"
)

const (
	// MaxBigIntBits is the maximum magnitude bit width of a BigInt: [-2^MaxBigIntBits, 2^MaxBigIntBits).
	MaxBigIntBits = (1 << 20) - 64

	// TooBig is the RangeError message when a BigInt exceeds MaxBigIntBits.
	TooBig = "Maximum BigInt size exceeded"

	mixErr = "Cannot mix BigInt and other types, use explicit conversions."

	// Inline marks a BigInt Value.Obj that stores a signed 31-bit integer inline without heap allocation.
	Inline = vm.BigInline

	inlineMin int64 = -(1 << 30)
	inlineMax int64 = (1 << 30) - 1
)

var (
	bigZero = big.NewInt(0)
	bigOne  = big.NewInt(1)
	bigMin1 = big.NewInt(-1)
	// int128Min = -2^127, int128Max = 2^127 - 1.
	int128Min = new(big.Int).Neg(new(big.Int).Lsh(bigOne, 127))
	int128Max = new(big.Int).Sub(new(big.Int).Lsh(bigOne, 127), bigOne)
	// maxDecimalDigits is the digit count beyond which a decimal integer always exceeds MaxBigIntBits.
	maxDecimalDigits = int(math.Ceil(float64(MaxBigIntBits)*math.Log10(2))) + 1
)

// Fits reports whether n lies in [-2^MaxBigIntBits, 2^MaxBigIntBits).
func Fits(n *big.Int) bool {
	// Accept bit lengths up to MaxBigIntBits, plus the exact lower bound -2^MaxBigIntBits.
	bits := n.BitLen()
	if bits <= MaxBigIntBits {
		return true
	}
	return n.Sign() < 0 && bits == MaxBigIntBits+1 && n.TrailingZeroBits() == MaxBigIntBits
}

// OnHeap reports whether BigInt id refers to a heap object rather than an inline value.
func OnHeap(id vm.Id) bool {
	return id&Inline == 0
}

// BigNumKind tags whether a heap BigInt is stored as a 128-bit pair or a *big.Int.
type BigNumKind uint8

const (
	// BigNumSmall stores a signed 128-bit integer in two 64-bit words.
	BigNumSmall BigNumKind = iota
	// BigNumLarge stores an arbitrary-precision *big.Int.
	BigNumLarge
)

// BigNum holds a heap-allocated BigInt's value in either 128-bit or arbitrary-precision form.
type BigNum struct {
	Kind  BigNumKind
	Small [2]uint64
	Large *big.Int
}

// NewSmallBigNum constructs a 128-bit BigNum from little-endian two's complement words.
func NewSmallBigNum(lo, hi uint64) BigNum {
	return BigNum{Kind: BigNumSmall, Small: [2]uint64{lo, hi}}
}

// NewLargeBigNum constructs an arbitrary-precision BigNum storing a copy of n.
func NewLargeBigNum(n *big.Int) BigNum {
	return BigNum{Kind: BigNumLarge, Large: new(big.Int).Set(n)}
}

// bigNumFrom returns the canonical BigNum for n: 128-bit form when n fits, arbitrary-precision otherwise.
func bigNumFrom(n *big.Int) BigNum {
	if lo, hi, ok := bigToInt128(n); ok {
		return NewSmallBigNum(lo, hi)
	}
	return NewLargeBigNum(n)
}

// ToBig returns the *big.Int value represented by bn.
func (bn *BigNum) ToBig() *big.Int {
	// Return a copy for Large or decode two's complement words for Small.
	if bn.Kind == BigNumLarge {
		return new(big.Int).Set(bn.Large)
	}
	return int128ToBig(bn.Small[0], bn.Small[1])
}

// Equal reports whether bn and other represent the same mathematical integer.
func (bn *BigNum) Equal(other *BigNum) bool {
	if bn.Kind != other.Kind {
		return false
	}
	if bn.Kind == BigNumSmall {
		return bn.Small == other.Small
	}
	return bn.Large.Cmp(other.Large) == 0
}

// int128ToBig converts little-endian two's complement (lo, hi) to *big.Int.
func int128ToBig(lo, hi uint64) *big.Int {
	// Construct unsigned 128-bit magnitude and subtract 2^128 if the sign bit is set.
	n := new(big.Int).SetUint64(hi)
	n.Lsh(n, 64)
	n.Or(n, new(big.Int).SetUint64(lo))
	if hi&(1<<63) != 0 {
		two128 := new(big.Int).Lsh(bigOne, 128)
		n.Sub(n, two128)
	}
	return n
}

// bigToInt128 converts n to little-endian two's complement (lo, hi) if it fits in signed 128 bits.
func bigToInt128(n *big.Int) (uint64, uint64, bool) {
	// Reject values outside [-2^127, 2^127 - 1].
	if n.Cmp(int128Min) < 0 || n.Cmp(int128Max) > 0 {
		return 0, 0, false
	}
	if n.Sign() >= 0 {
		lo := n.Uint64()
		hi := new(big.Int).Rsh(n, 64).Uint64()
		return lo, hi, true
	}
	two128 := new(big.Int).Lsh(bigOne, 128)
	u := new(big.Int).Add(n, two128)
	lo := u.Uint64()
	hi := new(big.Int).Rsh(u, 64).Uint64()
	return lo, hi, true
}

// hashBigNum computes a stable 64-bit hash for interning bn.
func hashBigNum(bn *BigNum) uint64 {
	// Hash the fixed 16-byte representation for Small or sign + big-endian bytes for Large.
	h := fnv.New64a()
	if bn.Kind == BigNumSmall {
		var buf [16]byte
		for i := 0; i < 8; i++ {
			buf[i] = byte(bn.Small[0] >> (8 * i))
			buf[8+i] = byte(bn.Small[1] >> (8 * i))
		}
		_, _ = h.Write(buf[:])
		return h.Sum64()
	}
	var sign byte
	if bn.Large.Sign() < 0 {
		sign = 1
	}
	_, _ = h.Write([]byte{sign})
	_, _ = h.Write(bn.Large.Bytes())
	return h.Sum64()
}

// Interned deduplicates live heap BigInt objects by value hash.
type Interned struct {
	byHash   map[uint64]vm.Id
	collided []collidedEntry
}

type collidedEntry struct {
	hash uint64
	id   vm.Id
}

// NewInterned constructs an empty BigInt interner.
func NewInterned() *Interned {
	return &Interned{byHash: make(map[uint64]vm.Id, 16)}
}

// HeapBytes returns an estimated byte footprint of the interner tables.
func (in *Interned) HeapBytes() int {
	return len(in.byHash)*24 + cap(in.collided)*16
}

// Add inserts id under hash h into the interner.
func (in *Interned) Add(h uint64, id vm.Id) {
	// Store the first entry in byHash and overflow hash collisions to collided.
	if in.byHash == nil {
		in.byHash = make(map[uint64]vm.Id, 16)
	}
	if _, exists := in.byHash[h]; exists {
		in.collided = append(in.collided, collidedEntry{hash: h, id: id})
		return
	}
	in.byHash[h] = id
}

// Forget removes freed BigInt id of value bn from the interner.
func (in *Interned) Forget(id vm.Id, bn *BigNum) {
	// Remove from byHash (promoting any matching collision) or from collided.
	if in.byHash == nil {
		return
	}
	h := hashBigNum(bn)
	if cur, ok := in.byHash[h]; ok && cur == id {
		delete(in.byHash, h)
		for i, c := range in.collided {
			if c.hash == h {
				in.byHash[h] = c.id
				in.collided[i] = in.collided[len(in.collided)-1]
				in.collided = in.collided[:len(in.collided)-1]
				return
			}
		}
		return
	}
	for i, c := range in.collided {
		if c.id == id {
			in.collided[i] = in.collided[len(in.collided)-1]
			in.collided = in.collided[:len(in.collided)-1]
			return
		}
	}
}

// storeOf returns the VM's BigInt interner, initializing it on first use.
func storeOf(v *vm.VM) *Interned {
	// Return existing VM interner or lazily create one.
	if in, ok := v.BigIntStore.(*Interned); ok && in != nil {
		return in
	}
	in := NewInterned()
	v.BigIntStore = in
	return in
}

// bigNumOf returns the value of the heap BigInt object id, or nil if id is not one.
func bigNumOf(v *vm.VM, id vm.Id) *BigNum {
	obj := v.Obj(id)
	if obj == nil || obj.Kind != vm.ObjBigInt || obj.BigInt == nil {
		return nil
	}
	bn := bigNumFrom(obj.BigInt)
	return &bn
}

// findBig searches the interner for an existing heap object equal to bn.
func findBig(v *vm.VM, h uint64, bn *BigNum) (vm.Id, bool) {
	// Check primary slot first, then scan any hash-collision entries.
	in := storeOf(v)
	first, ok := in.byHash[h]
	if !ok {
		return 0, false
	}
	if existing := bigNumOf(v, first); existing != nil && existing.Equal(bn) {
		return first, true
	}
	for _, c := range in.collided {
		if c.hash == h {
			if existing := bigNumOf(v, c.id); existing != nil && existing.Equal(bn) {
				return c.id, true
			}
		}
	}
	return 0, false
}

// heapBig interns bn on the heap and returns its BigInt Value.
func heapBig(v *vm.VM, bn BigNum) vm.Value {
	// Reuse existing interned object when present, otherwise allocate and register.
	h := hashBigNum(&bn)
	if id, ok := findBig(v, h, &bn); ok {
		return vm.BigValue(id)
	}
	if bn.Kind == BigNumLarge {
		v.ChargeHeap(uint64(len(bn.Large.Bits()) * 8))
	}
	obj := vm.NewObj(vm.NoID, vm.ObjBigInt)
	obj.BigInt = bn.ToBig()
	id := v.Alloc(obj)
	storeOf(v).Add(h, id)
	return vm.BigValue(id)
}

// Big returns the arbitrary-precision *big.Int value of BigInt id, which may be
// inline or reference a heap BigInt object.
func Big(v *vm.VM, id vm.Id) *big.Int {
	return v.BigOf(vm.BigValue(id)).Int()
}

// bigOf returns the *big.Int value of the BigInt val, whatever its representation.
func bigOf(v *vm.VM, val vm.Value) *big.Int {
	return v.BigOf(val).Int()
}

// BigSmall constructs a BigInt Value from a 64-bit signed integer, using inline form when possible.
func BigSmall(v *vm.VM, n int64) vm.Value {
	// Encode small values inline without allocating a heap object.
	if n >= inlineMin && n <= inlineMax {
		return vm.BigValue(Inline | (vm.Id(uint32(n)) & ^Inline))
	}
	lo := uint64(n)
	var hi uint64
	if n < 0 {
		hi = ^uint64(0)
	}
	return heapBig(v, NewSmallBigNum(lo, hi))
}

// BigSmall128 constructs a BigInt Value from a 128-bit signed integer (lo, hi).
func BigSmall128(v *vm.VM, lo, hi uint64) vm.Value {
	// Check if the 128-bit value fits in the 31-bit inline range.
	// A negative value is inline only when hi is pure sign extension of a negative lo.
	if (hi == 0 && lo <= uint64(inlineMax)) || (hi == ^uint64(0) && int64(lo) < 0 && int64(lo) >= inlineMin) {
		return BigSmall(v, int64(lo))
	}
	return heapBig(v, NewSmallBigNum(lo, hi))
}

// BigVal constructs a BigInt Value from n without checking the size cap.
func BigVal(v *vm.VM, n *big.Int) vm.Value {
	// Use inline or 128-bit heap form when n fits, otherwise store as Large.
	if n.IsInt64() {
		return BigSmall(v, n.Int64())
	}
	if lo, hi, ok := bigToInt128(n); ok {
		return heapBig(v, NewSmallBigNum(lo, hi))
	}
	return heapBig(v, NewLargeBigNum(n))
}

// CheckedBig constructs a BigInt Value from n, returning a RangeError if n exceeds MaxBigIntBits.
func CheckedBig(v *vm.VM, n *big.Int) (vm.Value, error) {
	if !Fits(n) {
		return vm.UndefVal(), v.ThrowRangeError(TooBig)
	}
	return BigVal(v, n), nil
}

// BigText returns the base-10 string representation of BigInt id.
func BigText(v *vm.VM, id vm.Id) string {
	return Big(v, id).Text(10)
}

// BigToF64 converts a *big.Int to float64 with IEEE-754 round-to-nearest-even semantics.
func BigToF64(n *big.Int) float64 {
	// Zero converts directly; large values saturate to signed infinity.
	if n.Sign() == 0 {
		return 0
	}
	f, _ := new(big.Float).SetPrec(64).SetInt(n).Float64()
	if math.IsInf(f, 0) {
		if n.Sign() < 0 {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}
	return f
}

// InternRestored registers heap BigInts from index from onward; returns false on duplicate values.
func InternRestored(v *vm.VM, from int) bool {
	// Scan restored heap slots and reject duplicate canonical BigInt objects.
	in := storeOf(v)
	for id := from; id < v.Heap.Len(); id++ {
		if bn := bigNumOf(v, vm.Id(id)); bn != nil {
			h := hashBigNum(bn)
			if _, dup := findBig(v, h, bn); dup {
				return false
			}
			in.Add(h, vm.Id(id))
		}
	}
	return true
}

// BigBinary executes a binary operator where at least one operand is a BigInt.
func BigBinary(v *vm.VM, op vm.OpCode, a, b vm.Value) (vm.Value, error) {
	// Require both operands to be BigInts, then compute and enforce MaxBigIntBits.
	if a.Kind != vm.KindBig || b.Kind != vm.KindBig {
		return vm.UndefVal(), v.ThrowTypeError(mixErr)
	}
	x := bigOf(v, a)
	y := bigOf(v, b)
	res, err := bigOp(v, op, x, y)
	if err != nil {
		return vm.UndefVal(), err
	}
	return CheckedBig(v, res)
}

// bigOp computes an arbitrary-precision binary operator on x and y.
func bigOp(v *vm.VM, op vm.OpCode, x, y *big.Int) (*big.Int, error) {
	// Dispatch arithmetic, exponentiation, bitwise, and shift operators.
	switch op {
	case vm.OpAdd:
		return new(big.Int).Add(x, y), nil
	case vm.OpSub:
		return new(big.Int).Sub(x, y), nil
	case vm.OpMul:
		return new(big.Int).Mul(x, y), nil
	case vm.OpDiv, vm.OpMod:
		if y.Sign() == 0 {
			return nil, v.ThrowRangeError("Division by zero")
		}
		if op == vm.OpDiv {
			return new(big.Int).Quo(x, y), nil
		}
		return new(big.Int).Rem(x, y), nil
	case vm.OpPow:
		return bigPow(v, x, y)
	case vm.OpBitAnd:
		return new(big.Int).And(x, y), nil
	case vm.OpBitOr:
		return new(big.Int).Or(x, y), nil
	case vm.OpBitXor:
		return new(big.Int).Xor(x, y), nil
	case vm.OpShl:
		return shiftLeft(v, x, y)
	case vm.OpShr:
		return shiftLeft(v, x, new(big.Int).Neg(y))
	case vm.OpUShr:
		return nil, v.ThrowTypeError("BigInts have no unsigned right shift, use >> instead.")
	default:
		return nil, v.ThrowTypeError("Unsupported BigInt operator.")
	}
}

// bigPow computes x ** y with pre-computation size bounds.
func bigPow(v *vm.VM, x, y *big.Int) (*big.Int, error) {
	// Reject negative exponents and short-circuit trivial bases/exponents.
	if y.Sign() < 0 {
		return nil, v.ThrowRangeError("Exponent must be non-negative")
	}
	if y.Sign() == 0 {
		return big.NewInt(1), nil
	}
	if x.Sign() == 0 {
		return big.NewInt(0), nil
	}
	if x.Cmp(bigOne) == 0 || y.Cmp(bigOne) == 0 {
		return new(big.Int).Set(x), nil
	}
	if x.Cmp(bigMin1) == 0 {
		if y.Bit(0) == 0 {
			return big.NewInt(1), nil
		}
		return big.NewInt(-1), nil
	}

	// Estimate result bit width before computing exponentiation.
	if !y.IsUint64() {
		return nil, v.ThrowRangeError(TooBig)
	}
	exp := y.Uint64()
	if exp >= MaxBigIntBits {
		return nil, v.ThrowRangeError(TooBig)
	}
	baseBits := uint64(x.BitLen())
	if baseBits > 1 && (baseBits-1) > MaxBigIntBits/exp {
		return nil, v.ThrowRangeError(TooBig)
	}
	return new(big.Int).Exp(x, y, nil), nil
}

// shiftLeft shifts x left by by (or arithmetic right when by is negative).
func shiftLeft(v *vm.VM, x, by *big.Int) (*big.Int, error) {
	// Handle zero base and right-shifts with two's complement floor semantics.
	if x.Sign() == 0 || by.Sign() <= 0 {
		if x.Sign() == 0 || by.Sign() == 0 {
			return new(big.Int).Set(x), nil
		}
		absBy := new(big.Int).Abs(by)
		if !absBy.IsUint64() || absBy.Uint64() > uint64(x.BitLen()) {
			if x.Sign() < 0 {
				return big.NewInt(-1), nil
			}
			return big.NewInt(0), nil
		}
		// math/big.Int.Rsh implements two's-complement arithmetic right shift.
		return new(big.Int).Rsh(x, uint(absBy.Uint64())), nil
	}

	// Guard left-shift count against MaxBigIntBits before allocating. A shift of
	// exactly MaxBigIntBits can still produce -2^MaxBigIntBits (when x == -1),
	// so the exact bound is checked by Fits.
	if !by.IsUint64() {
		return nil, v.ThrowRangeError(TooBig)
	}
	shift := by.Uint64()
	if shift > MaxBigIntBits || uint64(x.BitLen())+shift > MaxBigIntBits+1 {
		return nil, v.ThrowRangeError(TooBig)
	}
	return new(big.Int).Lsh(x, uint(shift)), nil
}

// BigUnary executes unary -, ~, ++, or -- on BigInt id.
func BigUnary(v *vm.VM, op vm.OpCode, id vm.Id) (vm.Value, error) {
	// Apply unary arithmetic or bitwise complement and enforce MaxBigIntBits.
	x := Big(v, id)
	var n *big.Int
	switch op {
	case vm.OpNeg:
		n = new(big.Int).Neg(x)
	case vm.OpBitNot:
		n = new(big.Int).Not(x)
	case vm.OpInc:
		n = new(big.Int).Add(x, bigOne)
	default:
		n = new(big.Int).Sub(x, bigOne)
	}
	return CheckedBig(v, n)
}

// BigCompare orders primitives where at least one is a BigInt.
// Returns (cmp, true, nil) when ordered, or (0, false, nil) for NaN or non-integer strings.
func BigCompare(v *vm.VM, a, b vm.Value) (int, bool, error) {
	// Convert both operands to numeric (BigInt or float64) and compare mathematically.
	na, err := toNumeric(v, a)
	if err != nil {
		return 0, false, err
	}
	nb, err := toNumeric(v, b)
	if err != nil {
		return 0, false, err
	}
	if na.isBig && nb.isBig {
		return na.big.Cmp(nb.big), true, nil
	}
	if na.isBig {
		c, ok := cmpBigNum(na.big, nb.num)
		return c, ok, nil
	}
	if nb.isBig {
		c, ok := cmpBigNum(nb.big, na.num)
		return -c, ok, nil
	}

	// Fallback when both operands reduced to floating-point numbers.
	if math.IsNaN(na.num) || math.IsNaN(nb.num) {
		return 0, false, nil
	}
	if na.num < nb.num {
		return -1, true, nil
	}
	if na.num > nb.num {
		return 1, true, nil
	}
	return 0, true, nil
}

// BigLessThan implements relational < when at least one operand is a BigInt.
func BigLessThan(v *vm.VM, a, b vm.Value) (bool, bool, error) {
	c, ok, err := BigCompare(v, a, b)
	if err != nil || !ok {
		return false, false, err
	}
	return c < 0, true, nil
}

// BigLooseEq implements abstract equality == when one operand is a BigInt.
func BigLooseEq(v *vm.VM, a, b vm.Value) (bool, error) {
	// BigInts are never loosely equal to null, undefined, or symbols; objects
	// compare via their primitive value (IsLooselyEqual steps 11-12).
	for _, x := range []vm.Value{a, b} {
		switch x.Kind {
		case vm.KindUndef, vm.KindNull, vm.KindUninit, vm.KindSym:
			return false, nil
		}
	}
	if a.Kind == vm.KindObj {
		prim, err := v.ToPrimitive(a, vm.HintDefault)
		if err != nil {
			return false, err
		}
		return BigLooseEq(v, prim, b)
	}
	if b.Kind == vm.KindObj {
		prim, err := v.ToPrimitive(b, vm.HintDefault)
		if err != nil {
			return false, err
		}
		return BigLooseEq(v, a, prim)
	}
	c, ok, err := BigCompare(v, a, b)
	if err != nil || !ok {
		return false, err
	}
	return c == 0, nil
}

type numeric struct {
	isBig bool
	big   *big.Int
	num   float64
}

func toNumeric(v *vm.VM, val vm.Value) (numeric, error) {
	// Parse strings as BigInt literals; convert other non-BigInt primitives via ToNumber.
	switch val.Kind {
	case vm.KindBig:
		return numeric{isBig: true, big: bigOf(v, val)}, nil
	case vm.KindStr:
		return textNumeric(v.Text(val.Str)), nil
	default:
		n, err := v.ToNumber(val)
		if err != nil {
			return numeric{}, err
		}
		return numeric{num: n}, nil
	}
}

func cmpBigNum(x *big.Int, n float64) (int, bool) {
	// Handle NaN and infinities, then compare against integer truncation and fractional residue.
	if math.IsNaN(n) {
		return 0, false
	}
	if math.IsInf(n, 1) {
		return -1, true
	}
	if math.IsInf(n, -1) {
		return 1, true
	}
	trunc := math.Trunc(n)
	intPart, _ := new(big.Float).SetFloat64(trunc).Int(nil)
	if c := x.Cmp(intPart); c != 0 {
		return c, true
	}
	frac := n - trunc
	if frac > 0 {
		return -1, true
	}
	if frac < 0 {
		return 1, true
	}
	return 0, true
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

func textNumeric(text string) numeric {
	// Parse text for BigInt comparison without materializing oversized integers.
	trimmed := strings.TrimFunc(text, vm.IsJSWhitespace)
	if !bigintSyntax(trimmed) {
		return numeric{num: math.NaN()}
	}
	radix, neg, digits := radixDigits(trimmed)
	digits = strings.TrimLeft(digits, "0")
	if digits == "" {
		return numeric{isBig: true, big: big.NewInt(0)}
	}
	var bitsPerDigit float64
	switch radix {
	case 16:
		bitsPerDigit = 4
	case 8:
		bitsPerDigit = 3
	case 2:
		bitsPerDigit = 1
	default:
		bitsPerDigit = math.Log2(10)
	}
	if float64(len(digits)-1)*bitsPerDigit >= float64(MaxBigIntBits) {
		if neg {
			return numeric{num: math.Inf(-1)}
		}
		return numeric{num: math.Inf(1)}
	}
	n, _ := new(big.Int).SetString(digits, radix)
	if neg {
		n.Neg(n)
	}
	return numeric{isBig: true, big: n}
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
		return stringToBig(v, v.Text(val.Str))
	default:
		return vm.UndefVal(), v.ThrowTypeError(fmt.Sprintf("Cannot convert %s to a BigInt.", describe(v, val)))
	}
}

func stringToBig(v *vm.VM, text string) (vm.Value, error) {
	// Validate syntax and digit length cap before parsing into a BigInt.
	trimmed := strings.TrimFunc(text, vm.IsJSWhitespace)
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
	ctorId := ctorVal.Obj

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

func bigintCall(v *vm.VM, this vm.Value, args []vm.Value, _ vm.Id) (vm.Value, error) {
	if this.IsUninit() {
		return vm.UndefVal(), v.ThrowTypeError("BigInt is not a constructor.")
	}
	// Coerce objects to primitives, convert exact integer numbers, or delegate to BigIntOf.
	raw := vm.Arg(args, 0)
	prim, err := v.ToPrimitive(raw, vm.HintNumber)
	if err != nil {
		return vm.UndefVal(), err
	}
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
}

func wrapBits(v *vm.VM, args []vm.Value, signed bool) (vm.Value, error) {
	// Validate bit width as a safe non-negative integer and coerce value to BigInt.
	// Per spec, ToIndex(bits) (including its RangeError) runs before ToBigInt(bigint).
	bitsPrim, err := v.ToPrimitive(vm.Arg(args, 0), vm.HintNumber)
	if err != nil {
		return vm.UndefVal(), err
	}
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
	valPrim, err := v.ToPrimitive(vm.Arg(args, 1), vm.HintNumber)
	if err != nil {
		return vm.UndefVal(), err
	}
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
	if this.Kind == vm.KindBig {
		return bigOf(v, this), nil
	}
	return nil, v.ThrowTypeError(fmt.Sprintf("BigInt.prototype.%s requires that 'this' be a BigInt.", name))
}

func toLocaleString(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
	n, err := thisBig(v, this, "toLocaleString")
	if err != nil {
		return vm.UndefVal(), err
	}
	return v.StrVal(n.Text(10)), nil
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
	return this, nil
}

// describe renders val for use in conversion error messages.
func describe(v *vm.VM, val vm.Value) string {
	switch val.Kind {
	case vm.KindStr:
		return vm.QuoteString(v.Text(val.Str))
	case vm.KindNum:
		return vm.NumToString(val.Num)
	case vm.KindBig:
		return bigOf(v, val).Text(10) + "n"
	case vm.KindSym:
		return "Symbol()"
	case vm.KindUndef:
		return "undefined"
	case vm.KindNull:
		return "null"
	case vm.KindBool:
		if val.Bool {
			return "true"
		}
		return "false"
	}
	return "[object Object]"
}
