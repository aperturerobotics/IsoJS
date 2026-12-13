package bigint_test

import (
	"math"
	"math/big"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/builtins/bigint"
	"github.com/aperturerobotics/isojs/vm"
)

func setupVM() *vm.VM {
	v := vm.NewDefault()
	bigint.Setup(v)
	return v
}

func TestInlineAndHeapInterning(t *testing.T) {
	// Verify inline encoding for 31-bit signed values and heap interning for larger values.
	v := setupVM()

	smallPos := bigint.BigSmall(v, 42)
	if bigint.OnHeap(smallPos.Obj) {
		t.Fatalf("expected 42n to be inline, got heap id %d", smallPos.Obj)
	}
	if got := bigint.BigText(v, smallPos.Obj); got != "42" {
		t.Fatalf("BigText(42n) = %q, want 42", got)
	}

	smallNeg := bigint.BigSmall(v, -(1 << 30))
	if bigint.OnHeap(smallNeg.Obj) {
		t.Fatalf("expected -2^30 to be inline")
	}
	if got := bigint.BigText(v, smallNeg.Obj); got != "-1073741824" {
		t.Fatalf("BigText(-2^30) = %q", got)
	}

	// Values beyond 31 bits allocate once on the heap and intern to the same Id.
	bigA := bigint.BigSmall(v, 1<<40)
	bigB := bigint.BigSmall(v, 1<<40)
	if !bigint.OnHeap(bigA.Obj) {
		t.Fatalf("expected 2^40 to be on heap")
	}
	if bigA.Obj != bigB.Obj {
		t.Fatalf("expected interned ids to match: %d vs %d", bigA.Obj, bigB.Obj)
	}

	// Values beyond 128 bits use Large BigNum and intern identically.
	huge := new(big.Int).Lsh(big.NewInt(1), 200)
	h1 := bigint.BigVal(v, huge)
	h2 := bigint.BigVal(v, new(big.Int).Set(huge))
	if h1.Obj != h2.Obj {
		t.Fatalf("expected large BigInts to intern to same id: %d vs %d", h1.Obj, h2.Obj)
	}
	if bigint.Big(v, h1.Obj).Cmp(huge) != 0 {
		t.Fatalf("round-trip mismatch for 2^200")
	}
}

func TestFitsAndCheckedBig(t *testing.T) {
	// Check exact boundary [-2^MaxBigIntBits, 2^MaxBigIntBits).
	v := setupVM()
	limitPos := new(big.Int).Lsh(big.NewInt(1), bigint.MaxBigIntBits)
	maxPos := new(big.Int).Sub(limitPos, big.NewInt(1))
	minNeg := new(big.Int).Neg(limitPos)
	belowMin := new(big.Int).Sub(minNeg, big.NewInt(1))

	if !bigint.Fits(maxPos) {
		t.Fatalf("expected 2^MaxBigIntBits - 1 to fit")
	}
	if bigint.Fits(limitPos) {
		t.Fatalf("expected 2^MaxBigIntBits to exceed cap")
	}
	if !bigint.Fits(minNeg) {
		t.Fatalf("expected -2^MaxBigIntBits to fit")
	}
	if bigint.Fits(belowMin) {
		t.Fatalf("expected -2^MaxBigIntBits - 1 to exceed cap")
	}
	if _, err := bigint.CheckedBig(v, limitPos); err == nil {
		t.Fatalf("expected CheckedBig to fail past cap")
	}
}

func TestBigBinaryAndUnary(t *testing.T) {
	// Exercise arithmetic, truncated div/rem, arithmetic right shift, pow, bitwise, and errors.
	v := setupVM()
	neg7 := bigint.BigSmall(v, -7)
	two := bigint.BigSmall(v, 2)
	neg5 := bigint.BigSmall(v, -5)
	one := bigint.BigSmall(v, 1)
	zero := bigint.BigSmall(v, 0)

	divRes, err := bigint.BigBinary(v, vm.OpDiv, neg7, two)
	if err != nil || bigint.BigText(v, divRes.Obj) != "-3" {
		t.Fatalf("-7n / 2n = %v, %v; want -3", divRes, err)
	}
	modRes, err := bigint.BigBinary(v, vm.OpMod, neg7, two)
	if err != nil || bigint.BigText(v, modRes.Obj) != "-1" {
		t.Fatalf("-7n %% 2n = %v, %v; want -1", modRes, err)
	}
	shrRes, err := bigint.BigBinary(v, vm.OpShr, neg5, one)
	if err != nil || bigint.BigText(v, shrRes.Obj) != "-3" {
		t.Fatalf("-5n >> 1n = %v, %v; want -3", shrRes, err)
	}

	// Verify exponentiation and error conditions.
	powRes, err := bigint.BigBinary(v, vm.OpPow, two, bigint.BigSmall(v, 10))
	if err != nil || bigint.BigText(v, powRes.Obj) != "1024" {
		t.Fatalf("2n ** 10n = %v, %v; want 1024", powRes, err)
	}
	if _, err := bigint.BigBinary(v, vm.OpDiv, two, zero); err == nil {
		t.Fatalf("expected division by zero error")
	}
	if _, err := bigint.BigBinary(v, vm.OpUShr, two, one); err == nil {
		t.Fatalf("expected >>> TypeError on BigInt")
	}
	if _, err := bigint.BigBinary(v, vm.OpAdd, two, vm.NumVal(1)); err == nil {
		t.Fatalf("expected mixed-type TypeError")
	}

	notRes, err := bigint.BigUnary(v, vm.OpBitNot, two.Obj)
	if err != nil || bigint.BigText(v, notRes.Obj) != "-3" {
		t.Fatalf("~2n = %v, %v; want -3", notRes, err)
	}
}

