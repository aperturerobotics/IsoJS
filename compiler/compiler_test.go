package compiler

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func findProto(t *testing.T, prog *Program, atoms *Strings, name string) *FuncProto {
	// Search compiled prototypes by interned function name.
	t.Helper()
	for _, p := range prog.Protos {
		if atoms.Text(p.Name) == name {
			return p
		}
	}
	t.Fatalf("prototype %q not found", name)
	return nil
}

func hasOp(proto *FuncProto, code OpCode) bool {
	for _, op := range proto.Code {
		if op.Code == code {
			return true
		}
	}
	return false
}

func TestEmptyAndParseErrors(t *testing.T) {
	// Reject blank/whitespace source with the exact expected message.
	atoms := NewStrings()
	_, err := Compile("   \n\t  ", false, atoms)
	if err == nil || err.Kind != DiagnosticParseError || err.Message != "Code cannot be empty." {
		t.Fatalf("expected empty-source ParseError, got %+v", err)
	}
	if err.Error() != "Code cannot be empty." {
		t.Fatalf("unexpected Error(): %q", err.Error())
	}

	// Reject malformed syntax with a ParseError and non-nil offset.
	_, err = Compile("const x = ;", false, atoms)
	if err == nil || err.Kind != DiagnosticParseError || err.Offset == nil {
		t.Fatalf("expected syntax ParseError with offset, got %+v", err)
	}

	// Reject duplicate lexical declarations in the same scope.
	_, err = Compile("let a = 1; let a = 2;", false, atoms)
	if err == nil || err.Kind != DiagnosticParseError {
		t.Fatalf("expected duplicate declaration error, got %+v", err)
	}

	// Reject illegal break/continue outside loops.
	if _, err = Compile("break;", false, atoms); err == nil {
		t.Fatalf("expected illegal break error")
	}
	if _, err = Compile("continue;", false, atoms); err == nil {
		t.Fatalf("expected illegal continue error")
	}
}

func TestFoldsSafeOuterConstsAndFusesImmediates(t *testing.T) {
	// Verify safe outer numeric consts fold away and fuse LocalStore/immediates.
	src := `
		"use strict";
		const SQRT = Math.sqrt;
		const SIM_W = 96;
		const SIM_H = 60;
		const PERTURBANCE = 0.03;
		function make() {
			const buf = new Float32Array(256);
			function update() {
				let s = 0;
				for (let x = 0; x < SIM_W; x += 1) {
					const row = x * SIM_W;
					s += buf[row + SIM_W * 2] * PERTURBANCE + (SIM_H - 2);
				}
				return s;
			}
			return {
				paint(u) {
					const sx = u * SIM_W;
					const a = buf;
					const base = 0;
					const hY = a[base + SIM_W * 2];
					return sx + hY + a[base + SIM_W * 2] + SQRT(0.6 * 0.6 + 1);
				},
				update,
			};
		}
		return make;
	`
	atoms := NewStrings()
	prog, err := CompileModule(src, false, atoms)
	if err != nil {
		t.Fatalf("CompileModule failed: %v", err)
	}
	update := findProto(t, prog, atoms, "update")
	paint := findProto(t, prog, atoms, "paint")

	// The folded outer consts are not read at all. The unfolded buf and SQRT
	// keep their checks: hoisted make and update may run before they are
	// initialized.
	for _, proto := range []*FuncProto{update, paint} {
		for _, op := range proto.Code {
			if name := atoms.Text(Atom(op.B)); op.Code == OpGetUpvalChk && name != "buf" && name != "SQRT" {
				t.Fatalf("proto %q checks folded upvalue %q", atoms.Text(proto.Name), name)
			}
		}
	}
	if len(update.Meta.Captures) != 1 {
		t.Fatalf("expected update to capture only buf, got %d captures", len(update.Meta.Captures))
	}

	// Verify fused JumpUnlessI, LocalStore(MUL_I), ArithLocalI(Add, 192), LocalStore(GET_ELEM), GetElemLocalOff, and 1.36 const.
	hasJumpUnlessI := false
	hasUpdateMulI := false
	hasAddI192 := false
	for _, op := range update.Code {
		if op.Code == OpJumpUnlessI && op.Arith == ArithLt && op.I == 96 {
			hasJumpUnlessI = true
		}
		if op.Code == OpLocalStore && op.Flags == LocalOpMulI && op.B == 96 {
			hasUpdateMulI = true
		}
		if op.Code == OpArithLocalI && op.Arith == ArithAdd && op.I == 192 {
			hasAddI192 = true
		}
	}
	if !hasJumpUnlessI {
		t.Fatalf("expected fused JumpUnlessI(Lt, 96) in update: %+v", update.Code)
	}
	if !hasUpdateMulI {
		t.Fatalf("expected fused LocalStore(MUL_I, 96) in update: %+v", update.Code)
	}
	if !hasAddI192 {
		t.Fatalf("expected folded ArithLocalI(Add, 192) in update: %+v", update.Code)
	}

	hasPaintMulI := false
	hasPaintGetElem := false
	hasGetElemLocalOff := false
	for _, op := range paint.Code {
		if op.Code == OpLocalStore && op.Flags == LocalOpMulI && op.B == 96 {
			hasPaintMulI = true
		}
		if op.Code == OpLocalStore && op.Flags == LocalOpGetElem && (op.B>>16) == 192 {
			hasPaintGetElem = true
		}
		if op.Code == OpGetElemLocalOff && op.I == 192 {
			hasGetElemLocalOff = true
		}
	}
	if !hasPaintMulI {
		t.Fatalf("expected fused LocalStore(MUL_I, 96) in paint: %+v", paint.Code)
	}
	if !hasPaintGetElem {
		t.Fatalf("expected fused LocalStore(GET_ELEM, off=192) in paint: %+v", paint.Code)
	}
	if !hasGetElemLocalOff {
		t.Fatalf("expected fused GetElemLocalOff(192) in paint: %+v", paint.Code)
	}

	six := 0.6
	expectedBits := math.Float64bits(six*six + 1.0)
	found136 := false
	for _, v := range prog.Consts {
		if v.Kind == ValueNum && math.Float64bits(v.Num) == expectedBits {
			found136 = true
			break
		}
	}
	if !found136 {
		t.Fatalf("expected folded constant 1.36 in prog.Consts: %+v", prog.Consts)
	}
}

func TestKeepsUpvalChkForEarlyHoistedCall(t *testing.T) {
	// Hoisted function called before outer const declaration must preserve GetUpvalChk (TDZ).
	src := `
		function outer() {
			f();
			const x = 42;
			function f() {
				return x;
			}
			return f;
		}
		return outer;
	`
	atoms := NewStrings()
	prog, err := CompileModule(src, false, atoms)
	if err != nil {
		t.Fatalf("CompileModule failed: %v", err)
	}
	f := findProto(t, prog, atoms, "f")
	if !hasOp(f, OpGetUpvalChk) {
		t.Fatalf("expected GetUpvalChk in f for early-hoisted call before const x")
	}
}

func TestCanonicalizesFoldedNaNBits(t *testing.T) {
	// Folded NaN constants must use canonical math.NaN() bits.
	src := `
		const a = 0 / 0;
		const b = NaN;
		return a + b;
	`
	atoms := NewStrings()
	prog, err := CompileModule(src, false, atoms)
	if err != nil {
		t.Fatalf("CompileModule failed: %v", err)
	}
	canon := math.Float64bits(math.NaN())
	sawNaN := false
	for _, c := range prog.Consts {
		if c.Kind == ValueNum && math.IsNaN(c.Num) {
			sawNaN = true
			if math.Float64bits(c.Num) != canon {
				t.Fatalf("non-canonical NaN bits: %x != %x", math.Float64bits(c.Num), canon)
			}
		}
	}
	if !sawNaN {
		t.Fatalf("expected canonical NaN in constant pool")
	}
}

func TestFusesNumericAddOneForLoopsOnlyWhenSound(t *testing.T) {
	// Helper reports whether compiled function f contains ForLoopLt / ForLoopLe.
	hasForLoop := func(src string) (bool, bool) {
		// Compile src and inspect function f for fused for-loop opcodes.
		atoms := NewStrings()
		prog, err := Compile(src, false, atoms)
		if err != nil {
			t.Fatalf("Compile(%q) failed: %v", src, err)
		}
		f := findProto(t, prog, atoms, "f")
		return hasOp(f, OpForLoopLt), hasOp(f, OpForLoopLe)
	}

	// Sound cases must fuse.
	lt, le := hasForLoop("function f(n) { for (let i = 0; i < n; i += 1) {} }")
	if !lt || le {
		t.Fatalf("expected (true, false) for < loop, got (%v, %v)", lt, le)
	}
	lt, le = hasForLoop("function f(n) { for (let i = 0; i <= n; i++) {} }")
	if lt || !le {
		t.Fatalf("expected (false, true) for <= loop, got (%v, %v)", lt, le)
	}
	lt, le = hasForLoop("function f(n) { for (var i = 0; i < n; i = i + 1) {} }")
	if !lt || le {
		t.Fatalf("expected (true, false) for var i = i + 1 loop, got (%v, %v)", lt, le)
	}

	// Unsound cases must NOT fuse.
	unsound := []string{
		"function f(n) { for (let i = 0, _ = (i = 'x'); i < n; i += 1) {} }",
		"function f(n) { for (var i = 0; i < n; i += 1) { var i = 'x'; } }",
		"function f(n) { for (i = 0; i < n; i += 1) { var i = 'x'; } }",
		"function f(n) { for (var i = 0, [i] = ['x']; i < n; i += 1) {} }",
		"function f(n) { for (let i = 0; i < n; i += 1) { const g = () => i; } }",
		"function f(n) { for (const i = 0; i < n; i += 1) {} }",
		"function f(n) { for (let i = 0; i < n; i += 1) { i = 10; } }",
	}
	for _, src := range unsound {
		gotLt, gotLe := hasForLoop(src)
		if gotLt || gotLe {
			t.Fatalf("must not fuse unsound loop %q, got (%v, %v)", src, gotLt, gotLe)
		}
	}
}

