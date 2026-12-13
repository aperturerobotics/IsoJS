package host

import (
	"math"
	"math/big"
	"strings"
	"testing"
)

// atomOps lists every instruction with an atom operand and the field holding it.
var atomOps = map[OpCode]string{
	OpGetLocalChk: "B", OpGetCellChk: "B", OpGetUpvalChk: "B", OpGetPropLocal: "B",
	OpThrowConst: "A", OpThrowRef: "A", OpGetProp: "A", OpSetProp: "A", OpDestructProp: "A",
	OpGetPropW: "A", OpGetMethod: "A", OpDelProp: "A", OpDefineField: "A", OpDefineAccessor: "A",
	OpDefineMethod: "A", OpGetSuper: "A", OpPutSuper: "A", OpDefineClassField: "A",
}

// rebaseBases names the base RebaseOp adds to each table-index instruction.
var rebaseBases = map[OpCode]string{
	OpClosure: "proto",
	OpConst:   "const", OpThrowType: "const", OpThrowUnsupported: "const", OpThrowSyntax: "const",
	OpThrowRange: "const", OpThrowReference: "const",
	OpGetGlobal: "global", OpTypeofGlobal: "global",
	OpTemplate: "template",
}

func TestConstants(t *testing.T) {
	// The numeric values are part of the bytecode format.
	got := []uint8{LocalOpAdd, LocalOpSub, LocalOpMul, LocalOpDiv, LocalOpGetElem, LocalOpAddI, LocalOpSubI,
		LocalOpSubImm, LocalOpMulI, LocalOpDivI}
	for i, v := range got {
		if int(v) != i {
			t.Errorf("LocalOp constant %d = %d", i, v)
		}
	}
	iters := []uint8{IterForOf, IterDestructure, IterDelegate, IterSpread, IterForAwait}
	for i, v := range iters {
		if int(v) != i {
			t.Errorf("Iter constant %d = %d", i, v)
		}
	}
	if ClassNone != 0 || ClassBase != 1 || ClassDerived != 2 {
		t.Errorf("class constants = %d %d %d", ClassNone, ClassBase, ClassDerived)
	}
	if ProgramSourceTag != 1 {
		t.Errorf("ProgramSourceTag = %d", ProgramSourceTag)
	}
}

func TestOpCodeTable(t *testing.T) {
	// Every instruction has a unique name and a well-formed operand list.
	if opCodeCount != 175 {
		t.Fatalf("opCodeCount = %d, want 175", opCodeCount)
	}
	seen := map[string]bool{}
	for c := OpCode(0); c < opCodeCount; c++ {
		name := c.String()
		if name == "" || seen[name] {
			t.Fatalf("opcode %d has empty or duplicate name %q", c, name)
		}
		seen[name] = true
		if !c.Valid() {
			t.Fatalf("%s not valid", name)
		}
		shape := c.Operands()
		if shape == "" {
			continue
		}
		regs := 0
		for _, kind := range strings.Split(shape, ",") {
			switch kind {
			case "u32", "atom":
				regs++
			case "i32", "u8", "bool", "arith":
			default:
				t.Fatalf("%s has unknown operand kind %q", name, kind)
			}
		}
		if regs > 3 {
			t.Fatalf("%s uses %d register operands", name, regs)
		}
		// Atom-carrying instructions are exactly those atomOperand knows.
		_, isAtom := atomOps[c]
		if strings.Contains(shape, "atom") != isAtom {
			t.Errorf("%s: atom operand mismatch (shape %q)", name, shape)
		}
	}
	if OpCode(opCodeCount).Valid() || !strings.HasPrefix(OpCode(250).String(), "OpCode(") || OpCode(250).Operands() != "" {
		t.Errorf("invalid opcode handling")
	}
	if OpNop != 0 || OpLocalStore != opCodeCount-1 {
		t.Errorf("opcode order changed: Nop=%d LocalStore=%d", OpNop, OpLocalStore)
	}
	checks := map[OpCode]string{
		OpGetProp: "atom,u32", OpGetPropLocal: "u32,atom", OpJumpUnlessI: "arith,i32,u32",
		OpDelegateCall: "u32,u8,u32", OpLocalStore: "u8,u32,u32", OpDefineAccessor: "atom,bool", OpInt: "i32",
		OpReturn: "",
	}
	for c, want := range checks {
		if got := c.Operands(); got != want {
			t.Errorf("%s.Operands() = %q, want %q", c, got, want)
		}
	}
}