func TestBigCompareAndToF64(t *testing.T) {
	// Verify cross-type comparisons with floats, NaN, infinities, and integer strings.
	v := setupVM()
	ten := bigint.BigSmall(v, 10)

	eq, err := bigint.BigLooseEq(v, ten, vm.NumVal(10))
	if err != nil || !eq {
		t.Fatalf("10n == 10: got %v, %v", eq, err)
	}
	eqStr, err := bigint.BigLooseEq(v, ten, v.StrVal(" 0xa "))
	if err != nil || !eqStr {
		t.Fatalf("10n == ' 0xa ': got %v, %v", eqStr, err)
	}
	lt, ok, err := bigint.BigLessThan(v, ten, vm.NumVal(10.5))
	if err != nil || !ok || !lt {
		t.Fatalf("10n < 10.5: got %v, %v, %v", lt, ok, err)
	}
	_, okNaN, err := bigint.BigLessThan(v, ten, vm.NumVal(math.NaN()))
	if err != nil || okNaN {
		t.Fatalf("10n < NaN should be unordered")
	}

	// Verify BigToF64 conversion and infinity saturation.
	if got := bigint.BigToF64(big.NewInt(12345)); got != 12345.0 {
		t.Fatalf("BigToF64(12345) = %v", got)
	}
	huge := new(big.Int).Lsh(big.NewInt(1), 2000)
	if !math.IsInf(bigint.BigToF64(huge), 1) {
		t.Fatalf("expected +Inf for 2^2000")
	}
}

func TestBigIntGlobalAndPrototype(t *testing.T) {
	// Test BigInt(), BigInt.asIntN, BigInt.asUintN, toString(radix), and valueOf.
	v := setupVM()
	ctor := v.GetGlobal("BigInt")

	b1, err := v.Invoke(ctor, vm.UndefVal(), []vm.Value{v.StrVal("0xff")})
	if err != nil || bigint.BigText(v, b1.Obj) != "255" {
		t.Fatalf("BigInt('0xff') = %v, %v", b1, err)
	}
	if _, err := v.Invoke(ctor, vm.UndefVal(), []vm.Value{vm.NumVal(1.5)}); err == nil {
		t.Fatalf("expected RangeError for non-integer 1.5")
	}

	asInt, err := v.CallMethod(ctor, "asIntN", vm.NumVal(8), bigint.BigSmall(v, 255))
	if err != nil || bigint.BigText(v, asInt.Obj) != "-1" {
		t.Fatalf("BigInt.asIntN(8, 255n) = %v, %v", asInt, err)
	}
	asUint, err := v.CallMethod(ctor, "asUintN", vm.NumVal(8), bigint.BigSmall(v, -1))
	if err != nil || bigint.BigText(v, asUint.Obj) != "255" {
		t.Fatalf("BigInt.asUintN(8, -1n) = %v, %v", asUint, err)
	}
	hexStr, err := v.CallMethod(b1, "toString", vm.NumVal(16))
	if err != nil || v.Text(hexStr.Str) != "ff" {
		t.Fatalf("(255n).toString(16) = %v, %v", hexStr, err)
	}
	valOf, err := v.CallMethod(b1, "valueOf")
	if err != nil || valOf.Obj != b1.Obj {
		t.Fatalf("(255n).valueOf() mismatch")
	}
}

func TestBigNumInternedAnd128Bit(t *testing.T) {
	// Exercise 128-bit BigInt interning, equality, and table lifecycle methods.
	v := setupVM()

	// Exercise BigSmall128 (positive and negative 128-bit values) and BigNum.Equal.
	pos128 := bigint.BigSmall128(v, 5, 1)                   // 2^64 + 5
	neg128 := bigint.BigSmall128(v, ^uint64(0), ^uint64(0)) // -1
	if bigint.BigText(v, neg128.Obj) != "-1" {
		t.Fatalf("BigSmall128(-1) = %q, want -1", bigint.BigText(v, neg128.Obj))
	}
	wantPos128 := new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 64), big.NewInt(5))
	if bigint.Big(v, pos128.Obj).Cmp(wantPos128) != 0 {
		t.Fatalf("BigSmall128(5,1) = %s, want %s", bigint.Big(v, pos128.Obj), wantPos128)
	}

	// Negative 128-bit value that requires heap storage.
	negLarge128 := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 100))
	nlv := bigint.BigVal(v, negLarge128)
	if bigint.Big(v, nlv.Obj).Cmp(negLarge128) != 0 {
		t.Fatalf("negative 128-bit round-trip mismatch")
	}

	// BigNum.Equal across small/large kinds.
	a := bigint.NewSmallBigNum(10, 0)
	b := bigint.NewSmallBigNum(10, 0)
	c := bigint.NewSmallBigNum(11, 0)
	l1 := bigint.NewLargeBigNum(big.NewInt(10))
	l2 := bigint.NewLargeBigNum(big.NewInt(10))
	if !a.Equal(&b) || a.Equal(&c) || a.Equal(&l1) || !l1.Equal(&l2) {
		t.Fatalf("BigNum.Equal mismatch")
	}

	// Interned: HeapBytes, Add collision, Forget, InternRestored.
	in := bigint.NewInterned()
	in.Add(123, vm.Id(1))
	in.Add(123, vm.Id(2))
	if in.HeapBytes() <= 0 {
		t.Fatalf("expected positive HeapBytes")
	}
	bn := bigint.NewSmallBigNum(1, 0)
	in.Forget(vm.Id(1), &bn)
	in.Forget(vm.Id(2), &bn)

	// InternRestored detects already-interned duplicates and succeeds on empty ranges.
	if bigint.InternRestored(v, 0) {
		t.Fatalf("expected InternRestored(0) to reject already-interned heap BigInts")
	}
	if !bigint.InternRestored(v, v.Heap.Len()) {
		t.Fatalf("expected InternRestored at heap end to succeed")
	}
}

