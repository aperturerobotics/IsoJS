package engine

import (
	"fmt"

	"github.com/aperturerobotics/isojs/compiler"
	"github.com/aperturerobotics/isojs/vm"
)

// AppendProgram lowers prog and appends its constants, prototypes, templates,
// and globals onto v without clobbering earlier REPL turns' closures/constants,
// returning the entry FuncProto for this compilation unit.
func AppendProgram(v *vm.Vm, prog *compiler.Program, atoms *compiler.Strings) (*vm.FuncProto, error) {
	vp, err := TranslateProgram(v, prog, atoms)
	if err != nil {
		return nil, err
	}
	return v.AppendProgram(vp), nil
}

// TranslateProgram lowers a compiler.Program and its interned compiler.Strings
// into a vm.Program ready to load and execute on v.
func TranslateProgram(v *vm.Vm, prog *compiler.Program, atoms *compiler.Strings) (*vm.Program, error) {
	return translateProgramWithAtomCache(v, prog, atoms, nil)
}

// translateProgramWithAtomCache lowers prog into a vm.Program, reusing
// atomCache (indexed by compiler.Atom, storing vm.Atom+1) when provided.
func translateProgramWithAtomCache(v *vm.Vm, prog *compiler.Program, atoms *compiler.Strings, atomCache []vm.Atom) (*vm.Program, error) {
	// Reject a nil program.
	if prog == nil {
		return nil, fmt.Errorf("engine: nil compiled program")
	}

	// Every prototype shares one copy of the program text for toString,
	// held apart from prog so closures do not keep the compiled program.
	src := new(string)
	*src = prog.Source

	// Remap compiler atoms to the target VM's string table, caching each
	// compiler atom's VM atom in a dense slice (stored as atom+1, 0 = unset).
	if atoms != nil && atoms.Len() > len(atomCache) {
		atomCache = make([]vm.Atom, atoms.Len())
	}
	mapAtom := func(a compiler.Atom) vm.Atom {
		if atoms == nil {
			return vm.Atom(a)
		}
		if int(a) < len(atomCache) {
			if cached := atomCache[a]; cached != 0 {
				return cached - 1
			}
			mapped := v.Atoms.InternCode(atoms.Text(a))
			atomCache[a] = mapped + 1
			return mapped
		}
		return v.Atoms.InternCode(atoms.Text(a))
	}

	// Convert compile-time constants into VM values.
	consts := make([]vm.Value, len(prog.Consts))
	for i, c := range prog.Consts {
		switch c.Kind {
		case compiler.ValueUndef:
			consts[i] = vm.UndefValue()
		case compiler.ValueNull:
			consts[i] = vm.NullValue()
		case compiler.ValueBool:
			consts[i] = vm.BoolValue(c.Bool)
		case compiler.ValueNum:
			consts[i] = vm.NumValue(c.Num)
		case compiler.ValueStr:
			consts[i] = v.CodeStrVal(c.Str)
		default:
			consts[i] = vm.UndefValue()
		}
	}

	// Convert BigInt constants.
	bigInts := make([]vm.BigIntConst, len(prog.BigInts))
	for i, bi := range prog.BigInts {
		bigInts[i] = vm.BigIntConst{Index: prog.BigIntSlots[i], Value: bi}
	}

	// Convert tagged template sites.
	templates := make([]vm.TemplateSite, len(prog.Templates))
	for i, ts := range prog.Templates {
		templates[i] = vm.TemplateSite{
			Cooked: append([]string(nil), ts.Cooked...),
			Raw:    append([]string(nil), ts.Raw...),
		}
		for j, ok := range ts.CookedValid {
			if !ok {
				if templates[i].Invalid == nil {
					templates[i].Invalid = make([]bool, len(ts.Cooked))
				}
				templates[i].Invalid[j] = true
			}
		}
	}

	// Convert global atom references.
	globals := make([]vm.Atom, len(prog.Globals))
	for i, g := range prog.Globals {
		globals[i] = mapAtom(g)
	}

	// Sum per-prototype slice lengths so the lowered program uses contiguous
	// pointer-free slabs instead of per-function small heap allocations or
	// retaining unused tails of compiler slabs.
	var totalOps, totalICs, totalCallees, totalCaptures, totalPos, totalSites int
	for _, cp := range prog.Protos {
		totalOps += len(cp.Code)
		icLen := len(cp.IC.Slots)
		if cp.Meta != nil {
			if int(cp.Meta.ICLen) > icLen {
				icLen = int(cp.Meta.ICLen)
			}
			totalCallees += len(cp.Meta.Callees)
			totalCaptures += len(cp.Meta.Captures)
			totalPos += len(cp.Meta.Pos)
			totalSites += len(cp.Meta.Sites)
		}
		totalICs += icLen
	}

	// Allocate contiguous slabs for prototypes, bytecode, positions, and inline caches.
	protoSlab := make([]vm.FuncProto, len(prog.Protos))
	opSlab := make([]vm.Op, totalOps)
	icSlab := make([]vm.ICSlot, totalICs)
	calleeSlab := make([][2]uint32, totalCallees)
	captureSlab := make([]vm.Capture, totalCaptures)
	posSlab := make([]uint32, totalPos)
	siteSlab := make([][3]uint32, totalSites)

	// Convert each function prototype and its instruction stream into the slabs.
	protos := make([]*vm.FuncProto, len(prog.Protos))
	opOff, icOff, calleeOff, captureOff, posOff, siteOff := 0, 0, 0, 0, 0, 0
	for i, cp := range prog.Protos {
		vp := &protoSlab[i]
		*vp = vm.FuncProto{
			Name:      mapAtom(cp.Name),
			Params:    cp.NParams,
			Length:    cp.Length,
			Locals:    cp.NLocals,
			IsAsync:   cp.IsAsync,
			IsGen:     cp.IsGenerator,
			IsArrow:   cp.IsArrow,
			IsCtor:    cp.Class != 0,
			IsDerived: cp.Class == compiler.ClassDerived,
			Source:    cp.SourceTag,
			Src:       src,
			IsEntry:   cp.IsProgram || cp.IsModuleEntry,
			Implicit:  cp.Implicit,
		}
		if cp.Meta != nil && cp.Meta.Text != nil {
			vp.Span = *cp.Meta.Text
		}
		if cp.Meta != nil {
			if n := len(cp.Meta.Pos); n > 0 {
				vp.Pos = posSlab[posOff : posOff+n : posOff+n]
				copy(vp.Pos, cp.Meta.Pos)
				posOff += n
			}
			if n := len(cp.Meta.Sites); n > 0 {
				vp.Sites = siteSlab[siteOff : siteOff+n : siteOff+n]
				copy(vp.Sites, cp.Meta.Sites)
				siteOff += n
			}
		}
		if cp.Meta != nil && len(cp.Meta.Callees) > 0 {
			n := len(cp.Meta.Callees)
			vp.Callees = calleeSlab[calleeOff : calleeOff+n : calleeOff+n]
			calleeOff += n
			for j, ce := range cp.Meta.Callees {
				vp.Callees[j] = [2]uint32{ce[0], uint32(mapAtom(compiler.Atom(ce[1])))}
			}
		}
		if cp.Meta != nil && len(cp.Meta.Captures) > 0 {
			n := len(cp.Meta.Captures)
			vp.Captures = captureSlab[captureOff : captureOff+n : captureOff+n]
			captureOff += n
			for j, cap := range cp.Meta.Captures {
				vp.Captures[j] = vm.Capture{Local: cap.Kind == compiler.CaptureCell, Index: cap.Index}
			}
		}
		icLen := len(cp.IC.Slots)
		if cp.Meta != nil && int(cp.Meta.ICLen) > icLen {
			icLen = int(cp.Meta.ICLen)
		}
		if icLen > 0 {
			vp.ICSlots = icSlab[icOff : icOff+icLen : icOff+icLen]
			icOff += icLen
		}
		if n := len(cp.Code); n > 0 {
			vp.Code = opSlab[opOff : opOff+n : opOff+n]
			opOff += n
			if err := translateOps(v, cp.Code, vp.Code, atoms, atomCache); err != nil {
				return nil, err
			}
			vm.MarkHotLoops(vp.Code)
		}
		protos[i] = vp
	}

	return &vm.Program{
		Consts:    consts,
		BigInts:   bigInts,
		Templates: templates,
		Protos:    protos,
		Globals:   globals,
	}, nil
}