func TestOpString(t *testing.T) {
	cases := []struct {
		op   Op
		want string
	}{
		{Op{Code: OpReturn}, "Return"},
		{Op{Code: OpInt, Imm: -3}, "Int(-3)"},
		{Op{Code: OpGetProp, A: 70, B: 2}, "GetProp(atom 70, 2)"},
		{Op{Code: OpJumpUnlessI, Arith: ArithLt, Imm: 10, A: 4}, "JumpUnlessI(Lt, 10, 4)"},
		{Op{Code: OpDelegateCall, A: 1, Byte: 2, B: 9}, "DelegateCall(1, 2, 9)"},
		{Op{Code: OpCtorReturn, Flag: true}, "CtorReturn(true)"},
	}
	for _, tc := range cases {
		if got := tc.op.String(); got != tc.want {
			t.Errorf("String() = %q, want %q", got, tc.want)
		}
	}
}

func TestArith(t *testing.T) {
	cases := []struct {
		code   OpCode
		arith  Arith
		name   string
		isComp bool
	}{
		{OpAdd, ArithAdd, "Add", false},
		{OpSub, ArithSub, "Sub", false},
		{OpMul, ArithMul, "Mul", false},
		{OpDiv, ArithDiv, "Div", false},
		{OpMod, ArithMod, "Mod", false},
		{OpLt, ArithLt, "Lt", true},
		{OpLe, ArithLe, "Le", true},
		{OpGt, ArithGt, "Gt", true},
		{OpGe, ArithGe, "Ge", true},
		{OpStrictEq, ArithStrictEq, "StrictEq", true},
		{OpStrictNe, ArithStrictNe, "StrictNe", true},
	}
	for _, tc := range cases {
		got, ok := ArithOf(Op{Code: tc.code})
		if !ok || got != tc.arith {
			t.Errorf("ArithOf(%s) = (%v, %v), want %v", tc.code, got, ok, tc.arith)
		}
		if got.IsComparison() != tc.isComp || got.String() != tc.name {
			t.Errorf("%s: IsComparison=%v String=%q", tc.name, got.IsComparison(), got.String())
		}
	}
	// Operators without a fused form map to nothing.
	for _, c := range []OpCode{OpNop, OpPow, OpEq, OpNe, OpBitAnd, OpShl, OpAddI} {
		if _, ok := ArithOf(Op{Code: c}); ok {
			t.Errorf("ArithOf(%s) unexpectedly succeeded", c)
		}
	}
	if Arith(99).String() != "Arith(99)" {
		t.Errorf("unknown Arith String = %q", Arith(99).String())
	}
}

func TestCallSite(t *testing.T) {
	program := NewCallSite(42, 0)
	if !program.IsProgram() || program.Source() != 0 || program.Offset() != 42 || program.Tag() != ProgramSourceTag {
		t.Errorf("program site = %+v", program)
	}
	module := NewCallSite(99, 2)
	if module.IsProgram() || module.Source() != 2 || module.Offset() != 99 || module.Tag() != 3 {
		t.Errorf("module site = %+v", module)
	}
	// A source index at the limit saturates instead of wrapping to tag 0.
	huge := NewCallSite(1, math.MaxUint32)
	if huge.IsProgram() || huge.Tag() != math.MaxUint32 || huge.Source() != math.MaxUint32-1 {
		t.Errorf("saturated site = %+v", huge)
	}
	if got := CallSiteFromTag(3, 7); got != module.withOffset(7) {
		t.Errorf("CallSiteFromTag(3, 7) = %+v", got)
	}
	if got := CallSiteFromTag(0, 5); !got.IsProgram() || got.Source() != 0 || got.Offset() != 5 {
		t.Errorf("CallSiteFromTag(0, 5) = %+v", got)
	}
	// The zero CallSite also reads as the main program.
	var zero CallSite
	if !zero.IsProgram() || zero.Source() != 0 || zero.Tag() != ProgramSourceTag {
		t.Errorf("zero site = %+v", zero)
	}
}

