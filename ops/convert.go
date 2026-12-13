package ops

import (
	"fmt"
	"math"
	"math/big"
	"strings"
	"unicode"

	"github.com/aperturerobotics/isojs/value"
)

// Hint selects the preferred primitive conversion target for ToPrimitive.
type Hint uint8

const (
	// HintDefault is the hint to use when the operation has no preference.
	HintDefault Hint = iota
	// HintNumber is the hint to prefer a number.
	HintNumber
	// HintString is the hint to prefer a string.
	HintString
)

// Name returns the string hint passed to Symbol.toPrimitive.
func (h Hint) Name() string {
	switch h {
	case HintNumber:
		return "number"
	case HintString:
		return "string"
	default:
		return "default"
	}
}

// ---------- data guards ----------

// IsOpaqueOperand reports whether v is a non-data opaque object (function, promise, generator,
// iterator, or namespace path) that operators reject and ToPrimitive preserves as-is.
func (vm *VM) IsOpaqueOperand(v Value) bool {
	if v.Tag != TagObj {
		return false
	}
	return vm.Heap.Get(v.ID).IsOpaqueKind()
}

func (vm *VM) opaqueText(id ID) string {
	o := vm.Heap.Get(id)
	switch o.Kind {
	case KindNamespace:
		return "[object Object]"
	case KindPromise:
		return "[object Promise]"
	case KindGenerator, KindAsyncGenerator, KindIterHelper:
		return "[object Generator]"
	case KindAsyncFromSync:
		return "[object AsyncFromSyncIterator]"
	case KindArrayIter:
		return "[object Array Iterator]"
	case KindMapIter:
		return "[object Map Iterator]"
	case KindStrIter:
		return "[object String Iterator]"
	default:
		if o.IsCallable() {
			return "[object Function]"
		}
		if o.Tag != "" {
			return fmt.Sprintf("[object %s]", o.Tag)
		}
		return "[object Iterator]"
	}
}

// DataOperand rejects opaque operands with an InvalidDataValue error using msg.
func (vm *VM) DataOperand(v Value, msg string) error {
	if vm.IsOpaqueOperand(v) {
		return vm.invalidData(msg)
	}
	return nil
}

// DataOperands rejects any opaque operand in a binary operation.
func (vm *VM) DataOperands(a, b Value) error {
	if vm.IsOpaqueOperand(a) || vm.IsOpaqueOperand(b) {
		return vm.invalidData("Binary operators require data values.")
	}
	return nil
}

// LooseEqOperands allows object-to-object and nullish comparisons without coercion,
// rejecting mixed opaque-vs-data comparisons.
func (vm *VM) LooseEqOperands(a, b Value) error {
	if a.Tag == TagObj && b.Tag == TagObj {
		return nil
	}
	if a.IsNullish() || b.IsNullish() {
		return nil
	}
	return vm.DataOperands(a, b)
}

// ---------- conversions ----------

// Truthy implements ECMAScript ToBoolean.
func (vm *VM) Truthy(v Value) bool {
	switch v.Tag {
	case TagBool:
		return v.Bool
	case TagNum:
		return v.Num != 0 && !math.IsNaN(v.Num)
	case TagStr:
		return len(vm.Atoms.Get(v.Str)) > 0
	case TagBig:
		return vm.Heap.BigInts[v.ID].Sign() != 0
	case TagObj, TagSym:
		return true
	default:
		return false
	}
}

// IsCallable reports whether v is a callable function object.
func (vm *VM) IsCallable(v Value) bool {
	return v.Tag == TagObj && vm.Heap.Get(v.ID).IsCallable()
}

// TypeOf implements the JavaScript typeof operator.
func (vm *VM) TypeOf(v Value) string {
	switch v.Tag {
	case TagUndef, TagUninit:
		return "undefined"
	case TagNull:
		return "object"
	case TagBool:
		return "boolean"
	case TagNum:
		return "number"
	case TagStr:
		return "string"
	case TagSym:
		return "symbol"
	case TagBig:
		return "bigint"
	case TagObj:
		if vm.IsCallable(v) {
			return "function"
		}
		return "object"
	default:
		return "undefined"
	}
}