// arithTable maps compiler.Arith codes to vm.ArithOp in one indexed load.
var arithTable = [...]vm.ArithOp{
	compiler.ArithAdd:      vm.ArithAdd,
	compiler.ArithSub:      vm.ArithSub,
	compiler.ArithMul:      vm.ArithMul,
	compiler.ArithDiv:      vm.ArithDiv,
	compiler.ArithLt:       vm.ArithLt,
	compiler.ArithLe:       vm.ArithLe,
	compiler.ArithGt:       vm.ArithGt,
	compiler.ArithGe:       vm.ArithGe,
	compiler.ArithStrictEq: vm.ArithStrictEq,
	compiler.ArithStrictNe: vm.ArithStrictNe,
	compiler.ArithMod:      vm.ArithMod,
	compiler.ArithBitAnd:   vm.ArithBitAnd,
	compiler.ArithBitOr:    vm.ArithBitOr,
	compiler.ArithBitXor:   vm.ArithBitXor,
	compiler.ArithShl:      vm.ArithShl,
	compiler.ArithShr:      vm.ArithShr,
	compiler.ArithUShr:     vm.ArithUShr,
}

// opFixKind classifies the per-opcode operand rewrite needed during translation.
type opFixKind uint8

const (
	opFixNone opFixKind = iota
	opFixAtomA
	opFixAtomB
	opFixGetPropLocal
	opFixPrivate
	opFixBindGlobal
	opFixJumpLocal
	opFixArithI
)