// withOffset returns c moved to offset, for comparisons in tests.
func (c CallSite) withOffset(offset uint32) CallSite { return CallSiteFromTag(c.Tag(), offset) }

func TestIC(t *testing.T) {
	ic := NewIC(3)
	if ic.Len() != 3 {
		t.Fatalf("Len = %d", ic.Len())
	}
	ic.Store(1, 55)
	if ic.Load(1) != 55 || ic.Load(0) != 0 {
		t.Fatalf("Load after Store = %d, %d", ic.Load(1), ic.Load(0))
	}
	cloned := ic.Clone()
	if cloned.Len() != 3 || cloned.Load(1) != 0 {
		t.Fatalf("Clone should be a fresh zeroed cache")
	}
	cloned.Store(2, 9)
	if ic.Load(2) != 0 {
		t.Fatalf("Clone shares storage with the original")
	}
	if NewIC(0).Len() != 0 || (IC{}).Clone().Len() != 0 {
		t.Fatalf("empty IC")
	}
}

func TestEmptyProtoMeta(t *testing.T) {
	a, b := EmptyProtoMeta(), EmptyProtoMeta()
	if a == nil || a != b {
		t.Fatalf("EmptyProtoMeta should return one shared instance")
	}
	if len(a.Pos) != 0 || len(a.Callees) != 0 || len(a.Sites) != 0 || a.Text != nil || a.ICLen != 0 {
		t.Fatalf("EmptyProtoMeta not empty: %+v", a)
	}
}

func TestFuncProtoLookups(t *testing.T) {
	proto := &FuncProto{
		Name:      Atom(70),
		SourceTag: 3,
		Code: []Op{
			{Code: OpGetProp, A: 71, B: 0},
			{Code: OpGetLocalChk, A: 1, B: 72},
			{Code: OpNop},
			{Code: OpGetPropLocal, A: 5, B: 73},
			{Code: OpDefineAccessor, A: 74, Flag: true},
			{Code: OpConst, A: 75},
		},
		Meta: &ProtoMeta{
			Callees: []CalleeEntry{{PC: 0, Name: "foo"}, {PC: 2, Name: "obj.bar"}, {PC: 9, Name: "late"}},
			Sites:   []MemberSite{{PC: 1, Offsets: [2]uint32{12, 16}}, {PC: 4, Offsets: [2]uint32{30, 34}}},
		},
	}
	if proto.Source() != 2 {
		t.Errorf("Source = %d, want 2", proto.Source())
	}
	want := []Atom{70, 71, 72, 73, 74}
	got := proto.Atoms()
	if len(got) != len(want) {
		t.Fatalf("Atoms = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Atoms = %v, want %v", got, want)
		}
	}

	for at, name := range map[int]string{0: "foo", 2: "obj.bar", 9: "late"} {
		if got, ok := proto.Callee(at); !ok || got != name {
			t.Errorf("Callee(%d) = (%q, %v), want %q", at, got, ok, name)
		}
	}
	for _, at := range []int{-1, 1, 3, 10} {
		if _, ok := proto.Callee(at); ok {
			t.Errorf("Callee(%d) unexpectedly matched", at)
		}
	}

	siteCases := []struct {
		at   int
		site Site
		want uint32
		ok   bool
	}{
		{1, SiteObject, 12, true},
		{1, SiteKey, 16, true},
		{1, SiteInstruction, 0, false},
		{4, SiteObject, 30, true},
		{4, SiteKey, 34, true},
		{2, SiteObject, 0, false},
		{-1, SiteKey, 0, false},
	}
	for _, tc := range siteCases {
		if got, ok := proto.Site(tc.at, tc.site); ok != tc.ok || got != tc.want {
			t.Errorf("Site(%d, %d) = (%d, %v), want (%d, %v)", tc.at, tc.site, got, ok, tc.want, tc.ok)
		}
	}

	// Without metadata, lookups find nothing and the main program is the source.
	bare := &FuncProto{}
	if _, ok := bare.Callee(0); ok {
		t.Errorf("bare Callee matched")
	}
	if _, ok := bare.Site(0, SiteKey); ok {
		t.Errorf("bare Site matched")
	}
	if bare.Source() != 0 || len(bare.Atoms()) != 1 || bare.Atoms()[0] != NoAtom {
		t.Errorf("bare proto: source %d atoms %v", bare.Source(), bare.Atoms())
	}
}