func (vm *VM) quietString(v Value) string {
	// Convert to string inline without triggering restartable conversions.
	prev := vm.ConvertOK
	vm.ConvertOK = false
	sid, err := vm.StringOf(v)
	vm.ConvertOK = prev
	if err != nil {
		return ""
	}
	return vm.Atoms.Get(sid)
}

func (vm *VM) operandNumber(p Value) (float64, error) {
	if p.Tag == TagSym {
		return 0, vm.typeError("Cannot convert a symbol to a number")
	}
	return vm.NumberOf(p)
}

// NumberOf implements ECMAScript ToNumber.
func (vm *VM) NumberOf(v Value) (float64, error) {
	switch v.Tag {
	case TagNum:
		return v.Num, nil
	case TagStr:
		return value.StrToNum(vm.Atoms.Get(v.Str)), nil
	case TagBool:
		if v.Bool {
			return 1, nil
		}
		return 0, nil
	case TagNull:
		return 0, nil
	case TagUndef, TagUninit:
		return math.NaN(), nil
	case TagSym:
		return 0, vm.typeError("Cannot convert a symbol to a number.")
	case TagBig:
		return 0, vm.typeError("Cannot convert a BigInt value to a number.")
	case TagObj:
		if vm.IsOpaqueOperand(v) {
			return math.NaN(), nil
		}
		p, err := vm.PrimitiveOf(v, HintNumber)
		if err != nil {
			return 0, err
		}
		return vm.NumberOf(p)
	default:
		return math.NaN(), nil
	}
}

// StringOf implements ECMAScript ToString, returning the StrID of the resulting string.
func (vm *VM) StringOf(v Value) (StrID, error) {
	switch v.Tag {
	case TagStr:
		return v.Str, nil
	case TagNum:
		if v.Num >= 0 && v.Num < 10 && math.Trunc(v.Num) == v.Num {
			return vm.CharStrs['0'+int(v.Num)], nil
		}
		return vm.Atoms.AllocStr(value.NumToString(v.Num)), nil
	case TagBool:
		if v.Bool {
			return vm.StaticID("true"), nil
		}
		return vm.StaticID("false"), nil
	case TagNull:
		return vm.StaticID("null"), nil
	case TagUndef, TagUninit:
		return vm.StaticID("undefined"), nil
	case TagSym:
		return vm.StaticID(symbolText(v.Sym)), nil
	case TagBig:
		return vm.Atoms.AllocStr(vm.Heap.BigInts[v.ID].String()), nil
	case TagObj:
		if vm.IsOpaqueOperand(v) {
			o := vm.Heap.Get(v.ID)
			if o.IsCallable() && !vm.isNamespace(v.ID) {
				name := vm.Atoms.Text(o.FuncName)
				return vm.Atoms.AllocStr(fmt.Sprintf("function %s() { [native code] }", name)), nil
			}
			return vm.StaticID(vm.opaqueText(v.ID)), nil
		}
		p, err := vm.PrimitiveOf(v, HintString)
		if err != nil {
			return 0, err
		}
		return vm.StringOf(p)
	default:
		return vm.StaticID("undefined"), nil
	}
}

