package compiler

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func TestLocalStoreVariantsAndAssignments(t *testing.T) {
	// Exercise all OpLocalStore register-register, register-immediate, and element-read forms.
	src := `
		function f(a, b, arr, idx) {
			const rAdd = a + b;
			const rSub = a - b;
			const rMul = a * b;
			const rDiv = a / b;
			const rAddI = a + 7;
			const rSubI = a - 3;
			const rSubImm = 10 - a;
			const rMulI = a * 5;
			const rMulIL = 6 * a;
			const rDivI = a / 2;
			const rElem0 = arr[idx];
			const rElemOff = arr[idx + 4];
			let dst = 0;
			dst = a + b;
			dst = a * 9;
			dst = arr[idx + 2];
			return rAdd + rSub + rMul + rDiv + rAddI + rSubI + rSubImm + rMulI + rMulIL + rDivI + rElem0 + rElemOff + dst;
		}
	`
	_, _, f := compileF(t, src)

	wantKinds := map[uint8]bool{
		LocalOpAdd:     false,
		LocalOpSub:     false,
		LocalOpMul:     false,
		LocalOpDiv:     false,
		LocalOpAddI:    false,
		LocalOpSubI:    false,
		LocalOpSubImm:  false,
		LocalOpMulI:    false,
		LocalOpDivI:    false,
		LocalOpGetElem: false,
	}
	for _, op := range f.Code {
		if op.Code == OpLocalStore {
			wantKinds[op.Flags] = true
		}
	}
	for k, seen := range wantKinds {
		if !seen {
			t.Fatalf("expected OpLocalStore kind %d in %+v", k, f.Code)
		}
	}
}

func TestArithLocalOperandFusions(t *testing.T) {
	// Exercise OpArithLocals, OpArithLocalL, OpArithLocalR, and JumpIfFalseLtLocal/LeLocal.
	src := `
		function f(a, b, g) {
			let x = g() + b;
			let y = a + g();
			if (a < b) {
				x = x + 1;
			}
			if (a <= b) {
				y = y + 1;
			}
			return x + y;
		}
	`
	_, _, f := compileF(t, src)
	requireOps(t, f, "local arith fusions",
		OpArithLocalR,
		OpArithLocalL,
		OpJumpIfFalseLtLocal,
		OpJumpIfFalseLeLocal,
	)

	// When RHS mutates the LHS local, OpArithLocalL must not be emitted.
	_, _, m := compileF(t, "function f(a) { return a + (a = 2); }")
	if hasOp(m, OpArithLocalL) {
		t.Fatalf("must not fuse OpArithLocalL when RHS mutates LHS: %+v", m.Code)
	}
}

// TestImportedNamesDoNotFuse checks that no instruction which reads a local
// slot takes an imported name, whose value is a property of its module's
// namespace, while the same source over locals does fuse.
func TestImportedNamesDoNotFuse(t *testing.T) {
	for _, tc := range []struct {
		src  string
		gone OpCode
	}{
		{"[x + y];", OpArithLocals},
		{"let a = 1; [x + a.b];", OpArithLocalL},
		{"let a = 1; [a.b < x];", OpArithLocalR},
		{"let r; r = x * y;", OpLocalStore},
		{"let r; r = x + 5;", OpLocalStore},
		{"let r; r = x[y];", OpLocalStore},
		{"for (let i = 0; i < x; i++) {}", OpForLoopLt},
		{"for (let i = 0; i <= x; i++) {}", OpForLoopLe},
	} {
		for head, want := range map[string]bool{
			"import { x, y } from './dep.js'; ": false,
			"let x = [], y = [];              ": true,
		} {
			prog, err := CompileESModule(head+tc.src, false, NewStrings())
			if err != nil {
				t.Fatalf("%s: %v", head+tc.src, err)
			}
			if got := hasOp(prog.Protos[0], tc.gone); got != want {
				t.Errorf("%s: holds %v = %v, want %v in %+v", head+tc.src, tc.gone, got, want, prog.Protos[0].Code)
			}
		}
	}
}

