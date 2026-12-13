package bytecode

import (
	"encoding/binary"
	"math"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"testing"

	psstrings "github.com/aperturerobotics/isojs/strings"
	"github.com/aperturerobotics/isojs/value"
)

// ---------- fixtures ----------

// baseCounts returns the base image string and atom counts.
func baseCounts() (bufs, atoms int) { return psstrings.BaseImage().Counts() }

// testAtoms builds a delta table with strings "hello", "wörld", "x" and atoms
// for the first two; it returns the table and the first delta string/atom ids.
func testAtoms() (*psstrings.ModuleStrings, uint32, psstrings.Atom) {
	bufs, atoms := baseCounts()
	text := "hello" + "wörld" + "x"
	ends := []uint32{5, 5 + uint32(len("wörld")), uint32(len(text))}
	atomStr := []psstrings.StrID{psstrings.StrID(bufs), psstrings.StrID(bufs + 1)}
	return psstrings.ModuleStringsFromDelta(text, ends, atomStr), uint32(bufs), psstrings.Atom(atoms)
}

// newProto builds a prototype with positions and inline cache slots filled in.
func newProto(nlocals uint32, code ...Op) *FuncProto {
	pos := make([]uint32, len(code))
	for i := range pos {
		pos[i] = uint32(i * 3)
	}
	meta := &ProtoMeta{Pos: pos}
	meta.ICLen = AssignICSlots(code)
	return &FuncProto{
		IC:      NewIC(int(meta.ICLen)),
		Code:    code,
		Meta:    meta,
		NLocals: nlocals,
	}
}

// newEntry builds a module entry prototype.
func newEntry(nlocals uint32, code ...Op) *FuncProto {
	p := newProto(nlocals, code...)
	p.IsModuleEntry = true
	return p
}

// minimalModule returns a valid module whose entry just returns.
func minimalModule() *CompiledModule {
	atoms, _, _ := testAtoms()
	return &CompiledModule{
		Program: Program{Protos: []*FuncProto{newEntry(0, Op{Kind: OpReturn})}},
		Atoms:   atoms,
		Source:  ModuleSource{Name: "mod.js", Code: "export {}"},
	}
}

// mustEncode encodes mod or fails the test.
func mustEncode(t *testing.T, mod *CompiledModule) []byte {
	t.Helper()
	data, err := EncodeModule(mod)
	if err != nil {
		t.Fatalf("EncodeModule: %v", err)
	}
	return data
}

// mustDecode decodes data or fails the test.
func mustDecode(t *testing.T, data []byte) *CompiledModule {
	t.Helper()
	mod, derr := DecodeModule(data)
	if derr != nil {
		t.Fatalf("DecodeModule: %v", derr)
	}
	return mod
}

// expectDecodeError asserts that decoding data fails with a message containing want.
func expectDecodeError(t *testing.T, data []byte, want string) {
	t.Helper()
	mod, derr := DecodeModule(data)
	if derr == nil {
		t.Fatalf("expected decode error containing %q, got module %+v", want, mod)
	}
	if !strings.Contains(derr.Message(), want) {
		t.Fatalf("expected decode error containing %q, got %q", want, derr.Message())
	}
	if derr.Error() != derr.Message() {
		t.Fatalf("Error() %q differs from Message() %q", derr.Error(), derr.Message())
	}
}

// seal wraps payload in a valid header for this build.
func seal(payload []byte) []byte {
	out := make([]byte, headerLen, headerLen+len(payload))
	copy(out, moduleMagic[:])
	binary.LittleEndian.PutUint32(out[offVersion:], FormatVersion)
	binary.LittleEndian.PutUint64(out[offFingerprint:], formatFingerprint())
	binary.LittleEndian.PutUint32(out[offPayloadLen:], uint32(len(payload)))
	binary.LittleEndian.PutUint64(out[offChecksum:], payloadChecksum(payload))
	return append(out, payload...)
}

// rawSpec customizes sections of a hand-assembled single-prototype module.
// Nil hooks write a minimal valid section.
type rawSpec struct {
	source    func(e *encoder)
	strings   func(e *encoder)
	consts    func(e *encoder)
	bigints   func(e *encoder)
	templates func(e *encoder)
	textSpan  func(e *encoder)
	captures  func(e *encoder)
	code      func(e *encoder)
	tail      func(e *encoder)
}

// rawModule assembles and seals a module byte-by-byte so wire-level corruption
// can be placed precisely.
func rawModule(s rawSpec) []byte {
	e := &encoder{}
	section := func(hook func(*encoder), fallback func(*encoder)) {
		if hook != nil {
			hook(e)
		} else {
			fallback(e)
		}
	}
	empty := func(e *encoder) { e.varU32(0) }
	section(s.source, func(e *encoder) {
		_ = e.str("raw.js")
		_ = e.str("let x")
		e.u8(0)
	})
	section(s.strings, func(e *encoder) {
		_ = e.str("")
		e.varU32(0)
		e.varU32(0)
	})
	e.boolean(false)
	section(s.consts, empty)
	section(s.bigints, empty)
	e.varU32(0) // globals
	section(s.templates, empty)
	e.varU32(1) // one prototype
	e.varU32(uint32(psstrings.SymIterator))
	e.varU32(0) // nparams
	e.varU32(0) // length
	e.varU32(2) // nlocals
	e.u8(protoModuleEntry)
	e.u8(ClassNone)
	section(s.textSpan, func(e *encoder) { e.u8(tagAbsent) })
	section(s.captures, empty)
	section(s.code, func(e *encoder) {
		e.varU32(1)
		_ = e.op(Op{Kind: OpReturn})
		e.varI32(0)
	})
	e.varU32(0) // callees
	e.varU32(0) // sites
	if s.tail != nil {
		s.tail(e)
	}
	return seal(e.out)
}

// codeOf returns a code hook writing ops followed by zero position deltas.
func codeOf(ops ...Op) func(e *encoder) {
	return func(e *encoder) {
		e.varU32(uint32(len(ops)))
		for _, op := range ops {
			_ = e.op(op)
		}
		for range ops {
			e.varI32(0)
		}
	}
}

// codeBytes returns a code hook writing one instruction from raw bytes then Return.
func codeBytes(raw ...byte) func(e *encoder) {
	return func(e *encoder) {
		e.varU32(2)
		e.out = append(e.out, raw...)
		_ = e.op(Op{Kind: OpReturn})
		e.varI32(0)
		e.varI32(0)
	}
}