// LookupMapKey converts v to a canonical MapKey without interning previously unseen strings.
func (vm *VM) LookupMapKey(v Value) (MapKey, bool) {
	switch v.Tag {
	case TagUndef, TagUninit:
		return MapKey{Kind: MapKeyUndef}, true
	case TagNull:
		return MapKey{Kind: MapKeyNull}, true
	case TagBool:
		return MapKey{Kind: MapKeyBool, Bool: v.Bool}, true
	case TagNum:
		// Normalize -0 to +0 and canonicalize NaN bit patterns for SameValueZero.
		n := v.Num
		if n == 0 {
			n = 0
		}
		var bits uint64
		if math.IsNaN(n) {
			bits = math.Float64bits(math.NaN())
		} else {
			bits = math.Float64bits(n)
		}
		return MapKey{Kind: MapKeyNum, Bits: bits}, true
	case TagStr:
		atom, ok := vm.Atoms.Lookup(vm.Atoms.Get(v.Str))
		if !ok {
			return MapKey{}, false
		}
		return MapKey{Kind: MapKeyStr, Atom: atom}, true
	case TagObj, TagBig:
		return MapKey{Kind: MapKeyObj, ID: v.ID}, true
	case TagSym:
		return MapKey{Kind: MapKeySym, Atom: v.Sym}, true
	default:
		return MapKey{Kind: MapKeyUndef}, true
	}
}

// MapKey converts v to a canonical MapKey, interning strings as needed.
func (vm *VM) MapKey(v Value) MapKey {
	// Intern string keys so equal strings share the same canonical MapKey.
	if v.Tag == TagStr {
		return MapKey{Kind: MapKeyStr, Atom: vm.Atoms.InternID(v.Str)}
	}
	mk, ok := vm.LookupMapKey(v)
	if !ok {
		return MapKey{Kind: MapKeyUndef}
	}
	return mk
}

// MapEntryKey returns the runtime Value stored in a Map or Set entry for key.
func (vm *VM) MapEntryKey(key MapKey, k Value) Value {
	if key.Kind == MapKeyStr {
		return vm.atomVal(key.Atom)
	}
	return k
}

func (vm *VM) bigintProto() ID {
	vm.Realm.BigIntLoaded = true
	return vm.Realm.BigIntProto
}

// StaticID interns s as an atom and returns its backing StrID.
func (vm *VM) StaticID(s string) StrID {
	a := vm.Atoms.Intern(s)
	return vm.Atoms.AtomStr(a)
}

// PrimitiveOf implements ECMAScript ToPrimitive with Symbol.toPrimitive, valueOf, and toString.
func (vm *VM) PrimitiveOf(v Value, hint Hint) (Value, error) {
	// Primitives, namespaces, and opaque values bypass method-based conversion.
	if v.Tag != TagObj {
		return v, nil
	}
	id := v.ID
	if vm.isNamespace(id) {
		return v, nil
	}
	vm.Fuel(1)
	if vm.IsOpaqueOperand(v) {
		return v, nil
	}

	// Consult Symbol.toPrimitive before ordinary valueOf/toString conversion.
	exoticToPrim, err := vm.getCalling(id, SymToPrimitive)
	if err != nil {
		return Value{}, err
	}
	if !exoticToPrim.IsNullish() {
		if !vm.IsCallable(exoticToPrim) {
			return Value{}, vm.typeError("Symbol.toPrimitive must be a function.")
		}
		h := StrVal(vm.StaticID(hint.Name()))
		res, err := vm.callCounted(exoticToPrim, v, []Value{h})
		if err != nil {
			return Value{}, err
		}
		if res.Tag == TagObj {
			return Value{}, vm.typeError("Cannot convert object to primitive value.")
		}
		return res, nil
	}

	// Fall back to OrdinaryToPrimitive; Date prefers string when hint is default.
	effectiveHint := hint
	if effectiveHint == HintDefault && vm.Heap.Get(id).Kind == KindDate {
		effectiveHint = HintString
	}
	order := [2]Atom{vm.Names.ValueOf, vm.Names.ToString}
	if effectiveHint == HintString {
		order = [2]Atom{vm.Names.ToString, vm.Names.ValueOf}
	}
	for _, methodKey := range order {
		fn, err := vm.getCalling(id, methodKey)
		if err != nil {
			return Value{}, err
		}
		if vm.IsCallable(fn) {
			res, err := vm.callCounted(fn, v, nil)
			if err != nil {
				return Value{}, err
			}
			if res.Tag != TagObj {
				return res, nil
			}
		}
	}
	return Value{}, vm.typeError("Cannot convert object to primitive value.")
}

