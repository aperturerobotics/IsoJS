package rt

import (
	"math"
	"testing"
)

func TestValuesAndConversions(t *testing.T) {
	// Verify tagged value constructors, type predicates, and numeric/string conversions.
	if !UndefValue().IsUndef() || !NullValue().IsNull() || UninitValue().Kind != KindUninit {
		t.Fatal("sentinel value predicates failed")
	}
	if !BoolValue(true).Truthy() || BoolValue(false).Truthy() {
		t.Fatal("boolean truthiness mismatch")
	}
	if NumValue(0).Truthy() || NumValue(math.NaN()).Truthy() || !NumValue(1).Truthy() {
		t.Fatal("number truthiness mismatch")
	}
	if StrValue("").Truthy() || !StrValue("a").Truthy() {
		t.Fatal("string truthiness mismatch")
	}
	if BigValue(NewBigNum(0)).Truthy() || !BigValue(NewBigNum(7)).Truthy() {
		t.Fatal("bigint truthiness mismatch")
	}

	// Verify SameValue and SameValueZero edge cases (+0/-0 and NaN).
	negZero := NumValue(math.Copysign(0, -1))
	posZero := NumValue(0)
	if SameValue(posZero, negZero) {
		t.Fatal("SameValue(+0, -0) must be false")
	}
	if !SameValueZero(posZero, negZero) {
		t.Fatal("SameValueZero(+0, -0) must be true")
	}
	if !SameValue(NumValue(math.NaN()), NumValue(math.NaN())) {
		t.Fatal("SameValue(NaN, NaN) must be true")
	}

	// Verify NumberOf, StringOf, FormatNumber, ParseFloatPrefix, and integer coercions.
	if n, err := NumberOf(StrValue(" 42.5 ")); err != nil || n != 42.5 {
		t.Fatalf("NumberOf string failed: %v, %v", n, err)
	}
	if _, err := NumberOf(SymValue(SymIterator)); err == nil {
		t.Fatal("NumberOf(Symbol) must error")
	}
	if s, err := StringOf(BigValue(NewBigNum(-99))); err != nil || s != "-99" {
		t.Fatalf("StringOf bigint failed: %q, %v", s, err)
	}
	if FormatNumber(math.NaN()) != "NaN" || FormatNumber(math.Inf(1)) != "Infinity" || FormatNumber(math.Inf(-1)) != "-Infinity" {
		t.Fatal("FormatNumber special values mismatch")
	}
	if ParseFloatPrefix("  -12.5xyz") != -12.5 {
		t.Fatalf("ParseFloatPrefix failed: %v", ParseFloatPrefix("  -12.5xyz"))
	}
	if ToInt32(-1) != -1 || ToUint32(-1) != math.MaxUint32 || ToInteger(-3.9) != -3 {
		t.Fatal("integer coercion mismatch")
	}
	if !IsASCII("hello") || IsASCII("héllo") {
		t.Fatal("IsASCII mismatch")
	}
	if TrimJSWhitespace("\u00A0abc\t\n") != "abc" {
		t.Fatal("TrimJSWhitespace mismatch")
	}
}

func TestElemOrderedMapAndVM(t *testing.T) {
	// Verify Elem metadata for every typed array element kind including Float16.
	for _, e := range TypedElems {
		if e.Name() == "" || e.Size() <= 0 {
			t.Fatalf("invalid Elem metadata for %v", e)
		}
	}
	if ElemFloat16.Name() != "Float16Array" || ElemFloat16.Size() != 2 {
		t.Fatalf("ElemFloat16 metadata mismatch: %s, %d", ElemFloat16.Name(), ElemFloat16.Size())
	}
	if !ElemBigInt64.IsBigInt() || ElemFloat64.IsBigInt() {
		t.Fatal("IsBigInt mismatch")
	}

	// Verify OrderedMap insertion order and lookup.
	om := NewOrderedMap()
	ka, kb, kc := StrValue("a"), StrValue("b"), StrValue("c")
	om.Set(ToMapKey(ka), ka, NumValue(1))
	om.Set(ToMapKey(kb), kb, NumValue(2))
	om.Set(ToMapKey(kc), kc, NumValue(3))
	if om.Live != 3 {
		t.Fatalf("expected live count 3, got %d", om.Live)
	}
	if v, ok := om.Get(ToMapKey(ka)); !ok || v.Num != 1 {
		t.Fatalf("OrderedMap.Get failed: %+v, %v", v, ok)
	}

	// Verify deletion and tombstone compaction when tombstones exceed live entries.
	if !om.Has(ToMapKey(kb)) || len(om.LiveKeys()) != 3 {
		t.Fatal("OrderedMap.Has/LiveKeys mismatch")
	}
	if !om.Delete(ToMapKey(ka)) || !om.Delete(ToMapKey(kb)) || om.Live != 1 {
		t.Fatal("OrderedMap.Delete failed")
	}
	om.Compact()
	if om.Live != 1 || len(om.Entries) != 1 {
		t.Fatal("OrderedMap.Compact failed")
	}

	// Verify VM allocation, string interning, properties, and error construction.
	vm := NewVM()
	sid := vm.InternString("hello")
	if vm.StringText(sid) != "hello" {
		t.Fatalf("InternString/StringText mismatch: %q", vm.StringText(sid))
	}
	objID := vm.Alloc(vm.Realm.ObjectProto, ObjPlain)
	if err := vm.SetProp(objID, "x", NumValue(7)); err != nil {
		t.Fatalf("SetProp failed: %v", err)
	}
	if v, err := vm.GetProp(objID, "x"); err != nil || v.Num != 7 {
		t.Fatalf("GetProp failed: %+v, %v", v, err)
	}
	if err := vm.TypeError("bad"); err == nil || err.Error() == "" {
		t.Fatal("TypeError returned empty error")
	}
}
