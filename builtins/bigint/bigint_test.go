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
	if s, err := v.CallMethod(negBig, "toLocaleString"); err != nil || v.Text(s.Str()) != "-1,208,925,819,614,629,174,706,176" {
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
		if err != nil || v.Text(s.Str()) != tc.want {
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