// assertModulesEqual compares modules, treating floats bitwise and BigInts by value.
func assertModulesEqual(t *testing.T, want, got *CompiledModule) {
	t.Helper()
	if want.Source != got.Source {
		t.Fatalf("source mismatch: want %+v got %+v", want.Source, got.Source)
	}
	if want.Atoms.DeltaText() != got.Atoms.DeltaText() ||
		!slices.Equal(want.Atoms.DeltaEnds(), got.Atoms.DeltaEnds()) ||
		!slices.Equal(want.Atoms.DeltaAtomStr(), got.Atoms.DeltaAtomStr()) {
		t.Fatalf("string table mismatch")
	}
	wp, gp := want.Program, got.Program
	if wp.NamesConstructor != gp.NamesConstructor {
		t.Fatalf("NamesConstructor mismatch")
	}
	if len(wp.Consts) != len(gp.Consts) {
		t.Fatalf("const count mismatch: %d vs %d", len(wp.Consts), len(gp.Consts))
	}
	for i := range wp.Consts {
		w, g := wp.Consts[i], gp.Consts[i]
		if w.Kind != g.Kind || w.Bool != g.Bool || w.Str != g.Str ||
			math.Float64bits(w.Num) != math.Float64bits(g.Num) {
			t.Fatalf("const %d mismatch: %+v vs %+v", i, w, g)
		}
	}
	if len(wp.BigInts) != len(gp.BigInts) {
		t.Fatalf("BigInt count mismatch")
	}
	for i := range wp.BigInts {
		if wp.BigInts[i].Index != gp.BigInts[i].Index || wp.BigInts[i].Value.Cmp(gp.BigInts[i].Value) != 0 {
			t.Fatalf("BigInt %d mismatch", i)
		}
	}
	if !slices.Equal(wp.Globals, gp.Globals) {
		t.Fatalf("globals mismatch: %v vs %v", wp.Globals, gp.Globals)
	}
	if len(wp.Templates) != len(gp.Templates) {
		t.Fatalf("template count mismatch")
	}
	for i := range wp.Templates {
		w, g := wp.Templates[i], gp.Templates[i]
		if !slices.Equal(w.Cooked, g.Cooked) || !slices.Equal(w.Raw, g.Raw) {
			t.Fatalf("template %d mismatch: %+v vs %+v", i, wp.Templates[i], gp.Templates[i])
		}
	}
	if len(wp.Protos) != len(gp.Protos) {
		t.Fatalf("proto count mismatch")
	}
	for i := range wp.Protos {
		assertProtosEqual(t, i, wp.Protos[i], gp.Protos[i])
	}
}

// assertProtosEqual compares prototypes, normalizing empty and nil metadata slices.
func assertProtosEqual(t *testing.T, idx int, want, got *FuncProto) {
	t.Helper()
	w, g := *want, *got
	wm, gm := *want.Meta, *got.Meta
	w.Meta, g.Meta = nil, nil
	if !reflect.DeepEqual(w, g) {
		t.Fatalf("proto %d mismatch:\nwant %+v\n got %+v", idx, w, g)
	}
	if !slices.Equal(wm.Captures, gm.Captures) || !slices.Equal(wm.Callees, gm.Callees) ||
		!slices.Equal(wm.Sites, gm.Sites) {
		t.Fatalf("proto %d captures/callees/sites mismatch", idx)
	}
	if !slices.Equal(wm.Pos, gm.Pos) || !reflect.DeepEqual(wm.Text, gm.Text) || wm.ICLen != gm.ICLen {
		t.Fatalf("proto %d positions/text/IC mismatch", idx)
	}
}

// ---------- round trips ----------

// fullModule builds a module exercising every section and metadata kind.
func fullModule() *CompiledModule {
	atoms, str0, atom0 := testAtoms()
	minBig := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), MaxBigIntBits))
	maxBig := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), MaxBigIntBits), big.NewInt(1))
	huge, _ := new(big.Int).SetString("-123456789012345678901234567890123456789", 10)

	entry := newEntry(2,
		Op{Kind: OpNewCell, A: 0},
		Op{Kind: OpClosure, A: 1},
		Op{Kind: OpSetLocal, A: 1},
		Op{Kind: OpGetProp, A: uint32(atom0)},
		Op{Kind: OpGetMethod, A: uint32(atom0 + 1)},
		Op{Kind: OpSetProp, A: uint32(atom0)},
		Op{Kind: OpReturn},
	)
	entry.Meta.Text = &SourceRange{Start: 0, End: 6}
	entry.Meta.Callees = []CalleeInfo{{PC: 1, Name: "fn"}, {PC: 4, Name: "obj.mëthod"}}
	entry.Meta.Sites = []MemberSite{{PC: 3, Object: 10, Key: 14}, {PC: 5, Object: 20, Key: 24}}
	entry.Meta.Pos = []uint32{40, 2, math.MaxUint32, 0, 7, 7, 1 << 30}

	child := newProto(3, Op{Kind: OpGetUpval, A: 0}, Op{Kind: OpThrow})
	child.Name = atom0 + 1
	child.NParams, child.Length = 2, 2
	child.IsAsync, child.IsGenerator, child.IsArrow = true, true, true
	child.Home, child.NeedsExtra, child.Implicit = true, true, true
	child.Class = ClassDerived
	child.Meta.Captures = []Capture{{Kind: CaptureCell, Slot: 0}}
	child.Meta.Text = &SourceRange{Start: 14, End: 17}

	return &CompiledModule{
		Program: Program{
			Protos: []*FuncProto{entry, child},
			Consts: []value.Value{
				value.Undef(), value.Null(), value.BoolVal(false), value.BoolVal(true),
				value.NumVal(1.5), value.NumVal(math.Copysign(0, -1)), value.NumVal(math.NaN()),
				value.NumVal(math.Inf(-1)), value.StrVal(str0), value.StrVal(1),
				value.Undef(), value.Undef(), value.Undef(), value.Undef(), value.Undef(),
			},
			BigInts: []BigIntConst{
				{Index: 0, Value: new(big.Int)},
				{Index: 10, Value: big.NewInt(42)},
				{Index: 11, Value: huge},
				{Index: 12, Value: minBig},
				{Index: 14, Value: maxBig},
			},
			Globals: []psstrings.Atom{atom0, psstrings.SymIterator, atom0 + 1},
			Templates: []TemplateSite{
				{Cooked: []value.Value{value.StrVal(str0), value.Undef()}, Raw: []value.Value{value.StrVal(str0), value.StrVal(str0 + 2)}},
				{},
			},
			NamesConstructor: true,
		},
		Atoms:  atoms,
		Source: ModuleSource{Name: "dir/mod.ts", Code: "const é = 1; f()", TypeScript: true, LineOffset: 3},
	}
}