// opFixTable classifies each compiler opcode's operand rewrite in one table load.
var opFixTable = [256]opFixKind{
	compiler.OpPrivate:            opFixPrivate,
	compiler.OpGetProp:            opFixAtomA,
	compiler.OpGetPropW:           opFixAtomA,
	compiler.OpSetProp:            opFixAtomA,
	compiler.OpDelProp:            opFixAtomA,
	compiler.OpDefineField:        opFixAtomA,
	compiler.OpDefineMethod:       opFixAtomA,
	compiler.OpDefineAccessor:     opFixAtomA,
	compiler.OpGetMethod:          opFixAtomA,
	compiler.OpGetMethodLocal:     opFixAtomA,
	compiler.OpGetPropThis:        opFixAtomA,
	compiler.OpSetPropThis:        opFixAtomA,
	compiler.OpDestructProp:       opFixAtomA,
	compiler.OpGetSuper:           opFixAtomA,
	compiler.OpPutSuper:           opFixAtomA,
	compiler.OpThrowType:          opFixAtomA,
	compiler.OpThrowRange:         opFixAtomA,
	compiler.OpThrowReference:     opFixAtomA,
	compiler.OpThrowSyntax:        opFixAtomA,
	compiler.OpThrowUnsupported:   opFixAtomA,
	compiler.OpThrowConst:         opFixAtomA,
	compiler.OpBindGlobal:         opFixBindGlobal,
	compiler.OpGetPropLocal:       opFixGetPropLocal,
	compiler.OpTeeGetProp:         opFixAtomB,
	compiler.OpGetLocalChk:        opFixAtomB,
	compiler.OpGetCellChk:         opFixAtomB,
	compiler.OpGetUpvalChk:        opFixAtomB,
	compiler.OpJumpIfFalseLtLocal: opFixJumpLocal,
	compiler.OpJumpIfFalseLeLocal: opFixJumpLocal,
	compiler.OpArithI:             opFixArithI,
}