func TestPeepholeFusions(t *testing.T) {
	// Verify GetLocal2, GetPropLocal, ArithLocalI, SubI/DivI, JumpIfFalseLtLocal, and JumpUnlessI.
	src := `
		function calc(a, b, obj) {
			let r = (a + 1) - 2 + (b * 3) / 4;
			if (a < b) {
				r += obj.x;
			}
			if (a < 10) {
				return r;
			}
			return 0;
		}
	`
	atoms := NewStrings()
	prog, err := Compile(src, false, atoms)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	calc := findProto(t, prog, atoms, "calc")
	for _, want := range []OpCode{OpArithLocalI, OpSubI, OpDivI, OpGetPropLocal, OpJumpIfFalseLtLocal, OpJumpUnlessI} {
		if !hasOp(calc, want) {
			t.Fatalf("expected peephole opcode %v in calc", want)
		}
	}
}

func TestConstantLeftOperandFusesWithNumericRight(t *testing.T) {
	// An integer constant left of + or * over a numeric operator commutes into
	// AddI or MulI; one over an operand that may be a string keeps its order.
	src := `
		function f(i, s) {
			return (97 + i % 26) + (3 * (i - 1)) + (1 + s);
		}
	`
	atoms := NewStrings()
	prog, err := Compile(src, false, atoms)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	f := findProto(t, prog, atoms, "f")
	for _, want := range []OpCode{OpAddI, OpMulI} {
		if !hasOp(f, want) {
			t.Fatalf("expected %v in f: %+v", want, f.Code)
		}
	}

	// Only 1 + s still pushes its constant first.
	ints := 0
	for _, op := range f.Code {
		if op.Code == OpInt {
			ints++
		}
	}
	if ints != 1 {
		t.Fatalf("got %d OpInt, want 1 for 1 + s: %+v", ints, f.Code)
	}
}

func TestClosuresAndNestedCaptures(t *testing.T) {
	// Verify cell creation in outer, CaptureCell in middle, and CaptureUpval in inner.
	src := `
		function outer(x) {
			let y = x + 1;
			function middle() {
				return () => y;
			}
			return middle;
		}
	`
	atoms := NewStrings()
	prog, err := Compile(src, false, atoms)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	outer := findProto(t, prog, atoms, "outer")
	middle := findProto(t, prog, atoms, "middle")
	if !hasOp(outer, OpNewCell) {
		t.Fatalf("expected OpNewCell in outer")
	}
	if len(middle.Meta.Captures) != 1 || middle.Meta.Captures[0].Kind != CaptureCell {
		t.Fatalf("expected CaptureCell in middle, got %+v", middle.Meta.Captures)
	}

	// Arrow prototype should forward via CaptureUpval.
	foundArrow := false
	for _, p := range prog.Protos {
		if p.IsArrow {
			foundArrow = true
			if len(p.Meta.Captures) != 1 || p.Meta.Captures[0].Kind != CaptureUpval {
				t.Fatalf("expected CaptureUpval in arrow, got %+v", p.Meta.Captures)
			}
		}
	}
	if !foundArrow {
		t.Fatalf("expected arrow prototype")
	}
}

func TestAsyncAwaitAndModuleRestrictions(t *testing.T) {
	// Top-level await and for-await succeed in Compile (async program) and fail in CompileModule.
	atoms := NewStrings()
	prog, err := Compile("const x = await fetch(); for await (const y of xs) { log(y); }", false, atoms)
	if err != nil {
		t.Fatalf("Compile with top-level await failed: %v", err)
	}
	if !prog.Protos[0].IsAsync || !prog.Protos[0].IsProgram {
		t.Fatalf("expected async program proto")
	}
	if !hasOp(prog.Protos[0], OpAwait) || !hasOp(prog.Protos[0], OpGetAsyncIter) {
		t.Fatalf("expected OpAwait and OpGetAsyncIter")
	}

	// Synchronous module rejects top-level for-await.
	if _, err := CompileModule("for await (const y of xs) {}", false, atoms); err == nil {
		t.Fatalf("expected CompileModule to reject top-level for-await")
	}

	// Synchronous module sets IsModuleEntry and IsAsync=false.
	mod, err := CompileModule("return 123;", false, atoms)
	if err != nil {
		t.Fatalf("CompileModule failed: %v", err)
	}
	if !mod.Protos[0].IsModuleEntry || mod.Protos[0].IsAsync {
		t.Fatalf("expected sync module entry flags")
	}
}

func TestGeneratorsClassesDestructuringAndControlFlow(t *testing.T) {
	// Compile a rich program exercising generators, classes, super, destructuring, spread, templates, and regex.
	src := `
		class Base {
			static tag = "base";
			static { this.ready = true; }
			x = 1;
			constructor(v) { this.v = v; }
			get val() { return this.v; }
			set val(n) { this.v = n; }
			[ "dyn" ]() { return this.x; }
		}
		class Derived extends Base {
			constructor(v) {
				super(v);
			}
			read() {
				return super.val;
			}
		}
		function* gen(arr) {
			yield 1;
			const v = yield 2;
			yield* arr;
			return v;
		}
		async function* agen(xs) {
			for await (const item of xs) {
				yield item;
			}
		}
		function work(a = 1, [b, , ...rest] = [2, 3, 4], { c: d = 5, ...others } = {}) {
			let total = a + b + d + rest.length;
			const copy = [...rest, 9];
			const merged = { ...others, total };
			const maybe = merged?.nested?.[0]?.(1) ?? fn(1, ...copy) ?? 0;
			const re = /abc[0-9]+/gi;
			const big = 123_456_789n;
			const hex = 0xff + 0b1010 + 0o77;
			const msg = ` + "`hello ${total}!`" + `;
			const tagged = tag` + "`raw\\n${maybe}`" + `;
			outer: for (let k in merged) {
				switch (k) {
				case "total":
					continue outer;
				default:
					break outer;
				}
			}
			try {
				if (re && big && hex && msg && tagged) {
					return total;
				}
			} catch (e) {
				throw e;
			} finally {
				total++;
			}
			return total;
		}
	`
	atoms := NewStrings()
	prog, err := Compile(src, false, atoms)
	if err != nil {
		t.Fatalf("Compile rich program failed: %v", err)
	}
	if !prog.NamesConstructor {
		t.Fatalf("expected NamesConstructor=true for class with constructor")
	}
	if len(prog.BigInts) != 1 || prog.BigInts[0].Int64() != 123456789 {
		t.Fatalf("unexpected BigInts: %+v", prog.BigInts)
	}
	if len(prog.Templates) != 1 || prog.Templates[0].Raw[0] != "raw\\n" {
		t.Fatalf("unexpected Templates: %+v", prog.Templates)
	}

	// Verify generator and control-flow opcodes across compiled prototypes.
	gen := findProto(t, prog, atoms, "gen")
	if !gen.IsGenerator || !hasOp(gen, OpGeneratorStart) || !hasOp(gen, OpYieldDrop) || !hasOp(gen, OpYield) || !hasOp(gen, OpYieldStar) {
		t.Fatalf("expected generator opcodes in gen")
	}
	work := findProto(t, prog, atoms, "work")
	for _, want := range []OpCode{OpArraySpread, OpObjectSpread, OpOptChain, OpOptCall, OpCallSpread, OpRegExp, OpTemplate, OpForIn, OpPushCatch, OpPushFinally} {
		if !hasOp(work, want) {
			t.Fatalf("expected opcode %v in work", want)
		}
	}
}

func TestTypeScriptErasureAndRejections(t *testing.T) {
	// Valid TypeScript with types, interfaces, type-only namespaces, generics, as/satisfies, and ambient decls.
	validTS := `
		type ID = string | number;
		interface User<T> { id: ID; data: T; }
		namespace TypesOnly {
			export type Flag = boolean;
			export interface Meta { version: number; }
		}
		declare enum AmbientEnum { A = 1 }
		declare namespace AmbientNS { const x: number; }
		declare function ext(x: number): void;

		function greet<T>(u: User<T>, prefix?: string): string {
			const id = (u.id as string)!;
			const meta = { ok: true } satisfies Record<string, boolean>;
			return (prefix ?? "hi") + id + (meta.ok ? "!" : "");
		}
		const out = greet<number>({ id: "1", data: 2 });
	`
	atoms := NewStrings()
	if _, err := Compile(validTS, true, atoms); err != nil {
		t.Fatalf("valid TypeScript failed to compile: %v", err)
	}

	// Unsupported TypeScript constructs must fail with DiagnosticUnsupportedSyntax and exact messages.
	rejected := []struct {
		src     string
		wantSub string
	}{
		{"@sealed class A {}", "Decorators are not supported"},
		{"enum Color { Red, Blue }", "TypeScript enums are not supported"},
		{"namespace Runtime { export const x = 1; }", "TypeScript namespaces with runtime values are not supported"},
		{"import x = require('y');", "TypeScript 'import =' declarations are not supported"},
		{"export = foo;", "TypeScript 'export =' declarations are not supported"},
		{"const x = <number>y;", "Angle-bracket type assertions are not supported"},
		{"class C { constructor(public x: number) {} }", "TypeScript parameter properties are not supported"},
	}
	for _, tc := range rejected {
		_, err := Compile(tc.src, true, atoms)
		if err == nil {
			t.Fatalf("expected error for %q", tc.src)
		}
		if err.Kind != DiagnosticUnsupportedSyntax {
			t.Fatalf("expected UnsupportedSyntax for %q, got %v (%s)", tc.src, err.Kind, err.Message)
		}
		if !strings.Contains(err.Message, tc.wantSub) {
			t.Fatalf("for %q expected %q in %q", tc.src, tc.wantSub, err.Message)
		}
	}

	// A sloppy with statement compiles and throws UnsupportedSyntax when it
	// runs, as psychoscript reports it.
	if _, err := Compile("with (obj) { a = 1; }", false, atoms); err != nil {
		t.Fatalf("with statement: got %+v, want a runtime throw", err)
	}

	// A declared private name compiles and throws only when it runs, as in
	// psychoscript; an undeclared one fails to compile.
	if _, err := Compile("class A { #x = 1; }", false, atoms); err != nil {
		t.Fatalf("expected private class member to compile, got %+v", err)
	}
	if _, err := Compile("class A { f(o) { return o.#y; } }", false, atoms); err == nil || !strings.Contains(err.Message, "Private class members") {
		t.Fatalf("expected a private name error for an undeclared name, got %+v", err)
	}
}