func TestRoundTripFullModule(t *testing.T) {
	mod := fullModule()
	data := mustEncode(t, mod)
	if string(data[:magicLen]) != "PSBC" {
		t.Fatalf("missing magic header")
	}
	got := mustDecode(t, data)
	assertModulesEqual(t, mod, got)

	// Decoding is canonical: re-encoding reproduces identical bytes.
	again := mustEncode(t, got)
	if string(again) != string(data) {
		t.Fatalf("re-encoded bytes differ")
	}

	// IC slots are reassigned and sized on decode.
	entry := got.Program.Protos[0]
	if entry.Meta.ICLen != 3 || len(entry.IC.Slots) != 3 || entry.Code[5].B != 2 {
		t.Fatalf("unexpected IC assignment: len=%d slots=%d B=%d", entry.Meta.ICLen, len(entry.IC.Slots), entry.Code[5].B)
	}
	if entry.SourceTag != ProgramSourceTag {
		t.Fatalf("unexpected source tag %d", entry.SourceTag)
	}
}

func TestRoundTripMinimalAndWrappers(t *testing.T) {
	mod := minimalModule()
	mod.Atoms = psstrings.ModuleStringsFromDelta("", nil, nil)
	data, err := mod.ToBytes()
	if err != nil {
		t.Fatalf("ToBytes: %v", err)
	}
	got, derr := CompiledModuleFromBytes(data)
	if derr != nil {
		t.Fatalf("CompiledModuleFromBytes: %v", derr)
	}
	assertModulesEqual(t, mod, got)
	if got.Source.TypeScript || got.Source.LineOffset != 0 {
		t.Fatalf("unexpected source flags: %+v", got.Source)
	}
}

// validOps gives each operand-carrying opcode operands that pass validation
// inside allOpcodesModule's prototype 1.
func validOps(atom uint32) map[OpKind]Op {
	pair := func(lo, hi uint32) uint32 { return lo | hi<<halfShift }
	return map[OpKind]Op{
		OpInt:                  {Imm: -7},
		OpConst:                {A: 0},
		OpGetLocal:             {A: 1},
		OpGetLocal2:            {A: 1, B: 2},
		OpGetLocalChk:          {A: 1, B: atom},
		OpSetLocal:             {A: 1},
		OpNewCell:              {A: 7},
		OpGetCell:              {A: 7},
		OpGetCellChk:           {A: 7, B: atom},
		OpSetCell:              {A: 7},
		OpGetUpval:             {A: 0},
		OpGetUpvalChk:          {A: 0, B: atom},
		OpSetUpval:             {A: 0},
		OpGetGlobal:            {A: 0},
		OpTypeofGlobal:         {A: 0},
		OpAddI:                 {Imm: 3},
		OpSubI:                 {Imm: -3},
		OpMulI:                 {Imm: math.MaxInt32},
		OpDivI:                 {Imm: math.MinInt32},
		OpArithI:               {Tag: uint8(ArithLt), Imm: -1},
		OpAddLocal:             {A: 1},
		OpAddLocalI:            {A: 1, Imm: 2},
		OpSubLocalI:            {A: 1, Imm: -2},
		OpIncLocal:             {A: 1},
		OpDecLocal:             {A: 1},
		OpArithLocalL:          {Tag: uint8(ArithMul), A: 2},
		OpArithLocalR:          {Tag: uint8(ArithDiv), A: 2},
		OpArithLocals:          {Tag: uint8(ArithLe), A: 1, B: 2},
		OpLocalStore:           {Tag: LocalOpGetElem, A: pair(1, 2), B: pair(3, 5)},
		OpMulAddLocals:         {Tag: 1, A: 2, B: 3},
		OpMulSubLocals:         {Tag: 1, A: 2, B: 3},
		OpAddMulLocals:         {Tag: 1, A: 2, B: 3},
		OpSubMulLocals:         {Tag: 1, A: 2, B: 3},
		OpDot2Locals:           {A: pair(1, 2), B: pair(3, 0)},
		OpGetElemLocalOff:      {Imm: -1, A: 1, B: 2},
		OpPrepElemLocalOff:     {Imm: 1, A: 1, B: 2},
		OpSetElemLocalOff:      {Imm: 2, A: 1, B: 2},
		OpForLoopLt:            {A: pair(1, 2), B: 0},
		OpForLoopLe:            {A: pair(1, 3), B: 1},
		OpJump:                 {A: 2},
		OpJumpIfFalse:          {A: 0},
		OpJumpIfTrue:           {A: 0},
		OpJumpUnless:           {Tag: uint8(ArithLt), A: 0},
		OpJumpUnlessI:          {Tag: uint8(ArithLe), Imm: 5, A: 0},
		OpJumpIfFalseLtLocal:   {A: 0, B: pair(1, 2)},
		OpJumpIfFalseLeLocal:   {A: 0, B: pair(2, 1)},
		OpJumpIfFalseKeep:      {A: 0},
		OpJumpIfTrueKeep:       {A: 0},
		OpJumpIfNotNullishKeep: {A: 0},
		OpJumpIfNotUndef:       {A: 0},
		OpOptChain:             {A: 0},
		OpOptCall:              {A: 0},
		OpPushCatch:            {A: 0},
		OpPushFinally:          {A: 0},
		OpThrowConst:           {A: atom},
		OpThrowRange:           {A: 0},
		OpThrowReference:       {A: 0},
		OpThrowSyntax:          {A: 0},
		OpThrowType:            {A: 0},
		OpThrowUnsupported:     {A: 0},
		OpNewObject:            {A: 3},
		OpNewArray:             {A: 2},
		OpObjRest:              {A: 1},
		OpGetProp:              {A: atom},
		OpGetPropLocal:         {A: 1, B: atom},
		OpGetPropW:             {A: atom},
		OpSetProp:              {A: atom},
		OpDelProp:              {A: atom},
		OpDefineField:          {A: atom},
		OpDefineAccessor:       {Flag: true, A: atom},
		OpDefineAccessorElem:   {Flag: true},
		OpDefineMethod:         {Tag: 0b1010, A: atom},
		OpDefineClassField:     {Flag: true, A: atom},
		OpDestructProp:         {A: atom},
		OpNameByKey:            {Tag: maxNameByKeyMode},
		OpConcat:               {A: 3},
		OpTemplate:             {A: 0},
		OpClosure:              {A: 2},
		OpCall:                 {A: 2},
		OpNew:                  {A: 1},
		OpGetMethod:            {A: atom},
		OpCtorReturn:           {Flag: true},
		OpRest:                 {A: 1},
		OpClass:                {Flag: true},
		OpSetHome:              {A: 1},
		OpGetSuper:             {Tag: getSuperFlags, A: atom},
		OpPutSuper:             {Tag: putSuperFlags, A: atom},
		OpSuperCall:            {A: 2, B: 3},
		OpForIn:                {A: 4},
		OpGetIter:              {Tag: IterForOf, A: 4},
		OpGetAsyncIter:         {Tag: IterForAwait, A: 4},
		OpIterNext:             {A: 4, B: 0},
		OpIterStep:             {A: 4},
		OpIterRest:             {A: 4},
		OpIterClose:            {A: 4},
		OpIterCloseQuiet:       {A: 4},
		OpYield:                {A: 0},
		OpYieldDrop:            {A: 1},
		OpYieldStar:            {A: 2},
		OpDelegateCall:         {Tag: DelegateAsync | DelegateNoArg | ReqThrow, A: 4, B: 0},
		OpDelegateResult:       {Tag: ReqReturn, A: 0},
		OpAsyncClose:           {A: 4, B: 0},
	}
}