func TestConstFoldingEdgeCases(t *testing.T) {
	// Verify ToInt32 (~), Math.pow (**), unary ops, and unshadowed vs shadowed globals.
	src := `
		const a = ~NaN;
		const b = ~Infinity;
		const c = ~4294967297;
		const d = ~(-1.9);
		const e = 1 ** Infinity;
		const f = (-1) ** -Infinity;
		const g = 2 ** 3;
		const h = +5;
		const i = !false;
		const j = void 0;
		const k = 10 % 3;
		const l = undefined;
		const m = null;
		const n = -4.5;
		return [a, b, c, d, e, f, g, h, i, j, k, l, m, n];
	`
	atoms := NewStrings()
	prog, err := Compile(src, false, atoms)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if !hasOp(prog.Protos[0], OpTrue) || !hasOp(prog.Protos[0], OpNull) || !hasOp(prog.Protos[0], OpUndef) {
		t.Fatalf("expected folded bool/null/undef ops in %+v", prog.Protos[0].Code)
	}

	// Verify jsToInt32 and jsPow edge cases directly.
	if jsToInt32(math.NaN()) != 0 || jsToInt32(math.Inf(1)) != 0 || jsToInt32(math.Inf(-1)) != 0 || jsToInt32(0) != 0 {
		t.Fatalf("jsToInt32 special values must be 0")
	}
	if jsToInt32(4294967297.0) != 1 || jsToInt32(-1.9) != -1 {
		t.Fatalf("jsToInt32 wraparound mismatch: %d %d", jsToInt32(4294967297.0), jsToInt32(-1.9))
	}
	if !math.IsNaN(jsPow(1, math.Inf(1))) || !math.IsNaN(jsPow(-1, math.Inf(-1))) || !math.IsNaN(jsPow(2, math.NaN())) {
		t.Fatalf("jsPow special NaN cases failed")
	}
	if jsPow(2, 10) != 1024 {
		t.Fatalf("jsPow(2, 10) = %v, want 1024", jsPow(2, 10))
	}

	// Deeply nested constant expression exceeds folding budget gracefully and still compiles.
	var sb strings.Builder
	sb.WriteString("return ")
	for idx := 0; idx < 80; idx++ {
		sb.WriteString("1 + (")
	}
	sb.WriteString("0")
	for idx := 0; idx < 80; idx++ {
		sb.WriteString(")")
	}
	sb.WriteString(";")
	if _, err := Compile(sb.String(), false, NewStrings()); err != nil {
		t.Fatalf("deep const expression should still compile: %v", err)
	}
}

func TestBigIntSizeLimit(t *testing.T) {
	// BigInt exceeding maxBigIntBits returns DiagnosticParseError with RangeError message.
	huge := "0x" + strings.Repeat("f", (maxBigIntBits/4)+2) + "n;"
	_, err := Compile(huge, false, NewStrings())
	if err == nil || err.Kind != DiagnosticParseError || err.Message != "RangeError: Maximum BigInt size exceeded" || err.Offset == nil {
		t.Fatalf("expected RangeError BigInt limit diagnostic, got %+v", err)
	}
}

func TestFuncAndClassExpressions(t *testing.T) {
	// Exercise parseFuncExpr, parseClassExpr, async/generator expressions, and class features.
	src := `
		const f1 = function named(a, b = 1, ...rest) { return a + b + rest.length; };
		const f2 = async function*(x) { yield await x; };
		const Base = class BaseCls {
			static count = 0;
			value = 10;
			constructor(v) { this.value = v; }
			get doubled() { return this.value * 2; }
			set doubled(v) { this.value = v / 2; }
			["comp"]() { return this.value; }
		};
		const Sub = class extends Base {
			constructor(v) { super(v); }
			callSuper() { return super.doubled; }
		};
		return [f1, f2, Base, Sub];
	`
	atoms := NewStrings()
	prog, err := Compile(src, false, atoms)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	if !prog.NamesConstructor {
		t.Fatalf("expected NamesConstructor to be true")
	}
	entry := prog.Protos[0]
	requireOps(t, entry, "class expressions", OpClass, OpDefineMethod, OpSetFields, OpInitStatic)
}