func TestCompileInternalIntrinsics(t *testing.T) {
	// Verify $Call and $ArraySet lower to OpCall and, in statement position,
	// OpSetElemDrop in CompileInternal.
	atoms := NewStrings()
	prog, err := CompileInternal("$Call(fn, thisArg, 1, 2); $ArraySet(arr, 0, 99);", atoms)
	if err != nil {
		t.Fatalf("CompileInternal failed: %v", err)
	}
	if !hasOp(prog.Protos[0], OpCall) || !hasOp(prog.Protos[0], OpSetElemDrop) {
		t.Fatalf("expected OpCall and OpSetElemDrop from internal intrinsics")
	}
}

func TestExportedContractHelpers(t *testing.T) {
	// Exercise all exported capability-contract helpers directly.
	atoms := NewStrings()
	a := atoms.Intern("foo")
	b := atoms.Intern("bar")
	if atoms.Text(a) != "foo" || atoms.Len() != 2 {
		t.Fatalf("unexpected Strings state")
	}
	list := Atoms(atoms)
	if len(list) != 2 || list[0] != "foo" || list[1] != "bar" {
		t.Fatalf("unexpected Atoms output: %v", list)
	}

	var code []Op
	imm := int32(5)
	Add(&code, &imm)
	Add(&code, nil)
	ArithOp(&code, ArithMul, &imm)
	ArithOp(&code, ArithLt, nil)
	AsyncClose(&code, 2)
	CopyProps(&code)
	Define(&code, a)
	DefineHidden(&code, b)
	DelegateCall(&code, 3, DelegateAsync|DelegateNoArg)

	if code[0].Code != OpAddI || code[1].Code != OpAdd || code[2].Code != OpMulI || code[3].Code != OpLt {
		t.Fatalf("unexpected Add/ArithOp instructions: %+v", code[:4])
	}
	if code[4].Code != OpAsyncClose || code[5].Code != OpObjectSpread || code[6].Code != OpDefineField || code[7].Code != OpDefineMethod || code[8].Code != OpDelegateCall {
		t.Fatalf("unexpected helper instructions: %+v", code[4:])
	}

	// Verify DataOperand and DataOperands.
	if op, ok := DataOperand(Op{Code: OpGetLocal, A: 7}); !ok || op != 7 {
		t.Fatalf("unexpected DataOperand: %d, %v", op, ok)
	}
	if ops := DataOperands(Op{Code: OpGetLocal2, A: 1, B: 2}); len(ops) != 2 || ops[0] != 1 || ops[1] != 2 {
		t.Fatalf("unexpected DataOperands: %v", ops)
	}

	// Verify ArrayLen, calleeName, CheckAssignment, NumToString, DiagnosticKind.String.
	if n, ok := ArrayLen([]Expr{&NumLit{Val: 1}, &NumLit{Val: 2}}); !ok || n != 2 {
		t.Fatalf("expected ArrayLen=2, true; got %d, %v", n, ok)
	}
	if _, ok := ArrayLen([]Expr{&SpreadExpr{Arg: &IdentExpr{Name: "x"}}}); ok {
		t.Fatalf("expected ArrayLen=false for spread")
	}
	if calleeName(&MemberExpr{Object: &IdentExpr{Name: "a"}, Property: &IdentExpr{Name: "b"}}) != "a.b" {
		t.Fatalf("unexpected calleeName")
	}
	if err := CheckAssignment(&NumLit{Val: 1}); err == nil {
		t.Fatalf("expected CheckAssignment error for literal")
	}
	if err := CheckAssignment(&IdentExpr{Name: "eval"}); err != nil {
		t.Fatalf("eval is assignable as in psychoscript: %v", err)
	}
	if NumToString(math.NaN()) != "NaN" || NumToString(math.Inf(1)) != "Infinity" || NumToString(math.Copysign(0, -1)) != "0" {
		t.Fatalf("unexpected NumToString output")
	}
	if DiagnosticParseError.String() != "ParseError" || DiagnosticUnsupportedSyntax.String() != "UnsupportedSyntax" || DiagnosticExecutionFailure.String() != "ExecutionFailure" {
		t.Fatalf("unexpected DiagnosticKind.String()")
	}
}

// --- Additional focused coverage tests ---

// compileF compiles src (non-TypeScript) and returns the program, atoms, and the prototype named "f".
func compileF(t *testing.T, src string) (*Program, *Strings, *FuncProto) {
	t.Helper()
	atoms := NewStrings()
	prog, err := Compile(src, false, atoms)
	if err != nil {
		t.Fatalf("Compile(%q) failed: %v", src, err)
	}
	return prog, atoms, findProto(t, prog, atoms, "f")
}

func countOp(proto *FuncProto, code OpCode) int {
	n := 0
	for _, op := range proto.Code {
		if op.Code == code {
			n++
		}
	}
	return n
}

func findOp(proto *FuncProto, code OpCode) (Op, bool) {
	for _, op := range proto.Code {
		if op.Code == code {
			return op, true
		}
	}
	return Op{}, false
}

func requireOps(t *testing.T, proto *FuncProto, what string, codes ...OpCode) {
	t.Helper()
	for _, code := range codes {
		if !hasOp(proto, code) {
			t.Fatalf("%s: expected opcode %v in %+v", what, code, proto.Code)
		}
	}
}

func requirePatchedJumps(t *testing.T, proto *FuncProto) {
	t.Helper()
	for i, op := range proto.Code {
		switch op.Code {
		case OpJump, OpJumpIfFalse, OpJumpIfTrue:
			if int(op.A) > len(proto.Code) {
				t.Fatalf("jump at %d targets %d beyond code length %d", i, op.A, len(proto.Code))
			}
		}
	}
}

func hasStrConst(prog *Program, s string) bool {
	for _, c := range prog.Consts {
		if c.Kind == ValueStr && c.Str == s {
			return true
		}
	}
	return false
}

func hasNumConst(prog *Program, n float64) bool {
	for _, c := range prog.Consts {
		if c.Kind == ValueNum && c.Num == n {
			return true
		}
	}
	return false
}

func TestWhileAndDoWhileLoops(t *testing.T) {
	// While loop: test, JumpIfFalse exit, body, backward Jump to loop top.
	_, _, f := compileF(t, "function f(n, g) { while (g(n)) { n = g(n); } return n; }")
	requireOps(t, f, "while", OpJumpIfFalse, OpJump, OpCall)
	jf, _ := findOp(f, OpJumpIfFalse)
	back := -1
	for i, op := range f.Code {
		if op.Code == OpJump && int(op.A) < i {
			back = i
		}
	}
	if back < 0 {
		t.Fatalf("while: expected backward jump, got %+v", f.Code)
	}
	if int(jf.A) != back+1 {
		t.Fatalf("while: exit jump target %d should follow back-edge at %d", jf.A, back)
	}

	// Do-while: body precedes test, conditional back-edge via JumpIfTrue to body top.
	_, _, f = compileF(t, "function f(n, g) { do { n = g(n); } while (g(n)); return n; }")
	jt, ok := findOp(f, OpJumpIfTrue)
	if !ok || jt.A != 0 {
		t.Fatalf("do-while: expected JumpIfTrue back to 0, got %+v", f.Code)
	}
	if hasOp(f, OpJumpIfFalse) {
		t.Fatalf("do-while must not emit JumpIfFalse: %+v", f.Code)
	}

	// Break/continue inside while resolve to loop exit / loop top.
	_, _, f = compileF(t, "function f(g) { while (g()) { if (g()) continue; if (g()) break; g(); } return 1; }")
	if countOp(f, OpJump) < 3 {
		t.Fatalf("while break/continue: expected >=3 jumps, got %+v", f.Code)
	}
	requirePatchedJumps(t, f)

	// Break/continue inside do-while: continue targets the test, break the loop end.
	_, _, f = compileF(t, "function f(g) { do { if (g()) continue; if (g()) break; } while (g()); return 2; }")
	requirePatchedJumps(t, f)
	jt, _ = findOp(f, OpJumpIfTrue)
	jtIdx := -1
	for i, op := range f.Code {
		if op.Code == OpJumpIfTrue {
			jtIdx = i
		}
	}
	var sawCont, sawBreak bool
	for i, op := range f.Code {
		if op.Code != OpJump || i > jtIdx {
			continue
		}
		if int(op.A) == jtIdx+1 {
			sawBreak = true
		} else if int(op.A) > i && int(op.A) < jtIdx {
			sawCont = true
		}
	}
	if !sawCont || !sawBreak || jt.A != 0 {
		t.Fatalf("do-while continue=%v break=%v: %+v", sawCont, sawBreak, f.Code)
	}
}

func TestLabeledBreakAndContinue(t *testing.T) {
	// Labeled continue to outer loop and labeled break out of nested loops.
	src := `
		function f(xs, ys) {
			let s = 0;
			outer: while (s < 100) {
				inner: for (const y of ys) {
					if (y) continue outer;
					if (!y) break inner;
					if (s) break outer;
				}
				s++;
			}
			block: {
				if (s) break block;
				s = 7;
			}
			a: b: for (let i = 0; i < 3; i++) { continue a; }
			sw: switch (s) { case 1: break sw; }
			return s;
		}
	`
	_, _, f := compileF(t, src)
	// Leaving the for-of via continue outer / break outer must close the iterator.
	if countOp(f, OpIterClose) < 2 {
		t.Fatalf("expected IterClose on labeled exits from for-of, got %+v", f.Code)
	}
	requirePatchedJumps(t, f)

	// Continue targeting a non-loop label is illegal.
	atoms := NewStrings()
	_, err := Compile("function f() { lbl: { continue lbl; } }", false, atoms)
	if err == nil || err.Kind != DiagnosticParseError || !strings.Contains(err.Message, "Unsyntactic continue") {
		t.Fatalf("expected unsyntactic continue for non-loop label, got %+v", err)
	}
	// Break to an unknown label is rejected.
	if _, err := Compile("function f() { while (1) { break nope; } }", false, atoms); err == nil {
		t.Fatalf("expected error for unknown break label")
	}
	_, err = Compile("break;", false, atoms)
	if err == nil || !strings.Contains(err.Message, "Unsyntactic break") || err.Offset == nil {
		t.Fatalf("expected illegal break message with offset, got %+v", err)
	}
}