func TestBigBinaryOpsAndEdgeCases(t *testing.T) {
	// Exercise BigInt binary/unary operations, shifts, powers, and error cases.
	v := setupVM()
	a := bigint.BigSmall(v, 15)
	b := bigint.BigSmall(v, 6)
	zero := bigint.BigSmall(v, 0)
	one := bigint.BigSmall(v, 1)
	negOne := bigint.BigSmall(v, -1)
	two := bigint.BigSmall(v, 2)

	cases := []struct {
		op   vm.OpCode
		l, r vm.Value
		want string
	}{
		{vm.OpAdd, a, b, "21"},
		{vm.OpSub, a, b, "9"},
		{vm.OpMul, a, b, "90"},
		{vm.OpBitAnd, a, b, "6"},
		{vm.OpBitOr, a, b, "15"},
		{vm.OpBitXor, a, b, "9"},
		{vm.OpShl, two, bigint.BigSmall(v, 3), "16"},
		{vm.OpShl, bigint.BigSmall(v, 16), bigint.BigSmall(v, -2), "4"},
		{vm.OpShl, zero, bigint.BigSmall(v, 1000000), "0"},
		{vm.OpShr, bigint.BigSmall(v, 16), bigint.BigSmall(v, -2), "64"},
		{vm.OpShr, bigint.BigSmall(v, 16), bigint.BigSmall(v, 100), "0"},
		{vm.OpShr, negOne, bigint.BigSmall(v, 100), "-1"},
		{vm.OpPow, zero, zero, "1"},
		{vm.OpPow, zero, two, "0"},
		{vm.OpPow, one, bigint.BigSmall(v, 999999), "1"},
		{vm.OpPow, negOne, bigint.BigSmall(v, 3), "-1"},
		{vm.OpPow, negOne, bigint.BigSmall(v, 4), "1"},
	}
	for _, tc := range cases {
		got, err := bigint.BigBinary(v, tc.op, tc.l, tc.r)
		if err != nil || bigint.BigText(v, got.Obj) != tc.want {
			t.Fatalf("op %v: got %v, %v; want %s", tc.op, got, err, tc.want)
		}
	}

	// Error cases: mod by zero, negative exponent, huge pow/shift overflow.
	if _, err := bigint.BigBinary(v, vm.OpMod, a, zero); err == nil {
		t.Fatalf("expected mod by zero error")
	}
	if _, err := bigint.BigBinary(v, vm.OpPow, two, negOne); err == nil {
		t.Fatalf("expected negative exponent error")
	}
	if _, err := bigint.BigBinary(v, vm.OpPow, two, bigint.BigSmall(v, int64(bigint.MaxBigIntBits+10))); err == nil {
		t.Fatalf("expected pow overflow error")
	}
	if _, err := bigint.BigBinary(v, vm.OpShl, two, bigint.BigSmall(v, int64(bigint.MaxBigIntBits+10))); err == nil {
		t.Fatalf("expected shl overflow error")
	}

	// Unary ops: Neg, Inc, Dec.
	negRes, err := bigint.BigUnary(v, vm.OpNeg, a.Obj)
	if err != nil || bigint.BigText(v, negRes.Obj) != "-15" {
		t.Fatalf("-15n failed: %v, %v", negRes, err)
	}
	incRes, err := bigint.BigUnary(v, vm.OpInc, a.Obj)
	if err != nil || bigint.BigText(v, incRes.Obj) != "16" {
		t.Fatalf("++15n failed: %v, %v", incRes, err)
	}
	decRes, err := bigint.BigUnary(v, vm.OpDec, a.Obj)
	if err != nil || bigint.BigText(v, decRes.Obj) != "14" {
		t.Fatalf("--15n failed: %v, %v", decRes, err)
	}
}

