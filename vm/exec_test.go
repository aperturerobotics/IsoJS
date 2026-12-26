package vm

import (
	"math"
	"strconv"
	"strings"
	"testing"
	"unsafe"
)

func TestLiteralsAndStackOps(t *testing.T) {
	v := NewDefault()
	p := program([]Op{
		{Code: OpNop},
		{Code: OpUndef},
		{Code: OpNull},
		{Code: OpTrue},
		{Code: OpFalse},
		{Code: OpUninit},
		{Code: OpInt, Imm: -7},
		{Code: OpConst, A: 0},
		{Code: OpNewArray, A: 7},
		{Code: OpReturn},
	}, 0)
	p.Consts = []Value{NumValue(2.5)}
	got := items(t, v, mustOk(t, v, runProgram(v, p)))
	want := []Value{UndefValue(), NullValue(), BoolValue(true), BoolValue(false), UninitValue(), NumValue(-7), NumValue(2.5)}
	if len(got) != len(want) {
		t.Fatalf("got %d items", len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	stackCases := []struct {
		name string
		ops  []Op
		want []float64
	}{
		{"pop", []Op{{Code: OpInt, Imm: 1}, {Code: OpInt, Imm: 2}, {Code: OpPop}}, []float64{1}},
		{"dup", []Op{{Code: OpInt, Imm: 1}, {Code: OpDup}}, []float64{1, 1}},
		{"dup2", []Op{{Code: OpInt, Imm: 1}, {Code: OpInt, Imm: 2}, {Code: OpDup2}}, []float64{1, 2, 1, 2}},
		{"swap", []Op{{Code: OpInt, Imm: 1}, {Code: OpInt, Imm: 2}, {Code: OpSwap}}, []float64{2, 1}},
		{"rot3", []Op{{Code: OpInt, Imm: 1}, {Code: OpInt, Imm: 2}, {Code: OpInt, Imm: 3}, {Code: OpRot3}}, []float64{3, 1, 2}},
		{"rot3back", []Op{{Code: OpInt, Imm: 1}, {Code: OpInt, Imm: 2}, {Code: OpInt, Imm: 3}, {Code: OpRot3Back}}, []float64{2, 3, 1}},
	}
	for _, c := range stackCases {
		code := append(append([]Op{}, c.ops...), Op{Code: OpNewArray, A: u32(len(c.want))}, Op{Code: OpReturn})
		got := items(t, v, mustOk(t, v, exec(v, code, 0)))
		for i, w := range c.want {
			if got[i].Num != w {
				t.Errorf("%s: item %d = %v, want %v", c.name, i, got[i].Num, w)
			}
		}
	}

	// Running off the end returns undefined; popping or peeking an empty stack is harmless.
	if r := mustOk(t, v, exec(v, []Op{{Code: OpInt, Imm: 1}, {Code: OpPop}}, 0)); r.Kind != KindUndef {
		t.Fatalf("falling off the end must return undefined, got %+v", r)
	}
	v.Stack = v.Stack[:0]
	if v.pop().Kind != KindUndef || v.top().Kind != KindUndef {
		t.Fatal("empty stack pops and peeks undefined")
	}
}

func TestLocalsGlobalsAndCells(t *testing.T) {
	v := NewDefault()
	// Locals: set, get, get two, and the TDZ check.
	got := mustOk(t, v, exec(v, []Op{
		{Code: OpInt, Imm: 4},
		{Code: OpSetLocal, A: 0},
		{Code: OpPop},
		{Code: OpInt, Imm: 5},
		{Code: OpSetLocal, A: 1},
		{Code: OpPop},
		{Code: OpGetLocal2, A: 0, B: 1},
		{Code: OpMul},
		{Code: OpGetLocalChk, A: 0},
		{Code: OpAdd},
		{Code: OpReturn},
	}, 2))
	if got.Num != 24 {
		t.Fatalf("locals computed %v", got.Num)
	}
	mustThrow(t, v, exec(v, []Op{{Code: OpUninit}, {Code: OpSetLocal, A: 0}, {Code: OpGetLocalChk, A: 0}}, 1), v.Realm.ReferenceErrorProto)

	// Globals: a binding defined before loading, an undefined one, a variable
	// bound to a name and a write to it, which the host sees.
	v.Global("answer", NumValue(41))
	p := program([]Op{
		{Code: OpUndef},
		{Code: OpSetLocal, A: 0},
		{Code: OpBindGlobal, A: 1, B: 0, Flags: uint8(BindingLet)},
		{Code: OpGetGlobal, A: 0},
		{Code: OpInc},
		{Code: OpSetGlobal, A: 1},
		{Code: OpTypeofGlobal, A: 2},
		{Code: OpReturn},
	}, 1)
	p.Globals = []Atom{v.Atoms.Intern("answer"), v.Atoms.Intern("result"), v.Atoms.Intern("missing")}
	if got := text(t, v, mustOk(t, v, runProgram(v, p))); got != "undefined" {
		t.Fatalf("typeof missing global = %q", got)
	}
	if got, err := v.readGlobal(1); err != nil || got.Num != 42 || v.GetGlobal("result").Num != 42 {
		t.Fatal("OpSetGlobal must update what the slot and the name read")
	}
	if v.GetGlobal("nope").Kind != KindUndef {
		t.Fatal("unknown globals read as undefined")
	}
	v.Global("result", NumValue(7))
	if v.Globals[1].Num != 7 {
		t.Fatal("Global must update a loaded program's slot")
	}
	p = program([]Op{{Code: OpUndef}, {Code: OpSetGlobal, A: 0}, {Code: OpUndef}, {Code: OpReturn}}, 0)
	p.Globals = []Atom{v.Atoms.Intern("answer")}
	mustThrow(t, v, runProgram(v, p), v.Realm.TypeErrorProto)
	p = program([]Op{{Code: OpGetGlobal, A: 0}, {Code: OpReturn}}, 0)
	p.Globals = []Atom{v.Atoms.Intern("ghost")}
	e := mustThrow(t, v, runProgram(v, p), v.Realm.ReferenceErrorProto)
	if !strings.Contains(v.describeThrown(e), "Unknown identifier 'ghost'.") {
		t.Fatalf("message = %q", v.describeThrown(e))
	}

	// Cells: allocate, write, read, and the TDZ check.
	got = mustOk(t, v, exec(v, []Op{
		{Code: OpNewCell, A: 0},
		{Code: OpInt, Imm: 9},
		{Code: OpSetCell, A: 0},
		{Code: OpPop},
		{Code: OpGetCell, A: 0},
		{Code: OpGetCellChk, A: 0},
		{Code: OpAdd},
		{Code: OpReturn},
	}, 1))
	if got.Num != 18 {
		t.Fatalf("cells computed %v", got.Num)
	}
	mustThrow(t, v, exec(v, []Op{{Code: OpNewCell, A: 0}, {Code: OpGetCellChk, A: 0}}, 1), v.Realm.ReferenceErrorProto)
}

func TestClosuresAndUpvalues(t *testing.T) {
	v := NewDefault()
	// inner reads, increments, and writes the captured counter.
	inner := &FuncProto{
		Captures: []Capture{{Local: true, Index: 0}},
		Code: []Op{
			{Code: OpGetUpvalChk, A: 0},
			{Code: OpInc},
			{Code: OpSetUpval, A: 0},
			{Code: OpPop},
			{Code: OpGetUpval, A: 0},
			{Code: OpReturn},
		},
	}
	// nested captures the outer function's upvalue rather than a local.
	nested := &FuncProto{
		Captures: []Capture{{Local: false, Index: 0}},
		Code:     []Op{{Code: OpGetUpval, A: 0}, {Code: OpReturn}},
	}
	// maker returns a closure over its parent's upvalue.
	maker := &FuncProto{
		Captures: []Capture{{Local: true, Index: 0}},
		Code:     []Op{{Code: OpClosure, A: 3}, {Code: OpReturn}},
	}
	got := mustOk(t, v, exec(v, []Op{
		{Code: OpNewCell, A: 0},
		{Code: OpInt, Imm: 10},
		{Code: OpSetCell, A: 0},
		{Code: OpPop},
		{Code: OpClosure, A: 1},
		{Code: OpSetLocal, A: 1},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpPop},
		{Code: OpGetLocal, A: 1},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpPop},
		{Code: OpClosure, A: 2},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpReturn},
	}, 2, inner, maker, nested))
	if got.Num != 12 {
		t.Fatalf("captured counter = %v, want 12", got.Num)
	}
	inner.Code = []Op{{Code: OpGetUpvalChk, A: 0}, {Code: OpReturn}}
	mustThrow(t, v, exec(v, []Op{
		{Code: OpNewCell, A: 0},
		{Code: OpClosure, A: 1},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpReturn},
	}, 1, inner), v.Realm.ReferenceErrorProto)
}

// binop runs a op b on v and returns the result or the thrown value.
func binop(v *Vm, code OpCode, a, b Value) Res {
	p := program([]Op{{Code: OpConst, A: 0}, {Code: OpConst, A: 1}, {Code: code}, {Code: OpReturn}}, 0)
	p.Consts = []Value{a, b}
	return runProgram(v, p)
}

// unop runs op a on v and returns the result or the thrown value.
func unop(v *Vm, code OpCode, a Value) Res {
	p := program([]Op{{Code: OpConst, A: 0}, {Code: code}, {Code: OpReturn}}, 0)
	p.Consts = []Value{a}
	return runProgram(v, p)
}