// allOpcodesModule returns a module whose prototype 1 contains every opcode.
func allOpcodesModule(t *testing.T) *CompiledModule {
	t.Helper()
	atoms, _, atom0 := testAtoms()
	ops := validOps(uint32(atom0))
	code := make([]Op, 0, len(opSpecs)+1)
	for _, spec := range opSpecs {
		op, ok := ops[spec.kind]
		if !ok && spec.fields != shapeUnit {
			t.Fatalf("no operand fixture for %s", spec.name)
		}
		op.Kind = spec.kind
		code = append(code, op)
	}
	code = append(code, Op{Kind: OpReturn})

	entry := newEntry(1, Op{Kind: OpNewCell, A: 0}, Op{Kind: OpClosure, A: 1}, Op{Kind: OpReturn})
	all := newProto(8, code...)
	all.Meta.Captures = []Capture{{Kind: CaptureCell, Slot: 0}}
	leaf := newProto(0, Op{Kind: OpUndef}, Op{Kind: OpReturn})
	leaf.Meta.Captures = []Capture{{Kind: CaptureCell, Slot: 7}, {Kind: CaptureUpval, Slot: 0}}
	return &CompiledModule{
		Program: Program{
			Protos:    []*FuncProto{entry, all, leaf},
			Consts:    []value.Value{value.NumVal(1)},
			Globals:   []psstrings.Atom{atom0},
			Templates: []TemplateSite{{Cooked: []value.Value{value.Undef()}, Raw: []value.Value{value.StrVal(0)}}},
		},
		Atoms:  atoms,
		Source: ModuleSource{Name: "all.js", Code: "all opcodes"},
	}
}

func TestRoundTripAllOpcodeShapes(t *testing.T) {
	mod := allOpcodesModule(t)
	got := mustDecode(t, mustEncode(t, mod))
	assertModulesEqual(t, mod, got)
	if n := len(got.Program.Protos[1].Code); n != len(opSpecs)+1 {
		t.Fatalf("decoded %d instructions, want %d", n, len(opSpecs)+1)
	}
}

func TestOpcodeTableCoversEveryKind(t *testing.T) {
	seen := map[OpKind]bool{}
	for i, spec := range opSpecs {
		if seen[spec.kind] {
			t.Fatalf("duplicate opcode %s", spec.name)
		}
		seen[spec.kind] = true
		got, tag, ok := specOf(spec.kind)
		if !ok || int(tag) != i || got.name != spec.name {
			t.Fatalf("specOf(%s) = %+v, %d, %v", spec.name, got, tag, ok)
		}
	}
	for k := range OpKind(opKindCount) {
		if !seen[k] {
			t.Fatalf("OpKind %d missing from opcode table", k)
		}
	}
	if _, _, ok := specOf(OpKind(opKindCount)); ok {
		t.Fatalf("specOf accepted an undefined OpKind")
	}
	if shapeUnit.String() != "unit" || (fArith|fImm|fA).String() != "arith,imm,a" {
		t.Fatalf("unexpected shape names")
	}
}

func TestFormatFingerprintStable(t *testing.T) {
	if formatFingerprint() == 0 || formatFingerprint() != formatFingerprint() {
		t.Fatalf("fingerprint must be non-zero and stable")
	}
	if len(arithNames) != arithCount || len(localOpSchema) != int(LocalOpGetElem)+1 {
		t.Fatalf("schema tables out of sync with bytecode constants")
	}
}

// ---------- varints and primitive readers ----------

func TestVarintRoundTrip(t *testing.T) {
	u32s := []uint32{0, 1, 0x7f, 0x80, 0x3fff, 0x4000, 1 << 21, 1 << 28, math.MaxUint32}
	i32s := []int32{0, 1, -1, 63, -64, 64, math.MaxInt32, math.MinInt32}
	e := &encoder{}
	for _, v := range u32s {
		e.varU32(v)
	}
	for _, v := range i32s {
		e.varI32(v)
	}
	r := &reader{data: e.out}
	for _, want := range u32s {
		if got, err := r.varU32(); err != nil || got != want {
			t.Fatalf("varU32: got %d, %v want %d", got, err, want)
		}
	}
	for _, want := range i32s {
		if got, err := r.varI32(); err != nil || got != want {
			t.Fatalf("varI32: got %d, %v want %d", got, err, want)
		}
	}
	if r.remaining() != 0 {
		t.Fatalf("leftover bytes")
	}
	small := &encoder{}
	small.varI32(-1)
	if len(small.out) != 1 || small.out[0] != 1 {
		t.Fatalf("zigzag(-1) = %v, want [1]", small.out)
	}
}