func TestBigCompareLooseEqAndConversion(t *testing.T) {
	// Exercise cross-type comparisons, loose equality, BigIntOf parsing, and prototype methods.
	v := setupVM()
	ten := bigint.BigSmall(v, 10)
	negTen := bigint.BigSmall(v, -10)

	// Cross-type comparisons: BigInt vs number (Inf, -Inf, float, int), string, bool, null/undef.
	if c, ok, err := bigint.BigCompare(v, ten, vm.NumVal(math.Inf(1))); err != nil || !ok || c != -1 {
		t.Fatalf("10n vs +Inf = %d, %v, %v", c, ok, err)
	}
	if c, ok, err := bigint.BigCompare(v, ten, vm.NumVal(math.Inf(-1))); err != nil || !ok || c != 1 {
		t.Fatalf("10n vs -Inf = %d, %v, %v", c, ok, err)
	}
	if c, ok, err := bigint.BigCompare(v, vm.NumVal(9.5), ten); err != nil || !ok || c != -1 {
		t.Fatalf("9.5 vs 10n = %d, %v, %v", c, ok, err)
	}
	if c, ok, err := bigint.BigCompare(v, ten, v.StrVal(" 0b1010 ")); err != nil || !ok || c != 0 {
		t.Fatalf("10n vs '0b1010' = %d, %v, %v", c, ok, err)
	}
	if c, ok, err := bigint.BigCompare(v, ten, v.StrVal("0o12")); err != nil || !ok || c != 0 {
		t.Fatalf("10n vs '0o12' = %d, %v, %v", c, ok, err)
	}
	if _, ok, err := bigint.BigCompare(v, ten, v.StrVal("notanumber")); err != nil || ok {
		t.Fatalf("10n vs invalid string should be unordered")
	}
	if c, ok, err := bigint.BigCompare(v, negTen, vm.BoolVal(false)); err != nil || !ok || c != -1 {
		t.Fatalf("-10n vs false = %d, %v, %v", c, ok, err)
	}
	if c, ok, err := bigint.BigCompare(v, vm.NullVal(), ten); err != nil || !ok || c != -1 {
		t.Fatalf("null vs 10n = %d, %v, %v", c, ok, err)
	}

	// BigLooseEq variants.
	if eq, err := bigint.BigLooseEq(v, ten, vm.NumVal(10.5)); err != nil || eq {
		t.Fatalf("10n == 10.5 should be false")
	}
	if eq, err := bigint.BigLooseEq(v, ten, vm.NumVal(math.NaN())); err != nil || eq {
		t.Fatalf("10n == NaN should be false")
	}
	if eq, err := bigint.BigLooseEq(v, vm.NumVal(10), ten); err != nil || !eq {
		t.Fatalf("10 == 10n should be true")
	}
	if eq, err := bigint.BigLooseEq(v, bigint.BigSmall(v, 1), vm.BoolVal(true)); err != nil || !eq {
		t.Fatalf("1n == true should be true")
	}
	if eq, err := bigint.BigLooseEq(v, ten, vm.NullVal()); err != nil || eq {
		t.Fatalf("10n == null should be false")
	}
	if eq, err := bigint.BigLooseEq(v, ten, v.StrVal("bad")); err != nil || eq {
		t.Fatalf("10n == 'bad' should be false")
	}

	// BigToF64 negative overflow and negative small.
	if got := bigint.BigToF64(big.NewInt(-42)); got != -42.0 {
		t.Fatalf("BigToF64(-42) = %v", got)
	}
	negHuge := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 2000))
	if !math.IsInf(bigint.BigToF64(negHuge), -1) {
		t.Fatalf("expected -Inf for -2^2000")
	}

	// BigIntOf conversions and errors.
	for _, tc := range []struct {
		in   vm.Value
		want string
	}{
		{vm.BoolVal(true), "1"},
		{vm.BoolVal(false), "0"},
		{vm.NumVal(-5), ""},
		{v.StrVal("  "), "0"},
		{v.StrVal("+42"), "42"},
		{v.StrVal("-0o10"), ""},
		{v.StrVal("0o77"), "63"},
		{v.StrVal("0b1101"), "13"},
	} {
		got, err := bigint.BigIntOf(v, tc.in)
		if tc.want == "" {
			if err == nil {
				t.Fatalf("expected error for %v", tc.in)
			}
			continue
		}
		if err != nil || bigint.BigText(v, got.Obj) != tc.want {
			t.Fatalf("BigIntOf(%v) = %v, %v; want %s", tc.in, got, err, tc.want)
		}
	}
	if _, err := bigint.BigIntOf(v, vm.NullVal()); err == nil {
		t.Fatalf("expected error for BigInt(null)")
	}
	if _, err := bigint.BigIntOf(v, vm.UndefVal()); err == nil {
		t.Fatalf("expected error for BigInt(undefined)")
	}

	// JSONError and HasToJSON.
	if bigint.JSONError(v, true) == nil || bigint.JSONError(v, false) == nil {
		t.Fatalf("expected non-nil JSONError")
	}
	if bigint.HasToJSON(v) {
		t.Fatalf("expected HasToJSON false by default")
	}

	// Prototype methods: toLocaleString, invalid radix, non-BigInt receiver, asIntN/asUintN edge cases.
	ctor := v.GetGlobal("BigInt")
	if ls, err := v.CallMethod(ten, "toLocaleString"); err != nil || v.Text(ls.Str) != "10" {
		t.Fatalf("toLocaleString = %v, %v", ls, err)
	}
	if _, err := v.CallMethod(ten, "toString", vm.NumVal(1)); err == nil {
		t.Fatalf("expected RangeError for radix 1")
	}
	if _, err := v.CallMethod(ten, "toString", vm.NumVal(37)); err == nil {
		t.Fatalf("expected RangeError for radix 37")
	}
	protoToStr, _ := v.Get(v.Realm.BigIntProto, v.Atoms.Intern("toString"))
	if _, err := v.Invoke(protoToStr, vm.NumVal(5), nil); err == nil {
		t.Fatalf("expected TypeError for BigInt.prototype.toString on number")
	}
	if zeroWrap, err := v.CallMethod(ctor, "asIntN", vm.NumVal(0), ten); err != nil || bigint.BigText(v, zeroWrap.Obj) != "0" {
		t.Fatalf("asIntN(0, 10n) = %v, %v", zeroWrap, err)
	}
	if _, err := v.CallMethod(ctor, "asIntN", vm.NumVal(-1), ten); err == nil {
		t.Fatalf("expected RangeError for negative bits")
	}
}

// wantErr asserts that err is non-nil and its message contains substr.
func wantErr(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q, got nil", substr)
	}
	if !strings.Contains(err.Error(), substr) {
		t.Fatalf("error %q does not contain %q", err.Error(), substr)
	}
}

// valueOfObj returns a plain object whose valueOf returns prim.
func valueOfObj(v *vm.VM, prim vm.Value) vm.Value {
	o := v.Plain(v.Realm.ObjectProto)
	v.Method(o, "valueOf", 0, func(*vm.VM, vm.Value, []vm.Value, vm.Id) (vm.Value, error) {
		return prim, nil
	})
	return vm.ObjVal(o)
}

// throwingObj returns an object whose primitive conversion throws.
func throwingObj(v *vm.VM) vm.Value {
	o := v.Plain(v.Realm.ObjectProto)
	boom := func(v *vm.VM, _ vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return vm.UndefVal(), v.ThrowTypeError("boom")
	}
	v.Method(o, "valueOf", 0, boom)
	v.Method(o, "toString", 0, boom)
	return vm.ObjVal(o)
}