// OpPrimitive converts an operand of a binary operator, charging fuel when the partner is an object.
func (vm *VM) OpPrimitive(v, other Value, hint Hint) (Value, error) {
	if v.Tag != TagObj && other.Tag == TagObj {
		vm.Fuel(1)
	}
	return vm.PrimitiveOf(v, hint)
}

func (vm *VM) concatStrings(x, y string) (Value, error) {
	if len(x)+len(y) > MaxStringLen {
		return Value{}, vm.rangeError("Invalid string length")
	}
	return vm.NewString(x + y), nil
}

func (vm *VM) concatIDs(x, y StrID) (Value, error) {
	return vm.concatStrings(vm.Atoms.Get(x), vm.Atoms.Get(y))
}

func (vm *VM) bigBinary(op ArithOp, pa, pb Value) (Value, error) {
	// Both operands must be BigInts; the result is a new BigInt, and division or
	// remainder by zero is a RangeError.
	if pa.Tag != TagBig || pb.Tag != TagBig {
		return Value{}, vm.typeError("Cannot mix BigInt and other types, use explicit conversions.")
	}
	x := vm.Heap.BigInts[pa.ID]
	y := vm.Heap.BigInts[pb.ID]
	res := new(big.Int)
	switch op {
	case ArithAdd:
		res.Add(x, y)
	case ArithSub:
		res.Sub(x, y)
	case ArithMul:
		res.Mul(x, y)
	case ArithDiv:
		if y.Sign() == 0 {
			return Value{}, vm.rangeError("Division by zero")
		}
		res.Quo(x, y)
	case ArithMod:
		if y.Sign() == 0 {
			return Value{}, vm.rangeError("Division by zero")
		}
		res.Rem(x, y)
	}
	return vm.NewBigInt(res), nil
}

// Add implements the JavaScript '+' operator (numeric addition, BigInt addition, or string concatenation).
func (vm *VM) Add(a, b Value) (Value, error) {
	// Fast paths for primitive numeric and string combinations.
	switch {
	case a.Tag == TagNum && b.Tag == TagNum:
		return NumVal(a.Num + b.Num), nil
	case a.Tag == TagStr && b.Tag == TagStr:
		return vm.concatIDs(a.Str, b.Str)
	case a.Tag == TagStr && b.Tag == TagNum:
		return vm.concatStrings(vm.Atoms.Get(a.Str), value.NumToString(b.Num))
	case a.Tag == TagNum && b.Tag == TagStr:
		return vm.concatStrings(value.NumToString(a.Num), vm.Atoms.Get(b.Str))
	}

	// Convert both operands to primitives in order, since either conversion may
	// throw.
	if err := vm.DataOperands(a, b); err != nil {
		return Value{}, err
	}
	pa, err := vm.OpPrimitive(a, b, HintDefault)
	if err != nil {
		return Value{}, err
	}
	pb, err := vm.OpPrimitive(b, a, HintDefault)
	if err != nil {
		return Value{}, err
	}

	// Concatenate as strings when either primitive is a string; symbols cannot be
	// converted.
	if pa.Tag == TagStr || pb.Tag == TagStr {
		if pa.Tag == TagSym || pb.Tag == TagSym {
			return Value{}, vm.typeError("Cannot convert a symbol to a string")
		}
		x, err := vm.StringOf(pa)
		if err != nil {
			return Value{}, err
		}
		y, err := vm.StringOf(pb)
		if err != nil {
			return Value{}, err
		}
		return vm.concatIDs(x, y)
	}

	// Add as BigInts when either primitive is a BigInt, which also rejects mixing
	// them with numbers.
	if pa.Tag == TagBig || pb.Tag == TagBig {
		return vm.bigBinary(ArithAdd, pa, pb)
	}

	// Otherwise add the primitives as numbers.
	x, err := vm.operandNumber(pa)
	if err != nil {
		return Value{}, err
	}
	y, err := vm.operandNumber(pb)
	if err != nil {
		return Value{}, err
	}
	return NumVal(x + y), nil
}