func TestRebaseOpTables(t *testing.T) {
	const proto, cnst, global, template = 10, 20, 30, 40
	bases := map[string]uint32{"proto": proto, "const": cnst, "global": global, "template": template}
	remap := func(a Atom) Atom { return a + 1000 }
	for c := OpCode(0); c < opCodeCount; c++ {
		op := Op{Code: c, A: 5, B: 6, C: 7, Imm: -1, Byte: 3, Flag: true, Arith: ArithGe}
		before := op
		if !RebaseOp(&op, proto, cnst, global, template, remap) {
			t.Fatalf("RebaseOp(%s) failed", c)
		}
		want := before
		if base, ok := rebaseBases[c]; ok {
			want.A += bases[base]
		}
		switch atomOps[c] {
		case "A":
			want.A += 1000
		case "B":
			want.B += 1000
		}
		if op != want {
			t.Errorf("RebaseOp(%s) = %+v, want %+v", c, op, want)
		}
	}
}

func TestRebaseOpOverflow(t *testing.T) {
	identity := func(a Atom) Atom { return a }
	cases := []struct {
		op                                Op
		proto, constant, global, template uint32
	}{
		{Op{Code: OpClosure, A: math.MaxUint32}, 1, 0, 0, 0},
		{Op{Code: OpConst, A: math.MaxUint32 - 1}, 0, 2, 0, 0},
		{Op{Code: OpThrowReference, A: 1}, 0, math.MaxUint32, 0, 0},
		{Op{Code: OpTypeofGlobal, A: math.MaxUint32}, 0, 0, 1, 0},
		{Op{Code: OpTemplate, A: 2}, 0, 0, 0, math.MaxUint32 - 1},
	}
	for _, tc := range cases {
		op := tc.op
		if RebaseOp(&op, tc.proto, tc.constant, tc.global, tc.template, identity) {
			t.Errorf("RebaseOp(%s) should overflow", tc.op.Code)
		}
		if op != tc.op {
			t.Errorf("RebaseOp(%s) changed the op on failure: %+v", tc.op.Code, op)
		}
	}
	// Exactly reaching the maximum is fine.
	op := Op{Code: OpClosure, A: math.MaxUint32 - 1}
	if !RebaseOp(&op, 1, 0, 0, 0, identity) || op.A != math.MaxUint32 {
		t.Errorf("RebaseOp to MaxUint32 = %+v", op)
	}
	// An unknown instruction is rejected.
	bad := Op{Code: opCodeCount}
	if RebaseOp(&bad, 0, 0, 0, 0, identity) {
		t.Errorf("RebaseOp accepted an unknown instruction")
	}
}