func TestInternedAddAndForgetWithoutVM(t *testing.T) {
	// A zero-value interner tolerates Forget and lazily allocates on Add.
	var in bigint.Interned
	bn := bigint.NewSmallBigNum(7, 0)
	in.Forget(vm.Id(1), &bn)
	in.Add(99, vm.Id(1))
	if in.HeapBytes() == 0 {
		t.Fatalf("expected Add to populate a zero-value interner")
	}

	// Forgetting an id that was never added leaves the table untouched.
	before := in.HeapBytes()
	in.Forget(vm.Id(42), &bn)
	if in.HeapBytes() != before {
		t.Fatalf("Forget of a missing key changed HeapBytes: %d -> %d", before, in.HeapBytes())
	}
}

func TestInternedCollisionChains(t *testing.T) {
	// Simulate a primary hash slot whose occupant no longer holds the probed
	// value, so the next intern of that value lands on the collision list.
	v := setupVM()
	in := bigint.NewInterned()
	v.BigIntStore = in

	const n = int64(1) << 40
	bn := bigint.NewSmallBigNum(uint64(n), 0)
	first := bigint.BigSmall(v, n)
	stale := v.Obj(first.Obj)
	stale.BigInt = big.NewInt(12345)

	second := bigint.BigSmall(v, n)
	if second.Obj == first.Obj {
		t.Fatalf("expected a fresh heap id once the primary slot is stale")
	}
	// findBig must skip the stale primary and resolve through the collision list.
	if again := bigint.BigSmall(v, n); again.Obj != second.Obj {
		t.Fatalf("expected collision lookup to return %d, got %d", second.Obj, again.Obj)
	}

	// Forgetting the collided id removes it from the chain only.
	in.Forget(second.Obj, &bn)
	third := bigint.BigSmall(v, n)
	if third.Obj == second.Obj || third.Obj == first.Obj {
		t.Fatalf("expected a new id after forgetting the collided entry, got %d", third.Obj)
	}

	// Forgetting the primary promotes the collided entry into its slot.
	in.Forget(first.Obj, &bn)
	if got := bigint.BigSmall(v, n); got.Obj != third.Obj {
		t.Fatalf("expected promoted id %d, got %d", third.Obj, got.Obj)
	}

	// Forgetting the promoted primary with no remaining collisions empties the slot.
	in.Forget(third.Obj, &bn)
	if got := bigint.BigSmall(v, n); got.Obj == third.Obj {
		t.Fatalf("expected re-interning after Forget to allocate a new id")
	}
	if got := bigint.BigText(v, bigint.BigSmall(v, n).Obj); got != "1099511627776" {
		t.Fatalf("re-interned value = %s", got)
	}
}

func TestInternRestored(t *testing.T) {
	// Restoring into a fresh interner registers each heap BigInt once.
	v := setupVM()
	from := v.Heap.Len()
	a := bigint.BigSmall(v, 1<<40)
	b := bigint.BigVal(v, new(big.Int).Lsh(big.NewInt(1), 200))

	v.BigIntStore = bigint.NewInterned()
	if !bigint.InternRestored(v, from) {
		t.Fatalf("expected InternRestored to accept distinct values")
	}
	if got := bigint.BigSmall(v, 1<<40); got.Obj != a.Obj {
		t.Fatalf("restored 2^40 should intern to %d, got %d", a.Obj, got.Obj)
	}
	if got := bigint.BigVal(v, new(big.Int).Lsh(big.NewInt(1), 200)); got.Obj != b.Obj {
		t.Fatalf("restored 2^200 should intern to %d, got %d", b.Obj, got.Obj)
	}
}