// Arith evaluates a binary arithmetic or relational operator on a and b.
func (vm *VM) Arith(op ArithOp, a, b Value) (Value, error) {
	if op != ArithAdd && op != ArithStrictEq && op != ArithStrictNe {
		if err := vm.DataOperands(a, b); err != nil {
			return Value{}, err
		}
	}
	switch op {
	case ArithAdd:
		return vm.Add(a, b)
	case ArithSub, ArithMul, ArithDiv, ArithMod:
		pa, err := vm.OpPrimitive(a, b, HintNumber)
		if err != nil {
			return Value{}, err
		}
		pb, err := vm.OpPrimitive(b, a, HintNumber)
		if err != nil {
			return Value{}, err
		}
		if pa.Tag == TagBig || pb.Tag == TagBig {
			return vm.bigBinary(op, pa, pb)
		}
		x, err := vm.operandNumber(pa)
		if err != nil {
			return Value{}, err
		}
		y, err := vm.operandNumber(pb)
		if err != nil {
			return Value{}, err
		}
		switch op {
		case ArithSub:
			return NumVal(x - y), nil
		case ArithMul:
			return NumVal(x * y), nil
		case ArithDiv:
			return NumVal(x / y), nil
		default:
			return NumVal(math.Mod(x, y)), nil
		}
	case ArithLt:
		lt, ok, err := vm.LessThan(a, b, true)
		if err != nil {
			return Value{}, err
		}
		return BoolVal(ok && lt), nil
	case ArithGt:
		lt, ok, err := vm.LessThan(b, a, false)
		if err != nil {
			return Value{}, err
		}
		return BoolVal(ok && lt), nil
	case ArithLe:
		lt, ok, err := vm.LessThan(b, a, false)
		if err != nil {
			return Value{}, err
		}
		return BoolVal(ok && !lt), nil
	case ArithGe:
		lt, ok, err := vm.LessThan(a, b, true)
		if err != nil {
			return Value{}, err
		}
		return BoolVal(ok && !lt), nil
	case ArithStrictEq:
		return BoolVal(vm.strictEq(a, b)), nil
	case ArithStrictNe:
		return BoolVal(!vm.strictEq(a, b)), nil
	default:
		return UndefVal(), nil
	}
}

// parseJSBigInt implements ECMAScript StringToBigInt without accepting Go underscores or legacy octal.
func parseJSBigInt(s string) (*big.Int, bool) {
	// Trim ECMAScript whitespace and line terminators; empty input parses to 0n.
	s = strings.TrimFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\uFEFF' || r == '\u2028' || r == '\u2029'
	})
	if s == "" {
		return new(big.Int), true
	}

	// Parse unsigned 0x/0o/0b literals strictly, without signs or digit separators.
	if len(s) >= 2 && s[0] == '0' {
		var base int
		switch s[1] {
		case 'x', 'X':
			base = 16
		case 'o', 'O':
			base = 8
		case 'b', 'B':
			base = 2
		}
		if base != 0 {
			digits := s[2:]
			if len(digits) == 0 || strings.ContainsRune(digits, '_') || digits[0] == '+' || digits[0] == '-' {
				return nil, false
			}
			return new(big.Int).SetString(digits, base)
		}
	}

	// Otherwise require an optional sign followed by one or more ASCII decimal digits.
	digits := s
	if digits[0] == '+' || digits[0] == '-' {
		digits = digits[1:]
	}
	if len(digits) == 0 {
		return nil, false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return nil, false
		}
	}
	return new(big.Int).SetString(s, 10)
}