func TestBinaryOperators(t *testing.T) {
	v := NewDefault()
	n := NumValue
	s := v.StrVal
	cases := []struct {
		name string
		code OpCode
		a, b Value
		want Value
	}{
		{"num add", OpAdd, n(2), n(3), n(5)},
		{"num sub", OpSub, n(2), n(3), n(-1)},
		{"num mul", OpMul, n(2), n(3), n(6)},
		{"num div", OpDiv, n(3), n(2), n(1.5)},
		{"num mod", OpMod, n(7), n(3), n(1)},
		{"num pow", OpPow, n(2), n(5), n(32)},
		{"num lt", OpLt, n(2), n(3), BoolValue(true)},
		{"num le", OpLe, n(3), n(3), BoolValue(true)},
		{"num gt", OpGt, n(2), n(3), BoolValue(false)},
		{"num ge", OpGe, n(2), n(3), BoolValue(false)},
		{"bool add", OpAdd, BoolValue(true), NullValue(), n(1)},
		{"coerced sub", OpSub, s("10"), BoolValue(true), n(9)},
		{"coerced mul", OpMul, s("4"), n(2), n(8)},
		{"coerced div", OpDiv, s("9"), n(3), n(3)},
		{"coerced mod", OpMod, s("9"), n(4), n(1)},
		{"coerced pow", OpPow, s("3"), n(2), n(9)},
		{"bit and", OpBitAnd, n(12), n(10), n(8)},
		{"bit or", OpBitOr, n(12), n(10), n(14)},
		{"bit xor", OpBitXor, n(12), n(10), n(6)},
		{"shl", OpShl, n(1), n(4), n(16)},
		{"shr", OpShr, n(-16), n(2), n(-4)},
		{"ushr", OpUShr, n(-16), n(28), n(15)},
		{"mixed lt", OpLt, s("2"), n(10), BoolValue(true)},
		{"mixed ge", OpGe, NullValue(), n(0), BoolValue(true)},
		{"strict eq", OpStrictEq, s("a"), s("a"), BoolValue(true)},
		{"strict ne", OpStrictNe, n(1), s("1"), BoolValue(true)},
		{"loose eq", OpEq, n(1), s("1"), BoolValue(true)},
		{"loose eq nullish", OpEq, NullValue(), UndefValue(), BoolValue(true)},
		{"loose eq bool", OpEq, BoolValue(true), n(1), BoolValue(true)},
		{"loose ne", OpNe, n(1), s("2"), BoolValue(true)},
		{"loose eq different kinds", OpEq, NullValue(), n(0), BoolValue(false)},
		{"undefined arithmetic", OpSub, UndefValue(), n(1), n(math.NaN())},
	}
	for _, c := range cases {
		got := mustOk(t, v, binop(v, c.code, c.a, c.b))
		if !v.SameValue(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}

	// String concatenation and relational comparison by UTF-16 code units.
	if got := text(t, v, mustOk(t, v, binop(v, OpAdd, s("x"), n(1.5)))); got != "x1.5" {
		t.Fatalf("string + number = %q", got)
	}
	if got := text(t, v, mustOk(t, v, binop(v, OpAdd, NullValue(), s("y")))); got != "nully" {
		t.Fatalf("null + string = %q", got)
	}
	strCmp := []struct {
		code OpCode
		a, b string
		want bool
	}{
		{OpLt, "a", "b", true},
		{OpLe, "b", "b", true},
		{OpGt, "b", "a", true},
		{OpGe, "a", "b", false},
		// U+FF61 sorts after the surrogate pair of U+1F600 by code point, before by code unit.
		{OpLt, "😀", "\uff61", true},
	}
	for _, c := range strCmp {
		got := mustOk(t, v, binop(v, c.code, s(c.a), s(c.b)))
		if got.Bool != c.want {
			t.Errorf("%q op%d %q = %v", c.a, c.code, c.b, got.Bool)
		}
	}

	// Symbols and BigInts cannot convert to numbers; symbols cannot convert to strings.
	sym := SymValue(1)
	big := v.BigVal(BigSmall(1))
	for _, code := range []OpCode{OpSub, OpLt, OpBitAnd} {
		mustThrow(t, v, binop(v, code, sym, n(1)), v.Realm.TypeErrorProto)
		mustThrow(t, v, binop(v, code, n(1), sym), v.Realm.TypeErrorProto)
	}
	// Loose equality never converts a symbol: true == Symbol() is false, not a TypeError.
	for _, pair := range [][2]Value{{sym, n(1)}, {BoolValue(true), sym}, {sym, BoolValue(false)}} {
		if mustOk(t, v, binop(v, OpEq, pair[0], pair[1])).Bool || !mustOk(t, v, binop(v, OpNe, pair[0], pair[1])).Bool {
			t.Errorf("%+v == %+v must be false", pair[0], pair[1])
		}
	}
	if !mustOk(t, v, binop(v, OpEq, BoolValue(false), s(""))).Bool || !mustOk(t, v, binop(v, OpEq, s("1"), BoolValue(true))).Bool {
		t.Fatal("booleans must compare numerically with strings")
	}
	mustThrow(t, v, binop(v, OpAdd, s("a"), sym), v.Realm.TypeErrorProto)
	mustThrow(t, v, binop(v, OpAdd, sym, s("a")), v.Realm.TypeErrorProto)
	mustThrow(t, v, binop(v, OpAdd, big, n(1)), v.Realm.TypeErrorProto)
	mustThrow(t, v, binop(v, OpAdd, n(1), big), v.Realm.TypeErrorProto)
	if got := mustOk(t, v, binop(v, OpStrictEq, big, v.BigVal(BigSmall(1)))); !got.Bool {
		t.Fatal("equal BigInts are strictly equal")
	}
}

func TestInAndInstanceOf(t *testing.T) {
	v := NewDefault()
	obj := v.NewObject()
	v.Define(obj, v.Atoms.Intern("k"), NumValue(1))
	arr := v.NewArray([]Value{NumValue(1)})
	cases := []struct {
		key  Value
		obj  Value
		want bool
	}{
		{v.StrVal("k"), ObjValue(obj), true},
		{v.StrVal("z"), ObjValue(obj), false},
		{NumValue(0), arr, true},
		{NumValue(1), arr, false},
		{v.StrVal("length"), arr, true},
	}
	for _, c := range cases {
		if got := mustOk(t, v, binop(v, OpIn, c.key, c.obj)); got.Bool != c.want {
			t.Errorf("in: got %v, want %v", got.Bool, c.want)
		}
	}
	mustThrow(t, v, binop(v, OpIn, v.StrVal("k"), NumValue(1)), v.Realm.TypeErrorProto)
	if got := mustOk(t, v, binop(v, OpIn, SymValue(1), ObjValue(obj))); got.Kind != KindBool || got.Bool {
		t.Errorf("symbol in object without it = %+v, want false", got)
	}

	// instanceof walks the prototype chain against ctor.prototype. A bound
	// function has no prototype property, so it throws, as in psychoscript.
	proto := v.NewObject()
	ctor := v.NativeFunction("C", 0, func(*Vm, Value, []Value, Id) (Value, error) { return UndefValue(), nil }, UndefValue())
	v.Define(ctor.Obj(), v.Names.Prototype, ObjValue(proto))
	inst := ObjValue(v.Plain(proto))
	boundObj := NewObj(v.Realm.FunctionProto, ObjBound)
	boundObj.SetBound(&BoundData{Target: ctor, This: UndefValue()})
	bound := ObjValue(v.Alloc(boundObj))
	if !mustOk(t, v, binop(v, OpInstanceOf, inst, ctor)).Bool {
		t.Fatal("instance must be instanceof its constructor")
	}
	mustThrow(t, v, binop(v, OpInstanceOf, inst, bound), v.Realm.TypeErrorProto)
	if mustOk(t, v, binop(v, OpInstanceOf, ObjValue(obj), ctor)).Bool || mustOk(t, v, binop(v, OpInstanceOf, NumValue(1), ctor)).Bool {
		t.Fatal("unrelated values are not instances")
	}
	mustThrow(t, v, binop(v, OpInstanceOf, inst, ObjValue(obj)), v.Realm.TypeErrorProto)
	noProto := v.NativeFunction("D", 0, func(*Vm, Value, []Value, Id) (Value, error) { return UndefValue(), nil }, UndefValue())
	mustThrow(t, v, binop(v, OpInstanceOf, inst, noProto), v.Realm.TypeErrorProto)
	getterCtor := v.NativeFunction("E", 0, func(*Vm, Value, []Value, Id) (Value, error) { return UndefValue(), nil }, UndefValue())
	v.DefineGetter(getterCtor.Obj(), v.Names.Prototype, v.NativeFunction("get", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return UndefValue(), m.ThrowRangeError("no prototype")
	}, UndefValue()))
	mustThrow(t, v, binop(v, OpInstanceOf, inst, getterCtor), v.Realm.RangeErrorProto)
}