func TestControlFlowHoistingAndTSErasure(t *testing.T) {
	// Exercise if/else-if/else, block-scoped function hoisting, loop mutation checks, and TS erasure.
	src := `
		import type { Foo } from "mod";
		export type Bar = Foo & { x: [number, string] | null };
		declare const env: Record<string, unknown>;
		declare function ext(a: number): void;
		namespace TypesOnly {
			export interface I { k: number; }
			export type T = I["k"];
		}
		function run(n: number): number {
			let out = 0;
			if (n < 0) {
				out = -1;
			} else if (n === 0) {
				out = 0;
			} else {
				function helper(v: number): number { return v * 2; }
				out = helper(n);
			}
			for (let i = 0; i < n; i += 1) {
				if (i === 2) {
					i++;
				}
			}
			for (let j = 0; j < n; j += 1) {
				try {
					out += j;
				} catch (e) {
					j = 99;
				} finally {
					out += 1;
				}
			}
			return out;
		}
		return run(5);
	`
	atoms := NewStrings()
	prog, err := Compile(src, true, atoms)
	if err != nil {
		t.Fatalf("Compile TS failed: %v", err)
	}
	run := findProto(t, prog, atoms, "run")
	if hasOp(run, OpForLoopLt) {
		t.Fatalf("loops whose induction var is mutated in body must not fuse to ForLoopLt: %+v", run.Code)
	}
}

func TestLocalElemMinusFuses(t *testing.T) {
	// Both local[i - k] forms fuse, carrying -k as a signed offset.
	src := `
		function f(arr, i) {
			const x = arr[i - 3];
			return x + arr[i - 255];
		}
	`
	_, _, f := compileF(t, src)
	stored, read := false, false
	for _, op := range f.Code {
		switch {
		case op.Code == OpLocalStore && op.Flags == LocalOpGetElem:
			stored = int16(op.B>>16) == -3
		case op.Code == OpGetElemLocalOff:
			read = op.I == -255
		}
	}
	if !stored || !read {
		t.Fatalf("local[i - k] did not fuse (store %v, read %v): %+v", stored, read, f.Code)
	}
}

// TestCompoundStatementStoresIntoLocal checks that a compound assignment
// statement to a local writes its result straight into the local: one
// ArithSetLocal when the right side is not a local, and the LocalStore of
// two locals when it is. A compound assignment used as a value keeps its
// SetLocal, and so does an assignment to another local.
func TestCompoundStatementStoresIntoLocal(t *testing.T) {
	cases := []struct {
		src  string
		want OpCode
		gone OpCode
	}{
		{"function f(o, t) { t += o.x; return t; }", OpArithSetLocal, OpArithLocalL},
		{"function f(o, t) { t = t - o.x; return t; }", OpArithSetLocal, OpArithLocalL},
		{"function f(u, t) { t *= u; return t; }", OpLocalStore, OpArithLocals},
		{"function f(o, t) { return t += o.x; }", OpArithLocalL, OpArithSetLocal},
		{"function f(o, t, u) { t = u + o.x; return t; }", OpArithLocalL, OpArithSetLocal},
		{"function f(t) { t += 3; return t; }", OpAddLocalI, OpAddI},
		{"function f(t) { t -= 3; return t; }", OpSubLocalI, OpSubI},
		{"function f(t) { return t += 3; }", OpArithLocalI, OpAddLocalI},
	}
	for _, tc := range cases {
		_, _, f := compileF(t, tc.src)
		if !hasOp(f, tc.want) || hasOp(f, tc.gone) {
			t.Fatalf("%q: want %v and no %v in %+v", tc.src, tc.want, tc.gone, f.Code)
		}
	}
}

// TestLocalImmediateFuses checks that a local read followed by an integer
// immediate operator compiles to one ArithLocalI, that the second local of
// a GetLocal2 pair splits off into it, and that comparisons, remainders and jump
// targets keep the unfused ops.
func TestLocalImmediateFuses(t *testing.T) {
	cases := []struct {
		src  string
		want OpCode
		gone OpCode
	}{
		{"function f(i) { return i * 7; }", OpArithLocalI, OpMulI},
		{"function f(i) { return i % 26; }", OpArithI, OpArithLocalI},
		{"function f(i) { return i & 3; }", OpArithLocalI, OpArithI},
		{"function f(a, i) { return [a, i + 1]; }", OpArithLocalI, OpAddI},
		{"function f(i) { return i < 3; }", OpArithI, OpArithLocalI},
		{"function f(i) { return 7 * i; }", OpArithLocalR, OpArithLocalI},
		{"function f(c, i) { return (c ? 2 : i) + 1; }", OpAddI, OpArithLocalI},
	}
	for _, tc := range cases {
		_, _, f := compileF(t, tc.src)
		if !hasOp(f, tc.want) || hasOp(f, tc.gone) {
			t.Fatalf("%q: want %v and no %v in %+v", tc.src, tc.want, tc.gone, f.Code)
		}
	}
}