func TestSwitchDefaultAndFallthrough(t *testing.T) {
	// Each case test fuses into JumpUnlessI(!==), which jumps to its body
	// when the values are equal; default is reached via the fallback Jump.
	src := `
		function f(x, g) {
			switch (x) {
			case 1:
				g(1);
			case 2:
				g(2);
				break;
			default:
				g(3);
			case 4:
				g(4);
			}
			return x;
		}
	`
	_, _, f := compileF(t, src)
	requirePatchedJumps(t, f)
	tests := 0
	for _, op := range f.Code {
		if op.Code == OpJumpUnlessI && op.Arith == ArithStrictNe {
			tests++
		}
	}
	if tests != 3 || countOp(f, OpStrictEq) != 0 || countOp(f, OpJumpIfTrue) != 0 {
		t.Fatalf("expected 3 fused !== case tests, got %d: %+v", tests, f.Code)
	}
	calls := []int{}
	for i, op := range f.Code {
		if op.Code == OpCall {
			calls = append(calls, i)
		}
	}
	if len(calls) != 4 {
		t.Fatalf("expected 4 calls, got %d", len(calls))
	}
	// Fallthrough: no jump between case 1 body call and case 2 body call.
	for i := calls[0]; i < calls[1]; i++ {
		if f.Code[i].Code == OpJump {
			t.Fatalf("unexpected jump between fallthrough cases: %+v", f.Code)
		}
	}
	// Default jump target must land at the default case body (after case 2's break).
	dispatchEnd := -1
	for i, op := range f.Code {
		if op.Code == OpJump {
			dispatchEnd = i
			break
		}
	}
	target := int(f.Code[dispatchEnd].A)
	if target <= calls[1] || target > calls[2] {
		t.Fatalf("default jump target %d should be in (%d, %d]", target, calls[1], calls[2])
	}

	// Switch without default: fallback jump goes past all cases.
	_, _, f = compileF(t, "function f(x, g) { switch (x) { case 'a': g(); } return 0; }")
	var j Op
	for _, op := range f.Code {
		if op.Code == OpJump {
			j = op
			break
		}
	}
	callIdx := -1
	for i, op := range f.Code {
		if op.Code == OpCall {
			callIdx = i
		}
	}
	if int(j.A) <= callIdx {
		t.Fatalf("no-default jump target %d should be after case body (%d)", j.A, callIdx)
	}
}

func TestTryCatchFinallyVariants(t *testing.T) {
	// try/catch only: PushCatch, PopTry, no PushFinally.
	_, _, f := compileF(t, "function f(g) { try { g(); } catch (e) { g(e); } }")
	requireOps(t, f, "try/catch", OpPushCatch, OpPopTry)
	if hasOp(f, OpPushFinally) {
		t.Fatalf("unexpected PushFinally without finally")
	}
	requirePatchedJumps(t, f)

	// Optional catch binding pops the exception value.
	_, _, f = compileF(t, "function f(g) { try { g(); } catch { g(0); } }")
	requireOps(t, f, "catch without param", OpPushCatch, OpPop)

	// Destructured catch parameter.
	_, _, f = compileF(t, "function f(g) { try { g(); } catch ({ message }) { g(message); } }")
	requireOps(t, f, "destructured catch", OpDestructProp)

	// try/finally: finally block emitted twice (normal + exceptional path) with rethrow.
	_, _, f = compileF(t, "function f(g) { try { g(1); } finally { g(2); } }")
	requireOps(t, f, "try/finally", OpPushFinally, OpPopTry, OpThrow)
	if hasOp(f, OpPushCatch) {
		t.Fatalf("unexpected PushCatch without catch")
	}
	if countOp(f, OpCall) != 3 {
		t.Fatalf("expected finally body duplicated (3 calls), got %d", countOp(f, OpCall))
	}

	// try/catch/finally with return inside try runs the finally block before returning.
	_, _, f = compileF(t, "function f(g) { try { return g(1); } catch (e) { throw e; } finally { g(2); } }")
	requireOps(t, f, "try/catch/finally", OpPushFinally, OpPushCatch, OpThrow, OpReturn)
	if countOp(f, OpCall) != 4 {
		t.Fatalf("expected finally inlined on return path (4 calls), got %d: %+v", countOp(f, OpCall), f.Code)
	}

	// break out of try/finally inside a loop also inlines finally.
	_, _, f = compileF(t, "function f(g) { while (g()) { try { break; } finally { g(); } } }")
	if countOp(f, OpCall) != 4 {
		t.Fatalf("expected finally inlined on break (4 calls), got %d: %+v", countOp(f, OpCall), f.Code)
	}
}

func TestForInForOfForAwaitOf(t *testing.T) {
	// for-in with const declaration.
	_, _, f := compileF(t, "function f(o, g) { for (const k in o) { g(k); } }")
	requireOps(t, f, "for-in", OpForIn, OpIterNext)
	if hasOp(f, OpGetIter) || hasOp(f, OpIterClose) {
		t.Fatalf("for-in must not use GetIter/IterClose")
	}

	// for-in with var and with an existing assignment target (member).
	_, _, f = compileF(t, "function f(o, t) { for (var k in o) {} for (t.k in o) {} }")
	if countOp(f, OpForIn) != 2 || !hasOp(f, OpSetProp) {
		t.Fatalf("for-in var/member target: %+v", f.Code)
	}

	// for-of with destructuring and break closes iterator.
	_, _, f = compileF(t, "function f(xs, g) { for (const [a, b] of xs) { if (a) break; g(b); } }")
	requireOps(t, f, "for-of", OpGetIter, OpIterNext, OpIterClose)
	if hasOp(f, OpAwait) || hasOp(f, OpGetAsyncIter) || hasOp(f, OpForIn) {
		t.Fatalf("sync for-of must not await or use ForIn")
	}
	requirePatchedJumps(t, f)

	// for-of with identifier target and let with continue.
	_, _, f = compileF(t, "function f(xs) { let x; for (x of xs) {} for (let y of xs) { continue; } return x; }")
	if countOp(f, OpGetIter) != 2 {
		t.Fatalf("expected 2 GetIter, got %+v", f.Code)
	}

	// for-await-of in async function: GetAsyncIter, then each step awaits
	// a DelegateCall's next() and reads its DelegateResult; return closes
	// asynchronously.
	_, _, f = compileF(t, "async function f(xs) { for await (const x of xs) { if (x) return x; } }")
	requireOps(t, f, "for-await", OpGetAsyncIter, OpDelegateCall, OpAwait, OpDelegateResult, OpAsyncClose, OpCheckObject)
	if !f.IsAsync {
		t.Fatalf("expected async proto")
	}
	if hasOp(f, OpIterClose) || hasOp(f, OpGetIter) || hasOp(f, OpIterNext) {
		t.Fatalf("for-await must use AsyncClose/GetAsyncIter/DelegateCall, not IterClose/GetIter/IterNext")
	}
	// for-await-of outside an async function is rejected.
	if _, err := Compile("function f(xs) { for await (const x of xs) {} }", false, NewStrings()); err == nil {
		t.Fatalf("expected for-await in non-async function to fail")
	}
}

func TestUnaryOperators(t *testing.T) {
	cases := []struct {
		src  string
		want OpCode
	}{
		{"function f(a) { return +a; }", OpToNumber},
		{"function f(a) { return -a; }", OpNeg},
		{"function f(a) { return !a; }", OpNot},
		{"function f(a) { return ~a; }", OpBitNot},
		{"function f(a) { return typeof a; }", OpTypeof},
		{"function f() { return typeof someGlobal; }", OpTypeofGlobal},
		{"function f(a) { return void a; }", OpUndef},
		{"function f(a) { return delete a.b; }", OpDelProp},
		{"function f(a, k) { return delete a[k]; }", OpDelElem},
	}
	for _, tc := range cases {
		_, _, f := compileF(t, tc.src)
		if !hasOp(f, tc.want) {
			t.Fatalf("%q: expected %v in %+v", tc.src, tc.want, f.Code)
		}
	}
	// typeof local must not use TypeofGlobal; typeof global must not emit plain Typeof.
	_, _, f := compileF(t, "function f(a) { return typeof a; }")
	if hasOp(f, OpTypeofGlobal) {
		t.Fatalf("typeof local should not use TypeofGlobal")
	}
	prog, atoms, f := compileF(t, "function f() { return typeof (someGlobal); }")
	op, _ := findOp(f, OpTypeofGlobal)
	if hasOp(f, OpTypeof) || atoms.Text(prog.Globals[op.A]) != "someGlobal" {
		t.Fatalf("typeof global: %+v globals=%v", f.Code, prog.Globals)
	}
	// delete on member records property atom.
	_, atoms, f = compileF(t, "function f(a) { return delete a.prop; }")
	op, _ = findOp(f, OpDelProp)
	if atoms.Text(Atom(op.A)) != "prop" {
		t.Fatalf("delete atom mismatch: %q", atoms.Text(Atom(op.A)))
	}
	// delete on a non-member expression evaluates, pops, and yields true.
	_, _, f = compileF(t, "function f(a) { return delete (a + 1); }")
	requireOps(t, f, "delete expr", OpPop, OpTrue)
	if hasOp(f, OpDelProp) || hasOp(f, OpDelElem) {
		t.Fatalf("delete expr must not delete a property")
	}
	// delete super.x throws ReferenceError at runtime.
	atoms = NewStrings()
	prog, err := Compile("class A { m() { return delete super.x; } }", false, atoms)
	if err != nil {
		t.Fatalf("delete super compile: %v", err)
	}
	if !hasOp(findProto(t, prog, atoms, "m"), OpThrowReference) {
		t.Fatalf("expected ThrowReference for delete super.x")
	}
	// void pops its operand.
	_, _, f = compileF(t, "function f(g) { return void g(); }")
	requireOps(t, f, "void", OpCall, OpPop, OpUndef)
}