func TestAssignICSlots(t *testing.T) {
	code := []Op{
		{Code: OpGetProp, A: 70, B: 99},
		{Code: OpNop},
		{Code: OpGetPropLocal, A: 7 | 0xabcd<<16, B: 71},
		{Code: OpSetProp, A: 72},
		{Code: OpGetMethod, A: 73},
		{Code: OpGetElem},
	}
	if n := AssignICSlots(code); n != 4 {
		t.Fatalf("AssignICSlots = %d, want 4", n)
	}
	if code[0].B != 0 || code[2].A&0xffff != 7 || code[2].A>>16 != 1 || code[2].B != 71 || code[3].B != 2 ||
		code[4].B != 3 {
		t.Fatalf("unexpected slots: %+v", code)
	}
	if code[0].A != 70 || code[3].A != 72 || code[4].A != 73 {
		t.Fatalf("atoms were disturbed: %+v", code)
	}
	if n := AssignICSlots(nil); n != 0 {
		t.Fatalf("AssignICSlots(nil) = %d", n)
	}
	if n := AssignICSlots([]Op{{Code: OpAdd}, {Code: OpReturn}}); n != 0 {
		t.Fatalf("AssignICSlots without property ops = %d", n)
	}
}

func TestAssignICSlotsSaturatesPackedSlot(t *testing.T) {
	// Slots 0..65,535 fit; later GetPropLocal sites share the last packed slot and stop counting.
	code := make([]Op, math.MaxUint16+3)
	for i := range code {
		code[i] = Op{Code: OpGetPropLocal, A: 3}
	}
	n := AssignICSlots(code)
	if n != math.MaxUint16+1 {
		t.Fatalf("AssignICSlots = %d, want %d", n, math.MaxUint16+1)
	}
	last := code[len(code)-1]
	if last.A>>16 != math.MaxUint16 || last.A&0xffff != 3 {
		t.Fatalf("last packed op = %#x", last.A)
	}
	if code[math.MaxUint16-1].A>>16 != math.MaxUint16-1 {
		t.Fatalf("slot before saturation = %d", code[math.MaxUint16-1].A>>16)
	}
	// A later unpacked property op still gets the next dense slot.
	code = append(code, Op{Code: OpGetProp})
	if n := AssignICSlots(code); n != math.MaxUint16+2 || code[len(code)-1].B != math.MaxUint16+1 {
		t.Fatalf("after saturation: n = %d, slot = %d", n, code[len(code)-1].B)
	}
}

func TestProgramTypes(t *testing.T) {
	// The program containers hold what the compiler produces.
	cooked := StrValue(1)
	prog := Program{
		Protos:           []*FuncProto{{Name: NoAtom, IsProgram: true, Meta: EmptyProtoMeta()}},
		Consts:           []Value{NumValue(1), UndefValue()},
		BigInts:          []BigIntConst{{Index: 1, Value: big.NewInt(42)}},
		Globals:          []Atom{70},
		Templates:        []TemplateSite{{Cooked: []*Value{&cooked, nil}, Raw: []Value{StrValue(1), StrValue(2)}}},
		NamesConstructor: true,
	}
	if !prog.Protos[0].IsProgram || prog.BigInts[0].Value.Int64() != 42 || prog.Templates[0].Cooked[1] != nil {
		t.Fatalf("unexpected program: %+v", prog)
	}
	src := ModuleSource{Name: "mod.ts", Code: "export {}", TypeScript: true, LineOffset: 2}
	if src.Name != "mod.ts" || !src.TypeScript || src.LineOffset != 2 {
		t.Fatalf("unexpected module source: %+v", src)
	}
	capture := Capture{Kind: CaptureUpval, Index: 4}
	if capture.Kind == CaptureCell || capture.Index != 4 {
		t.Fatalf("unexpected capture: %+v", capture)
	}
	span := TextSpan{Start: 3, End: 9}
	if span.End-span.Start != 6 {
		t.Fatalf("unexpected span: %+v", span)
	}
}