func TestFieldLiteralBuildsInOneInstruction(t *testing.T) {
	// A literal of plain fields evaluates its values, then OpNewLiteral
	// names each key in the OpDefineField that follows it. Methods,
	// accessors, computed keys and spreads keep OpNewObject.
	cases := []struct {
		src  string
		want OpCode
		gone OpCode
	}{
		{"function f(x) { return {a: x, b: {c: x}}; }", OpNewLiteral, OpNewObject},
		{"function f(x) { return {x}; }", OpNewLiteral, OpNewObject},
		{"function f(x) { return {a: x, m() {}}; }", OpNewObject, OpNewLiteral},
		{"function f(x) { return {a: x, get g() { return 1 }}; }", OpNewObject, OpNewLiteral},
		{"function f(x) { return {[x]: 1}; }", OpNewObject, OpNewLiteral},
		{"function f(x) { return {...x}; }", OpNewObject, OpNewLiteral},
		{"function f(x) { return {}; }", OpNewObject, OpNewLiteral},
	}
	for _, tc := range cases {
		_, _, f := compileF(t, tc.src)
		if !hasOp(f, tc.want) || hasOp(f, tc.gone) {
			t.Fatalf("%q: want %v and no %v in %+v", tc.src, tc.want, tc.gone, f.Code)
		}
	}

	// The keys follow OpNewLiteral in source order.
	_, _, f := compileF(t, "function f(x, y) { return {b: x, a: y}; }")
	for i, op := range f.Code {
		if op.Code != OpNewLiteral {
			continue
		}
		if op.A != 2 || f.Code[i+1].Code != OpDefineField || f.Code[i+2].Code != OpDefineField {
			t.Fatalf("literal keys = %+v", f.Code[i:])
		}
		return
	}
	t.Fatalf("no OpNewLiteral in %+v", f.Code)
}

// TestForOfTestsAtBottom checks that a for-of loop's back edge is a second
// IterNext that jumps back to the body, with no backward Jump, and that a
// continue lands on it.
func TestForOfTestsAtBottom(t *testing.T) {
	_, _, f := compileF(t, "function f(xs, g) { for (const x of xs) { if (x) continue; g(x); } }")
	var steps []int
	for i, op := range f.Code {
		if op.Code == OpIterNext {
			steps = append(steps, i)
		}
		if op.Code == OpJump && int(op.A) <= i {
			t.Fatalf("backward Jump at %d in %+v", i, f.Code)
		}
	}
	if len(steps) != 2 {
		t.Fatalf("want two IterNext, got %+v", f.Code)
	}
	top, back := f.Code[steps[0]], f.Code[steps[1]]
	if top.Flags != 0 || int(top.B) != steps[1]+1 {
		t.Fatalf("entry step %+v should exit past the back edge at %d", top, steps[1])
	}
	if back.Flags != IterNextLoop || int(back.B) != steps[0]+1 {
		t.Fatalf("back edge %+v should loop to the body at %d", back, steps[0]+1)
	}
	if !slices.ContainsFunc(f.Code, func(op Op) bool { return jumpWithTarget(op.Code) && int(op.A) == steps[1] }) {
		t.Fatalf("continue should jump to the back edge at %d: %+v", steps[1], f.Code)
	}
}

func TestPlainCallLoadsUndefinedThis(t *testing.T) {
	// A callee read from a local carries the undefined receiver, and the
	// argument read after it stays a separate GetLocal.
	_, _, f := compileF(t, "function f(g, x) { return g(x); }")
	want := []OpCode{OpGetLocal, OpGetLocal, OpCall}
	for i, code := range want {
		if f.Code[i].Code != code {
			t.Fatalf("want %v at %d in %+v", code, i, f.Code)
		}
	}
	if f.Code[0].Flags != LoadThisUndef || f.Code[1].Flags != 0 {
		t.Fatalf("only the callee load should carry LoadThisUndef: %+v", f.Code)
	}

	// A callee stored and kept by TeeLocal carries it too.
	_, _, f = compileF(t, "function f(xs) { for (const g of xs) g(1); }")
	if !slices.ContainsFunc(f.Code, func(op Op) bool { return op.Code == OpTeeLocal && op.Flags == LoadThisUndef }) {
		t.Fatalf("want a TeeLocal with LoadThisUndef in %+v", f.Code)
	}

	// A callee whose value a jump joins keeps its own Undef.
	_, _, f = compileF(t, "function f(c, g, h) { return (c ? g : h)(1); }")
	call := slices.IndexFunc(f.Code, func(op Op) bool { return op.Code == OpCall })
	if call < 0 || !slices.ContainsFunc(f.Code[:call], func(op Op) bool { return op.Code == OpUndef }) {
		t.Fatalf("joined callee should keep Undef in %+v", f.Code)
	}
}

