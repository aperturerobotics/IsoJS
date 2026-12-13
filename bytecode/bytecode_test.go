package bytecode_test

import (
	"testing"

	"github.com/aperturerobotics/isojs/bytecode"
)

func TestAssignICSlotsAndArithOf(t *testing.T) {
	// Verify AssignICSlots stamps GetProp, SetProp, and GetMethod sequentially.
	code := []bytecode.Op{
		{Kind: bytecode.OpGetLocal, A: 0},
		{Kind: bytecode.OpGetProp, A: 10},
		{Kind: bytecode.OpGetMethod, A: 11},
		{Kind: bytecode.OpSetProp, A: 12},
		{Kind: bytecode.OpReturn},
	}
	n := bytecode.AssignICSlots(code)
	if n != 3 {
		t.Fatalf("expected 3 IC slots, got %d", n)
	}
	if code[1].B != 0 || code[2].B != 1 || code[3].B != 2 {
		t.Fatalf("unexpected IC slot indices: %d, %d, %d", code[1].B, code[2].B, code[3].B)
	}

	// Verify ArithOf and IsComparison.
	a, ok := bytecode.ArithOf(bytecode.OpLt)
	if !ok || a != bytecode.ArithLt || !a.IsComparison() {
		t.Fatalf("expected OpLt to map to comparison ArithLt")
	}
	if _, ok := bytecode.ArithOf(bytecode.OpMod); ok {
		t.Fatalf("expected OpMod not to map to Arith")
	}
}

// TestArithOfAllAndJSRem verifies every ArithOf mapping and JSRem sign behavior.
func TestArithOfAllAndJSRem(t *testing.T) {
	cases := []struct {
		op   bytecode.OpKind
		want bytecode.Arith
		cmp  bool
	}{
		{bytecode.OpAdd, bytecode.ArithAdd, false},
		{bytecode.OpSub, bytecode.ArithSub, false},
		{bytecode.OpMul, bytecode.ArithMul, false},
		{bytecode.OpDiv, bytecode.ArithDiv, false},
		{bytecode.OpLt, bytecode.ArithLt, true},
		{bytecode.OpLe, bytecode.ArithLe, true},
	}
	for _, tc := range cases {
		got, ok := bytecode.ArithOf(tc.op)
		if !ok || got != tc.want || got.IsComparison() != tc.cmp {
			t.Errorf("ArithOf(%v) = (%v, %v, cmp=%v), want (%v, true, cmp=%v)", tc.op, got, ok, got.IsComparison(), tc.want, tc.cmp)
		}
	}
	if r := bytecode.JSRem(7, 3); r != 1 {
		t.Errorf("JSRem(7, 3) = %v, want 1", r)
	}
	if r := bytecode.JSRem(-7, 3); r != -1 {
		t.Errorf("JSRem(-7, 3) = %v, want -1", r)
	}
}