func TestUnaryOperators(t *testing.T) {
	v := NewDefault()
	cases := []struct {
		name string
		code OpCode
		a    Value
		want Value
	}{
		{"neg", OpNeg, NumValue(3), NumValue(-3)},
		{"neg string", OpNeg, v.StrVal("2"), NumValue(-2)},
		{"inc", OpInc, NumValue(3), NumValue(4)},
		{"dec", OpDec, BoolValue(true), NumValue(0)},
		{"bitnot", OpBitNot, NumValue(5), NumValue(-6)},
		{"not", OpNot, v.StrVal(""), BoolValue(true)},
		{"not object", OpNot, ObjValue(v.NewObject()), BoolValue(false)},
		{"to number", OpToNumber, v.StrVal(" 0x10 "), NumValue(16)},
	}
	for _, c := range cases {
		if got := mustOk(t, v, unop(v, c.code, c.a)); !v.SameValue(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
	for _, code := range []OpCode{OpNeg, OpInc, OpDec, OpBitNot, OpToNumber} {
		mustThrow(t, v, unop(v, code, SymValue(3)), v.Realm.TypeErrorProto)
	}
	if got := text(t, v, mustOk(t, v, unop(v, OpToStr, SymValue(uint32(SymToStringTag))))); got != "Symbol(Symbol.toStringTag)" {
		t.Errorf("ToStr(Symbol.toStringTag) = %q", got)
	}
	if got := text(t, v, mustOk(t, v, unop(v, OpToStr, NumValue(1e21)))); got != "1e+21" {
		t.Fatalf("OpToStr = %q", got)
	}

	fn := v.NativeFunction("f", 0, func(*Vm, Value, []Value, Id) (Value, error) { return UndefValue(), nil }, UndefValue())
	typeofs := []struct {
		val  Value
		want string
	}{
		{UndefValue(), "undefined"},
		{UninitValue(), "undefined"},
		{NullValue(), "object"},
		{BoolValue(false), "boolean"},
		{NumValue(1), "number"},
		{v.StrVal("s"), "string"},
		{SymValue(1), "symbol"},
		{v.BigVal(BigSmall(1)), "bigint"},
		{ObjValue(v.NewObject()), "object"},
		{fn, "function"},
		{Value{Kind: ValueKind(200)}, "undefined"},
	}
	for _, c := range typeofs {
		if got := text(t, v, mustOk(t, v, unop(v, OpTypeof, c.val))); got != c.want {
			t.Errorf("typeof kind %d = %q, want %q", c.val.Kind, got, c.want)
		}
		if v.TypeOf(c.val) != c.want {
			t.Errorf("TypeOf kind %d", c.val.Kind)
		}
	}
}

func TestFusedOperators(t *testing.T) {
	v := NewDefault()
	// Immediate forms take the left operand from the stack.
	imm := []struct {
		code OpCode
		want float64
	}{{OpAddI, 13}, {OpSubI, 7}, {OpMulI, 30}, {OpDivI, 10.0 / 3}}
	for _, c := range imm {
		got := mustOk(t, v, exec(v, []Op{{Code: OpInt, Imm: 10}, {Code: c.code, Imm: 3}, {Code: OpReturn}}, 0))
		if got.Num != c.want {
			t.Errorf("op %d = %v, want %v", c.code, got.Num, c.want)
		}
	}
	p0 := program([]Op{{Code: OpConst, A: 0}, {Code: OpAddI, Imm: 3}, {Code: OpReturn}}, 0)
	p0.Consts = []Value{v.StrVal("x")}
	if got := text(t, v, mustOk(t, v, runProgram(v, p0))); got != "x3" {
		t.Fatalf("string + imm = %q", got)
	}

	// Local-register forms.
	got := mustOk(t, v, exec(v, []Op{
		{Code: OpInt, Imm: 5},
		{Code: OpSetLocal, A: 0},
		{Code: OpPop},
		{Code: OpAddLocalI, A: 0, Imm: 10}, // 15
		{Code: OpSubLocalI, A: 0, Imm: 3},  // 12
		{Code: OpIncLocal, A: 0},           // 13
		{Code: OpDecLocal, A: 0},           // 12
		{Code: OpDecLocal, A: 0},           // 11
		{Code: OpInt, Imm: 1},
		{Code: OpAddLocal, A: 0},                           // 12 on stack
		{Code: OpArithI, Arith: ArithMul, Imm: 2},          // 24
		{Code: OpArithLocalL, A: 0, Arith: ArithSub},       // 11 - 24 = -13
		{Code: OpArithLocalR, A: 0, Arith: ArithAdd},       // -13 + 11 = -2
		{Code: OpArithLocals, A: 0, B: 0, Arith: ArithMul}, // 121
		{Code: OpAdd},
		{Code: OpReturn},
	}, 1))
	if got.Num != 119 {
		t.Fatalf("fused locals computed %v, want 119", got.Num)
	}

	// Non-numeric locals take the coercing slow paths.
	p := program([]Op{
		{Code: OpConst, A: 0},
		{Code: OpSetLocal, A: 0},
		{Code: OpSetLocal, A: 1},
		{Code: OpPop},
		{Code: OpAddLocalI, A: 0, Imm: 1}, // "4" + 1 = "41"
		{Code: OpSubLocalI, A: 1, Imm: 1}, // "4" - 1 = 3
		{Code: OpConst, A: 0},
		{Code: OpSetLocal, A: 2},
		{Code: OpPop},
		{Code: OpIncLocal, A: 2}, // "4" -> 5
		{Code: OpConst, A: 0},
		{Code: OpArithLocalL, A: 0, Arith: ArithAdd}, // "41" + "4" = "414"
		{Code: OpConst, A: 0},
		{Code: OpArithLocalR, A: 1, Arith: ArithStrictNe}, // "4" !== 3
		{Code: OpConst, A: 0},
		{Code: OpSetLocal, A: 3},
		{Code: OpPop},
		{Code: OpArithLocals, A: 3, B: 2, Arith: ArithMod}, // "4" % 5 = 4
		{Code: OpNewArray, A: 3},
		{Code: OpReturn},
	}, 4)
	p.Consts = []Value{v.StrVal("4")}
	res := items(t, v, mustOk(t, v, runProgram(v, p)))
	if text(t, v, res[0]) != "414" || !res[1].Bool || res[2].Num != 4 {
		t.Fatalf("slow fused paths = %+v", res)
	}

	// Each fused op rethrows a failed conversion.
	sym := []Op{{Code: OpConst, A: 0}, {Code: OpSetLocal, A: 0}, {Code: OpPop}}
	throwing := [][]Op{
		{{Code: OpAddLocalI, A: 0, Imm: 1}},
		{{Code: OpSubLocalI, A: 0, Imm: 1}},
		{{Code: OpIncLocal, A: 0}},
		{{Code: OpDecLocal, A: 0}},
		{{Code: OpGetLocal, A: 0}, {Code: OpArithI, Arith: ArithAdd, Imm: 1}},
		{{Code: OpInt, Imm: 1}, {Code: OpArithLocalL, A: 0, Arith: ArithSub}},
		{{Code: OpInt, Imm: 1}, {Code: OpArithLocalR, A: 0, Arith: ArithSub}},
		{{Code: OpArithLocals, A: 0, B: 0, Arith: ArithSub}},
		{{Code: OpGetLocal, A: 0}, {Code: OpAddI, Imm: 1}},
	}
	for i, ops := range throwing {
		p := program(append(append([]Op{}, sym...), ops...), 1)
		p.Consts = []Value{SymValue(1)}
		if r := runProgram(v, p); !r.IsErr {
			t.Errorf("fused case %d must throw", i)
		}
	}
}

func TestForLoopAndJumps(t *testing.T) {
	v := NewDefault()
	// sum = 0; for (i = 0; i < 10; i++) sum += i
	loop := func(code OpCode, limit Value) Res {
		p := program([]Op{
			{Code: OpInt, Imm: 0},
			{Code: OpSetLocal, A: 0}, // i
			{Code: OpSetLocal, A: 2}, // sum
			{Code: OpPop},
			{Code: OpConst, A: 0},
			{Code: OpSetLocal, A: 1}, // limit
			{Code: OpPop},
			{Code: OpGetLocal, A: 2}, // 7: body
			{Code: OpGetLocal, A: 0},
			{Code: OpAdd},
			{Code: OpSetLocal, A: 2},
			{Code: OpPop},
			{Code: code, A: 0, B: 1, C: 7},
			{Code: OpGetLocal, A: 2},
			{Code: OpReturn},
		}, 3)
		p.Consts = []Value{limit}
		return runProgram(v, p)
	}
	if got := mustOk(t, v, loop(OpForLoopLt, NumValue(10))); got.Num != 45 {
		t.Fatalf("for < sum = %v", got.Num)
	}
	if got := mustOk(t, v, loop(OpForLoopLe, NumValue(10))); got.Num != 55 {
		t.Fatalf("for <= sum = %v", got.Num)
	}
	if got := mustOk(t, v, loop(OpForLoopLt, v.StrVal("4"))); got.Num != 6 {
		t.Fatalf("for < string limit sum = %v", got.Num)
	}
	if got := mustOk(t, v, loop(OpForLoopLe, v.StrVal("4"))); got.Num != 10 {
		t.Fatalf("for <= string limit sum = %v", got.Num)
	}
	mustThrow(t, v, loop(OpForLoopLt, SymValue(1)), v.Realm.TypeErrorProto)

	// Each conditional jump: push 1 when taken, 0 when not.
	branch := func(pre []Op, j Op) float64 {
		code := append(append([]Op{}, pre...), j)
		target := u32(len(code) + 2)
		if j.Code == OpJumpIfFalseLtLocal || j.Code == OpJumpIfFalseLeLocal {
			code[len(code)-1].C = target
		} else {
			code[len(code)-1].A = target
		}
		code = append(code, Op{Code: OpInt, Imm: 0}, Op{Code: OpReturn}, Op{Code: OpInt, Imm: 1}, Op{Code: OpReturn})
		return mustOk(t, v, exec(v, code, 2)).Num
	}
	one := Op{Code: OpInt, Imm: 1}
	zero := Op{Code: OpInt, Imm: 0}
	setLocals := []Op{{Code: OpInt, Imm: 3}, {Code: OpSetLocal, A: 0}, {Code: OpInt, Imm: 5}, {Code: OpSetLocal, A: 1}, {Code: OpPop}, {Code: OpPop}}
	cases := []struct {
		name string
		pre  []Op
		jump Op
		want float64
	}{
		{"jump", nil, Op{Code: OpJump}, 1},
		{"if false taken", []Op{zero}, Op{Code: OpJumpIfFalse}, 1},
		{"if false not taken", []Op{one}, Op{Code: OpJumpIfFalse}, 0},
		{"if true taken", []Op{one}, Op{Code: OpJumpIfTrue}, 1},
		{"if false keep", []Op{zero}, Op{Code: OpJumpIfFalseKeep}, 1},
		{"if true keep", []Op{one}, Op{Code: OpJumpIfTrueKeep}, 1},
		{"not nullish keep taken", []Op{zero}, Op{Code: OpJumpIfNotNullishKeep}, 1},
		{"not nullish keep null", []Op{{Code: OpNull}}, Op{Code: OpJumpIfNotNullishKeep}, 0},
		{"not undef taken", []Op{{Code: OpNull}}, Op{Code: OpJumpIfNotUndef}, 1},
		{"not undef undef", []Op{{Code: OpUndef}}, Op{Code: OpJumpIfNotUndef}, 0},
		{"unless taken", []Op{{Code: OpInt, Imm: 5}, {Code: OpInt, Imm: 3}}, Op{Code: OpJumpUnless, Arith: ArithLt}, 1},
		{"unless not taken", []Op{{Code: OpInt, Imm: 3}, {Code: OpInt, Imm: 5}}, Op{Code: OpJumpUnless, Arith: ArithLt}, 0},
		{"unless coerced", []Op{{Code: OpNull}, {Code: OpTrue}}, Op{Code: OpJumpUnless, Arith: ArithGe}, 1},
		{"unless imm", []Op{{Code: OpInt, Imm: 9}}, Op{Code: OpJumpUnlessI, Arith: ArithLe, Imm: 4}, 1},
		{"lt local taken", setLocals, Op{Code: OpJumpIfFalseLtLocal, A: 1, B: 0}, 1},
		{"lt local not taken", setLocals, Op{Code: OpJumpIfFalseLtLocal, A: 0, B: 1}, 0},
		{"le local taken", setLocals, Op{Code: OpJumpIfFalseLeLocal, A: 1, B: 0}, 1},
		{"le local equal", setLocals, Op{Code: OpJumpIfFalseLeLocal, A: 0, B: 0}, 0},
	}
	for _, c := range cases {
		if got := branch(c.pre, c.jump); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	symJumps := []Op{
		{Code: OpJumpUnless, Arith: ArithLt},
		{Code: OpJumpUnlessI, Arith: ArithLt},
	}
	for _, j := range symJumps {
		p := program([]Op{{Code: OpConst, A: 0}, {Code: OpConst, A: 0}, j}, 0)
		p.Consts = []Value{SymValue(1)}
		mustThrow(t, v, runProgram(v, p), v.Realm.TypeErrorProto)
	}
	p := program([]Op{{Code: OpInt, Imm: 1}, {Code: OpConst, A: 0}, {Code: OpJumpUnless, Arith: ArithLt}}, 0)
	p.Consts = []Value{SymValue(1)}
	mustThrow(t, v, runProgram(v, p), v.Realm.TypeErrorProto)
	for _, code := range []OpCode{OpJumpIfFalseLtLocal, OpJumpIfFalseLeLocal} {
		for _, order := range [][2]uint32{{0, 1}, {1, 0}} {
			p := program([]Op{{Code: OpInt, Imm: 1}, {Code: OpSetLocal, A: 0}, {Code: OpConst, A: 0}, {Code: OpSetLocal, A: 1}, {Code: code, A: order[0], B: order[1]}}, 2)
			p.Consts = []Value{SymValue(1)}
			mustThrow(t, v, runProgram(v, p), v.Realm.TypeErrorProto)
		}
	}
}

func TestObjectAndArrayOps(t *testing.T) {
	v := NewDefault()
	k := v.Atoms.Intern("k")
	m := v.Atoms.Intern("m")
	p := program([]Op{
		{Code: OpNewObject},
		{Code: OpInt, Imm: 1},
		{Code: OpDefineField, A: u32(int(k))},
		{Code: OpConst, A: 0}, // computed key "c"
		{Code: OpInt, Imm: 2},
		{Code: OpDefineElem},
		{Code: OpInt, Imm: 3},
		{Code: OpDefineMethod, A: u32(int(m))},
		{Code: OpSetLocal, A: 0},
		{Code: OpPop},
		{Code: OpGetLocal, A: 0},
		{Code: OpInt, Imm: 10},
		{Code: OpSetProp, A: u32(int(k))},
		{Code: OpPop},
		{Code: OpGetLocal, A: 0},
		{Code: OpConst, A: 0},
		{Code: OpInt, Imm: 20},
		{Code: OpSetElem},
		{Code: OpPop},
		{Code: OpGetLocal, A: 0},
		{Code: OpConst, A: 1}, // key "d"
		{Code: OpInt, Imm: 30},
		{Code: OpSetElemDrop},
		{Code: OpGetLocal, A: 0},
		{Code: OpDelProp, A: u32(int(m))},
		{Code: OpGetLocal, A: 0},
		{Code: OpConst, A: 1},
		{Code: OpDelElem},
		{Code: OpGetLocal, A: 0},
		{Code: OpGetProp, A: u32(int(k))},
		{Code: OpGetLocal, A: 0},
		{Code: OpConst, A: 0},
		{Code: OpGetElem},
		{Code: OpGetPropLocal, A: 0, B: u32(int(m))},
		{Code: OpNewArray, A: 5},
		{Code: OpReturn},
	}, 1)
	p.Consts = []Value{v.StrVal("c"), v.StrVal("d")}
	got := items(t, v, mustOk(t, v, runProgram(v, p)))
	if !got[0].Bool || !got[1].Bool || got[2].Num != 10 || got[3].Num != 20 || got[4].Kind != KindUndef {
		t.Fatalf("object ops = %+v", got)
	}

	// OpArrayPush appends to arrays.
	got = items(t, v, mustOk(t, v, exec(v, []Op{{Code: OpNewArray, A: 0}, {Code: OpInt, Imm: 7}, {Code: OpArrayPush}, {Code: OpReturn}}, 0)))
	if len(got) != 1 || got[0].Num != 7 {
		t.Fatalf("OpArrayPush = %+v", got)
	}
}

func TestArrayOpsDetailed(t *testing.T) {
	v := NewDefault()
	arr := v.NewArray([]Value{NumValue(7)})
	p := program([]Op{
		{Code: OpConst, A: 0},
		{Code: OpInt, Imm: 3},
		{Code: OpInt, Imm: 9},
		{Code: OpSetElem},
		{Code: OpPop},
		{Code: OpConst, A: 0},
		{Code: OpInt, Imm: 0},
		{Code: OpInt, Imm: 8},
		{Code: OpSetElemDrop},
		{Code: OpConst, A: 0},
		{Code: OpGetProp, A: u32(int(v.Names.Length))},
		{Code: OpConst, A: 0},
		{Code: OpInt, Imm: 3},
		{Code: OpDelElem},
		{Code: OpConst, A: 0},
		{Code: OpInt, Imm: 50},
		{Code: OpGetElem},
		{Code: OpConst, A: 0},
		{Code: OpConst, A: 1},
		{Code: OpGetElem},
		{Code: OpConst, A: 0},
		{Code: OpConst, A: 2},
		{Code: OpInt, Imm: 5},
		{Code: OpSetElemDrop},
		{Code: OpConst, A: 0},
		{Code: OpConst, A: 2},
		{Code: OpDelElem},
		{Code: OpNewArray, A: 5},
		{Code: OpReturn},
	}, 0)
	p.Consts = []Value{arr, v.StrVal("0"), v.StrVal("x")}
	got := items(t, v, mustOk(t, v, runProgram(v, p)))
	if got[0].Num != 4 || !got[1].Bool || got[2].Kind != KindUndef || got[3].Num != 8 || !got[4].Bool {
		t.Fatalf("array ops = %+v", got)
	}
	elems := items(t, v, arr)
	// Growth past the end and delete both leave holes.
	if len(elems) != 4 || elems[0].Num != 8 || elems[1].Kind != KindUninit || elems[3].Kind != KindUninit {
		t.Fatalf("array contents = %+v", elems)
	}
	if v.getObjProp(arr.Obj(), v.Atoms.Intern("x")).Kind != KindUndef {
		t.Fatal("OpDelElem must remove a named array property")
	}

	// OpArrayPush on a non-array leaves the value alone.
	got2 := mustOk(t, v, exec(v, []Op{{Code: OpNewObject}, {Code: OpInt, Imm: 1}, {Code: OpArrayPush}, {Code: OpReturn}}, 0))
	if got2.Kind != KindObj || v.IsArray(got2) {
		t.Fatal("OpArrayPush must ignore non-arrays")
	}
}

func TestPropertyErrorsAndPrimitiveReceivers(t *testing.T) {
	v := NewDefault()
	k := u32(int(v.Atoms.Intern("k")))
	nullish := []Op{{Code: OpNull}, {Code: OpUndef}}
	for _, recv := range nullish {
		mustThrow(t, v, exec(v, []Op{recv, {Code: OpGetProp, A: k}}, 0), v.Realm.TypeErrorProto)
		mustThrow(t, v, exec(v, []Op{recv, {Code: OpInt, Imm: 0}, {Code: OpGetElem}}, 0), v.Realm.TypeErrorProto)
	}
	e := mustThrow(t, v, exec(v, []Op{{Code: OpNull}, {Code: OpGetProp, A: k}}, 0), v.Realm.TypeErrorProto)
	if !strings.Contains(v.describeThrown(e), "of null") {
		t.Fatalf("message = %q", v.describeThrown(e))
	}
	mustThrow(t, v, exec(v, []Op{{Code: OpInt, Imm: 1}, {Code: OpInt, Imm: 2}, {Code: OpSetProp, A: k}}, 0), v.Realm.TypeErrorProto)
	mustThrow(t, v, exec(v, []Op{{Code: OpInt, Imm: 1}, {Code: OpInt, Imm: 0}, {Code: OpInt, Imm: 2}, {Code: OpSetElem}}, 0), v.Realm.TypeErrorProto)
	mustThrow(t, v, exec(v, []Op{{Code: OpInt, Imm: 1}, {Code: OpInt, Imm: 0}, {Code: OpInt, Imm: 2}, {Code: OpDefineElem}}, 0), v.Realm.TypeErrorProto)

	// Symbol keys are property keys: missing reads give undefined, and writes
	// and deletes on objects succeed.
	for _, ops := range [][]Op{
		{{Code: OpNewObject}, {Code: OpConst, A: 0}, {Code: OpGetElem}},
		{{Code: OpConst, A: 1}, {Code: OpConst, A: 0}, {Code: OpGetElem}},
		{{Code: OpNewObject}, {Code: OpConst, A: 0}, {Code: OpInt, Imm: 1}, {Code: OpSetElem}},
		{{Code: OpNewObject}, {Code: OpConst, A: 0}, {Code: OpDelElem}},
	} {
		p := program(ops, 0)
		p.Consts = []Value{SymValue(1), v.StrVal("abc")}
		mustOk(t, v, runProgram(v, p))
	}

	// Primitive receivers: strings expose length and code units; others read undefined.
	p := program([]Op{
		{Code: OpConst, A: 0},
		{Code: OpGetProp, A: u32(int(v.Names.Length))},
		{Code: OpConst, A: 0},
		{Code: OpInt, Imm: 1},
		{Code: OpGetElem},
		{Code: OpConst, A: 0},
		{Code: OpConst, A: 1},
		{Code: OpGetElem},
		{Code: OpConst, A: 0},
		{Code: OpConst, A: 2},
		{Code: OpGetElem},
		{Code: OpConst, A: 0},
		{Code: OpInt, Imm: 9},
		{Code: OpGetElem},
		{Code: OpInt, Imm: 5},
		{Code: OpGetProp, A: k},
		{Code: OpInt, Imm: 5},
		{Code: OpInt, Imm: 0},
		{Code: OpGetElem},
		{Code: OpConst, A: 0},
		{Code: OpGetProp, A: k},
		{Code: OpNewArray, A: 8},
		{Code: OpReturn},
	}, 0)
	p.Consts = []Value{v.StrVal("a😀é"), v.StrVal("length"), v.StrVal("3")}
	got := items(t, v, mustOk(t, v, runProgram(v, p)))
	if got[0].Num != 4 || got[2].Num != 4 || text(t, v, got[3]) != "é" {
		t.Fatalf("string reads = %+v", got)
	}
	if got[1].Kind != KindStr || got[4].Kind != KindUndef || got[5].Kind != KindUndef || got[6].Kind != KindUndef || got[7].Kind != KindUndef {
		t.Fatalf("string reads = %+v", got)
	}
	// A primitive holds no data fields to delete, as in psychoscript.
	mustThrow(t, v, exec(v, []Op{{Code: OpInt, Imm: 1}, {Code: OpDelProp, A: k}, {Code: OpReturn}}, 0), v.Realm.TypeErrorProto)
	mustThrow(t, v, exec(v, []Op{{Code: OpInt, Imm: 1}, {Code: OpInt, Imm: 0}, {Code: OpDelElem}, {Code: OpReturn}}, 0), v.Realm.TypeErrorProto)
}

func TestGetterAndSetterPropagation(t *testing.T) {
	v := NewDefault()
	k := v.Atoms.Intern("k")
	obj := v.NewObject()
	v.DefineGetter(obj, k, v.NativeFunction("get", 0, func(m *Vm, _ Value, _ []Value, _ Id) (Value, error) {
		return UndefValue(), m.ThrowRangeError("getter")
	}, UndefValue()))
	setterProto := v.NewObject()
	setter := nativeFn(v, func(m *Vm, _ Value, _ []Value, _ Id) Res { return ErrRes(m.RangeError("setter")) })
	v.Heap.Get(setterProto).Props.PushNew(k, UndefValue(), PropConfigurable)
	v.Heap.SetAccessor(&v.Heap.Get(setterProto).Props.List[0], nil, &setter)
	child := v.Plain(setterProto)
	p := program([]Op{{Code: OpConst, A: 0}, {Code: OpGetProp, A: u32(int(k))}}, 0)
	p.Consts = []Value{ObjValue(obj)}
	mustThrow(t, v, runProgram(v, p), v.Realm.RangeErrorProto)
	p = program([]Op{{Code: OpConst, A: 0}, {Code: OpConst, A: 1}, {Code: OpGetElem}}, 0)
	p.Consts = []Value{ObjValue(obj), v.StrVal("k")}
	mustThrow(t, v, runProgram(v, p), v.Realm.RangeErrorProto)
	p = program([]Op{{Code: OpConst, A: 0}, {Code: OpInt, Imm: 1}, {Code: OpSetProp, A: u32(int(k))}}, 0)
	p.Consts = []Value{ObjValue(child)}
	mustThrow(t, v, runProgram(v, p), v.Realm.RangeErrorProto)
	p = program([]Op{{Code: OpConst, A: 0}, {Code: OpConst, A: 1}, {Code: OpInt, Imm: 1}, {Code: OpSetElem}}, 0)
	p.Consts = []Value{ObjValue(child), v.StrVal("k")}
	mustThrow(t, v, runProgram(v, p), v.Realm.RangeErrorProto)
}

func TestInlineCache(t *testing.T) {
	v := NewDefault()
	k := v.Atoms.Intern("k")
	a := v.NewObject()
	v.setProp(a, v.Atoms.Intern("other"), NumValue(0))
	v.setProp(a, k, NumValue(1))
	b := v.NewObject()
	v.setProp(b, k, NumValue(2))
	proto := &FuncProto{
		Params:  1,
		Locals:  1,
		ICSlots: make([]ICSlot, 1),
		Code:    []Op{{Code: OpGetPropLocal, A: 0, B: u32(int(k)), C: 0}, {Code: OpReturn}},
	}
	v.Load(&Program{Protos: []*FuncProto{proto}})
	fn := closureOf(v, proto)
	read := func(id Id) float64 { return mustOk(t, v, v.Call(fn, UndefValue(), []Value{ObjValue(id)})).Num }

	if read(a) != 1 || proto.ICSlots[0].Shape != v.Heap.Get(a).Props.Shape || proto.ICSlots[0].Index != 1 {
		t.Fatalf("first read must fill the cache: %+v", proto.ICSlots[0])
	}
	v.Heap.Get(a).Props.List[1].Value = NumValue(5)
	if read(a) != 5 {
		t.Fatal("cache hit must read the current value")
	}
	if read(b) != 2 || proto.ICSlots[0].Shape != v.Heap.Get(b).Props.Shape {
		t.Fatal("a different shape must miss and refill the cache")
	}
	// Deleting changes the shape, so the stale slot must not be used.
	v.deleteObjProp(b, k)
	v.setProp(b, v.Atoms.Intern("z"), NumValue(3))
	if got := mustOk(t, v, v.Call(fn, UndefValue(), []Value{ObjValue(b)})); got.Kind != KindUndef {
		t.Fatalf("deleted property read %+v through a stale cache", got)
	}
	// An accessor never fills the cache.
	c := v.NewObject()
	v.DefineGetter(c, k, v.NativeFunction("g", 0, func(*Vm, Value, []Value, Id) (Value, error) { return NumValue(8), nil }, UndefValue()))
	if read(c) != 8 || proto.ICSlots[0].Shape == v.Heap.Get(c).Props.Shape {
		t.Fatal("accessors must bypass the cache")
	}
	// Arrays read their length directly.
	if got := mustOk(t, v, v.Call(closureOf(v, &FuncProto{Params: 1, Locals: 1, ICSlots: make([]ICSlot, 1),
		Code: []Op{{Code: OpGetPropLocal, A: 0, B: u32(int(v.Names.Length))}, {Code: OpReturn}}}), UndefValue(), []Value{v.NewArray(make([]Value, 3))})); got.Num != 3 {
		t.Fatalf("array length = %v", got.Num)
	}
}

func TestConcatAndTemplates(t *testing.T) {
	v := NewDefault()
	p := program([]Op{
		{Code: OpConst, A: 0},
		{Code: OpInt, Imm: 42},
		{Code: OpTrue},
		{Code: OpNull},
		{Code: OpConcat, A: 4},
		{Code: OpReturn},
	}, 0)
	p.Consts = []Value{v.StrVal("n=")}
	if got := text(t, v, mustOk(t, v, runProgram(v, p))); got != "n=42truenull" {
		t.Fatalf("concat = %q", got)
	}
	p = program([]Op{{Code: OpConst, A: 0}, {Code: OpConcat, A: 1}, {Code: OpReturn}}, 0)
	p.Consts = []Value{SymValue(uint32(SymIterator))}
	if got := text(t, v, mustOk(t, v, runProgram(v, p))); got != "Symbol(Symbol.iterator)" {
		t.Fatalf("concat symbol = %q", got)
	}

	p = program([]Op{
		{Code: OpTemplate, A: 0},
		{Code: OpTemplate, A: 0},
		{Code: OpTemplate, A: 7},
		{Code: OpNewArray, A: 3},
		{Code: OpReturn},
	}, 0)
	p.Templates = []TemplateSite{{Cooked: []string{"a", "\n"}, Raw: []string{"a", "\\n"}}}
	got := items(t, v, mustOk(t, v, runProgram(v, p)))
	if got[0] != got[1] || got[2].Kind != KindUndef {
		t.Fatal("template objects must be cached per site; unknown sites are undefined")
	}
	cooked := items(t, v, got[0])
	if text(t, v, cooked[1]) != "\n" {
		t.Fatal("cooked strings wrong")
	}
	raw := v.getObjProp(got[0].Obj(), v.Atoms.Intern("raw"))
	if text(t, v, items(t, v, raw)[1]) != "\\n" {
		t.Fatal("raw strings wrong")
	}
	if objs := v.TemplateObjsRef(); len(objs) != 1 || objs[0] != got[0].Obj() {
		t.Fatal("TemplateObjsRef must expose the cache")
	}
	*v.TemplateObjsMut() = []Id{NoID}
	if v.TemplateObjsRef()[0] != NoID {
		t.Fatal("TemplateObjsMut must allow resetting the cache")
	}
}

func TestCallsAndFrames(t *testing.T) {
	v := NewDefault()
	// callee: returns [this, callee, arguments, rest, a, b]. The arguments
	// object reads the extra arguments before OpRest takes them, the order
	// the compiler emits.
	callee := &FuncProto{
		Params: 2,
		Locals: 2,
		Code: []Op{
			{Code: OpThis},
			{Code: OpCallee},
			{Code: OpArguments},
			{Code: OpRest},
			{Code: OpGetLocal, A: 0},
			{Code: OpGetLocal, A: 1},
			{Code: OpNewArray, A: 6},
			{Code: OpReturn},
		},
	}
	p := program([]Op{
		{Code: OpClosure, A: 1},
		{Code: OpInt, Imm: 99}, // this
		{Code: OpInt, Imm: 1},
		{Code: OpInt, Imm: 2},
		{Code: OpInt, Imm: 3},
		{Code: OpInt, Imm: 4},
		{Code: OpCall, A: 4},
		{Code: OpReturn},
	}, 0, callee)
	got := items(t, v, mustOk(t, v, runProgram(v, p)))
	if got[0].Num != 99 || got[1].Kind != KindObj {
		t.Fatalf("this/callee = %+v", got[:2])
	}
	if rest := items(t, v, got[3]); len(rest) != 2 || rest[0].Num != 3 || rest[1].Num != 4 {
		t.Fatalf("rest = %+v", rest)
	}
	if args := argValues(t, v, got[2]); len(args) != 4 || args[0].Num != 1 || args[3].Num != 4 {
		t.Fatalf("arguments = %+v", args)
	}
	// Fewer arguments than parameters pad with undefined.
	got = items(t, v, mustOk(t, v, v.Call(closureOf(v, callee), UndefValue(), []Value{NumValue(1)})))
	if got[5].Kind != KindUndef || len(argValues(t, v, got[2])) != 1 || len(items(t, v, got[3])) != 0 {
		t.Fatalf("short call = %+v", got)
	}

	// Native and bound callees, called from bytecode.
	add := nativeFn(v, func(m *Vm, this Value, args []Value, _ Id) Res {
		return Ok(NumValue(this.Num + Arg(args, 0).Num + Arg(args, 1).Num))
	})
	boundObj := NewObj(v.Realm.FunctionProto, ObjBound)
	boundObj.SetBound(&BoundData{Target: add, This: NumValue(100), Args: []Value{NumValue(10)}})
	bound := ObjValue(v.Alloc(boundObj))
	p = program([]Op{
		{Code: OpConst, A: 0},
		{Code: OpInt, Imm: 1},
		{Code: OpInt, Imm: 2},
		{Code: OpInt, Imm: 3},
		{Code: OpCall, A: 2},
		{Code: OpConst, A: 1},
		{Code: OpUndef},
		{Code: OpInt, Imm: 5},
		{Code: OpCall, A: 1},
		{Code: OpAdd},
		{Code: OpReturn},
	}, 0)
	p.Consts = []Value{add, bound}
	if got := mustOk(t, v, runProgram(v, p)); got.Num != 6+115 {
		t.Fatalf("native+bound = %v", got.Num)
	}
	if got := mustOk(t, v, v.Call(bound, UndefValue(), []Value{NumValue(1)})); got.Num != 111 {
		t.Fatalf("Call(bound) = %v", got.Num)
	}

	// Throwing native and bound callees propagate.
	boom := nativeFn(v, func(m *Vm, _ Value, _ []Value, _ Id) Res { return ErrRes(m.RangeError("boom")) })
	boundBoom := NewObj(v.Realm.FunctionProto, ObjBound)
	boundBoom.SetBound(&BoundData{Target: boom})
	for _, f := range []Value{boom, ObjValue(v.Alloc(boundBoom))} {
		p = program([]Op{{Code: OpConst, A: 0}, {Code: OpUndef}, {Code: OpCall, A: 0}}, 0)
		p.Consts = []Value{f}
		mustThrow(t, v, runProgram(v, p), v.Realm.RangeErrorProto)
	}

	// Non-callables throw from bytecode and from Call.
	for _, f := range []Value{NumValue(1), ObjValue(v.NewObject())} {
		p = program([]Op{{Code: OpConst, A: 0}, {Code: OpUndef}, {Code: OpCall, A: 0}}, 0)
		p.Consts = []Value{f}
		mustThrow(t, v, runProgram(v, p), v.Realm.TypeErrorProto)
		mustThrow(t, v, v.Call(f, UndefValue(), nil), v.Realm.TypeErrorProto)
	}
}

func TestNamespaceCalls(t *testing.T) {
	v := NewDefault()
	root := v.NsRef(NsPath{Name: v.Atoms.Intern("tools"), Parent: NoID, Root: true})
	leaf := v.NsRef(NsPath{Name: v.Atoms.Intern("run"), Parent: root.Obj()})
	e := mustThrow(t, v, v.Call(root, UndefValue(), nil), v.Realm.TypeErrorProto)
	if !strings.Contains(v.describeThrown(e), "tools is not a function") {
		t.Fatalf("message = %q", v.describeThrown(e))
	}
	mustThrow(t, v, v.Call(leaf, UndefValue(), nil), v.Realm.TypeErrorProto)

	var gotArgs []Value
	v.Host.OnNamespace = func(m *Vm, id Id, args []Value, callee Value) Res {
		if id != leaf.Obj() || callee != leaf {
			t.Errorf("OnNamespace got id %d", id)
		}
		gotArgs = args
		return Ok(NumValue(77))
	}
	if got := mustOk(t, v, v.Call(leaf, UndefValue(), []Value{NumValue(1)})); got.Num != 77 || len(gotArgs) != 1 {
		t.Fatal("Call must route namespaces to the host")
	}
	// Calls from bytecode reach the host the same way.
	p := program([]Op{{Code: OpConst, A: 0}, {Code: OpUndef}, {Code: OpInt, Imm: 4}, {Code: OpInt, Imm: 5}, {Code: OpCall, A: 2}, {Code: OpReturn}}, 0)
	p.Consts = []Value{leaf}
	if got := mustOk(t, v, runProgram(v, p)); got.Num != 77 || len(gotArgs) != 2 || gotArgs[1].Num != 5 {
		t.Fatalf("bytecode namespace call = %v, args %+v", got.Num, gotArgs)
	}
	// As in psychoscript, the root is an object and a path a function, and
	// reading a path makes a new reference one level down.
	if v.typeofStr(root) != "object" || v.typeofStr(leaf) != "function" {
		t.Fatal("typeof namespace: root must be object, path function")
	}
	r := v.getProp(leaf.Obj(), v.Atoms.Intern("deep"), leaf)
	if r.IsErr || !v.IsNamespace(r.Value) || r.Value == v.getProp(leaf.Obj(), v.Atoms.Intern("deep"), leaf).Value {
		t.Fatal("reading a namespace path must make a new reference")
	}
	if name, keys := v.NsPathOf(r.Value.Obj()); v.Atoms.Text(name) != "tools" || len(keys) != 2 {
		t.Fatalf("path of tools.run.deep = %d keys", len(keys))
	}
}

func TestNewInstruction(t *testing.T) {
	v := NewDefault()
	x := v.Atoms.Intern("x")
	// function Ctor(a) { this.x = a }
	ctor := &FuncProto{
		Params: 1,
		Locals: 1,
		IsCtor: true,
		Code: []Op{
			{Code: OpThis},
			{Code: OpGetLocal, A: 0},
			{Code: OpSetProp, A: u32(int(x))},
			{Code: OpPop},
			{Code: OpUndef},
			{Code: OpReturn},
		},
	}
	// function Other() { return {} }
	other := &FuncProto{IsCtor: true, Code: []Op{{Code: OpNewObject}, {Code: OpReturn}}}
	v.Load(&Program{Protos: []*FuncProto{ctor, other}})
	ctorFn := closureOf(v, ctor)
	proto := v.NewObject()
	v.Define(ctorFn.Obj(), v.Names.Prototype, ObjValue(proto))

	p := program([]Op{{Code: OpConst, A: 0}, {Code: OpInt, Imm: 5}, {Code: OpNew, A: 1}, {Code: OpReturn}}, 0)
	p.Consts = []Value{ctorFn}
	inst := mustOk(t, v, runProgram(v, p))
	if v.Heap.Get(inst.Obj()).Proto != proto || v.getObjProp(inst.Obj(), x).Num != 5 {
		t.Fatal("new must create an instance of ctor.prototype")
	}

	// A constructor returning an object replaces the instance; no prototype falls back to Object.prototype.
	p = program([]Op{{Code: OpConst, A: 0}, {Code: OpNew, A: 0}, {Code: OpReturn}}, 0)
	p.Consts = []Value{closureOf(v, other)}
	got := mustOk(t, v, runProgram(v, p))
	if got.Kind != KindObj || v.Heap.Get(got.Obj()).Proto != v.Realm.ObjectProto {
		t.Fatal("returned object must replace the instance")
	}

	// Host constructors receive the uninitialized receiver.
	var sawThis Value
	hostProto := v.NewObject()
	hostCtor := v.Ctor("Thing", 0, func(m *Vm, this Value, _ []Value, _ Id) (Value, error) {
		sawThis = this
		return ObjValue(m.Plain(hostProto)), nil
	}, hostProto, UndefValue())
	p = program([]Op{{Code: OpConst, A: 0}, {Code: OpNew, A: 0}, {Code: OpReturn}}, 0)
	p.Consts = []Value{hostCtor}
	got = mustOk(t, v, runProgram(v, p))
	if !sawThis.IsUninit() || v.Heap.Get(got.Obj()).Proto != hostProto {
		t.Fatal("host constructors must see an uninitialized receiver")
	}

	for _, c := range []Value{NumValue(3), ObjValue(v.NewObject())} {
		p = program([]Op{{Code: OpConst, A: 0}, {Code: OpNew, A: 0}}, 0)
		p.Consts = []Value{c}
		mustThrow(t, v, runProgram(v, p), v.Realm.TypeErrorProto)
	}
}

func TestExceptions(t *testing.T) {
	v := NewDefault()
	// try { throw 1 } catch (e) { return e + 1 }
	got := mustOk(t, v, exec(v, []Op{
		{Code: OpPushCatch, A: 4},
		{Code: OpInt, Imm: 1},
		{Code: OpThrow},
		{Code: OpReturn},
		{Code: OpAddI, Imm: 1}, // 4: catch
		{Code: OpReturn},
	}, 0))
	if got.Num != 2 {
		t.Fatalf("caught value = %v", got.Num)
	}
	// PopTry removes the handler, so a later throw escapes.
	e := mustThrow(t, v, exec(v, []Op{
		{Code: OpPushFinally, A: 5},
		{Code: OpPopTry},
		{Code: OpPopTry}, // no handler left in this frame: harmless
		{Code: OpInt, Imm: 3},
		{Code: OpThrow},
		{Code: OpReturn},
	}, 0), NoID)
	if e.Num != 3 {
		t.Fatalf("escaped value = %+v", e)
	}

	// A throw in a callee unwinds to the caller's handler and restores the stack.
	thrower := &FuncProto{Code: []Op{{Code: OpInt, Imm: 7}, {Code: OpThrow}}}
	got = mustOk(t, v, exec(v, []Op{
		{Code: OpInt, Imm: 100},
		{Code: OpPushCatch, A: 6},
		{Code: OpClosure, A: 1},
		{Code: OpUndef},
		{Code: OpCall, A: 0},
		{Code: OpReturn},
		{Code: OpAdd}, // 6: 100 + 7
		{Code: OpReturn},
	}, 0, thrower))
	if got.Num != 107 {
		t.Fatalf("cross-frame catch = %v", got.Num)
	}
	if len(v.HandlersRef()) != 0 || len(v.Frames) != 0 {
		t.Fatal("handlers and frames must be unwound")
	}

	msg := v.Atoms.Intern("bad thing")
	throws := []struct {
		code  OpCode
		proto Id
		kind  DiagnosticKind
	}{
		{OpThrowType, v.Realm.TypeErrorProto, DiagnosticExecutionFailure},
		{OpThrowRange, v.Realm.RangeErrorProto, DiagnosticExecutionFailure},
		{OpThrowReference, v.Realm.ReferenceErrorProto, DiagnosticExecutionFailure},
		{OpThrowSyntax, v.Realm.SyntaxErrorProto, DiagnosticExecutionFailure},
		{OpThrowUnsupported, v.Realm.SyntaxErrorProto, DiagnosticUnsupportedSyntax},
	}
	for _, c := range throws {
		e := mustThrow(t, v, exec(v, []Op{{Code: c.code, A: u32(int(msg))}}, 0), c.proto)
		f := v.Heap.Get(e.Obj()).Failure()
		if f == nil || f.Kind != c.kind || f.Message != "bad thing" {
			t.Errorf("op %d failure = %+v", c.code, f)
		}
	}

	// HandlersMut exposes the live handler stack.
	*v.HandlersMut() = append(*v.HandlersMut(), Handler{PC: 1, SP: 0})
	if len(v.HandlersRef()) != 1 {
		t.Fatal("HandlersMut must modify the handler stack")
	}
	*v.HandlersMut() = nil
}

func TestRecursionLimits(t *testing.T) {
	v := NewDefault()
	// function f() { return f() } via the callee slot.
	rec := []Op{{Code: OpCallee}, {Code: OpUndef}, {Code: OpCall, A: 0}, {Code: OpReturn}}
	e := mustThrow(t, v, exec(v, rec, 0), v.Realm.RangeErrorProto)
	if !strings.Contains(v.describeThrown(e), "Maximum call stack size exceeded") {
		t.Fatalf("message = %q", v.describeThrown(e))
	}
	if len(v.Frames) != 0 || len(v.Stack) != 0 {
		t.Fatalf("stack overflow must unwind: %d frames, %d slots", len(v.Frames), len(v.Stack))
	}

	// Native re-entry is bounded by MaxNativeDepth.
	var reenter Value
	reenter = nativeFn(v, func(m *Vm, _ Value, _ []Value, _ Id) Res { return m.Call(reenter, UndefValue(), nil) })
	mustThrow(t, v, v.Call(reenter, UndefValue(), nil), v.Realm.RangeErrorProto)
	proto := &FuncProto{Code: []Op{{Code: OpInt, Imm: 1}, {Code: OpReturn}}}
	v.nativeDepth = MaxNativeDepth
	mustThrow(t, v, v.Call(closureOf(v, proto), UndefValue(), nil), v.Realm.RangeErrorProto)
	v.nativeDepth = 0
	if got := mustOk(t, v, v.Call(closureOf(v, proto), UndefValue(), nil)); got.Num != 1 {
		t.Fatal("depth must recover after the limit")
	}
}

func TestStepLimit(t *testing.T) {
	steps := uint64(50)
	v := New(RunHost{}, Limits{MaxSteps: &steps}, NewStrings())
	// An infinite loop: jump back to 0.
	r := exec(v, []Op{{Code: OpNop}, {Code: OpJump, A: 0}}, 0)
	if !r.IsErr || v.Fatal == nil || v.Fatal.Kind != DiagnosticStepExceeded {
		t.Fatalf("expected a step-limit fatal error, got %+v / %+v", r, v.Fatal)
	}
	if !strings.Contains(v.Fatal.Message, "50 steps") {
		t.Fatalf("message = %q", v.Fatal.Message)
	}
	if v.stepsUsed() <= steps {
		t.Fatalf("stepsUsed = %d", v.stepsUsed())
	}
	// A fatal error cannot be caught by a handler.
	v2 := New(RunHost{}, Limits{MaxSteps: &steps}, NewStrings())
	r = exec(v2, []Op{{Code: OpPushCatch, A: 3}, {Code: OpNop}, {Code: OpJump, A: 1}, {Code: OpInt, Imm: 1}, {Code: OpReturn}}, 0)
	if !r.IsErr || v2.Fatal == nil {
		t.Fatal("handlers must not catch a fatal error")
	}
	// startStepBudget resets the count.
	v2.startStepBudget()
	if v2.Host.Meter.Steps != 0 {
		t.Fatal("startStepBudget must reset steps")
	}
	NewDefault().startStepBudget()
}

func TestTimeoutAndSliceLimits(t *testing.T) {
	zero := uint64(0)
	v := New(RunHost{}, Limits{TimeoutMS: &zero}, NewStrings())
	r := exec(v, []Op{{Code: OpJump, A: 0}}, 0)
	if !r.IsErr || v.Fatal == nil || v.Fatal.Kind != DiagnosticTimeoutExceeded {
		t.Fatalf("expected a timeout, got %+v", v.Fatal)
	}
	if !strings.Contains(v.Fatal.Message, "timed out after 0ms") {
		t.Fatalf("message = %q", v.Fatal.Message)
	}

	v = New(RunHost{}, Limits{SliceMS: &zero}, NewStrings())
	if v.Slice == nil {
		t.Fatal("SliceMS must create slice state")
	}
	r = exec(v, []Op{{Code: OpJump, A: 0}}, 0)
	if !r.IsErr || v.Fatal == nil || v.Fatal.Kind != DiagnosticSliceExceeded {
		t.Fatalf("expected a slice error, got %+v", v.Fatal)
	}
	// A paused slice never runs over; restarting clears the pause.
	v = New(RunHost{}, Limits{SliceMS: &zero}, NewStrings())
	v.slicePause()
	if v.sliceOver() || v.CheckTime().IsErr {
		t.Fatal("a paused slice is not over")
	}
	v.sliceRestart()
	if v.Slice.Paused || !v.sliceOver() {
		t.Fatal("a restarted zero-length slice is over")
	}
	v.Slice = nil
	v.sliceRestart()
	if v.Slice == nil {
		t.Fatal("sliceRestart must create slice state")
	}
	d := NewDefault()
	d.sliceRestart()
	d.slicePause()
	if d.Slice != nil || d.sliceOver() {
		t.Fatal("without SliceMS there is no slice")
	}
	long := uint64(1 << 40)
	v = New(RunHost{}, Limits{TimeoutMS: &long, SliceMS: &long}, NewStrings())
	if v.CheckTime().IsErr {
		t.Fatal("generous limits must not fail")
	}
}

func TestHeapLimit(t *testing.T) {
	limit := uint64(1000)
	v := New(RunHost{}, Limits{MaxHeapBytes: &limit}, NewStrings())
	if v.HeapMeter == nil || v.HeapMeter.Limit != limit {
		t.Fatal("MaxHeapBytes must create a heap meter")
	}
	// Each iteration allocates an array of ten elements; the loop must die of memory.
	r := exec(v, []Op{
		{Code: OpInt, Imm: 0}, {Code: OpInt, Imm: 0}, {Code: OpInt, Imm: 0}, {Code: OpInt, Imm: 0}, {Code: OpInt, Imm: 0},
		{Code: OpInt, Imm: 0}, {Code: OpInt, Imm: 0}, {Code: OpInt, Imm: 0}, {Code: OpInt, Imm: 0}, {Code: OpInt, Imm: 0},
		{Code: OpNewArray, A: 10},
		{Code: OpPop},
		{Code: OpJump, A: 0},
	}, 0)
	if !r.IsErr || v.Fatal == nil || !strings.Contains(v.Fatal.Message, "memory limit") {
		t.Fatalf("expected out of memory, got %+v", v.Fatal)
	}
	v.ChargeHeap(5)
	// A fresh VM's own objects already cost about 3KiB, as psychoscript's
	// boot objects count toward its measured heap.
	roomy := uint64(1 << 20)
	v2 := New(RunHost{}, Limits{MaxHeapBytes: &roomy}, NewStrings())
	before := v2.HeapMeter.Debt
	v2.concatTexts([]string{"abc", "de"})
	if v2.HeapMeter.Debt != before+stringBytes+10 {
		t.Fatalf("concatenation charged %d, want a string and twice its 5 bytes", v2.HeapMeter.Debt-before)
	}

	// A + of two flat strings copies both; appending to the rope it made
	// copies only the new part, as psychoscript's in place append does.
	long, tail := v2.StringVal(strings.Repeat("a", 40)), v2.StringVal("bcd")
	before = v2.HeapMeter.Debt
	rope, _ := v2.concatPair(long.Str(), tail.Str())
	if got := v2.HeapMeter.Debt - before; got != stringBytes+2*43 {
		t.Fatalf("a + b charged %d, want %d", got, stringBytes+2*43)
	}
	before = v2.HeapMeter.Debt
	v2.concatPair(rope, tail.Str())
	if got := v2.HeapMeter.Debt - before; got != stringBytes+2*3 {
		t.Fatalf("appending to a rope charged %d, want %d", got, stringBytes+2*3)
	}
	v2.heapPoint(0)
	if v2.Fatal != nil {
		t.Fatal("debt under the limit is fine")
	}
}

func TestSuspendAndContinueFrames(t *testing.T) {
	// Verify frame suspension, loop-head resumption, and nested non-resumable calls.
	v := NewDefault()
	if r := v.ContinueFrames(); r.IsErr {
		t.Fatal("ContinueFrames with nothing to run is a no-op")
	}
	// for (i = 0; i < 100; i++) {} return i, with a suspend request pending.
	proto := &FuncProto{Locals: 2, Code: []Op{
		{Code: OpInt, Imm: 100},
		{Code: OpSetLocal, A: 1},
		{Code: OpPop},
		{Code: OpNop}, // 3: body
		{Code: OpForLoopLt, A: 0, B: 1, C: 3},
		{Code: OpGetLocal, A: 0},
		{Code: OpReturn},
	}}
	v.Load(&Program{Protos: []*FuncProto{proto}})
	fpos := len(v.Stack)
	v.push(closureOf(v, proto))
	v.push(UndefValue())
	if thrown, failed := v.pushClosureFrame(v.Stack[fpos].Obj(), fpos, 0, true, false); failed {
		t.Fatal(thrown)
	}
	v.Stack[fpos+2] = NumValue(0)
	v.SuspendWanted = true
	v.ResumableRun = true
	exit, _, isErr := v.Run()
	if isErr || exit.Kind != ExitSuspend || !v.Suspended || len(v.Frames) != 1 {
		t.Fatalf("expected a suspension, got %+v", exit)
	}
	if v.ResumableRun {
		t.Fatal("Run must consume ResumableRun")
	}
	v.SuspendWanted = false
	v.Suspended = false
	if r := v.ContinueFrames(); r.IsErr || len(v.Frames) != 0 {
		t.Fatal("ContinueFrames must finish the suspended frames")
	}

	// A suspend at a backward jump continues at the loop head.
	jumpy := &FuncProto{Params: 1, Locals: 1, Code: []Op{
		{Code: OpIncLocal, A: 0}, // 0
		{Code: OpGetLocal, A: 0},
		{Code: OpJumpUnlessI, Arith: ArithGe, Imm: 3, A: 0},
		{Code: OpGetLocal, A: 0},
		{Code: OpReturn},
	}}
	v.Load(&Program{Protos: []*FuncProto{jumpy}})
	fpos = len(v.Stack)
	v.push(closureOf(v, jumpy))
	v.push(UndefValue())
	v.pushClosureFrame(v.Stack[fpos].Obj(), fpos, 0, true, false)
	v.Stack[fpos+2] = NumValue(0)
	v.SuspendWanted = true
	v.ResumableRun = true
	exit, _, _ = v.Run()
	if exit.Kind != ExitSuspend || v.Frames[0].PC != 0 {
		t.Fatalf("jump suspension = %+v at pc %d", exit, v.Frames[0].PC)
	}
	v.SuspendWanted = false
	v.ResumableRun = true
	exit, _, _ = v.Run()
	if exit.Kind != ExitReturn || exit.Value.Num != 3 {
		t.Fatalf("resumed loop = %+v", exit)
	}

	// Non-resumable runs (like nested calls) ignore suspend requests.
	v.SuspendWanted = true
	if got := mustOk(t, v, v.Call(closureOf(v, jumpy), UndefValue(), []Value{NumValue(0)})); got.Num != 3 {
		t.Fatal("nested runs must not suspend")
	}
	v.SuspendWanted = false
}

func TestEntryPause(t *testing.T) {
	v := NewDefault()
	proto := &FuncProto{Code: []Op{{Code: OpEntryPause}, {Code: OpInt, Imm: 5}, {Code: OpReturn}}}
	v.Load(&Program{Protos: []*FuncProto{proto}})
	// Without a resumable run the pause is ignored.
	if got := mustOk(t, v, v.Call(closureOf(v, proto), UndefValue(), nil)); got.Num != 5 {
		t.Fatal("OpEntryPause must be a no-op in nested runs")
	}
	v.ResumableRun = true
	if got := mustOk(t, v, v.Call(closureOf(v, proto), UndefValue(), nil)); got.Kind != KindUndef || !v.Suspended {
		t.Fatal("a resumable run must pause at entry")
	}
	v.Suspended = false
	exit, _, _ := v.Run()
	if exit.Value.Num != 5 {
		t.Fatalf("continuing after the pause = %+v", exit)
	}
}

func TestRoundtripCheckpoints(t *testing.T) {
	v := NewDefault()
	v.StartRoundtrip(5)
	if v.RoundtripEvery != 5 {
		t.Fatal("StartRoundtrip must record the interval")
	}
	proto := &FuncProto{Locals: 1, Code: []Op{
		{Code: OpIncLocal, A: 0},
		{Code: OpGetLocal, A: 0},
		{Code: OpJumpUnlessI, Arith: ArithGe, Imm: 1000, A: 0},
		{Code: OpGetLocal, A: 0},
		{Code: OpReturn},
	}}
	v.Load(&Program{Protos: []*FuncProto{proto}})
	fpos := len(v.Stack)
	v.push(closureOf(v, proto))
	v.push(UndefValue())
	v.pushClosureFrame(v.Stack[fpos].Obj(), fpos, 0, true, false)
	v.Stack[fpos+2] = NumValue(0)
	suspensions := 0
	for {
		v.ResumableRun = true
		exit, _, isErr := v.Run()
		if isErr {
			t.Fatal("unexpected error")
		}
		if exit.Kind == ExitReturn {
			if exit.Value.Num != 1000 {
				t.Fatalf("result = %v", exit.Value.Num)
			}
			break
		}
		suspensions++
		v.SuspendWanted = false
		v.Suspended = false
		if suspensions > 1000 {
			t.Fatal("too many suspensions")
		}
	}
	if suspensions < 10 {
		t.Fatalf("expected regular round trips, got %d", suspensions)
	}

	// A host suspend request is noted at the next checkpoint.
	v2 := NewDefault()
	v2.Host.SuspendReq = true
	v2.checkpoint()
	if !v2.SuspendWanted {
		t.Fatal("SuspendReq must request suspension at a checkpoint")
	}
}

func TestHandoverLaunchesQueuedCalls(t *testing.T) {
	launched := 0
	v := New(RunHost{OnLaunch: func(m *Vm) { launched++; m.Host.Queued = nil }}, Limits{}, NewStrings())
	v.StartHandoverFuel()
	if v.Host.Meter.Handover != HandoverFuel+1 {
		t.Fatal("StartHandoverFuel must refill handover fuel")
	}
	v.Host.Queued = []Id{1}
	// Spin for more than HandoverFuel back-edges.
	proto := &FuncProto{Locals: 1, Code: []Op{
		{Code: OpIncLocal, A: 0},
		{Code: OpGetLocal, A: 0},
		{Code: OpJumpUnlessI, Arith: ArithGe, Imm: int32(HandoverFuel) + 10, A: 0},
		{Code: OpReturn},
	}}
	v.Load(&Program{Protos: []*FuncProto{proto}})
	fpos := len(v.Stack)
	v.push(closureOf(v, proto))
	v.push(UndefValue())
	v.pushClosureFrame(v.Stack[fpos].Obj(), fpos, 0, true, false)
	v.Stack[fpos+2] = NumValue(0)
	v.Run()
	if launched != 1 {
		t.Fatalf("queued calls launched %d times", launched)
	}
	// A failed run never launches host calls.
	v.Host.Queued = []Id{1}
	v.OutOfMemory()
	v.launchQueued()
	if launched != 1 {
		t.Fatal("a fatal run must not launch")
	}
	limit := uint64(1)
	v3 := New(RunHost{OnLaunch: func(*Vm) { launched++ }}, Limits{MaxHeapBytes: &limit}, NewStrings())
	v3.ChargeHeap(10)
	v3.launchQueued()
	if launched != 1 || v3.Fatal == nil {
		t.Fatal("an over-limit heap must fail before launching")
	}
	v4 := NewDefault()
	v4.launchQueued() // no OnLaunch: harmless
	v4.handover()
}

func TestNativeFuelIsSpent(t *testing.T) {
	steps := uint64(120)
	v := New(RunHost{}, Limits{MaxSteps: &steps}, NewStrings())
	f := nativeFn(v, func(*Vm, Value, []Value, Id) Res { return Ok(UndefValue()) })

	// A native's call of a native spends nothing, as psychoscript's call.
	v.Call(f, UndefValue(), nil)
	if used := v.stepsUsed(); used != 0 {
		t.Fatalf("an uncounted native call must spend nothing, used %d", used)
	}

	// A counted call spends NativeFuel each time.
	v.CallCounted(f, UndefValue(), nil)
	v.CallCounted(f, UndefValue(), nil)
	v.CallCounted(f, UndefValue(), nil)
	if v.stepsUsed() < 150 {
		t.Fatalf("counted native calls must spend fuel, used %d", v.stepsUsed())
	}
}

func TestCompareStringsAndHelpers(t *testing.T) {
	if !compareStrings(OpLt, "a", "b") || compareStrings(OpGt, "a", "b") || !compareStrings(OpLe, "a", "a") || !compareStrings(OpGe, "b", "a") {
		t.Fatal("compareStrings wrong")
	}
	if nullishName(NullValue()) != "null" || nullishName(UndefValue()) != "undefined" {
		t.Fatal("nullishName wrong")
	}
	code := []Op{{Code: OpJump, A: 2}, {Code: OpNop}, {Code: OpYieldStar}}
	if delegateContinue(code, 0) != 2 || delegateContinue(code, 1) != 1 || delegateContinue(code, -1) != -1 {
		t.Fatal("delegateContinue wrong")
	}
	if delegateContinue([]Op{{Code: OpJump, A: 9}}, 0) != 0 {
		t.Fatal("delegateContinue must ignore out-of-range targets")
	}
	v := NewDefault()
	if v.coroutineResult(99).Kind != KindUndef {
		t.Fatal("unknown coroutines have no result")
	}
}

func TestSharedShapes(t *testing.T) {
	v := NewDefault()
	x, y, m := v.Atoms.Intern("x"), v.Atoms.Intern("y"), v.Atoms.Intern("m")
	build := func(keys ...Atom) Id {
		id := v.NewObject()
		for i, k := range keys {
			v.setProp(id, k, NumValue(float64(i+1)))
		}
		return id
	}
	shape := func(id Id) uint32 { return v.Heap.Get(id).Props.Shape }

	// Objects built with the same keys in the same order share a shape; a
	// different order does not.
	a, b, c := build(x, y), build(x, y), build(y, x)
	if shape(a) == 0 || shape(a) != shape(b) || shape(a) == shape(c) {
		t.Fatalf("shapes a=%x b=%x c=%x", shape(a), shape(b), shape(c))
	}
	// Removing and re-adding a key leaves the shared tree.
	v.deleteObjProp(b, y)
	v.setProp(b, y, NumValue(2))
	if shape(b) == shape(a) {
		t.Fatal("a rebuilt layout must not rejoin the shared shape")
	}
	// A layout change that bypasses the Vm clears the shape.
	v.Heap.Get(a).Props.PushNew(m, NumValue(0), PropDefault)
	if shape(a) != 0 {
		t.Fatal("PushNew must clear the shape")
	}

	// A prototype read from an instance with own fields hits by shape until
	// the instance shadows the key or changes prototype.
	proto := v.NewObject()
	v.setProp(proto, m, NumValue(7))
	inst := func() Id {
		id := build(x, y)
		v.Heap.Get(id).Proto = proto
		return id
	}
	p, q := inst(), inst()
	fp := &FuncProto{Params: 1, Locals: 1, ICSlots: make([]ICSlot, 1), Code: []Op{{Code: OpGetPropLocal, A: 0, B: u32(int(m)), C: 0}, {Code: OpReturn}}}
	v.Load(&Program{Protos: []*FuncProto{fp}})
	fn := closureOf(v, fp)
	read := func(id Id) float64 { return mustOk(t, v, v.Call(fn, UndefValue(), []Value{ObjValue(id)})).Num }
	if read(p) != 7 || !fp.ICSlots[0].Proto || fp.ICSlots[0].Shape != shape(p) {
		t.Fatalf("prototype read must fill a shape entry: %+v", fp.ICSlots[0])
	}
	if read(q) != 7 {
		t.Fatal("a same-shape instance must read the prototype")
	}
	v.setProp(q, m, NumValue(9))
	if read(q) != 9 {
		t.Fatal("an own key must shadow the cached prototype read")
	}
	other := v.NewObject()
	v.setProp(other, m, NumValue(3))
	v.Heap.Get(p).Proto = other
	if read(p) != 3 {
		t.Fatal("a new prototype must miss the cached holder")
	}
}

func TestSharedShapeLimits(t *testing.T) {
	v := NewDefault()
	before := max(len(v.Heap.shapes), 1)
	id := v.NewObject()
	for i := range maxSharedKeys + 2 {
		v.setProp(id, v.Atoms.Intern(strconv.Itoa(i+1000)), NumValue(0))
	}
	if s := v.Heap.Get(id).Props.Shape; s < uniqueShapes {
		t.Fatalf("an object past maxSharedKeys must take a unique shape, got %x", s)
	}
	if grew := len(v.Heap.shapes) - before; grew > maxSharedKeys {
		t.Fatalf("tree grew by %d nodes", grew)
	}
	arr := v.NewArray(nil)
	v.setProp(arr.Obj(), v.Atoms.Intern("tag"), NumValue(1))
	if s := v.Heap.Get(arr.Obj()).Props.Shape; s != 0 && s < uniqueShapes {
		t.Fatal("only ordinary objects share shapes")
	}
}

// TestPropSize pins Value at 16 bytes and Prop at 32, so a property list
// keeps two entries in each cache line and no entry straddles one.
func TestPropSize(t *testing.T) {
	if n := unsafe.Sizeof(Value{}); n != 16 {
		t.Fatalf("Value is %d bytes, want 16", n)
	}
	if n := unsafe.Sizeof(Prop{}); n != 32 {
		t.Fatalf("Prop is %d bytes, want 32", n)
	}
}

// TestNativeArgsAreIndependent cuts argument slices across several blocks
// and checks each keeps its values, has capacity equal to its length so an
// append copies, and that a long list gets its own slice.
func TestNativeArgsAreIndependent(t *testing.T) {
	v := NewDefault()
	var kept [][]Value
	for i := range 3 * argSlabLen {
		src := make([]Value, i%5)
		for j := range src {
			src[j] = NumValue(float64(i*10 + j))
		}
		args := v.nativeArgs(src)
		if len(args) != len(src) || cap(args) != len(src) {
			t.Fatalf("call %d: len %d cap %d, want %d", i, len(args), cap(args), len(src))
		}
		kept = append(kept, args)
	}
	for i, args := range kept {
		for j, a := range args {
			if a.Num != float64(i*10+j) {
				t.Fatalf("call %d arg %d reads %v after later calls", i, j, a.Num)
			}
		}
	}
	long := make([]Value, argSlabLen/4+1)
	if args := v.nativeArgs(long); &args[0] == &long[0] || len(args) != len(long) {
		t.Fatal("a long argument list must get its own copy")
	}
}