func TestRemainderStoresLocal(t *testing.T) {
	// A remainder by a literal of 2 or more stored to a local in statement
	// position carries the store, and no SetLocal follows it.
	_, _, f := compileF(t, "function f(x) { let s = 1; s = (s + x) % 1003; return s; }")
	at := slices.IndexFunc(f.Code, func(op Op) bool { return op.Code == OpArithI && op.Arith == ArithMod })
	if at < 0 || f.Code[at].Flags != RemStoreLocal || f.Code[at+1].Code == OpSetLocal {
		t.Fatalf("want a storing remainder in %+v", f.Code)
	}
	if want := f.Code[at-2].A; f.Code[at].C != want {
		t.Fatalf("remainder stores local %d, want %d: %+v", f.Code[at].C, want, f.Code)
	}

	// A remainder by 1, one whose value is used, and one stored to another
	// kind of binding keep their own store.
	for _, src := range []string{
		"function f(x) { let s = 0; s = x % 1; return s; }",
		"function f(x) { let s = 0; return (s = x % 7); }",
		"function f(x) { let s = 0; const g = () => s; s = x % 7; return g; }",
	} {
		_, _, f := compileF(t, src)
		if slices.ContainsFunc(f.Code, func(op Op) bool { return op.Flags == RemStoreLocal && op.Code == OpArithI }) {
			t.Fatalf("%s: unexpected storing remainder in %+v", src, f.Code)
		}
	}
}

func TestConstOperandFuses(t *testing.T) {
	// A string constant fuses into the operator after it, and into the read
	// of an arithmetic local right of it. A number constant keeps Const and
	// the operator, which run inline, and a comparison keeps Const for the
	// JumpUnless fusion. An added key read as o['k' + i] fuses with its
	// element read.
	cases := []struct {
		src  string
		want OpCode
		gone OpCode
	}{
		{"function f(x) { return (x + 1) % 2147483648; }", OpMod, OpArithK},
		{"function f(s) { return s.t + ','; }", OpArithK, OpConst},
		{"function f(i) { return 0.5 * i; }", OpArithLocalR, OpConstArithLocal},
		{"function f(i) { return 'k' + i; }", OpConstArithLocal, OpConst},
		{"function f(x) { if (x.v < 'm') return 1; return 2; }", OpJumpUnless, OpArithK},
		{"function f(c, i) { return (c ? 'a' : 'b') + i; }", OpArithLocalR, OpConstArithLocal},
		{"function f(o, i) { return o['k' + i]; }", OpGetElemConcat, OpConstArithLocal},
		{"function f(o, i) { return o['k' - i]; }", OpGetElem, OpGetElemConcat},
	}
	for _, tc := range cases {
		_, _, f := compileF(t, tc.src)
		if !hasOp(f, tc.want) || hasOp(f, tc.gone) {
			t.Fatalf("%q: want %v and no %v in %+v", tc.src, tc.want, tc.gone, f.Code)
		}
	}
}

func TestComparisonFuses(t *testing.T) {
	// >, >=, === and !== fuse into the branch that tests them, with an
	// integer into JumpUnlessI and otherwise into JumpUnless, as < and <=
	// do. As values they stay plain ops, which run inline. Each case names
	// the op the code must hold and the op it must not.
	cases := []struct {
		src  string
		want OpCode
		gone OpCode
	}{
		{"function f(x) { if (x > 0) return 1; return 2; }", OpJumpUnlessI, OpGt},
		{"function f(x) { if (x !== -1) return 1; return 2; }", OpJumpUnlessI, OpStrictNe},
		{"function f(x) { if (x.length >= 3) return 1; return 2; }", OpJumpUnlessI, OpGe},
		{"function f(x, y) { if (x.k === y) return 1; return 2; }", OpJumpUnless, OpStrictEq},
		{"function f(x) { if (x.k === 'm') return 1; return 2; }", OpJumpUnless, OpStrictEq},
		{"function f(x) { return x % 2 === 0; }", OpStrictEq, OpJumpUnlessI},
		{"function f(x, y) { return x >= y; }", OpGe, OpArithLocals},
		{"function f(c, x) { if ((c ? x : 0) > 1) return 1; return 2; }", OpJumpUnlessI, OpGt},
	}
	for _, tc := range cases {
		_, _, f := compileF(t, tc.src)
		if !hasOp(f, tc.want) || hasOp(f, tc.gone) {
			t.Fatalf("%q: want %v and no %v in %+v", tc.src, tc.want, tc.gone, f.Code)
		}
	}
}