func TestBigCompareMatrix(t *testing.T) {
	v := setupVM()
	ten := bigint.BigSmall(v, 10)
	negTen := bigint.BigSmall(v, -10)
	zero := bigint.BigSmall(v, 0)
	huge := bigint.BigVal(v, new(big.Int).Lsh(big.NewInt(1), 1100))

	cases := []struct {
		name string
		a, b vm.Value
		cmp  int
		ok   bool
	}{
		{"big<big", ten, bigint.BigSmall(v, 11), -1, true},
		{"big==big", ten, bigint.BigSmall(v, 10), 0, true},
		{"big>big", ten, negTen, 1, true},
		{"big vs NaN", ten, vm.NumVal(math.NaN()), 0, false},
		{"NaN vs big", vm.NumVal(math.NaN()), ten, 0, false},
		{"big vs +Inf", huge, vm.NumVal(math.Inf(1)), -1, true},
		{"-Inf vs big", vm.NumVal(math.Inf(-1)), negTen, -1, true},
		{"big vs int", ten, vm.NumVal(10), 0, true},
		{"big vs fraction above", ten, vm.NumVal(10.25), -1, true},
		{"big vs fraction below", ten, vm.NumVal(9.75), 1, true},
		{"neg big vs neg fraction", negTen, vm.NumVal(-10.5), 1, true},
		{"neg big vs neg fraction above", negTen, vm.NumVal(-9.5), -1, true},
		{"zero vs -0", zero, vm.NumVal(math.Copysign(0, -1)), 0, true},
		{"huge big vs huge float", huge, vm.NumVal(1e300), 1, true},
		{"huge float vs big", vm.NumVal(1e300), ten, 1, true},
		{"big vs decimal string", ten, v.StrVal("10"), 0, true},
		{"big vs signed string", negTen, v.StrVal("  -10\n"), 0, true},
		{"big vs zero-padded string", ten, v.StrVal("0000"), 1, true},
		{"big vs empty string", zero, v.StrVal(""), 0, true},
		{"big vs hex string", ten, v.StrVal("0xF"), -1, true},
		{"big vs fractional string", ten, v.StrVal("10.5"), 0, false},
		{"big vs bare prefix", ten, v.StrVal("0x"), 0, false},
		{"big vs bare sign", ten, v.StrVal("-"), 0, false},
		{"big vs bad octal", ten, v.StrVal("0o9"), 0, false},
		{"big vs bad binary", ten, v.StrVal("0b2"), 0, false},
		{"string vs big", v.StrVal("11"), ten, 1, true},
		{"big vs true", bigint.BigSmall(v, 1), vm.BoolVal(true), 0, true},
		{"big vs null", zero, vm.NullVal(), 0, true},
		{"big vs undefined", zero, vm.UndefVal(), 0, false},
		{"string vs string", v.StrVal("1"), v.StrVal("2"), -1, true},
		{"string vs number", v.StrVal("3"), vm.NumVal(2), 1, true},
		{"number vs number", vm.NumVal(2), vm.NumVal(2), 0, true},
		{"invalid string vs number", v.StrVal("x"), vm.NumVal(1), 0, false},
		{"number vs object", vm.NumVal(4), valueOfObj(v, vm.NumVal(4)), 0, true},
	}
	for _, tc := range cases {
		c, ok, err := bigint.BigCompare(v, tc.a, tc.b)
		if err != nil {
			t.Fatalf("%s: unexpected error %v", tc.name, err)
		}
		if ok != tc.ok || (ok && c != tc.cmp) {
			t.Fatalf("%s: got (%d, %v), want (%d, %v)", tc.name, c, ok, tc.cmp, tc.ok)
		}
	}

	// Strings with more digits than any BigInt can hold saturate to infinity.
	for _, tc := range []struct {
		text string
		want int
	}{
		{strings.Repeat("9", 400000), -1},
		{"-" + strings.Repeat("9", 400000), 1},
		{"0x" + strings.Repeat("f", bigint.MaxBigIntBits/4+1), -1},
		{"0o" + strings.Repeat("7", bigint.MaxBigIntBits/3+1), -1},
		{"0b1" + strings.Repeat("0", bigint.MaxBigIntBits), -1},
	} {
		c, ok, err := bigint.BigCompare(v, huge, v.StrVal(tc.text))
		if err != nil || !ok || c != tc.want {
			t.Fatalf("huge vs %d-char string = (%d, %v, %v), want %d", len(tc.text), c, ok, err, tc.want)
		}
	}

	// Errors from ToNumber on either side propagate.
	if _, _, err := bigint.BigCompare(v, throwingObj(v), ten); err == nil {
		t.Fatalf("expected left conversion error to propagate")
	}
	if _, _, err := bigint.BigCompare(v, ten, throwingObj(v)); err == nil {
		t.Fatalf("expected right conversion error to propagate")
	}
	if lt, ok, err := bigint.BigLessThan(v, ten, throwingObj(v)); err == nil || ok || lt {
		t.Fatalf("BigLessThan should propagate errors, got %v, %v, %v", lt, ok, err)
	}
}

func TestBigLooseEqMatrix(t *testing.T) {
	v := setupVM()
	ten := bigint.BigSmall(v, 10)
	zero := bigint.BigSmall(v, 0)

	cases := []struct {
		name string
		a, b vm.Value
		want bool
	}{
		{"big == big", ten, bigint.BigSmall(v, 10), true},
		{"big != big", ten, zero, false},
		{"big == -0", zero, vm.NumVal(math.Copysign(0, -1)), true},
		{"big != +Inf", ten, vm.NumVal(math.Inf(1)), false},
		{"big != -Inf", ten, vm.NumVal(math.Inf(-1)), false},
		{"big == huge float", bigint.BigVal(v, new(big.Int).Lsh(big.NewInt(1), 70)), vm.NumVal(math.Ldexp(1, 70)), true},
		{"big == string", ten, v.StrVal("10"), true},
		{"string == big", v.StrVal("0o12"), ten, true},
		{"big != fractional string", ten, v.StrVal("10.0"), false},
		{"big == false", zero, vm.BoolVal(false), true},
		{"big != true", ten, vm.BoolVal(true), false},
		{"null != big", vm.NullVal(), zero, false},
		{"big != undefined", zero, vm.UndefVal(), false},
		{"undefined != big", vm.UndefVal(), zero, false},
		{"big != uninit", zero, vm.UninitVal(), false},
		{"big != symbol", zero, vm.SymValue(1), false},
		{"object == big", valueOfObj(v, vm.NumVal(10)), ten, true},
		{"big == object", ten, valueOfObj(v, v.StrVal("10")), true},
		{"big != object", ten, valueOfObj(v, vm.NumVal(11)), false},
		{"object yielding big", valueOfObj(v, ten), ten, true},
	}
	for _, tc := range cases {
		got, err := bigint.BigLooseEq(v, tc.a, tc.b)
		if err != nil || got != tc.want {
			t.Fatalf("%s: got %v, %v; want %v", tc.name, got, err, tc.want)
		}
	}

	if _, err := bigint.BigLooseEq(v, throwingObj(v), ten); err == nil {
		t.Fatalf("expected ToPrimitive error from left object")
	}
	if _, err := bigint.BigLooseEq(v, ten, throwingObj(v)); err == nil {
		t.Fatalf("expected ToPrimitive error from right object")
	}
}