func TestUpdateExpressions(t *testing.T) {
	// Prefix and postfix increments on members.
	_, _, f := compileF(t, "function f(o, k) { return [o.x++, --o[k], ++o.y, o[k]--]; }")
	requireOps(t, f, "member update", OpInc, OpDec, OpToNumeric, OpSetProp, OpSetElem)
	if countOp(f, OpToNumeric) != 2 {
		t.Fatalf("only postfix updates emit ToNumeric, got %d", countOp(f, OpToNumeric))
	}
	// A discarded postfix update compiles as prefix, and a static store to
	// this reads this after the value through OpSetPropThis, dropping it.
	_, _, f = compileF(t, "function f(o) { o.x++; this.z--; }")
	if countOp(f, OpToNumeric) != 0 || countOp(f, OpThis) != 0 {
		t.Fatalf("statement updates keep no old value: %+v", f.Code)
	}
	requireOps(t, f, "statement update", OpInc, OpDec, OpSetProp, OpSetPropThis)
	for _, op := range f.Code {
		if (op.Code == OpSetProp || op.Code == OpSetPropThis) && op.C != 1 {
			t.Fatalf("statement store keeps its value: %+v", op)
		}
	}
	if _, err := Compile("function f() { 1++; }", false, NewStrings()); err == nil {
		t.Fatalf("expected invalid update target error")
	}
	if _, err := Compile("function f() { eval++; }", false, NewStrings()); err != nil {
		t.Fatalf("eval updates compile as in psychoscript: %v", err)
	}
}

func TestNewExpressions(t *testing.T) {
	// new without spread uses OpNew with argument count.
	_, _, f := compileF(t, "function f(C, a, b) { return new C(a, b); }")
	op, ok := findOp(f, OpNew)
	if !ok || op.A != 2 || hasOp(f, OpNewSpread) {
		t.Fatalf("expected OpNew A=2, got %+v", f.Code)
	}
	// new without parentheses has zero args.
	_, _, f = compileF(t, "function f(C) { return new C; }")
	op, ok = findOp(f, OpNew)
	if !ok || op.A != 0 {
		t.Fatalf("expected OpNew A=0, got %+v", f.Code)
	}
	// new with spread pushes its arguments under a count and uses
	// OpNewSpread, building no arguments array.
	_, _, f = compileF(t, "function f(C, xs, a) { return new C(a, ...xs, a); }")
	requireOps(t, f, "new spread", OpArgSpread, OpArgPush, OpNewSpread)
	if hasOp(f, OpNew) || hasOp(f, OpCallSpread) || hasOp(f, OpNewArray) || hasOp(f, OpArraySpread) {
		t.Fatalf("spread new must not emit OpNew/OpCallSpread or an array")
	}

	// Call with spread uses CallSpread; optional call uses OptCall.
	_, _, f = compileF(t, "function f(g, xs) { g(...xs); g?.(1); }")
	requireOps(t, f, "call spread", OpArgSpread, OpCallSpread, OpOptCall)
	// Member callee.
	_, _, f = compileF(t, "function f(ns) { return new ns.Ctor(1); }")
	op, _ = findOp(f, OpNew)
	if op.A != 1 {
		t.Fatalf("member new: %+v", f.Code)
	}
}

func TestBinaryOperators(t *testing.T) {
	ops := map[string]OpCode{
		"+": OpAdd, "-": OpSub, "*": OpMul, "/": OpDiv, "%": OpMod, "**": OpPow,
		"&": OpBitAnd, "|": OpBitOr, "^": OpBitXor, "<<": OpShl, ">>": OpShr, ">>>": OpUShr,
		"==": OpEq, "!=": OpNe, "===": OpStrictEq, "!==": OpStrictNe,
		"<": OpLt, "<=": OpLe, ">": OpGt, ">=": OpGe, "in": OpIn, "instanceof": OpInstanceOf,
	}
	for sym, want := range ops {
		// Non-local operands emit the unfused binary opcode directly.
		src := "function f(g, h) { return g() " + sym + " h(); }"
		_, _, f := compileF(t, src)
		if !hasOp(f, want) {
			t.Fatalf("%q: expected %v in %+v", src, want, f.Code)
		}
		for other, code := range ops {
			if other != sym && code != want && hasOp(f, code) {
				t.Fatalf("%q: unexpected %v", src, code)
			}
		}
		// Plain local operands fuse fusible arithmetic/comparisons into OpArithLocals.
		if arith, fusible := ArithOf(want); fusible {
			localSrc := "function f(a, b) { return a " + sym + " b; }"
			_, _, lf := compileF(t, localSrc)
			op, ok := findOp(lf, OpArithLocals)
			if !ok || op.Arith != arith {
				t.Fatalf("%q: expected OpArithLocals(%v), got %+v", localSrc, arith, lf.Code)
			}
		}
		if binaryOpCode(sym) != want {
			t.Fatalf("binaryOpCode(%q) = %v, want %v", sym, binaryOpCode(sym), want)
		}
	}
	if binaryOpCode("??") != OpNop {
		t.Fatalf("binaryOpCode of unknown op should be OpNop")
	}
	// Logical operators use keep-jumps, which pop the left operand when they
	// fall through, so no Pop follows them.
	logical := map[string]OpCode{"&&": OpJumpIfFalseKeep, "||": OpJumpIfTrueKeep, "??": OpJumpIfNotNullishKeep}
	for sym, want := range logical {
		_, _, f := compileF(t, "function f(a, b) { return a "+sym+" b; }")
		if !hasOp(f, want) || hasOp(f, OpPop) {
			t.Fatalf("%s: expected %v and no Pop in %+v", sym, want, f.Code)
		}
		for _, other := range logical {
			if other != want && hasOp(f, other) {
				t.Fatalf("%s: unexpected %v", sym, other)
			}
		}
	}
	// Conditional expression: the first arm's jump to the shared return
	// becomes a return of its own.
	_, _, f := compileF(t, "function f(a, b, c) { return a ? b : c; }")
	requireOps(t, f, "conditional", OpJumpIfFalse, OpReturn)
	if hasOp(f, OpJump) {
		t.Fatalf("conditional kept a jump to its return: %+v", f.Code)
	}
	requirePatchedJumps(t, f)
	// A conditional that is not returned keeps its jump.
	_, _, g := compileF(t, "function f(a, b, c) { const x = a ? b : c; return x + 1 }")
	requireOps(t, g, "conditional store", OpJumpIfFalse, OpJump)
}

// hasLocalArith reports whether f computes op over a local in one fused
// instruction, as a compound assignment to a local does: ArithLocals,
// ArithSetLocal, or the LocalStore that stores the result of two locals.
func hasLocalArith(f *FuncProto, op OpCode) bool {
	arith, ok := ArithOf(op)
	if !ok {
		return false
	}
	kind, storable := localStoreKind(arith)
	for _, o := range f.Code {
		switch {
		case (o.Code == OpArithLocals || o.Code == OpArithSetLocal) && o.Arith == arith:
			return true
		case o.Code == OpLocalStore && storable && o.Flags == kind:
			return true
		}
	}
	return false
}

func TestCompoundAndLogicalAssignment(t *testing.T) {
	compound := map[string]OpCode{
		"+=": OpAdd, "-=": OpSub, "*=": OpMul, "/=": OpDiv, "%=": OpMod, "**=": OpPow,
		"<<=": OpShl, ">>=": OpShr, ">>>=": OpUShr, "&=": OpBitAnd, "^=": OpBitXor, "|=": OpBitOr,
	}
	for sym, want := range compound {
		for _, src := range []string{
			"function f(a, b) { a " + sym + " b; return a; }",
			"function f(o, b) { o.x " + sym + " b; }",
			"function f(o, k, b) { o[k] " + sym + " b; }",
		} {
			_, _, f := compileF(t, src)
			if !hasOp(f, want) && !hasLocalArith(f, want) {
				t.Fatalf("%q: expected %v in %+v", src, want, f.Code)
			}
		}
	}
	logical := map[string]OpCode{"&&=": OpJumpIfFalseKeep, "||=": OpJumpIfTrueKeep, "??=": OpJumpIfNotNullishKeep}
	for sym, want := range logical {
		_, _, f := compileF(t, "function f(o, b) { o.x "+sym+" b; }")
		if !hasOp(f, want) || !hasOp(f, OpSetProp) {
			t.Fatalf("%s: expected %v and SetProp in %+v", sym, want, f.Code)
		}
		// The short-circuit jump must skip the store.
		j, _ := findOp(f, want)
		setIdx := -1
		for i, op := range f.Code {
			if op.Code == OpSetProp {
				setIdx = i
			}
		}
		if int(j.A) <= setIdx {
			t.Fatalf("%s: short-circuit target %d should be after store %d", sym, j.A, setIdx)
		}
	}
	// Assignment to a global reads it, throwing for an unknown name, then
	// refuses the store: globals are constants.
	_, _, f := compileF(t, "function f(v) { someGlobal = v; }")
	requireOps(t, f, "global assign", OpGetGlobal, OpThrowConst)
	// Invalid assignment targets.
	for _, src := range []string{"function f() { 1 = 2; }", "function f(a) { a + 1 += 2; }"} {
		if _, err := Compile(src, false, NewStrings()); err == nil {
			t.Fatalf("expected invalid assignment error for %q", src)
		}
	}
}

func TestDestructuringAssignmentTargets(t *testing.T) {
	// Array target with hole, default, nested, rest, and member targets.
	_, _, f := compileF(t, "function f(v, o, k) { let a, b, c, r; [a, , b = 5, [c], ...r] = v; [o.x, o[k]] = v; return a; }")
	requireOps(t, f, "array assign", OpGetIter, OpIterStep, OpIterRest, OpIterClose, OpIterCloseQuiet, OpJumpIfNotUndef, OpSetProp, OpSetElemDrop)
	if countOp(f, OpGetIter) != 3 || countOp(f, OpIterClose) != 3 || countOp(f, OpIterCloseQuiet) != 3 {
		t.Fatalf("expected 3 GetIter/IterCloseQuiet (outer, nested, second), got %+v", f.Code)
	}

	// Object target with rename, default, computed key, nested, rest, and member target.
	_, atoms, f := compileF(t, "function f(v, o, k) { let a, c, d, r; ({ a, b: c = 1, [k]: d, n: { m: o.z }, ...r } = v); return a; }")
	requireOps(t, f, "object assign", OpRequireCoercible, OpDestructProp, OpDestructElem, OpObjRest, OpJumpIfNotUndef, OpSetProp)
	rest, _ := findOp(f, OpObjRest)
	if rest.A != 4 {
		t.Fatalf("ObjRest should exclude 4 keys (a, b, [k], n), got %d", rest.A)
	}
	names := map[string]bool{}
	for _, op := range f.Code {
		if op.Code == OpDestructProp {
			names[atoms.Text(Atom(op.A))] = true
		}
	}
	for _, n := range []string{"a", "b", "n", "m"} {
		if !names[n] {
			t.Fatalf("missing DestructProp for %q: %v", n, names)
		}
	}

	// Invalid nested targets are rejected.
	if _, err := Compile("function f(v) { [1] = v; }", false, NewStrings()); err == nil {
		t.Fatalf("expected invalid nested array target error")
	}
	if _, err := Compile("function f(v) { ({ a: 1 } = v); }", false, NewStrings()); err == nil {
		t.Fatalf("expected invalid nested object target error")
	}

	// Super property assignment.
	atoms = NewStrings()
	prog, err := Compile("class A { m(v, k) { super.x = v; super[k] = v; } }", false, atoms)
	if err != nil {
		t.Fatalf("super assign: %v", err)
	}
	m := findProto(t, prog, atoms, "m")
	if countOp(m, OpPutSuper) != 2 || !hasOp(m, OpHome) {
		t.Fatalf("expected 2 PutSuper + Home, got %+v", m.Code)
	}
}