func TestNullishTestFuses(t *testing.T) {
	// == and != against a null or undefined constant fuse with the branch
	// testing them into JumpNullish, whose B says which way it jumps; as a
	// value, or with null on the left, the comparison stays.
	cases := []struct {
		src  string
		want OpCode
		gone OpCode
		b    uint32
	}{
		{"function f(x) { if (x == null) return 1; return 2; }", OpJumpNullish, OpEq, 1},
		{"function f(x) { if (x != undefined) return 1; return 2; }", OpJumpNullish, OpNe, 0},
		{"function f(x) { if (!(x == null)) return 1; return 2; }", OpJumpNullish, OpEq, 0},
		{"function f(x, y) { if (x != null || y) return 1; return 2; }", OpJumpNullish, OpNe, 1},
		{"function f(x) { return x == null; }", OpEq, OpJumpNullish, 0},
		{"function f(x) { if (null == x) return 1; return 2; }", OpEq, OpJumpNullish, 0},
	}
	for _, tc := range cases {
		_, _, f := compileF(t, tc.src)
		if !hasOp(f, tc.want) || hasOp(f, tc.gone) {
			t.Fatalf("%q: want %v and no %v in %+v", tc.src, tc.want, tc.gone, f.Code)
		}
		for _, op := range f.Code {
			if op.Code == OpJumpNullish && op.B != tc.b {
				t.Fatalf("%q: JumpNullish B = %d, want %d", tc.src, op.B, tc.b)
			}
		}
	}
}

func TestBranchTestsCompileToJumps(t *testing.T) {
	// A test read only for truthiness compiles &&, || and ! into jumps, so
	// each operand's comparison fuses into its own branch and no Keep jump,
	// Pop or Not runs. A strict equality before JumpIfTrue fuses negated,
	// as a switch case test does. As a value, && and || keep their value.
	cases := []struct {
		src  string
		want OpCode
		gone OpCode
	}{
		{"function f(x, y) { while (x > 0 && y < 3) x--; return x; }", OpJumpUnlessI, OpJumpIfFalseKeep},
		{"function f(x, y) { if (x === 0 || y) return 1; return 2; }", OpJumpUnlessI, OpJumpIfTrueKeep},
		{"function f(x, y) { if (x === 0 || y) return 1; return 2; }", OpJumpUnlessI, OpPop},
		{"function f(x) { if (!x) return 1; return 2; }", OpJumpIfTrue, OpNot},
		{"function f(x, y) { return !(x > y) ? 1 : 2; }", OpJumpIfTrue, OpNot},
		{"function f(x) { do x++; while (x !== 9); return x; }", OpJumpUnlessI, OpJumpIfTrue},
		{"function f(x) { switch (x) { case 'a': return 1; } return 2; }", OpJumpUnless, OpStrictEq},
		{"function f(x) { do x++; while (x < 9); return x; }", OpJumpIfTrue, OpJumpUnlessI},
		{"function f(x, y) { return x && y; }", OpJumpIfFalseKeep, OpJumpIfFalse},
		{"function f(x) { return !x; }", OpNot, OpJumpIfTrue},
	}
	for _, tc := range cases {
		_, _, f := compileF(t, tc.src)
		requirePatchedJumps(t, f)
		if !hasOp(f, tc.want) || hasOp(f, tc.gone) {
			t.Fatalf("%q: want %v and no %v in %+v", tc.src, tc.want, tc.gone, f.Code)
		}
	}
}