func TestReaderErrors(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		read func(r *reader) *DecodeError
		want string
	}{
		{"u32 overflow", []byte{0xff, 0xff, 0xff, 0xff, 0x10}, func(r *reader) *DecodeError { _, err := r.varU32(); return err }, "varint u32 overflow"},
		{"u32 continuation overflow", []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x00}, func(r *reader) *DecodeError { _, err := r.varU32(); return err }, "varint u32 overflow"},
		{"u32 truncated", []byte{0x80, 0x80}, func(r *reader) *DecodeError { _, err := r.varU32(); return err }, "unexpected end of input"},
		{"i32 truncated", []byte{}, func(r *reader) *DecodeError { _, err := r.varI32(); return err }, "unexpected end of input"},
		{"bad bool", []byte{2}, func(r *reader) *DecodeError { _, err := r.boolean(); return err }, "invalid boolean byte 2"},
		{"f64 truncated", []byte{1, 2, 3}, func(r *reader) *DecodeError { _, err := r.f64(); return err }, "unexpected end of input"},
		{"string truncated", []byte{5, 'a'}, func(r *reader) *DecodeError { _, err := r.str(); return err }, "unexpected end of input"},
		{"string bad utf8", []byte{2, 0xc3, 0x28}, func(r *reader) *DecodeError { _, err := r.str(); return err }, "invalid UTF-8"},
		{"count too large", []byte{3, 0, 0}, func(r *reader) *DecodeError { _, err := r.count(1); return err }, "item count exceeds remaining input"},
		{"count min bytes", []byte{2, 0, 0, 0}, func(r *reader) *DecodeError { _, err := r.count(2); return err }, "item count exceeds remaining input"},
		{"unknown op tag", []byte{uint8(len(opSpecs))}, func(r *reader) *DecodeError { _, err := r.op(); return err }, "unknown Op tag"},
		{"unknown arith", []byte{opWireTag[OpArithI], uint8(arithCount), 0}, func(r *reader) *DecodeError { _, err := r.op(); return err }, "unknown Arith tag"},
		{"bad op flag", []byte{opWireTag[OpClass], 7}, func(r *reader) *DecodeError { _, err := r.op(); return err }, "invalid boolean byte"},
		{"op truncated", []byte{opWireTag[OpGetLocal2], 1}, func(r *reader) *DecodeError { _, err := r.op(); return err }, "unexpected end of input"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.read(&reader{data: tc.data})
			if err == nil || !strings.Contains(err.Message(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
	if got, err := (&reader{data: []byte{2, 0, 0, 0}}).count(1); err != nil || got != 2 {
		t.Fatalf("count(1) = %d, %v", got, err)
	}
}

// ---------- header errors ----------

func TestDecodeHeaderErrors(t *testing.T) {
	valid := mustEncode(t, minimalModule())
	mutate := func(f func(b []byte) []byte) []byte {
		return f(append([]byte(nil), valid...))
	}
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"empty", nil, "unexpected end of input"},
		{"short magic", []byte("PS"), "unexpected end of input"},
		{"bad magic", mutate(func(b []byte) []byte { b[0] = 'X'; return b }), "bad magic header"},
		{"short header", valid[:headerLen-1], "unexpected end of input"},
		{"bad version", mutate(func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[offVersion:], FormatVersion+1)
			return b
		}), "Unsupported module bytecode format version"},
		{"bad fingerprint", mutate(func(b []byte) []byte { b[offFingerprint] ^= 1; return b }), "different build"},
		{"checksum mismatch", mutate(func(b []byte) []byte { b[len(b)-1] ^= 0x40; return b }), "payload checksum mismatch"},
		{"bad checksum field", mutate(func(b []byte) []byte { b[offChecksum] ^= 1; return b }), "payload checksum mismatch"},
		{"truncated payload", valid[:len(valid)-1], "unexpected end of input"},
		{"trailing bytes", append(append([]byte(nil), valid...), 0, 0), "2 trailing byte(s)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { expectDecodeError(t, tc.data, tc.want) })
	}
}

// ---------- wire-level payload errors ----------