func (vm *VM) bigLessThan(pa, pb Value) (bool, bool, error) {
	// Two BigInts compare directly.
	if pa.Tag == TagBig && pb.Tag == TagBig {
		return vm.Heap.BigInts[pa.ID].Cmp(vm.Heap.BigInts[pb.ID]) < 0, true, nil
	}

	// Extract the BigInt and its partner, keeping operand order for the final comparison.
	bigOnLeft := pa.Tag == TagBig
	var bigVal *big.Int
	var other Value
	if bigOnLeft {
		bigVal = vm.Heap.BigInts[pa.ID]
		other = pb
	} else {
		bigVal = vm.Heap.BigInts[pb.ID]
		other = pa
	}

	// Compare BigInt against String using exact StringToBigInt semantics.
	if other.Tag == TagStr {
		parsed, ok := parseJSBigInt(vm.Atoms.Get(other.Str))
		if !ok {
			return false, false, nil
		}
		cmp := bigVal.Cmp(parsed)
		if bigOnLeft {
			return cmp < 0, true, nil
		}
		return cmp > 0, true, nil
	}

	// Compare the BigInt with a Number exactly, as rationals; NaN is unordered and infinities order by sign.
	numVal, err := vm.operandNumber(other)
	if err != nil {
		return false, false, err
	}
	if math.IsNaN(numVal) {
		return false, false, nil
	}
	if math.IsInf(numVal, 1) {
		return bigOnLeft, true, nil
	}
	if math.IsInf(numVal, -1) {
		return !bigOnLeft, true, nil
	}

	// Compare the two as exact rationals, ordering the BigInt by which side it
	// came from.
	bigRat := new(big.Rat).SetInt(bigVal)
	numRat := new(big.Rat).SetFloat64(numVal)
	cmp := bigRat.Cmp(numRat)
	if bigOnLeft {
		return cmp < 0, true, nil
	}
	return cmp > 0, true, nil
}

// LessThan implements ECMAScript IsLessThan, returning (less, valid, err) where valid=false indicates NaN.
func (vm *VM) LessThan(a, b Value, leftFirst bool) (bool, bool, error) {
	// Convert both operands to numbers in the order the caller asked for, since
	// conversion has effects.
	var pa, pb Value
	var err error
	if leftFirst {
		pa, err = vm.OpPrimitive(a, b, HintNumber)
		if err != nil {
			return false, false, err
		}
		pb, err = vm.OpPrimitive(b, a, HintNumber)
		if err != nil {
			return false, false, err
		}
	} else {
		pb, err = vm.OpPrimitive(b, a, HintNumber)
		if err != nil {
			return false, false, err
		}
		pa, err = vm.OpPrimitive(a, b, HintNumber)
		if err != nil {
			return false, false, err
		}
	}

	// Two strings compare by UTF-16 code units, and a BigInt operand takes the
	// mixed comparison.
	if pa.Tag == TagStr && pb.Tag == TagStr {
		return Cmp16(vm.Atoms.Get(pa.Str), vm.Atoms.Get(pb.Str)) < 0, true, nil
	}
	if pa.Tag == TagBig || pb.Tag == TagBig {
		return vm.bigLessThan(pa, pb)
	}

	// Otherwise compare as numbers, where NaN is unordered.
	x, err := vm.operandNumber(pa)
	if err != nil {
		return false, false, err
	}
	y, err := vm.operandNumber(pb)
	if err != nil {
		return false, false, err
	}
	if math.IsNaN(x) || math.IsNaN(y) {
		return false, false, nil
	}
	return x < y, true, nil
}

func (vm *VM) bigLooseEq(a, b Value) (bool, error) {
	// Pick out the BigInt and its partner, then compare for equality by the
	// partner's type: a string parses as a BigInt, and a number must be a finite
	// integer.
	var bigVal *big.Int
	var other Value
	if a.Tag == TagBig {
		bigVal = vm.Heap.BigInts[a.ID]
		other = b
	} else {
		bigVal = vm.Heap.BigInts[b.ID]
		other = a
	}
	if other.Tag == TagStr {
		parsed, ok := parseJSBigInt(vm.Atoms.Get(other.Str))
		if !ok {
			return false, nil
		}
		return bigVal.Cmp(parsed) == 0, nil
	}
	if other.Tag == TagNum {
		if math.IsNaN(other.Num) || math.IsInf(other.Num, 0) || math.Trunc(other.Num) != other.Num {
			return false, nil
		}
		otherRat := new(big.Rat).SetFloat64(other.Num)
		return new(big.Rat).SetInt(bigVal).Cmp(otherRat) == 0, nil
	}
	return false, nil
}