// TestLiteralPatternBindsFromStack checks that a declaration binding plain
// names from a fresh literal builds nothing: an object literal's values pop
// straight into the names, and an array literal's do behind
// OpJumpIfUnwalked, with the array walk kept on its other side. Anything
// the walk or read could observe keeps the generic code.
func TestLiteralPatternBindsFromStack(t *testing.T) {
	// The fused forms skip the literal on their fast path.
	_, _, f := compileF(t, "function f(x, y) { const {a, b: c} = {b: y, a: x, z: 1}; return a + c; }")
	if hasOp(f, OpNewLiteral) || hasOp(f, OpDestructProp) {
		t.Fatalf("object literal pattern built the object: %+v", f.Code)
	}
	_, _, f = compileF(t, "function f(x, y) { const [a, , c] = [x, y]; return a + c; }")
	at := slices.IndexFunc(f.Code, func(op Op) bool { return op.Code == OpJumpIfUnwalked })
	if at < 0 || !hasOp(f, OpGetIter) || int(f.Code[at].A) <= at {
		t.Fatalf("array literal pattern = %+v", f.Code)
	}
	if fast := f.Code[at+1 : f.Code[at].A]; slices.ContainsFunc(fast, func(op Op) bool {
		return op.Code == OpNewArray || op.Code == OpGetIter
	}) {
		t.Fatalf("array fast path builds the array: %+v", fast)
	}

	// Defaults, rest, nested patterns, repeated names, literal holes and
	// spreads, computed or missing keys and __proto__ keep the generic code.
	generic := []string{
		"function f(x) { const [a = 1] = [x]; return a; }",
		"function f(x) { const [a, ...b] = [x]; return a + b; }",
		"function f(x) { const [[a]] = [x]; return a; }",
		"function f(x) { var [a, a] = [x, x]; return a; }",
		"function f(x) { const [a, b] = [x, , x]; return a + b; }",
		"function f(x) { const [a] = [...x]; return a; }",
		"function f(x) { const {a = 1} = {a: x}; return a; }",
		"function f(x) { const {a, b} = {a: x}; return a + b; }",
		"function f(x) { const {[x]: a} = {a: x}; return a; }",
		"function f(x) { const {a} = {a: x, a: 1}; return a; }",
		"function f(x) { const {__proto__: a} = {__proto__: x}; return a; }",
		"function f(x) { var {a: b, c: b} = {a: x, c: x}; return b; }",
	}
	for _, src := range generic {
		_, _, f := compileF(t, src)
		if hasOp(f, OpJumpIfUnwalked) || !hasOp(f, OpGetIter) && !hasOp(f, OpDestructProp) && !hasOp(f, OpDestructElem) {
			t.Fatalf("%q fused: %+v", src, f.Code)
		}
	}

	// An assignment statement to plain names with silent stores or plain
	// members fuses; one whose value is read, or with a const, possibly
	// uninitialized or repeated name target, keeps the walk.
	fused := []string{
		"function f(x, y) { let a = 0, b = 0; [a, b] = [b, a]; return a + b; }",
		"function f(x, o) { let a = 0; [a, o.b] = [x, x]; return a; }",
		"function f(a, i) { [a[i], a[i + 1]] = [a[i + 1], a[i]]; }",
	}
	for _, src := range fused {
		_, _, f := compileF(t, src)
		if !hasOp(f, OpJumpIfUnwalked) {
			t.Fatalf("%q did not fuse: %+v", src, f.Code)
		}
	}
	walked := []string{
		"function f(x) { let a = 0, b = 0; return [a, b] = [x, x]; }",
		"function f(x) { let a = 0; const b = 0; [a, b] = [x, x]; return a; }",
		"function f(x) { let a = 0; [a, b] = [x, x]; let b = 0; return a + b; }",
		"function f(x) { let a = 0; [a, a] = [x, x]; return a; }",
	}
	for _, src := range walked {
		_, _, f := compileF(t, src)
		if hasOp(f, OpJumpIfUnwalked) || !hasOp(f, OpGetIter) {
			t.Fatalf("%q fused: %+v", src, f.Code)
		}
	}
}

// TestSetElemDropFusion checks that an element store whose value a
// statement discards drops it with the receiver and key, and that one whose
// value is read keeps it.
func TestSetElemDropFusion(t *testing.T) {
	_, _, f := compileF(t, "function f(a, i, x) { a[i] = x; }")
	if !hasOp(f, OpSetElemDrop) || hasOp(f, OpSetElem) || hasOp(f, OpPop) {
		t.Fatalf("statement store did not fuse: %+v", f.Code)
	}
	_, _, f = compileF(t, "function f(a, i, x) { return a[i] = x; }")
	if hasOp(f, OpSetElemDrop) || !hasOp(f, OpSetElem) {
		t.Fatalf("read store fused: %+v", f.Code)
	}
}