func TestDecodePayloadErrors(t *testing.T) {
	// The unmodified hand-assembled module must decode, so each case isolates one fault.
	mustDecode(t, rawModule(rawSpec{}))

	bufs, atoms := baseCounts()
	cases := []struct {
		name string
		spec rawSpec
		want string
	}{
		{"source bad utf8", rawSpec{source: func(e *encoder) {
			e.varU32(1)
			e.u8(0xff)
		}}, "invalid UTF-8 string"},
		{"unknown source flags", rawSpec{source: func(e *encoder) {
			_ = e.str("m")
			_ = e.str("c")
			e.u8(0x04)
		}}, "unknown module source flags"},
		{"source line offset truncated", rawSpec{source: func(e *encoder) {
			_ = e.str("m")
			_ = e.str("c")
			e.u8(srcFlagLineOffset)
			e.u8(0x80)
		}}, ""},
		{"string slice off boundary", rawSpec{strings: func(e *encoder) {
			_ = e.str("é")
			e.varU32(2)
			e.varU32(1)
			e.varU32(1)
			e.varU32(0)
		}}, "string slice offset out of bounds"},
		{"string slice beyond text", rawSpec{strings: func(e *encoder) {
			_ = e.str("ab")
			e.varU32(1)
			e.varU32(3)
			e.varU32(0)
		}}, "string slice offset out of bounds"},
		{"string text not covered", rawSpec{strings: func(e *encoder) {
			_ = e.str("abc")
			e.varU32(1)
			e.varU32(2)
			e.varU32(0)
		}}, "trailing bytes in string text blob"},
		{"atom string out of bounds", rawSpec{strings: func(e *encoder) {
			_ = e.str("")
			e.varU32(0)
			e.varU32(1)
			e.varU32(uint32(bufs))
		}}, "atom string"},
		{"unknown const tag", rawSpec{consts: func(e *encoder) {
			e.varU32(1)
			e.u8(constStr + 1)
		}}, "unknown const tag"},
		{"const string out of bounds", rawSpec{consts: func(e *encoder) {
			e.varU32(1)
			e.u8(constStr)
			e.varU32(uint32(bufs))
		}}, "string index"},
		{"const number truncated", rawSpec{consts: func(e *encoder) {
			e.varU32(1)
			e.u8(constNum)
			e.u8(0)
		}}, ""},
		{"bigint index out of bounds", rawSpec{bigints: func(e *encoder) {
			e.varU32(1)
			e.varU32(0)
			e.u8(bigZero)
		}}, "BigInt const index 0 out of bounds"},
		{"bigint slot not empty", rawSpec{
			consts:  func(e *encoder) { e.varU32(1); e.u8(constNull) },
			bigints: func(e *encoder) { e.varU32(1); e.varU32(0); e.u8(bigZero) },
		}, "is not empty"},
		{"bigint out of order", rawSpec{
			consts: func(e *encoder) { e.varU32(2); e.u8(constUndef); e.u8(constUndef) },
			bigints: func(e *encoder) {
				e.varU32(2)
				e.varU32(1)
				e.u8(bigZero)
				e.varU32(1)
				e.u8(bigZero)
			},
		}, "duplicate or out-of-order BigInt"},
		{"bigint sign tag", rawSpec{
			consts:  func(e *encoder) { e.varU32(1); e.u8(constUndef) },
			bigints: func(e *encoder) { e.varU32(1); e.varU32(0); e.u8(bigNegative + 1) },
		}, "unknown BigInt sign tag"},
		{"bigint too many bytes", rawSpec{
			consts:  func(e *encoder) { e.varU32(1); e.u8(constUndef) },
			bigints: func(e *encoder) { e.varU32(1); e.varU32(0); e.u8(bigPositive); e.varU32(maxBigIntBytes + 1) },
		}, "BigInt constant exceeds maximum size"},
		{"bigint too many bits", rawSpec{
			consts: func(e *encoder) { e.varU32(1); e.u8(constUndef) },
			bigints: func(e *encoder) {
				e.varU32(1)
				e.varU32(0)
				e.u8(bigPositive)
				mag := make([]byte, maxBigIntBytes)
				mag[len(mag)-1] = 0xff
				_ = e.length(len(mag))
				e.out = append(e.out, mag...)
			},
		}, "BigInt constant exceeds maximum size"},
		{"template cooked tag", rawSpec{templates: func(e *encoder) {
			e.varU32(1)
			e.varU32(1)
			e.u8(tagPresent + 1)
			e.varU32(0)
		}}, "unknown template cooked tag"},
		{"template length mismatch", rawSpec{templates: func(e *encoder) {
			e.varU32(1)
			e.varU32(1)
			e.u8(tagAbsent)
			e.varU32(0)
		}}, "template cooked/raw length mismatch"},
		{"template raw out of bounds", rawSpec{templates: func(e *encoder) {
			e.varU32(1)
			e.varU32(0)
			e.varU32(1)
			e.varU32(uint32(bufs + 1))
		}}, "string index"},
		{"text span tag", rawSpec{textSpan: func(e *encoder) { e.u8(tagPresent + 1) }}, "unknown text span tag"},
		{"text span reversed", rawSpec{textSpan: func(e *encoder) { e.u8(tagPresent); e.varU32(3); e.varU32(1) }}, "function source span out of bounds"},
		{"text span past end", rawSpec{textSpan: func(e *encoder) { e.u8(tagPresent); e.varU32(0); e.varU32(6) }}, "function source span out of bounds"},
		{"text span mid char", rawSpec{
			source:   func(e *encoder) { _ = e.str("m"); _ = e.str("é"); e.u8(0) },
			textSpan: func(e *encoder) { e.u8(tagPresent); e.varU32(1); e.varU32(2) },
		}, "function source span out of bounds"},
		{"entry captures", rawSpec{captures: func(e *encoder) { e.varU32(1); e.u8(captureTagCell); e.varU32(0) }}, "cannot have captures"},
		{"empty code", rawSpec{code: func(e *encoder) { e.varU32(0) }}, "empty bytecode"},
		{"unknown op tag", rawSpec{code: codeBytes(uint8(len(opSpecs)))}, "unknown Op tag"},
		{"unknown arith tag", rawSpec{code: codeBytes(opWireTag[OpJumpUnless], uint8(arithCount), 0)}, "unknown Arith tag"},
		{"op bad bool", rawSpec{code: codeBytes(opWireTag[OpCtorReturn], 2)}, "invalid boolean byte"},
		{"op varint overflow", rawSpec{code: codeBytes(opWireTag[OpJump], 0xff, 0xff, 0xff, 0xff, 0x7f)}, "varint u32 overflow"},
		{"trailing payload bytes", rawSpec{tail: func(e *encoder) { e.u8(0) }}, "1 trailing byte(s)"},
		{"atom out of bounds", rawSpec{code: codeOf(Op{Kind: OpGetProp, A: uint32(atoms + 5)}, Op{Kind: OpReturn})}, "opcode atom"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := rawModule(tc.spec)
			// An empty want accepts any decode error.
			if tc.want == "" {
				if _, derr := DecodeModule(data); derr == nil {
					t.Fatalf("expected a decode error")
				}
				return
			}
			expectDecodeError(t, data, tc.want)
		})
	}
}

func TestDecodeCountsAndCapacities(t *testing.T) {
	// A count larger than the remaining input is rejected before allocating.
	expectDecodeError(t, rawModule(rawSpec{consts: func(e *encoder) { e.varU32(math.MaxUint32) }}),
		"item count exceeds remaining input")
	expectDecodeError(t, rawModule(rawSpec{code: func(e *encoder) { e.varU32(1 << 20) }}),
		"item count exceeds remaining input")
}

// ---------- structural validation errors ----------