func TestBigIntOfErrors(t *testing.T) {
	v := setupVM()
	same := bigint.BigSmall(v, 3)
	if got, err := bigint.BigIntOf(v, same); err != nil || got != same {
		t.Fatalf("BigIntOf(3n) = %v, %v; want identity", got, err)
	}

	for _, tc := range []struct {
		in   vm.Value
		want string
	}{
		{vm.NumVal(1.5), "Cannot convert a number to a BigInt."},
		{vm.NumVal(7), "Cannot convert a number to a BigInt."},
		{vm.UndefVal(), "Cannot convert undefined to a BigInt."},
		{vm.NullVal(), "Cannot convert null to a BigInt."},
		{vm.SymValue(1), "Cannot convert a symbol to a BigInt."},
		{valueOfObj(v, vm.NumVal(1)), "Cannot convert a data object to a BigInt."},
		{v.StrVal("12abc"), `Cannot convert "12abc" to a BigInt.`},
		{v.StrVal("1e3"), "to a BigInt."},
		{v.StrVal("--1"), "to a BigInt."},
		{v.StrVal("0x"), "to a BigInt."},
	} {
		_, err := bigint.BigIntOf(v, tc.in)
		wantErr(t, err, tc.want)
	}

	// Long invalid text is truncated in the message.
	long := strings.Repeat("z", 100)
	_, err := bigint.BigIntOf(v, v.StrVal(long))
	wantErr(t, err, strings.Repeat("z", 64)+`"`)

	// Oversized literals are rejected before parsing.
	_, err = bigint.BigIntOf(v, v.StrVal(strings.Repeat("9", 400000)))
	wantErr(t, err, bigint.TooBig)
	_, err = bigint.BigIntOf(v, v.StrVal("0b"+strings.Repeat("1", bigint.MaxBigIntBits+1)))
	wantErr(t, err, bigint.TooBig)

	// Zero-prefixed decimal text is still decimal.
	if got, err := bigint.BigIntOf(v, v.StrVal("007")); err != nil || bigint.BigText(v, got.Obj) != "7" {
		t.Fatalf("BigIntOf('007') = %v, %v", got, err)
	}
	if got, err := bigint.BigIntOf(v, v.StrVal("-0")); err != nil || bigint.BigText(v, got.Obj) != "0" {
		t.Fatalf("BigIntOf('-0') = %v, %v", got, err)
	}
}

func TestBigIntCall(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("BigInt")
	call := func(arg vm.Value) (vm.Value, error) {
		return v.Invoke(ctor, vm.UndefVal(), []vm.Value{arg})
	}

	if _, err := v.Construct(ctor, []vm.Value{vm.NumVal(1)}); err == nil {
		t.Fatalf("expected new BigInt(1) to throw")
	} else {
		wantErr(t, err, "(...) is not supported; call ")
	}

	for _, tc := range []struct {
		name string
		in   vm.Value
		want string
	}{
		{"integer", vm.NumVal(-42), "-42"},
		{"negative zero", vm.NumVal(math.Copysign(0, -1)), "0"},
		{"huge float", vm.NumVal(1e20), "100000000000000000000"},
		{"negative huge float", vm.NumVal(-math.Ldexp(1, 64)), "-18446744073709551616"},
		{"true", vm.BoolVal(true), "1"},
		{"string", v.StrVal(" 123 "), "123"},
		{"object to number", valueOfObj(v, vm.NumVal(9)), "9"},
		{"object to string", valueOfObj(v, v.StrVal("0b11")), "3"},
		{"bigint passthrough", bigint.BigSmall(v, 5), "5"},
	} {
		got, err := call(tc.in)
		if err != nil || bigint.BigText(v, got.Obj) != tc.want {
			t.Fatalf("BigInt(%s) = %v, %v; want %s", tc.name, got, err, tc.want)
		}
	}

	for _, tc := range []struct {
		name string
		in   vm.Value
		want string
	}{
		{"NaN", vm.NumVal(math.NaN()), "The number NaN cannot be converted to a BigInt because it is not an integer."},
		{"Infinity", vm.NumVal(math.Inf(1)), "The number Infinity cannot be converted"},
		{"-Infinity", vm.NumVal(math.Inf(-1)), "The number -Infinity cannot be converted"},
		{"fraction", vm.NumVal(0.5), "The number 0.5 cannot be converted"},
		{"undefined", vm.UndefVal(), "Cannot convert undefined to a BigInt."},
		{"null", vm.NullVal(), "Cannot convert null to a BigInt."},
		{"symbol", vm.SymValue(1), "Cannot convert a symbol to a BigInt."},
		{"bad string", v.StrVal("1.5"), `Cannot convert "1.5" to a BigInt.`},
		{"throwing object", throwingObj(v), "boom"},
	} {
		_, err := call(tc.in)
		wantErr(t, err, tc.want)
	}
}