// mapAtomCached remaps compiler atom a to v's string table using atomCache.
func mapAtomCached(v *vm.Vm, atoms *compiler.Strings, atomCache []vm.Atom, a compiler.Atom) vm.Atom {
	if atoms == nil {
		return vm.Atom(a)
	}
	if int(a) < len(atomCache) {
		if cached := atomCache[a]; cached != 0 {
			return cached - 1
		}
		mapped := v.Atoms.InternCode(atoms.Text(a))
		atomCache[a] = mapped + 1
		return mapped
	}
	return v.Atoms.InternCode(atoms.Text(a))
}

// translateOps lowers src compiler instructions into dst VM instructions in one pass.
func translateOps(v *vm.Vm, src []compiler.Op, dst []vm.Op, atoms *compiler.Strings, atomCache []vm.Atom) error {
	lengthAtom := v.Names.Length
	for j := range src {
		cop := src[j]
		idx := int(cop.Code)
		if idx >= len(opCodeTable) || !opCodeTable[idx].ok {
			return fmt.Errorf("engine: unmapped compiler opcode %d", cop.Code)
		}
		var arith vm.ArithOp
		if int(cop.Arith) < len(arithTable) {
			arith = arithTable[cop.Arith]
		}
		out := vm.Op{
			Code:  opCodeTable[idx].code,
			Arith: arith,
			Flags: cop.Flags,
			A:     cop.A,
			B:     cop.B,
			C:     cop.C,
			Imm:   cop.I,
		}
		if fix := opFixTable[idx]; fix != opFixNone {
			switch fix {
			case opFixAtomA:
				out.A = uint32(mapAtomCached(v, atoms, atomCache, compiler.Atom(cop.A)))
			case opFixAtomB:
				out.B = uint32(mapAtomCached(v, atoms, atomCache, compiler.Atom(cop.B)))
			case opFixGetPropLocal:
				a := mapAtomCached(v, atoms, atomCache, compiler.Atom(cop.B))
				out.B = uint32(a)
				if a == lengthAtom {
					out.Code = vm.OpGetLenLocal
				}
			case opFixPrivate:
				if cop.Flags == compiler.PrivateNew {
					out.A = uint32(mapAtomCached(v, atoms, atomCache, compiler.Atom(cop.A)))
				}
			case opFixBindGlobal:
				if int(cop.Flags) < len(bindingKinds) {
					out.Flags = uint8(bindingKinds[cop.Flags])
				} else {
					out.Flags = 0
				}
			case opFixJumpLocal:
				// The compiler keeps the jump target in A and packs locals into B.
				out.A = cop.B & 0xffff
				out.B = cop.B >> 16
				out.C = cop.A
			case opFixArithI:
				if out.Arith == vm.ArithMod && out.Imm >= 2 {
					m := vm.RemReciprocal(uint32(out.Imm))
					out.Code, out.A, out.B = vm.OpRemI, uint32(m), uint32(m>>32)
					if cop.Flags == compiler.RemStoreLocal {
						out.Code, out.Flags = vm.OpRemIStore, 0
					}
				}
			}
		}
		dst[j] = out
	}
	return nil
}

// bindingKinds maps the compiler's flags of OpBindGlobal to the VM's.
var bindingKinds = [...]vm.BindingKind{
	compiler.GlobalLet:   vm.BindingLet,
	compiler.GlobalConst: vm.BindingConst,
	compiler.GlobalVar:   vm.BindingVar,
}

// opCodeEntry maps a compiler.OpCode to its vm.OpCode and validity bit.
type opCodeEntry struct {
	code vm.OpCode
	ok   bool
}