func TestDecodeValidationErrors(t *testing.T) {
	_, _, atom0 := testAtoms()
	entryWith := func(nlocals uint32, code ...Op) func(m *CompiledModule) {
		return func(m *CompiledModule) { m.Program.Protos = []*FuncProto{newEntry(nlocals, code...)} }
	}
	withNested := func(child *FuncProto) func(m *CompiledModule) {
		return func(m *CompiledModule) {
			m.Program.Protos = []*FuncProto{newEntry(0, Op{Kind: OpReturn}), child}
		}
	}
	ret := Op{Kind: OpReturn}
	cases := []struct {
		name   string
		mutate func(m *CompiledModule)
		want   string
	}{
		{"no protos", func(m *CompiledModule) { m.Program.Protos = nil }, "no function prototypes"},
		{"not terminated", entryWith(0, Op{Kind: OpUndef}), "does not terminate with Return/Throw"},
		{"local out of bounds", entryWith(1, Op{Kind: OpGetLocal, A: 1}, ret), "local slot 1 out of bounds"},
		{"packed local out of bounds", entryWith(2, Op{Kind: OpDot2Locals, A: 1 | 2<<halfShift}, ret), "local slot 2 out of bounds"},
		{"upvalue out of bounds", entryWith(0, Op{Kind: OpGetUpval}, ret), "upvalue slot 0 out of bounds"},
		{"iterator slot", entryWith(1, Op{Kind: OpGetIter}, ret), "iterator slot 0 out of bounds"},
		{"const out of bounds", entryWith(0, Op{Kind: OpConst, A: 0}, ret), "opcode const 0 out of bounds"},
		{"global out of bounds", entryWith(0, Op{Kind: OpGetGlobal, A: 0}, ret), "opcode global 0 out of bounds"},
		{"template out of bounds", entryWith(0, Op{Kind: OpTemplate, A: 0}, ret), "opcode template 0 out of bounds"},
		{"atom out of bounds", entryWith(0, Op{Kind: OpDefineField, A: uint32(atom0 + 2)}, ret), "opcode atom"},
		{"closure out of bounds", entryWith(0, Op{Kind: OpClosure, A: 1}, ret), "closure proto 1 out of bounds"},
		{"jump out of bounds", entryWith(0, Op{Kind: OpJump, A: 2}, ret), "jump target 2 out of bounds"},
		{"packed jump out of bounds", entryWith(2, Op{Kind: OpJumpIfFalseLtLocal, A: 9, B: 1}, ret), "jump target 9"},
		{"new object cap", entryWith(0, Op{Kind: OpNewObject, A: minNewObjectProps + 1}, ret), "NewObject property reservation"},
		{"cell without NewCell", entryWith(1, Op{Kind: OpGetCell}, ret), "closure cell slot"},
		{"cell overwritten", entryWith(1, Op{Kind: OpNewCell}, Op{Kind: OpSetLocal}, Op{Kind: OpSetCell}, ret), "closure cell slot"},
		{"captured cell overwritten", func(m *CompiledModule) {
			child := newProto(0, ret)
			child.Meta.Captures = []Capture{{Kind: CaptureCell, Slot: 0}}
			m.Program.Protos = []*FuncProto{
				newEntry(1, Op{Kind: OpNewCell}, Op{Kind: OpIncLocal}, Op{Kind: OpClosure, A: 1}, ret), child,
			}
		}, "closure cell slot"},
		{"capture upvalue out of bounds", func(m *CompiledModule) {
			child := newProto(0, ret)
			child.Meta.Captures = []Capture{{Kind: CaptureUpval, Slot: 0}}
			m.Program.Protos = []*FuncProto{newEntry(0, Op{Kind: OpClosure, A: 1}, ret), child}
		}, "upvalue slot 0 out of bounds"},
		{"cell in param slot", func(m *CompiledModule) {
			child := newProto(1, Op{Kind: OpNewCell}, Op{Kind: OpGetCell}, ret)
			child.NParams = 1
			withNested(child)(m)
		}, "closure cell slot"},
		{"for loop unused bits", entryWith(2, Op{Kind: OpForLoopLt, A: 1 << 8}, ret), "unused bits in ForLoop"},
		{"local store kind", entryWith(2, Op{Kind: OpLocalStore, Tag: maxLocalOp + 1}, ret), "invalid LocalStore kind"},
		{"local store unused bits", entryWith(2, Op{Kind: OpLocalStore, A: 1 << 8}, ret), "unused bits in LocalStore destination"},
		{"local store elem bits", entryWith(2, Op{Kind: OpLocalStore, Tag: LocalOpGetElem, B: 1 << elemOffsetShift}, ret), "unused bits in LocalStore element offset"},
		{"local store operand", entryWith(2, Op{Kind: OpLocalStore, Tag: LocalOpMul, B: 2}, ret), "local slot 2"},
		{"name by key mode", entryWith(0, Op{Kind: OpNameByKey, Tag: maxNameByKeyMode + 1}, ret), "invalid NameByKey mode"},
		{"define method flags", entryWith(0, Op{Kind: OpDefineMethod, Tag: 0x10}, ret), "invalid DefineMethod flags"},
		{"get super flags", entryWith(0, Op{Kind: OpGetSuper, Tag: 4}, ret), "invalid GetSuper flags"},
		{"put super flags", entryWith(0, Op{Kind: OpPutSuper, Tag: 1}, ret), "invalid PutSuper flags"},
		{"yield star resume", entryWith(0, Op{Kind: OpYieldStar}, ret), "YieldStar without resume target"},
		{"iterator context", entryWith(2, Op{Kind: OpGetAsyncIter, Tag: maxIterKind + 1}, ret), "invalid iterator context"},
		{"delegate flags", entryWith(2, Op{Kind: OpDelegateCall, Tag: 0x10}, ret, ret), "invalid DelegateCall flags"},
		{"delegate request", entryWith(2, Op{Kind: OpDelegateCall, Tag: delegateReqMask}, ret, ret), "invalid DelegateCall flags"},
		{"delegate continuation", entryWith(2, Op{Kind: OpDelegateCall}, ret), "DelegateCall without continuation"},
		{"delegate result kind", entryWith(0, Op{Kind: OpDelegateResult, Tag: ReqThrow + 1}, ret), "invalid DelegateResult kind"},
		{"super call target local", entryWith(0, Op{Kind: OpSuperCall}, ret), "local slot 0"},
		{"too many locals", entryWith(MaxLocals+1, ret), "invalid function local/param counts"},
		{"params exceed locals", func(m *CompiledModule) {
			child := newProto(0, ret)
			child.NParams = 1
			withNested(child)(m)
		}, "invalid function local/param counts"},
		{"entry flags", func(m *CompiledModule) { m.Program.Protos[0].IsAsync = true }, "invalid module entry prototype"},
		{"entry not flagged", func(m *CompiledModule) { m.Program.Protos[0].IsModuleEntry = false }, "invalid module entry prototype"},
		{"entry params", func(m *CompiledModule) { m.Program.Protos[0].Length = 1 }, "invalid module entry prototype"},
		{"is program", func(m *CompiledModule) { m.Program.Protos[0].IsProgram = true }, "cannot set is_program"},
		{"class kind", func(m *CompiledModule) { m.Program.Protos[0].Class = ClassDerived + 1 }, "unknown class kind"},
		{"nested module entry", func(m *CompiledModule) {
			child := newProto(0, ret)
			child.IsModuleEntry = true
			withNested(child)(m)
		}, "non-entry prototype cannot set is_module_entry"},
		{"callee out of order", func(m *CompiledModule) {
			m.Program.Protos = []*FuncProto{newEntry(0, Op{Kind: OpNop}, ret)}
			m.Program.Protos[0].Meta.Callees = []CalleeInfo{{PC: 1, Name: "b"}, {PC: 1, Name: "a"}}
		}, "callee entry pc out of order or bounds"},
		{"callee out of bounds", func(m *CompiledModule) {
			m.Program.Protos[0].Meta.Callees = []CalleeInfo{{PC: 1, Name: "x"}}
		}, "callee entry pc out of order or bounds"},
		{"site out of bounds", func(m *CompiledModule) {
			m.Program.Protos[0].Meta.Sites = []MemberSite{{PC: 5}}
		}, "member site pc out of order or bounds"},
		{"site out of order", func(m *CompiledModule) {
			m.Program.Protos = []*FuncProto{newEntry(0, Op{Kind: OpNop}, ret)}
			m.Program.Protos[0].Meta.Sites = []MemberSite{{PC: 1}, {PC: 0}}
		}, "member site pc out of order or bounds"},
		{"global atom", func(m *CompiledModule) { m.Program.Globals = []psstrings.Atom{atom0 + 2} }, "atom index"},
		{"proto name atom", func(m *CompiledModule) { m.Program.Protos[0].Name = atom0 + 2 }, "atom index"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mod := minimalModule()
			tc.mutate(mod)
			expectDecodeError(t, mustEncode(t, mod), tc.want)
		})
	}
}