func TestWrapBits(t *testing.T) {
	v := setupVM()
	ctor := v.GetGlobal("BigInt")
	big65 := new(big.Int).Lsh(big.NewInt(1), 65)

	for _, tc := range []struct {
		method string
		bits   vm.Value
		val    vm.Value
		want   string
	}{
		{"asIntN", vm.NumVal(8), bigint.BigSmall(v, 127), "127"},
		{"asIntN", vm.NumVal(8), bigint.BigSmall(v, 128), "-128"},
		{"asIntN", vm.NumVal(8), bigint.BigSmall(v, -129), "127"},
		{"asIntN", vm.NumVal(64), bigint.BigVal(v, new(big.Int).Lsh(big.NewInt(1), 63)), "-9223372036854775808"},
		{"asIntN", vm.NumVal(70), bigint.BigVal(v, big65), "36893488147419103232"},
		{"asIntN", vm.NumVal(65), bigint.BigVal(v, big65), "0"},
		{"asIntN", vm.NumVal(math.NaN()), bigint.BigSmall(v, 5), "0"},
		{"asIntN", vm.UndefVal(), bigint.BigSmall(v, 5), "0"},
		{"asIntN", vm.NumVal(3.9), bigint.BigSmall(v, 7), "-1"},
		{"asIntN", v.StrVal("4"), v.StrVal("15"), "-1"},
		{"asIntN", vm.NumVal(1e15), bigint.BigSmall(v, -3), "-3"},
		{"asUintN", vm.NumVal(0), bigint.BigSmall(v, -1), "0"},
		{"asUintN", vm.NumVal(1), bigint.BigSmall(v, 3), "1"},
		{"asUintN", vm.NumVal(64), bigint.BigSmall(v, -1), "18446744073709551615"},
		{"asUintN", vm.NumVal(100), bigint.BigVal(v, big65), "36893488147419103232"},
		{"asUintN", vm.NumVal(66), bigint.BigVal(v, new(big.Int).Neg(big65)), "36893488147419103232"},
		{"asUintN", vm.NumVal(1e15), bigint.BigSmall(v, 3), "3"},
		{"asUintN", vm.NumVal(8), vm.BoolVal(true), "1"},
	} {
		got, err := v.CallMethod(ctor, tc.method, tc.bits, tc.val)
		if err != nil || bigint.BigText(v, got.Obj) != tc.want {
			t.Fatalf("%s(%v, %v) = %v, %v; want %s", tc.method, tc.bits, tc.val, got, err, tc.want)
		}
	}

	for _, tc := range []struct {
		method string
		bits   vm.Value
		val    vm.Value
		want   string
	}{
		{"asUintN", vm.NumVal(-1), bigint.BigSmall(v, 1), "safe integer"},
		{"asIntN", vm.NumVal(math.Inf(1)), bigint.BigSmall(v, 1), "safe integer"},
		{"asIntN", vm.NumVal(math.Ldexp(1, 53)), bigint.BigSmall(v, 1), "safe integer"},
		{"asUintN", vm.NumVal(1e15), bigint.BigSmall(v, -1), bigint.TooBig},
		{"asIntN", vm.NumVal(8), vm.NumVal(1), "Cannot convert a number to a BigInt."},
		{"asIntN", vm.NumVal(8), v.StrVal("x"), "to a BigInt."},
		{"asIntN", throwingObj(v), bigint.BigSmall(v, 1), "boom"},
		{"asIntN", vm.NumVal(8), throwingObj(v), "boom"},
		{"asIntN", bigint.BigSmall(v, 8), bigint.BigSmall(v, 1), ""},
		{"asIntN", vm.SymValue(1), bigint.BigSmall(v, 1), ""},
	} {
		_, err := v.CallMethod(ctor, tc.method, tc.bits, tc.val)
		wantErr(t, err, tc.want)
	}
}

func TestPrototypeMethodReceivers(t *testing.T) {
	v := setupVM()
	ten := bigint.BigSmall(v, 10)
	proto := func(name string) vm.Value {
		f, err := v.Get(v.Realm.BigIntProto, v.Atoms.Intern(name))
		if err != nil || !v.IsCallable(f) {
			t.Fatalf("BigInt.prototype.%s missing", name)
		}
		return f
	}

	for _, name := range []string{"toString", "toLocaleString", "valueOf"} {
		_, err := v.Invoke(proto(name), v.StrVal("10"), nil)
		wantErr(t, err, "BigInt.prototype."+name+" requires that 'this' be a BigInt.")
	}

	negBig := bigint.BigVal(v, new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 80)))
	if s, err := v.CallMethod(negBig, "toLocaleString"); err != nil || v.Text(s.Str) != "-1,208,925,819,614,629,174,706,176" {
		t.Fatalf("toLocaleString(-2^80) = %v, %v", s, err)
	}
	for _, tc := range []struct {
		radix vm.Value
		want  string
	}{
		{vm.UndefVal(), "10"},
		{vm.NumVal(2), "1010"},
		{vm.NumVal(36), "a"},
		{vm.NumVal(16.9), "a"},
		{v.StrVal("8"), "12"},
	} {
		s, err := v.CallMethod(ten, "toString", tc.radix)
		if err != nil || v.Text(s.Str) != tc.want {
			t.Fatalf("toString(%v) = %v, %v; want %s", tc.radix, s, err, tc.want)
		}
	}
	for _, radix := range []vm.Value{vm.NumVal(0), vm.NumVal(math.NaN()), vm.NumVal(math.Inf(1))} {
		_, err := v.CallMethod(ten, "toString", radix)
		wantErr(t, err, "radix must be between 2 and 36")
	}
	_, err := v.CallMethod(ten, "toString", throwingObj(v))
	wantErr(t, err, "boom")
}

func TestBigToF64Rounding(t *testing.T) {
	for _, tc := range []struct {
		in   *big.Int
		want float64
	}{
		{big.NewInt(0), 0},
		{big.NewInt(-1), -1},
		{new(big.Int).Lsh(big.NewInt(1), 53), math.Ldexp(1, 53)},
		// 2^53 + 1 is not representable and rounds to even (2^53).
		{new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 53), big.NewInt(1)), math.Ldexp(1, 53)},
		{new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 1000)), -math.Ldexp(1, 1000)},
		{new(big.Int).Lsh(big.NewInt(1), 1024), math.Inf(1)},
		{new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 1024)), math.Inf(-1)},
	} {
		if got := bigint.BigToF64(tc.in); got != tc.want {
			t.Fatalf("BigToF64(%s) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestHasToJSONAndJSONError(t *testing.T) {
	// Without BigInt set up there is no prototype to inspect.
	if bigint.HasToJSON(vm.NewDefault()) {
		t.Fatalf("expected HasToJSON false without BigInt.prototype")
	}

	v := setupVM()
	if bigint.HasToJSON(v) {
		t.Fatalf("expected HasToJSON false by default")
	}
	v.Define(v.Realm.BigIntProto, v.Names.ToJSON, v.NativeFunction("toJSON", 0, func(v *vm.VM, this vm.Value, _ []vm.Value, _ vm.Id) (vm.Value, error) {
		return this, nil
	}, vm.UndefVal()))
	if !bigint.HasToJSON(v) {
		t.Fatalf("expected HasToJSON true after defining BigInt.prototype.toJSON")
	}

	wantErr(t, bigint.JSONError(v, false), "Do not know how to serialize a BigInt")
	wantErr(t, bigint.JSONError(v, true), "cannot cross to the host")
}