// LooseEq implements ECMAScript Abstract Equality Comparison (==).
func (vm *VM) LooseEq(a, b Value) (bool, error) {
	if a.IsNullish() && b.IsNullish() {
		return true, nil
	}
	if a.IsNullish() || b.IsNullish() {
		return false, nil
	}
	switch {
	case a.Tag == TagNum && b.Tag == TagStr:
		return a.Num == value.StrToNum(vm.Atoms.Get(b.Str)), nil
	case a.Tag == TagStr && b.Tag == TagNum:
		return value.StrToNum(vm.Atoms.Get(a.Str)) == b.Num, nil
	case a.Tag == TagStr && b.Tag == TagStr:
		return vm.Atoms.Get(a.Str) == vm.Atoms.Get(b.Str), nil
	case a.Tag == TagBool:
		n := 0.0
		if a.Bool {
			n = 1.0
		}
		return vm.LooseEq(NumVal(n), b)
	case b.Tag == TagBool:
		n := 0.0
		if b.Bool {
			n = 1.0
		}
		return vm.LooseEq(a, NumVal(n))
	case (a.Tag == TagBig && (b.Tag == TagNum || b.Tag == TagStr)) ||
		(b.Tag == TagBig && (a.Tag == TagNum || a.Tag == TagStr)):
		return vm.bigLooseEq(a, b)
	case a.Tag == TagObj && (b.Tag == TagNum || b.Tag == TagStr || b.Tag == TagSym || b.Tag == TagBig):
		p, err := vm.PrimitiveOf(a, HintDefault)
		if err != nil {
			return false, err
		}
		vm.Fuel(1)
		if p.Tag == TagObj {
			return false, nil
		}
		return vm.LooseEq(p, b)
	case b.Tag == TagObj && (a.Tag == TagNum || a.Tag == TagStr || a.Tag == TagSym || a.Tag == TagBig):
		vm.Fuel(1)
		p, err := vm.PrimitiveOf(b, HintDefault)
		if err != nil {
			return false, err
		}
		if p.Tag == TagObj {
			return false, nil
		}
		return vm.LooseEq(a, p)
	default:
		return vm.strictEq(a, b), nil
	}
}

// ErrorText extracts the message text of an Error object, or formats any other value.
func (vm *VM) ErrorText(e Value) string {
	if e.Tag == TagObj && vm.Heap.Get(e.ID).Kind == KindError {
		msg := vm.GetObj(e.ID, vm.Names.Message)
		if msg.Tag == TagStr {
			return vm.Atoms.Get(msg.Str)
		}
	}
	return vm.quietString(e)
}

// DescribeData returns a human-readable description of v for diagnostic messages.
func (vm *VM) DescribeData(v Value) string {
	switch v.Tag {
	case TagNull:
		return "null"
	case TagUndef, TagUninit:
		return "undefined"
	case TagBool:
		return "a boolean"
	case TagNum:
		return "a number"
	case TagStr:
		return "a string"
	case TagSym:
		return "a symbol"
	case TagBig:
		return "a bigint"
	case TagObj:
		o := vm.Heap.Get(v.ID)
		switch o.Kind {
		case KindArray:
			return "an array"
		case KindDate:
			return "a Date"
		case KindPromise:
			return "a Promise"
		case KindMap:
			return "a Map"
		case KindSet:
			return "a Set"
		case KindError:
			return "an Error"
		default:
			if o.IsCallable() {
				return "a function"
			}
			return "a data object"
		}
	default:
		return "a value"
	}
}