// ---------- encode errors ----------

func TestEncodeErrors(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(m *CompiledModule)
		want   string
	}{
		{"nil atoms", func(m *CompiledModule) { m.Atoms = nil }, "without a string table"},
		{"non-literal const", func(m *CompiledModule) { m.Program.Consts = []value.Value{value.ObjVal(1)} }, "non-literal"},
		{"nil bigint", func(m *CompiledModule) { m.Program.BigInts = []BigIntConst{{Index: 0}} }, "has no value"},
		{"oversized bigint", func(m *CompiledModule) {
			m.Program.BigInts = []BigIntConst{{Value: new(big.Int).Lsh(big.NewInt(1), MaxBigIntBits)}}
		}, "exceeds maximum size"},
		{"cooked non-string", func(m *CompiledModule) {
			m.Program.Templates = []TemplateSite{{Cooked: []value.Value{value.NumVal(1)}}}
		}, "template cooked"},
		{"raw non-string", func(m *CompiledModule) {
			m.Program.Templates = []TemplateSite{{Raw: []value.Value{value.Null()}}}
		}, "template raw"},
		{"nil meta", func(m *CompiledModule) { m.Program.Protos[0].Meta = nil }, "missing prototype or metadata"},
		{"nil proto", func(m *CompiledModule) { m.Program.Protos = append(m.Program.Protos, nil) }, "missing prototype or metadata"},
		{"pos length", func(m *CompiledModule) { m.Program.Protos[0].Meta.Pos = nil }, "position table length"},
		{"unknown op kind", func(m *CompiledModule) { m.Program.Protos[0].Code[0].Kind = OpKind(opKindCount) }, "unknown opcode kind"},
		{"stray operand", func(m *CompiledModule) { m.Program.Protos[0].Code[0].C = 1 }, "outside its encoded shape"},
		{"stray flag", func(m *CompiledModule) { m.Program.Protos[0].Code[0].Flag = true }, "outside its encoded shape"},
		{"bad arith", func(m *CompiledModule) {
			m.Program.Protos[0].Code = []Op{{Kind: OpArithI, Tag: uint8(arithCount)}, {Kind: OpReturn}}
			m.Program.Protos[0].Meta.Pos = []uint32{0, 0}
		}, "unknown Arith tag"},
		{"capture kind", func(m *CompiledModule) {
			m.Program.Protos[0].Meta.Captures = []Capture{{Kind: CaptureUpval + 1}}
		}, "unknown capture kind"},
		{"invalid utf8 name", func(m *CompiledModule) { m.Source.Name = "\xff" }, "invalid UTF-8"},
		{"string ends unordered", func(m *CompiledModule) {
			m.Atoms = psstrings.ModuleStringsFromDelta("ab", []uint32{2, 1}, nil)
		}, "not ascending"},
		{"string ends short", func(m *CompiledModule) {
			m.Atoms = psstrings.ModuleStringsFromDelta("ab", []uint32{1}, nil)
		}, "do not cover"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mod := minimalModule()
			tc.mutate(mod)
			if _, err := EncodeModule(mod); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want error containing %q", err, tc.want)
			}
		})
	}
	if _, err := EncodeModule(nil); err == nil {
		t.Fatalf("expected error for nil module")
	}
}

// ---------- robustness ----------

// TestDecodeCorruptionNeverPanics re-seals every truncation and single-byte
// mutation of a rich module so corruption reaches the structural decoder.
func TestDecodeCorruptionNeverPanics(t *testing.T) {
	data := mustEncode(t, allOpcodesModule(t))
	payload := data[headerLen:]
	for n := range len(payload) {
		if _, derr := DecodeModule(seal(payload[:n])); derr == nil {
			t.Fatalf("truncated payload of %d bytes decoded successfully", n)
		}
	}
	mutated := make([]byte, len(payload))
	for i := range payload {
		for _, delta := range []byte{1, 0x80, 0xff} {
			copy(mutated, payload)
			mutated[i] += delta
			_, _ = DecodeModule(seal(mutated))
		}
	}
}