func TestObjectLiteralForms(t *testing.T) {
	src := `
		function f(a, k, other) {
			return {
				a,
				plain: 1,
				"quoted key": 2,
				3: 3,
				[k]: 4,
				method() { return 1; },
				get g() { return 1; },
				set g(v) {},
				get [k + 1]() { return 2; },
				set [k + 2](v) {},
				...other,
			};
		}
	`
	_, atoms, f := compileF(t, src)
	requireOps(t, f, "object literal", OpNewObject, OpDefineField, OpDefineElem, OpDefineMethod, OpDefineAccessor, OpDefineAccessorElem, OpObjectSpread)
	var getters, setters, elemGet, elemSet int
	fields := map[string]bool{}
	for _, op := range f.Code {
		switch op.Code {
		case OpDefineAccessor:
			if op.Flags == 0 {
				getters++
			} else {
				setters++
			}
			if atoms.Text(Atom(op.A)) != "g" {
				t.Fatalf("accessor key should be g, got %q", atoms.Text(Atom(op.A)))
			}
		case OpDefineAccessorElem:
			if op.Flags == 0 {
				elemGet++
			} else {
				elemSet++
			}
		case OpDefineField:
			fields[atoms.Text(Atom(op.A))] = true
		case OpDefineMethod:
			if atoms.Text(Atom(op.A)) != "method" {
				t.Fatalf("method key mismatch: %q", atoms.Text(Atom(op.A)))
			}
		}
	}
	if getters != 1 || setters != 1 || elemGet != 1 || elemSet != 1 {
		t.Fatalf("accessor counts: get=%d set=%d elemGet=%d elemSet=%d", getters, setters, elemGet, elemSet)
	}
	for _, k := range []string{"a", "plain", "quoted key", "3"} {
		if !fields[k] {
			t.Fatalf("missing field %q in %v", k, fields)
		}
	}
	if countOp(f, OpDefineElem) != 1 || countOp(f, OpObjectSpread) != 1 {
		t.Fatalf("expected one DefineElem and one ObjectSpread: %+v", f.Code)
	}
}

// TestObjectSpreadReservesLaterFields checks that each run of named
// entries is reserved where it starts: OpNewObject reserves the run before
// the first spread, and each spread the run after it.
func TestObjectSpreadReservesLaterFields(t *testing.T) {
	src := `function f(x, y) { return { a: 1, ...x, b: 2, c: 3, ...y, ...x, d: 4 }; }`
	_, _, f := compileF(t, src)

	// Collect the reservations in code order.
	var got []uint32
	for _, op := range f.Code {
		if op.Code == OpNewObject || op.Code == OpObjectSpread {
			got = append(got, op.A)
		}
	}
	want := []uint32{1, 2, 0, 1}
	if !slices.Equal(got, want) {
		t.Fatalf("reservations: got %v, want %v", got, want)
	}
}

func TestStringTemplateAndEscapeLiterals(t *testing.T) {
	src := "function f(x) {\n" +
		"  const s1 = 'a\\n\\t\\\\\\'b';\n" +
		"  const s2 = \"\\x41\\u0042\\u{1F600}\\0\";\n" +
		"  const s3 = '\\r\\b\\f\\v';\n" +
		"  const s4 = 'line\\\ncont';\n" +
		"  const t1 = `pre\\n${x}mid${x}post\\u0041`;\n" +
		"  const t2 = `only`;\n" +
		"  return [s1, s2, s3, s4, t1, t2];\n" +
		"}\n"
	prog, _, f := compileF(t, src)
	for _, want := range []string{"a\n\t\\'b", "AB\U0001F600\x00", "\r\b\f\v", "linecont", "pre\n", "mid", "postA", "only"} {
		if !hasStrConst(prog, want) {
			t.Fatalf("missing string constant %q in %+v", want, prog.Consts)
		}
	}
	concat, ok := findOp(f, OpConcat)
	if !ok || !hasOp(f, OpToStr) || concat.A != 5 {
		t.Fatalf("expected 5-part Concat with ToStr: %+v", f.Code)
	}
	// Single-expression template emits ToStr without Concat.
	_, _, g := compileF(t, "function f(x) { return `${x}`; }")
	if ts, _ := findOp(g, OpToStr); ts.A != 0 || hasOp(g, OpConcat) {
		t.Fatalf("single-expr template: %+v", g.Code)
	}
	// Leading-empty template: expression first, then trailing text.
	_, _, g = compileF(t, "function f(x) { return `${x}!`; }")
	if c, _ := findOp(g, OpConcat); c.A != 2 {
		t.Fatalf("expected 2-part concat, got %+v", g.Code)
	}
	if ts, _ := findOp(g, OpToStr); ts.A != 1 {
		t.Fatalf("a part an OpConcat joins converts only objects: %+v", g.Code)
	}

	// Identifier with unicode escape.
	_, _, h := compileF(t, "function f() { const \\u0061bc = 1; return abc; }")
	if h == nil {
		t.Fatalf("unicode escape identifier failed")
	}

	// Tagged template: invalid escape cooks to undefined but raw is preserved.
	atoms := NewStrings()
	tprog, err := Compile("tag`\\unicode and \\x${1}`;", false, atoms)
	if err != nil {
		t.Fatalf("tagged template with invalid escape: %v", err)
	}
	if len(tprog.Templates) != 1 || tprog.Templates[0].CookedValid[0] || tprog.Templates[0].Raw[0] != "\\unicode and \\x" {
		t.Fatalf("unexpected template site: %+v", tprog.Templates)
	}
	// Unterminated string literal.
	if _, err := Compile("const s = 'abc", false, atoms); err == nil || err.Kind != DiagnosticParseError {
		t.Fatalf("expected unterminated string error, got %+v", err)
	}
}