var opCodeTable = [256]opCodeEntry{
	compiler.OpNop:                  {code: vm.OpNop, ok: true},
	compiler.OpUndef:                {code: vm.OpUndef, ok: true},
	compiler.OpNull:                 {code: vm.OpNull, ok: true},
	compiler.OpTrue:                 {code: vm.OpTrue, ok: true},
	compiler.OpFalse:                {code: vm.OpFalse, ok: true},
	compiler.OpUninit:               {code: vm.OpUninit, ok: true},
	compiler.OpInt:                  {code: vm.OpInt, ok: true},
	compiler.OpConst:                {code: vm.OpConst, ok: true},
	compiler.OpRegExp:               {code: vm.OpRegExp, ok: true},
	compiler.OpTemplate:             {code: vm.OpTemplate, ok: true},
	compiler.OpPop:                  {code: vm.OpPop, ok: true},
	compiler.OpDup:                  {code: vm.OpDup, ok: true},
	compiler.OpDup2:                 {code: vm.OpDup2, ok: true},
	compiler.OpSwap:                 {code: vm.OpSwap, ok: true},
	compiler.OpRot3:                 {code: vm.OpRot3, ok: true},
	compiler.OpRot3Back:             {code: vm.OpRot3Back, ok: true},
	compiler.OpGetLocal:             {code: vm.OpGetLocal, ok: true},
	compiler.OpGetLocal2:            {code: vm.OpGetLocal2, ok: true},
	compiler.OpGetLocalChk:          {code: vm.OpGetLocalChk, ok: true},
	compiler.OpSetLocal:             {code: vm.OpSetLocalPop, ok: true},
	compiler.OpTeeLocal:             {code: vm.OpSetLocal, ok: true},
	compiler.OpLocalStore:           {code: vm.OpLocalStore, ok: true},
	compiler.OpNewCell:              {code: vm.OpNewCell, ok: true},
	compiler.OpGetCell:              {code: vm.OpGetCell, ok: true},
	compiler.OpGetCellChk:           {code: vm.OpGetCellChk, ok: true},
	compiler.OpSetCell:              {code: vm.OpSetCellPop, ok: true},
	compiler.OpGetUpval:             {code: vm.OpGetUpval, ok: true},
	compiler.OpGetUpvalChk:          {code: vm.OpGetUpvalChk, ok: true},
	compiler.OpSetUpval:             {code: vm.OpSetUpvalPop, ok: true},
	compiler.OpGetGlobal:            {code: vm.OpGetGlobal, ok: true},
	compiler.OpTypeofGlobal:         {code: vm.OpTypeofGlobal, ok: true},
	compiler.OpSetGlobal:            {code: vm.OpSetGlobal, ok: true},
	compiler.OpDeclareGlobal:        {code: vm.OpDeclareGlobal, ok: true},
	compiler.OpBindGlobal:           {code: vm.OpBindGlobal, ok: true},
	compiler.OpAdd:                  {code: vm.OpAdd, ok: true},
	compiler.OpSub:                  {code: vm.OpSub, ok: true},
	compiler.OpMul:                  {code: vm.OpMul, ok: true},
	compiler.OpDiv:                  {code: vm.OpDiv, ok: true},
	compiler.OpMod:                  {code: vm.OpMod, ok: true},
	compiler.OpPow:                  {code: vm.OpPow, ok: true},
	compiler.OpAddI:                 {code: vm.OpAddI, ok: true},
	compiler.OpSubI:                 {code: vm.OpSubI, ok: true},
	compiler.OpMulI:                 {code: vm.OpMulI, ok: true},
	compiler.OpDivI:                 {code: vm.OpDivI, ok: true},
	compiler.OpAddLocal:             {code: vm.OpAddLocal, ok: true},
	compiler.OpAddLocalI:            {code: vm.OpAddLocalI, ok: true},
	compiler.OpArithLocalI:          {code: vm.OpArithLocalI, ok: true},
	compiler.OpSubLocalI:            {code: vm.OpSubLocalI, ok: true},
	compiler.OpIncLocal:             {code: vm.OpIncLocal, ok: true},
	compiler.OpDecLocal:             {code: vm.OpDecLocal, ok: true},
	compiler.OpArithI:               {code: vm.OpArithI, ok: true},
	compiler.OpArithLocalL:          {code: vm.OpArithLocalL, ok: true},
	compiler.OpArithLocalR:          {code: vm.OpArithLocalR, ok: true},
	compiler.OpArithK:               {code: vm.OpArithK, ok: true},
	compiler.OpConstArithLocal:      {code: vm.OpConstArithLocal, ok: true},
	compiler.OpGetElemConcat:        {code: vm.OpGetElemConcat, ok: true},
	compiler.OpArithLocals:          {code: vm.OpArithLocals, ok: true},
	compiler.OpArithSetLocal:        {code: vm.OpArithSetLocal, ok: true},
	compiler.OpAddMulLocals:         {code: vm.OpAddMulLocals, ok: true},
	compiler.OpSubMulLocals:         {code: vm.OpSubMulLocals, ok: true},
	compiler.OpMulAddLocals:         {code: vm.OpMulAddLocals, ok: true},
	compiler.OpMulSubLocals:         {code: vm.OpMulSubLocals, ok: true},
	compiler.OpDot2Locals:           {code: vm.OpDot2Locals, ok: true},
	compiler.OpGetElemLocalOff:      {code: vm.OpGetElemLocalOff, ok: true},
	compiler.OpPrepElemLocalOff:     {code: vm.OpPrepElemLocalOff, ok: true},
	compiler.OpSetElemLocalOff:      {code: vm.OpSetElemLocalOff, ok: true},
	compiler.OpBitAnd:               {code: vm.OpBitAnd, ok: true},
	compiler.OpBitOr:                {code: vm.OpBitOr, ok: true},
	compiler.OpBitXor:               {code: vm.OpBitXor, ok: true},
	compiler.OpShl:                  {code: vm.OpShl, ok: true},
	compiler.OpShr:                  {code: vm.OpShr, ok: true},
	compiler.OpUShr:                 {code: vm.OpUShr, ok: true},
	compiler.OpNeg:                  {code: vm.OpNeg, ok: true},
	compiler.OpInc:                  {code: vm.OpInc, ok: true},
	compiler.OpDec:                  {code: vm.OpDec, ok: true},
	compiler.OpBitNot:               {code: vm.OpBitNot, ok: true},
	compiler.OpNot:                  {code: vm.OpNot, ok: true},
	compiler.OpTypeof:               {code: vm.OpTypeof, ok: true},
	compiler.OpToNumber:             {code: vm.OpToNumber, ok: true},
	compiler.OpToNumeric:            {code: vm.OpToNumeric, ok: true},
	compiler.OpToStr:                {code: vm.OpToStr, ok: true},
	compiler.OpToKey:                {code: vm.OpToKey, ok: true},
	compiler.OpLt:                   {code: vm.OpLt, ok: true},
	compiler.OpLe:                   {code: vm.OpLe, ok: true},
	compiler.OpGt:                   {code: vm.OpGt, ok: true},
	compiler.OpGe:                   {code: vm.OpGe, ok: true},
	compiler.OpEq:                   {code: vm.OpEq, ok: true},
	compiler.OpNe:                   {code: vm.OpNe, ok: true},
	compiler.OpStrictEq:             {code: vm.OpStrictEq, ok: true},
	compiler.OpStrictNe:             {code: vm.OpStrictNe, ok: true},
	compiler.OpIn:                   {code: vm.OpIn, ok: true},
	compiler.OpInstanceOf:           {code: vm.OpInstanceOf, ok: true},
	compiler.OpJump:                 {code: vm.OpJump, ok: true},
	compiler.OpJumpIfFalse:          {code: vm.OpJumpIfFalse, ok: true},
	compiler.OpJumpIfTrue:           {code: vm.OpJumpIfTrue, ok: true},
	compiler.OpJumpIfFalseKeep:      {code: vm.OpJumpIfFalseKeep, ok: true},
	compiler.OpJumpIfTrueKeep:       {code: vm.OpJumpIfTrueKeep, ok: true},
	compiler.OpJumpIfNotNullishKeep: {code: vm.OpJumpIfNotNullishKeep, ok: true},
	compiler.OpJumpIfNotUndef:       {code: vm.OpJumpIfNotUndef, ok: true},
	compiler.OpJumpIfUnwalked:       {code: vm.OpJumpIfUnwalked, ok: true},
	compiler.OpUnpackArray:          {code: vm.OpUnpackArray, ok: true},
	compiler.OpJumpIfEntries:        {code: vm.OpJumpIfEntries, ok: true},
	compiler.OpJumpNullish:          {code: vm.OpJumpNullish, ok: true},
	compiler.OpJumpUnless:           {code: vm.OpJumpUnless, ok: true},
	compiler.OpJumpUnlessI:          {code: vm.OpJumpUnlessI, ok: true},
	compiler.OpJumpIfFalseLtLocal:   {code: vm.OpJumpIfFalseLtLocal, ok: true},
	compiler.OpJumpIfFalseLeLocal:   {code: vm.OpJumpIfFalseLeLocal, ok: true},
	compiler.OpForLoopLt:            {code: vm.OpForLoopLt, ok: true},
	compiler.OpForLoopLe:            {code: vm.OpForLoopLe, ok: true},
	compiler.OpOptChain:             {code: vm.OpOptChain, ok: true},
	compiler.OpOptCall:              {code: vm.OpOptCall, ok: true},
	compiler.OpNewObject:            {code: vm.OpNewObject, ok: true},
	compiler.OpNewLiteral:           {code: vm.OpNewLiteral, ok: true},
	compiler.OpNewArray:             {code: vm.OpNewArray, ok: true},
	compiler.OpArrayPush:            {code: vm.OpArrayPush, ok: true},
	compiler.OpArraySpread:          {code: vm.OpArraySpread, ok: true},
	compiler.OpArgPush:              {code: vm.OpArgPush, ok: true},
	compiler.OpArgSpread:            {code: vm.OpArgSpread, ok: true},
	compiler.OpObjectSpread:         {code: vm.OpObjectSpread, ok: true},
	compiler.OpGetProp:              {code: vm.OpGetProp, ok: true},
	compiler.OpGetPropW:             {code: vm.OpGetPropW, ok: true},
	compiler.OpGetPropLocal:         {code: vm.OpGetPropLocal, ok: true},
	compiler.OpTeeGetProp:           {code: vm.OpSetLocalGetProp, ok: true},
	compiler.OpSetProp:              {code: vm.OpSetProp, ok: true},
	compiler.OpDelProp:              {code: vm.OpDelProp, ok: true},
	compiler.OpGetElem:              {code: vm.OpGetElem, ok: true},
	compiler.OpSetElem:              {code: vm.OpSetElem, ok: true},
	compiler.OpSetElemDrop:          {code: vm.OpSetElemDrop, ok: true},
	compiler.OpDelElem:              {code: vm.OpDelElem, ok: true},
	compiler.OpDefineField:          {code: vm.OpDefineField, ok: true},
	compiler.OpDefineElem:           {code: vm.OpDefineElem, ok: true},
	compiler.OpDefineMethod:         {code: vm.OpDefineMethod, ok: true},
	compiler.OpDefineAccessor:       {code: vm.OpDefineAccessor, ok: true},
	compiler.OpDefineAccessorElem:   {code: vm.OpDefineAccessorElem, ok: true},
	compiler.OpDefineClassField:     {code: vm.OpDefineClassField, ok: true},
	compiler.OpGetMethod:            {code: vm.OpLoadMethod, ok: true},
	compiler.OpGetMethodLocal:       {code: vm.OpLoadMethodLocal, ok: true},
	compiler.OpGetPropThis:          {code: vm.OpGetPropThis, ok: true},
	compiler.OpSetPropThis:          {code: vm.OpSetPropThis, ok: true},
	compiler.OpDestructElem:         {code: vm.OpDestructElem, ok: true},
	compiler.OpDestructProp:         {code: vm.OpDestructProp, ok: true},
	compiler.OpObjRest:              {code: vm.OpObjRest, ok: true},
	compiler.OpCheckObject:          {code: vm.OpCheckObject, ok: true},
	compiler.OpRequireCoercible:     {code: vm.OpRequireCoercible, ok: true},
	compiler.OpConcat:               {code: vm.OpConcat, ok: true},
	compiler.OpClosure:              {code: vm.OpClosure, ok: true},
	compiler.OpCall:                 {code: vm.OpCall, ok: true},
	compiler.OpCallSpread:           {code: vm.OpCallSpread, ok: true},
	compiler.OpNew:                  {code: vm.OpNew, ok: true},
	compiler.OpNewSpread:            {code: vm.OpNewSpread, ok: true},
	compiler.OpReturn:               {code: vm.OpReturn, ok: true},
	compiler.OpCtorReturn:           {code: vm.OpCtorReturn, ok: true},
	compiler.OpThis:                 {code: vm.OpThis, ok: true},
	compiler.OpCallee:               {code: vm.OpCallee, ok: true},
	compiler.OpRest:                 {code: vm.OpRest, ok: true},
	compiler.OpArguments:            {code: vm.OpArguments, ok: true},
	compiler.OpClass:                {code: vm.OpClass, ok: true},
	compiler.OpInitStatic:           {code: vm.OpInitStatic, ok: true},
	compiler.OpSetFields:            {code: vm.OpSetFields, ok: true},
	compiler.OpHome:                 {code: vm.OpHome, ok: true},
	compiler.OpSetHome:              {code: vm.OpSetHome, ok: true},
	compiler.OpSuperBind:            {code: vm.OpSuperBind, ok: true},
	compiler.OpSuperCall:            {code: vm.OpSuperCall, ok: true},
	compiler.OpGetSuper:             {code: vm.OpGetSuper, ok: true},
	compiler.OpPutSuper:             {code: vm.OpPutSuper, ok: true},
	compiler.OpNameByKey:            {code: vm.OpNameByKey, ok: true},
	compiler.OpWriteKey:             {code: vm.OpWriteKey, ok: true},
	compiler.OpPushCatch:            {code: vm.OpPushCatch, ok: true},
	compiler.OpPushFinally:          {code: vm.OpPushFinally, ok: true},
	compiler.OpPopTry:               {code: vm.OpPopTry, ok: true},
	compiler.OpThrow:                {code: vm.OpThrow, ok: true},
	compiler.OpThrowType:            {code: vm.OpThrowType, ok: true},
	compiler.OpThrowRange:           {code: vm.OpThrowRange, ok: true},
	compiler.OpThrowReference:       {code: vm.OpThrowReference, ok: true},
	compiler.OpThrowSyntax:          {code: vm.OpThrowSyntax, ok: true},
	compiler.OpThrowUnsupported:     {code: vm.OpThrowUnsupported, ok: true},
	compiler.OpPrivate:              {code: vm.OpPrivate, ok: true},
	compiler.OpNewTarget:            {code: vm.OpNewTarget, ok: true},
	compiler.OpSetLiteralProto:      {code: vm.OpSetLiteralProto, ok: true},
	compiler.OpThrowConst:           {code: vm.OpThrowConst, ok: true},
	compiler.OpForIn:                {code: vm.OpForIn, ok: true},
	compiler.OpGetIter:              {code: vm.OpGetIter, ok: true},
	compiler.OpGetAsyncIter:         {code: vm.OpGetAsyncIter, ok: true},
	compiler.OpIterNext:             {code: vm.OpIterNext, ok: true},
	compiler.OpIterStep:             {code: vm.OpIterStep, ok: true},
	compiler.OpIterClose:            {code: vm.OpIterClose, ok: true},
	compiler.OpIterCloseQuiet:       {code: vm.OpIterCloseQuiet, ok: true},
	compiler.OpIterRest:             {code: vm.OpIterRest, ok: true},
	compiler.OpAsyncClose:           {code: vm.OpAsyncClose, ok: true},
	compiler.OpGeneratorStart:       {code: vm.OpGeneratorStart, ok: true},
	compiler.OpYield:                {code: vm.OpYield, ok: true},
	compiler.OpYieldDrop:            {code: vm.OpYieldDrop, ok: true},
	compiler.OpYieldStar:            {code: vm.OpYieldStar, ok: true},
	compiler.OpDelegateCall:         {code: vm.OpDelegateCall, ok: true},
	compiler.OpDelegateResult:       {code: vm.OpDelegateResult, ok: true},
	compiler.OpAwait:                {code: vm.OpAwait, ok: true},
}