func TestRegexBigIntAndComments(t *testing.T) {
	src := `
		// single-line comment with 'quotes' and /slashes/
		/* multi-line
		   comment */
		function f(s) {
			/** doc */ const re = /a\/b[/]c/gimsuy; // trailing
			const big = 0x1Fn + 42n;
			const n = 1_000.25;
			return re.test(s) && big > /* inline */ n;
		}
	`
	prog, _, f := compileF(t, src)
	op, ok := findOp(f, OpRegExp)
	if !ok {
		t.Fatalf("expected OpRegExp")
	}
	if prog.Consts[op.A].Str != "a\\/b[/]c" || prog.Consts[op.B].Str != "gimsuy" {
		t.Fatalf("regex pattern/flags: %q %q", prog.Consts[op.A].Str, prog.Consts[op.B].Str)
	}
	if len(prog.BigInts) != 2 || prog.BigInts[0].Int64() != 31 || prog.BigInts[1].Int64() != 42 {
		t.Fatalf("unexpected bigints: %v", prog.BigInts)
	}
	if !hasNumConst(prog, 1000.25) {
		t.Fatalf("expected numeric separator literal 1000.25 in %+v", prog.Consts)
	}
	// Unterminated comments and regex, and fractional bigint, are syntax errors.
	for _, bad := range []string{"/* never closed", "const r = /abc", "const b = 1.5n;"} {
		if _, err := Compile(bad, false, NewStrings()); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestValueConstructorsAndNumToString(t *testing.T) {
	if v := UndefValue(); v.Kind != ValueUndef || v.Bool || v.Num != 0 || v.Str != "" {
		t.Fatalf("UndefValue: %+v", v)
	}
	if v := NullValue(); v.Kind != ValueNull || v.Bool || v.Num != 0 || v.Str != "" {
		t.Fatalf("NullValue: %+v", v)
	}
	if v := BoolValue(true); v.Kind != ValueBool || !v.Bool {
		t.Fatalf("BoolValue(true): %+v", v)
	}
	if v := BoolValue(false); v.Kind != ValueBool || v.Bool {
		t.Fatalf("BoolValue(false): %+v", v)
	}
	if v := StrValue("hi"); v.Kind != ValueStr || v.Str != "hi" {
		t.Fatalf("StrValue: %+v", v)
	}
	if v := NumValue(2.5); v.Kind != ValueNum || v.Num != 2.5 {
		t.Fatalf("NumValue: %+v", v)
	}
	weird := math.Float64frombits(0x7ff8000000000123)
	if v := NumValue(weird); math.Float64bits(v.Num) != math.Float64bits(math.NaN()) {
		t.Fatalf("NumValue should canonicalize NaN")
	}

	cases := []struct {
		in   float64
		want string
	}{
		{math.NaN(), "NaN"},
		{0, "0"},
		{math.Copysign(0, -1), "0"},
		{math.Inf(1), "Infinity"},
		{math.Inf(-1), "-Infinity"},
		{1, "1"},
		{-42, "-42"},
		{3.5, "3.5"},
		{-0.25, "-0.25"},
		{0.1, "0.1"},
		{1e21, "1e+21"},
	}
	for _, tc := range cases {
		if got := NumToString(tc.in); got != tc.want {
			t.Fatalf("NumToString(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if DiagnosticKind(99).String() != "Unknown" {
		t.Fatalf("expected Unknown diagnostic kind")
	}
	var nilErr *CompileError
	if nilErr.Error() != "" {
		t.Fatalf("nil CompileError.Error() should be empty")
	}
}

func TestArithOfAndArithOp(t *testing.T) {
	pairs := []struct {
		op   OpCode
		kind Arith
	}{
		{OpAdd, ArithAdd}, {OpSub, ArithSub}, {OpMul, ArithMul}, {OpDiv, ArithDiv}, {OpLt, ArithLt}, {OpLe, ArithLe}, {OpMod, ArithMod},
	}
	for _, p := range pairs {
		if k, ok := ArithOf(p.op); !ok || k != p.kind {
			t.Fatalf("ArithOf(%v) = %v, %v; want %v", p.op, k, ok, p.kind)
		}
	}
	for _, op := range []OpCode{OpGt, OpNop, OpPow, OpGe, OpStrictEq, OpStrictNe} {
		if k, ok := ArithOf(op); ok || k != ArithNone {
			t.Fatalf("ArithOf(%v) should be (ArithNone, false), got (%v, %v)", op, k, ok)
		}
	}
	for _, k := range []Arith{ArithLt, ArithLe, ArithGt, ArithGe, ArithStrictEq, ArithStrictNe} {
		if !k.IsComparison() {
			t.Fatalf("%v should be comparison", k)
		}
	}
	for _, k := range []Arith{ArithNone, ArithAdd, ArithSub, ArithMul, ArithDiv, ArithMod} {
		if k.IsComparison() {
			t.Fatalf("%v should not be comparison", k)
		}
	}

	imm := int32(-7)
	withImm := []struct {
		kind Arith
		code OpCode
	}{
		{ArithAdd, OpAddI}, {ArithSub, OpSubI}, {ArithMul, OpMulI}, {ArithDiv, OpDivI},
		{ArithLt, OpArithI}, {ArithLe, OpArithI}, {ArithMod, OpArithI}, {ArithNone, OpArithI},
	}
	for _, tc := range withImm {
		code := []Op{{Code: OpNop}}
		idx := ArithOp(&code, tc.kind, &imm)
		if idx != 1 || len(code) != 2 || code[1].Code != tc.code || code[1].I != -7 {
			t.Fatalf("ArithOp(%v, imm): idx=%d code=%+v", tc.kind, idx, code)
		}
		if tc.code == OpArithI && code[1].Arith != tc.kind {
			t.Fatalf("ArithOp(%v, imm) should carry Arith kind, got %v", tc.kind, code[1].Arith)
		}
	}
	noImm := []struct {
		kind Arith
		code OpCode
	}{
		{ArithAdd, OpAdd}, {ArithSub, OpSub}, {ArithMul, OpMul}, {ArithDiv, OpDiv},
		{ArithLt, OpLt}, {ArithLe, OpLe}, {ArithMod, OpMod}, {ArithNone, OpNop},
		{ArithGt, OpGt}, {ArithGe, OpGe}, {ArithStrictEq, OpStrictEq}, {ArithStrictNe, OpStrictNe},
	}
	for _, tc := range noImm {
		var code []Op
		idx := ArithOp(&code, tc.kind, nil)
		if idx != 0 || len(code) != 1 || code[0].Code != tc.code || code[0].I != 0 {
			t.Fatalf("ArithOp(%v, nil): idx=%d code=%+v", tc.kind, idx, code)
		}
	}

	// Emitter helpers return the appended index and carry operands.
	var code []Op
	if Add(&code, nil) != 0 || Add(&code, &imm) != 1 || code[1].I != -7 {
		t.Fatalf("Add indices: %+v", code)
	}
	if AsyncClose(&code, 9) != 2 || code[2].A != 9 {
		t.Fatalf("AsyncClose: %+v", code[2])
	}
	if CopyProps(&code) != 3 || Define(&code, 4) != 4 || code[4].A != 4 || DefineHidden(&code, 5) != 5 || code[5].A != 5 {
		t.Fatalf("Define helpers: %+v", code)
	}
	if DelegateCall(&code, 6, DelegateAsync) != 6 || code[6].A != 6 || code[6].Flags != DelegateAsync {
		t.Fatalf("DelegateCall: %+v", code[6])
	}

	// NewIc and AssignICSlots.
	if ic := NewIc(0); ic.Slots != nil {
		t.Fatalf("NewIc(0) should be empty")
	}
	if ic := NewIc(3); len(ic.Slots) != 3 {
		t.Fatalf("NewIc(3) len %d", len(ic.Slots))
	}
	icCode := []Op{{Code: OpGetProp}, {Code: OpAdd}, {Code: OpSetProp}, {Code: OpGetPropLocal}, {Code: OpGetMethod}, {Code: OpGetPropW}}
	if n := AssignICSlots(icCode); n != 5 || icCode[0].B != 0 || icCode[1].B != 0 || icCode[2].B != 1 || icCode[3].C != 2 || icCode[4].B != 3 || icCode[5].B != 4 {
		t.Fatalf("AssignICSlots: n=%d code=%+v", n, icCode)
	}
}

func TestThreadJumps(t *testing.T) {
	// The if's exit jump inside a for of lands on the loop's back edge, so it
	// must go straight to the loop head; the condition that skips the then
	// branch of a plain loop must keep its forward target, since a conditional
	// back edge would not meter the budget.
	_, _, f := compileF(t, "function f(rs, g) { let t = 0; for (const o of rs) { if (o.a) t += o.b; else t -= o.c } while (g()) { if (g()) g() } return t }")
	for i, op := range f.Code {
		if !jumpWithTarget(op.Code) {
			continue
		}
		if op.Code == OpJump && f.Code[op.A].Code == OpJump {
			t.Fatalf("jump %d lands on jump %d: %+v", i, op.A, f.Code)
		}
		if op.Code != OpJump && int(op.A) <= i {
			t.Fatalf("conditional jump %d goes back to %d: %+v", i, op.A, f.Code)
		}
	}

	// The program body is finished on its own path and threads the same way.
	prog, _, _ := compileF(t, "let t = 0, i = 0; while (i < 9) { if (i & 1) t += 1; else t -= 2; i++ } function f() {}")
	for i, op := range prog.Protos[0].Code {
		if op.Code == OpJump && prog.Protos[0].Code[op.A].Code == OpJump {
			t.Fatalf("program jump %d lands on jump %d: %+v", i, op.A, prog.Protos[0].Code)
		}
	}

	// A chain of jumps that loops on itself ends at the hop limit.
	code := []Op{{Code: OpJump, A: 1}, {Code: OpJump, A: 2}, {Code: OpJump, A: 1}, {Code: OpJumpIfFalse, A: 0}}
	threadJumps(code)
	if code[0].Code != OpJump || code[3].A != 0 {
		t.Fatalf("threadJumps on a loop of jumps: %+v", code)
	}
}

func TestLoopPeepholes(t *testing.T) {
	// A literal bound fuses into ForLoopLt, x % k into ArithI, a discarded
	// assignment drops its Dup and Pop, a store then load of the same local
	// becomes one TeeLocal, and a TeeLocal then a property read becomes one
	// TeeGetProp.
	_, _, f := compileF(t, "function f(g) { let s = 0; for (let i = 0; i < 1e6; i++) s = (s + i) % 7; const o = g(s); return o.x }")
	requireOps(t, f, "loop", OpForLoopLt, OpArithI, OpTeeGetProp)
	if hasOp(f, OpTeeLocal) || hasOp(f, OpGetProp) {
		t.Fatalf("store then property read kept TeeLocal or GetProp: %+v", f.Code)
	}
	_, _, tee := compileF(t, "function f(g, h) { const o = g(); return o[h] }")
	requireOps(t, tee, "store then element read", OpTeeLocal, OpGetElem)
	if hasOp(f, OpDup) || hasOp(f, OpPop) || hasOp(f, OpJump) || hasOp(f, OpMod) {
		t.Fatalf("loop peepholes left a Dup, Pop, Jump or Mod: %+v", f.Code)
	}
	for _, op := range f.Code {
		if op.Code == OpArithI && op.Arith != ArithMod {
			t.Fatalf("ArithI should carry ArithMod: %+v", op)
		}
	}
}

func TestMethodCallShape(t *testing.T) {
	// A named method call loads the method under its receiver in one
	// GetMethod, or one GetMethodLocal when the receiver is a local; only
	// computed method names still Dup and Swap.
	_, _, f := compileF(t, "function f(o) { return o.m(1) }")
	requireOps(t, f, "method call", OpGetMethodLocal, OpCall)
	if hasOp(f, OpDup) || hasOp(f, OpSwap) || hasOp(f, OpGetLocal) || hasOp(f, OpGetMethod) {
		t.Fatalf("named method call on a local kept a Dup, Swap or GetLocal: %+v", f.Code)
	}
	_, _, p := compileF(t, "function f(o) { return o.p.m(1) }")
	requireOps(t, p, "method call on a property", OpGetMethod, OpCall)
	_, _, two := compileF(t, "function f(g, a, o) { return g(a, o.m(1)) }")
	requireOps(t, two, "method call after a local", OpGetMethodLocal, OpCall)
	if hasOp(two, OpGetMethod) || hasOp(two, OpGetLocal2) {
		t.Fatalf("method call after a local kept GetLocal2 then GetMethod: %+v", two.Code)
	}
	_, _, g := compileF(t, "function f(o, k) { return o[k](1) }")
	requireOps(t, g, "computed method call", OpDup, OpGetElem, OpSwap, OpCall)
}

func TestThisPropShape(t *testing.T) {
	// A read of a named property of this fuses into one GetPropThis; this
	// alone and a computed read keep OpThis.
	_, _, f := compileF(t, "function f() { return this.x + 1 }")
	requireOps(t, f, "this read", OpGetPropThis)
	if hasOp(f, OpThis) {
		t.Fatalf("this.x kept an OpThis: %+v", f.Code)
	}
	_, _, g := compileF(t, "function f(k) { return [this, this[k]] }")
	requireOps(t, g, "bare and computed this", OpThis)
}

// TestPublishKeepsLocals checks that a published variable no closure captured
// keeps the forms for a plain local until the program ends, and that a var the
// session holds already is read and written as its global.
func TestPublishKeepsLocals(t *testing.T) {
	src := "let sum = 0; for (let i = 0; i < 9; i++) sum += i; const f = () => 1; sum"
	compileTurn := func(src string, opt Options) *FuncProto {
		prog, err := CompileWith(src, NewStrings(), opt)
		if err != nil {
			t.Fatal(err)
		}
		return prog.Protos[0]
	}
	entry := compileTurn(src, Options{Publish: []string{"sum", "f"}})
	requireOps(t, entry, "published local", OpBindGlobal)
	for _, code := range []OpCode{OpNewCell, OpGetCell, OpSetCell, OpSetGlobal} {
		if hasOp(entry, code) {
			t.Errorf("a published local uses op %d: %+v", code, entry.Code)
		}
	}

	entry = compileTurn("var x = 1; x++", Options{Publish: []string{"x"}, GlobalVar: func(string) bool { return true }})
	requireOps(t, entry, "session var", OpDeclareGlobal, OpGetGlobal, OpSetGlobal)
	if hasOp(entry, OpBindGlobal) || hasOp(entry, OpIncLocal) {
		t.Errorf("a session var has a local: %+v", entry.Code)
	}
}

func TestDataOperandHelpers(t *testing.T) {
	single := []OpCode{OpConst, OpGetLocal, OpGetLocalChk, OpSetLocal, OpTeeLocal, OpLocalStore,
		OpGetCell, OpGetCellChk, OpSetCell, OpGetUpval, OpGetUpvalChk, OpSetUpval,
		OpGetGlobal, OpTypeofGlobal, OpSetGlobal, OpDeclareGlobal, OpClosure, OpGetProp, OpSetProp, OpDelProp,
		OpCall, OpNew, OpNewArray, OpTemplate, OpRegExp}
	for _, code := range single {
		op := Op{Code: code, A: 11, B: 22, C: 33}
		if v, ok := DataOperand(op); !ok || v != 11 {
			t.Fatalf("DataOperand(%v) = %d, %v", code, v, ok)
		}
		if vs := DataOperands(op); len(vs) != 1 || vs[0] != 11 {
			t.Fatalf("DataOperands(%v) = %v", code, vs)
		}
	}
	pairs := []OpCode{OpGetLocal2, OpGetPropLocal, OpArithLocals, OpForLoopLt, OpForLoopLe,
		OpAddLocal, OpAddLocalI, OpSubLocalI, OpArithLocalL, OpArithLocalR}
	for _, code := range pairs {
		vs := DataOperands(Op{Code: code, A: 1, B: 2, C: 3})
		if len(vs) != 2 || vs[0] != 1 || vs[1] != 2 {
			t.Fatalf("DataOperands(%v) = %v", code, vs)
		}
		if _, ok := DataOperand(Op{Code: code, A: 1}); ok {
			t.Fatalf("DataOperand(%v) should be false", code)
		}
	}
	triples := []OpCode{OpAddMulLocals, OpSubMulLocals, OpMulAddLocals, OpMulSubLocals, OpDot2Locals}
	for _, code := range triples {
		vs := DataOperands(Op{Code: code, A: 1, B: 2, C: 3})
		if len(vs) != 3 || vs[0] != 1 || vs[1] != 2 || vs[2] != 3 {
			t.Fatalf("DataOperands(%v) = %v", code, vs)
		}
	}
	for _, code := range []OpCode{OpNop, OpAdd, OpJump, OpReturn} {
		if v, ok := DataOperand(Op{Code: code, A: 5}); ok || v != 0 {
			t.Fatalf("DataOperand(%v) should be (0, false)", code)
		}
		if vs := DataOperands(Op{Code: code, A: 5}); vs != nil {
			t.Fatalf("DataOperands(%v) should be nil, got %v", code, vs)
		}
	}
}

func TestCalleeAndCheckAssignment(t *testing.T) {
	// Callee names follow psychoscript's callee_name.
	id := &IdentExpr{Name: "fn"}
	names := []struct {
		e    Expr
		want string
	}{
		{id, "fn"},
		{&ParenExpr{Expr: id}, "fn"},
		{&MemberExpr{Object: id, Property: &IdentExpr{Name: "m"}}, "fn.m"},
		{&MemberExpr{Object: id, Property: &StrLit{Val: "m"}, Computed: true}, "fn.m"},
		{&MemberExpr{Object: id, Property: &IdentExpr{Name: "m"}, Computed: true}, ""},
		{&MemberExpr{Object: id, Property: &NumLit{Val: 0}, Computed: true}, ""},
		{&CallExpr{Callee: id}, "fn(...)"},
		{&NumLit{Val: 1}, ""},
		{&ThisExpr{}, ""},
	}
	for _, n := range names {
		if got := calleeName(n.e); got != n.want {
			t.Fatalf("calleeName(%T) = %q, want %q", n.e, got, n.want)
		}
	}

	valid := []Expr{
		&IdentExpr{Name: "x"},
		&ParenExpr{Expr: &IdentExpr{Name: "x"}},
		&MemberExpr{Object: id, Property: &IdentExpr{Name: "p"}},
		&ArrayExpr{},
		&ObjectExpr{},
	}
	for _, e := range valid {
		if err := CheckAssignment(e); err != nil {
			t.Fatalf("CheckAssignment(%T) unexpected error: %v", e, err)
		}
		if err := CheckAssignmentAt(e, 3); err != nil {
			t.Fatalf("CheckAssignmentAt(%T) unexpected error: %v", e, err)
		}
	}
	invalid := []struct {
		e    Expr
		want string
	}{
		{&NumLit{Val: 1, Sp: Span{Start: 4}}, "SyntaxError: Assigning to rvalue. Code must be plain JavaScript written as a program body."},
		{&CallExpr{Callee: id, Sp: Span{Start: 4}}, "SyntaxError: Assigning to rvalue. Code must be plain JavaScript written as a program body."},
		{&ThisExpr{Sp: Span{Start: 4}}, "SyntaxError: Assigning to rvalue. Code must be plain JavaScript written as a program body."},
		{&ChainExpr{Expr: id, Sp: Span{Start: 4}}, "SyntaxError: Optional chaining cannot appear in left-hand side. Code must be plain JavaScript written as a program body."},
	}
	for _, tc := range invalid {
		err := CheckAssignment(tc.e)
		if err == nil || err.Kind != DiagnosticParseError || err.Message != tc.want || err.Offset == nil || *err.Offset != 4 {
			t.Fatalf("CheckAssignment(%T) = %+v, want %q at 4", tc.e, err, tc.want)
		}
		err = CheckAssignmentAt(tc.e, 17)
		if err == nil || err.Offset == nil || *err.Offset != 17 || err.Message != tc.want {
			t.Fatalf("CheckAssignmentAt(%T, 17) = %+v", tc.e, err)
		}
	}
	if err := CheckAssignmentAt(nil, 9); err == nil || *err.Offset != 9 || err.Message != "SyntaxError: Assigning to rvalue. Code must be plain JavaScript written as a program body." {
		t.Fatalf("CheckAssignmentAt(nil) = %+v", err)
	}
	if parseMessage("SyntaxError: x") != "SyntaxError: x" || parseMessage("x") != "SyntaxError: x. Code must be plain JavaScript written as a program body." {
		t.Fatalf("parseMessage prefixing")
	}
}

func TestStringsTextAndAtoms(t *testing.T) {
	s := NewStrings()
	if s.Len() != 0 || len(Atoms(s)) != 0 {
		t.Fatalf("new Strings should be empty")
	}
	a := s.Intern("x")
	b := s.Intern("y")
	if a != 0 || b != 1 || s.Intern("x") != a || s.Len() != 2 {
		t.Fatalf("Intern dedupe/order broken: a=%d b=%d len=%d", a, b, s.Len())
	}
	if s.Text(a) != "x" || s.Text(b) != "y" || s.Text(2) != "" || s.Text(Atom(math.MaxUint32)) != "" {
		t.Fatalf("Text out of range handling broken")
	}
	list := Atoms(s)
	if len(list) != 2 || list[0] != "x" || list[1] != "y" {
		t.Fatalf("Atoms order: %v", list)
	}
	list[0] = "mutated"
	if s.Text(a) != "x" {
		t.Fatalf("Atoms must return a copy")
	}
	if Atoms(nil) != nil {
		t.Fatalf("Atoms(nil) should be nil")
	}
	var zero Strings
	if zero.Intern("z") != 0 || zero.Text(0) != "z" || zero.Len() != 1 {
		t.Fatalf("zero-value Strings should lazily init index")
	}
}

// TestSourceSizeIsCallerLimit checks that Compile applies no size cap of its
// own, so hosts with larger configured limits compile larger programs, and
// that CheckSourceSize refuses past the limit it is given.
func TestSourceSizeIsCallerLimit(t *testing.T) {
	// Compile a program past psychoscript's default cap.
	src := strings.Repeat("1;\n", DefaultMaxSourceBytes/3+10) + "return 1;\n"
	if _, err := Compile(src, false, NewStrings()); err != nil {
		t.Fatalf("Compile of %d bytes: %v", len(src), err.Message)
	}

	// Refuse the same program under the default cap, and accept it at size.
	err := CheckSourceSize(src, DefaultMaxSourceBytes)
	if err == nil || err.Message != "Program is larger than 262144 bytes." {
		t.Fatalf("CheckSourceSize = %+v", err)
	}
	if err := CheckSourceSize(src, len(src)); err != nil {
		t.Fatalf("CheckSourceSize at size = %+v", err)
	}
}

func TestDeadZoneMarkerSkipped(t *testing.T) {
	// A block const read only after its declarator needs no Uninit marker.
	_, _, f := compileF(t, "function f(x, n) { let s = 0; for (let i = 0; i < n; i++) { const a = x[i], b = a + 1; s += b } return s }")
	if countOp(f, OpUninit) != 0 {
		t.Fatalf("late-read bindings keep a TDZ marker: %+v", f.Code)
	}
	// An earlier read, a self reference or a closure keeps it.
	for _, src := range []string{
		"function f(k) { for (;;) { if (k) k(a); const a = 1 } }",
		"function f() { const c = c + 1; return c }",
		"function f() { const a = 1; return () => a }",
		"function f(v) { switch (v) { case 0: let s = 1; case 1: return s } }",
	} {
		_, _, f := compileF(t, src)
		if countOp(f, OpUninit) == 0 {
			t.Fatalf("%s: TDZ marker dropped", src)
		}
	}
}
