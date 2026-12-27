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
	var atomCache []vm.Atom
	if atoms != nil && atoms.Len() > 0 {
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

	// Convert each function prototype and its instruction stream.
	protos := make([]*vm.FuncProto, len(prog.Protos))
	for i, cp := range prog.Protos {
		vp := &vm.FuncProto{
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
			vp.Pos = cp.Meta.Pos
			vp.Sites = cp.Meta.Sites
		}
		if cp.Meta != nil && len(cp.Meta.Callees) > 0 {
			vp.Callees = make([][2]uint32, len(cp.Meta.Callees))
			for j, ce := range cp.Meta.Callees {
				vp.Callees[j] = [2]uint32{ce[0], uint32(mapAtom(compiler.Atom(ce[1])))}
			}
		}
		if cp.Meta != nil && len(cp.Meta.Captures) > 0 {
			vp.Captures = make([]vm.Capture, len(cp.Meta.Captures))
			for j, cap := range cp.Meta.Captures {
				vp.Captures[j] = vm.Capture{Local: cap.Kind == compiler.CaptureCell, Index: cap.Index}
			}
		}
		icLen := len(cp.IC.Slots)
		if cp.Meta != nil && int(cp.Meta.ICLen) > icLen {
			icLen = int(cp.Meta.ICLen)
		}
		if icLen > 0 {
			vp.ICSlots = make([]vm.ICSlot, icLen)
		}
		vp.Code = make([]vm.Op, len(cp.Code))
		for j, cop := range cp.Code {
			vop, err := translateOp(cop, mapAtom)
			if err != nil {
				return nil, err
			}
			if vop.Code == vm.OpGetPropLocal && vm.Atom(vop.B) == v.Names.Length {
				vop.Code = vm.OpGetLenLocal
			}
			vp.Code[j] = vop
		}
		vm.MarkHotLoops(vp.Code)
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

func mapArith(a compiler.Arith) vm.ArithOp {
	switch a {
	case compiler.ArithAdd:
		return vm.ArithAdd
	case compiler.ArithSub:
		return vm.ArithSub
	case compiler.ArithMul:
		return vm.ArithMul
	case compiler.ArithDiv:
		return vm.ArithDiv
	case compiler.ArithLt:
		return vm.ArithLt
	case compiler.ArithLe:
		return vm.ArithLe
	case compiler.ArithGt:
		return vm.ArithGt
	case compiler.ArithGe:
		return vm.ArithGe
	case compiler.ArithStrictEq:
		return vm.ArithStrictEq
	case compiler.ArithStrictNe:
		return vm.ArithStrictNe
	case compiler.ArithMod:
		return vm.ArithMod
	case compiler.ArithBitAnd:
		return vm.ArithBitAnd
	case compiler.ArithBitOr:
		return vm.ArithBitOr
	case compiler.ArithBitXor:
		return vm.ArithBitXor
	case compiler.ArithShl:
		return vm.ArithShl
	case compiler.ArithShr:
		return vm.ArithShr
	case compiler.ArithUShr:
		return vm.ArithUShr
	default:
		return vm.ArithAdd
	}
}

func translateOp(op compiler.Op, mapAtom func(compiler.Atom) vm.Atom) (vm.Op, error) {
	// Copy the operands, arithmetic kind and flags.
	out := vm.Op{
		A:     op.A,
		B:     op.B,
		C:     op.C,
		Imm:   op.I,
		Arith: mapArith(op.Arith),
		Flags: op.Flags,
	}

	// Remap Atom operands carried directly in op.A or op.B.
	switch op.Code {
	case compiler.OpPrivate:
		if op.Flags == compiler.PrivateNew {
			out.A = uint32(mapAtom(compiler.Atom(op.A)))
		}
	case compiler.OpGetProp, compiler.OpGetPropW, compiler.OpSetProp, compiler.OpDelProp,
		compiler.OpDefineField, compiler.OpDefineMethod, compiler.OpDefineAccessor,
		compiler.OpGetMethod, compiler.OpGetMethodLocal, compiler.OpGetPropThis, compiler.OpSetPropThis,
		compiler.OpDestructProp, compiler.OpGetSuper, compiler.OpPutSuper,
		compiler.OpThrowType, compiler.OpThrowRange, compiler.OpThrowReference,
		compiler.OpThrowSyntax, compiler.OpThrowUnsupported, compiler.OpThrowConst:
		out.A = uint32(mapAtom(compiler.Atom(op.A)))
	case compiler.OpBindGlobal:
		out.Flags = uint8(bindingKinds[op.Flags])
	case compiler.OpGetPropLocal, compiler.OpTeeGetProp, compiler.OpGetLocalChk, compiler.OpGetCellChk, compiler.OpGetUpvalChk:
		out.B = uint32(mapAtom(compiler.Atom(op.B)))
	case compiler.OpJumpIfFalseLtLocal, compiler.OpJumpIfFalseLeLocal:
		// The compiler keeps the jump target in A, where patch rewrites it, and
		// packs the two locals into B as a | b<<16. The VM reads the locals
		// from A and B and the target from C.
		out.A = op.B & 0xffff
		out.B = op.B >> 16
		out.C = op.A
	}

	// Look up the VM opcode that matches the compiler opcode.
	code, ok := opCodeTable[op.Code]
	if !ok {
		return vm.Op{}, fmt.Errorf("engine: unmapped compiler opcode %d", op.Code)
	}
	out.Code = code
	if code == vm.OpArithI && out.Arith == vm.ArithMod && out.Imm >= 2 {
		m := vm.RemReciprocal(uint32(out.Imm))
		out.Code, out.A, out.B = vm.OpRemI, uint32(m), uint32(m>>32)
		if op.Flags == compiler.RemStoreLocal {
			out.Code, out.Flags = vm.OpRemIStore, 0
		}
	}
	return out, nil
}

// bindingKinds maps the compiler's flags of OpBindGlobal to the VM's.
var bindingKinds = map[uint8]vm.BindingKind{
	compiler.GlobalLet:   vm.BindingLet,
	compiler.GlobalConst: vm.BindingConst,
	compiler.GlobalVar:   vm.BindingVar,
}

var opCodeTable = map[compiler.OpCode]vm.OpCode{
	compiler.OpNop:                  vm.OpNop,
	compiler.OpUndef:                vm.OpUndef,
	compiler.OpNull:                 vm.OpNull,
	compiler.OpTrue:                 vm.OpTrue,
	compiler.OpFalse:                vm.OpFalse,
	compiler.OpUninit:               vm.OpUninit,
	compiler.OpInt:                  vm.OpInt,
	compiler.OpConst:                vm.OpConst,
	compiler.OpRegExp:               vm.OpRegExp,
	compiler.OpTemplate:             vm.OpTemplate,
	compiler.OpPop:                  vm.OpPop,
	compiler.OpDup:                  vm.OpDup,
	compiler.OpDup2:                 vm.OpDup2,
	compiler.OpSwap:                 vm.OpSwap,
	compiler.OpRot3:                 vm.OpRot3,
	compiler.OpRot3Back:             vm.OpRot3Back,
	compiler.OpGetLocal:             vm.OpGetLocal,
	compiler.OpGetLocal2:            vm.OpGetLocal2,
	compiler.OpGetLocalChk:          vm.OpGetLocalChk,
	compiler.OpSetLocal:             vm.OpSetLocalPop,
	compiler.OpTeeLocal:             vm.OpSetLocal,
	compiler.OpLocalStore:           vm.OpLocalStore,
	compiler.OpNewCell:              vm.OpNewCell,
	compiler.OpGetCell:              vm.OpGetCell,
	compiler.OpGetCellChk:           vm.OpGetCellChk,
	compiler.OpSetCell:              vm.OpSetCellPop,
	compiler.OpGetUpval:             vm.OpGetUpval,
	compiler.OpGetUpvalChk:          vm.OpGetUpvalChk,
	compiler.OpSetUpval:             vm.OpSetUpvalPop,
	compiler.OpGetGlobal:            vm.OpGetGlobal,
	compiler.OpTypeofGlobal:         vm.OpTypeofGlobal,
	compiler.OpSetGlobal:            vm.OpSetGlobal,
	compiler.OpDeclareGlobal:        vm.OpDeclareGlobal,
	compiler.OpBindGlobal:           vm.OpBindGlobal,
	compiler.OpAdd:                  vm.OpAdd,
	compiler.OpSub:                  vm.OpSub,
	compiler.OpMul:                  vm.OpMul,
	compiler.OpDiv:                  vm.OpDiv,
	compiler.OpMod:                  vm.OpMod,
	compiler.OpPow:                  vm.OpPow,
	compiler.OpAddI:                 vm.OpAddI,
	compiler.OpSubI:                 vm.OpSubI,
	compiler.OpMulI:                 vm.OpMulI,
	compiler.OpDivI:                 vm.OpDivI,
	compiler.OpAddLocal:             vm.OpAddLocal,
	compiler.OpAddLocalI:            vm.OpAddLocalI,
	compiler.OpArithLocalI:          vm.OpArithLocalI,
	compiler.OpSubLocalI:            vm.OpSubLocalI,
	compiler.OpIncLocal:             vm.OpIncLocal,
	compiler.OpDecLocal:             vm.OpDecLocal,
	compiler.OpArithI:               vm.OpArithI,
	compiler.OpArithLocalL:          vm.OpArithLocalL,
	compiler.OpArithLocalR:          vm.OpArithLocalR,
	compiler.OpArithK:               vm.OpArithK,
	compiler.OpConstArithLocal:      vm.OpConstArithLocal,
	compiler.OpGetElemConcat:        vm.OpGetElemConcat,
	compiler.OpArithLocals:          vm.OpArithLocals,
	compiler.OpArithSetLocal:        vm.OpArithSetLocal,
	compiler.OpAddMulLocals:         vm.OpAddMulLocals,
	compiler.OpSubMulLocals:         vm.OpSubMulLocals,
	compiler.OpMulAddLocals:         vm.OpMulAddLocals,
	compiler.OpMulSubLocals:         vm.OpMulSubLocals,
	compiler.OpDot2Locals:           vm.OpDot2Locals,
	compiler.OpGetElemLocalOff:      vm.OpGetElemLocalOff,
	compiler.OpPrepElemLocalOff:     vm.OpPrepElemLocalOff,
	compiler.OpSetElemLocalOff:      vm.OpSetElemLocalOff,
	compiler.OpBitAnd:               vm.OpBitAnd,
	compiler.OpBitOr:                vm.OpBitOr,
	compiler.OpBitXor:               vm.OpBitXor,
	compiler.OpShl:                  vm.OpShl,
	compiler.OpShr:                  vm.OpShr,
	compiler.OpUShr:                 vm.OpUShr,
	compiler.OpNeg:                  vm.OpNeg,
	compiler.OpInc:                  vm.OpInc,
	compiler.OpDec:                  vm.OpDec,
	compiler.OpBitNot:               vm.OpBitNot,
	compiler.OpNot:                  vm.OpNot,
	compiler.OpTypeof:               vm.OpTypeof,
	compiler.OpToNumber:             vm.OpToNumber,
	compiler.OpToNumeric:            vm.OpToNumeric,
	compiler.OpToStr:                vm.OpToStr,
	compiler.OpToKey:                vm.OpToKey,
	compiler.OpLt:                   vm.OpLt,
	compiler.OpLe:                   vm.OpLe,
	compiler.OpGt:                   vm.OpGt,
	compiler.OpGe:                   vm.OpGe,
	compiler.OpEq:                   vm.OpEq,
	compiler.OpNe:                   vm.OpNe,
	compiler.OpStrictEq:             vm.OpStrictEq,
	compiler.OpStrictNe:             vm.OpStrictNe,
	compiler.OpIn:                   vm.OpIn,
	compiler.OpInstanceOf:           vm.OpInstanceOf,
	compiler.OpJump:                 vm.OpJump,
	compiler.OpJumpIfFalse:          vm.OpJumpIfFalse,
	compiler.OpJumpIfTrue:           vm.OpJumpIfTrue,
	compiler.OpJumpIfFalseKeep:      vm.OpJumpIfFalseKeep,
	compiler.OpJumpIfTrueKeep:       vm.OpJumpIfTrueKeep,
	compiler.OpJumpIfNotNullishKeep: vm.OpJumpIfNotNullishKeep,
	compiler.OpJumpIfNotUndef:       vm.OpJumpIfNotUndef,
	compiler.OpJumpIfUnwalked:       vm.OpJumpIfUnwalked,
	compiler.OpUnpackArray:          vm.OpUnpackArray,
	compiler.OpJumpIfEntries:        vm.OpJumpIfEntries,
	compiler.OpJumpNullish:          vm.OpJumpNullish,
	compiler.OpJumpUnless:           vm.OpJumpUnless,
	compiler.OpJumpUnlessI:          vm.OpJumpUnlessI,
	compiler.OpJumpIfFalseLtLocal:   vm.OpJumpIfFalseLtLocal,
	compiler.OpJumpIfFalseLeLocal:   vm.OpJumpIfFalseLeLocal,
	compiler.OpForLoopLt:            vm.OpForLoopLt,
	compiler.OpForLoopLe:            vm.OpForLoopLe,
	compiler.OpOptChain:             vm.OpOptChain,
	compiler.OpOptCall:              vm.OpOptCall,
	compiler.OpNewObject:            vm.OpNewObject,
	compiler.OpNewLiteral:           vm.OpNewLiteral,
	compiler.OpNewArray:             vm.OpNewArray,
	compiler.OpArrayPush:            vm.OpArrayPush,
	compiler.OpArraySpread:          vm.OpArraySpread,
	compiler.OpArgPush:              vm.OpArgPush,
	compiler.OpArgSpread:            vm.OpArgSpread,
	compiler.OpObjectSpread:         vm.OpObjectSpread,
	compiler.OpGetProp:              vm.OpGetProp,
	compiler.OpGetPropW:             vm.OpGetPropW,
	compiler.OpGetPropLocal:         vm.OpGetPropLocal,
	compiler.OpTeeGetProp:           vm.OpSetLocalGetProp,
	compiler.OpSetProp:              vm.OpSetProp,
	compiler.OpDelProp:              vm.OpDelProp,
	compiler.OpGetElem:              vm.OpGetElem,
	compiler.OpSetElem:              vm.OpSetElem,
	compiler.OpSetElemDrop:          vm.OpSetElemDrop,
	compiler.OpDelElem:              vm.OpDelElem,
	compiler.OpDefineField:          vm.OpDefineField,
	compiler.OpDefineElem:           vm.OpDefineElem,
	compiler.OpDefineMethod:         vm.OpDefineMethod,
	compiler.OpDefineAccessor:       vm.OpDefineAccessor,
	compiler.OpDefineAccessorElem:   vm.OpDefineAccessorElem,
	compiler.OpDefineClassField:     vm.OpDefineClassField,
	compiler.OpGetMethod:            vm.OpLoadMethod,
	compiler.OpGetMethodLocal:       vm.OpLoadMethodLocal,
	compiler.OpGetPropThis:          vm.OpGetPropThis,
	compiler.OpSetPropThis:          vm.OpSetPropThis,
	compiler.OpDestructElem:         vm.OpDestructElem,
	compiler.OpDestructProp:         vm.OpDestructProp,
	compiler.OpObjRest:              vm.OpObjRest,
	compiler.OpCheckObject:          vm.OpCheckObject,
	compiler.OpRequireCoercible:     vm.OpRequireCoercible,
	compiler.OpConcat:               vm.OpConcat,
	compiler.OpClosure:              vm.OpClosure,
	compiler.OpCall:                 vm.OpCall,
	compiler.OpCallSpread:           vm.OpCallSpread,
	compiler.OpNew:                  vm.OpNew,
	compiler.OpNewSpread:            vm.OpNewSpread,
	compiler.OpReturn:               vm.OpReturn,
	compiler.OpCtorReturn:           vm.OpCtorReturn,
	compiler.OpThis:                 vm.OpThis,
	compiler.OpCallee:               vm.OpCallee,
	compiler.OpRest:                 vm.OpRest,
	compiler.OpArguments:            vm.OpArguments,
	compiler.OpClass:                vm.OpClass,
	compiler.OpInitStatic:           vm.OpInitStatic,
	compiler.OpSetFields:            vm.OpSetFields,
	compiler.OpHome:                 vm.OpHome,
	compiler.OpSetHome:              vm.OpSetHome,
	compiler.OpSuperBind:            vm.OpSuperBind,
	compiler.OpSuperCall:            vm.OpSuperCall,
	compiler.OpGetSuper:             vm.OpGetSuper,
	compiler.OpPutSuper:             vm.OpPutSuper,
	compiler.OpNameByKey:            vm.OpNameByKey,
	compiler.OpWriteKey:             vm.OpWriteKey,
	compiler.OpPushCatch:            vm.OpPushCatch,
	compiler.OpPushFinally:          vm.OpPushFinally,
	compiler.OpPopTry:               vm.OpPopTry,
	compiler.OpThrow:                vm.OpThrow,
	compiler.OpThrowType:            vm.OpThrowType,
	compiler.OpThrowRange:           vm.OpThrowRange,
	compiler.OpThrowReference:       vm.OpThrowReference,
	compiler.OpThrowSyntax:          vm.OpThrowSyntax,
	compiler.OpThrowUnsupported:     vm.OpThrowUnsupported,
	compiler.OpPrivate:              vm.OpPrivate,
	compiler.OpNewTarget:            vm.OpNewTarget,
	compiler.OpSetLiteralProto:      vm.OpSetLiteralProto,
	compiler.OpThrowConst:           vm.OpThrowConst,
	compiler.OpForIn:                vm.OpForIn,
	compiler.OpGetIter:              vm.OpGetIter,
	compiler.OpGetAsyncIter:         vm.OpGetAsyncIter,
	compiler.OpIterNext:             vm.OpIterNext,
	compiler.OpIterStep:             vm.OpIterStep,
	compiler.OpIterClose:            vm.OpIterClose,
	compiler.OpIterCloseQuiet:       vm.OpIterCloseQuiet,
	compiler.OpIterRest:             vm.OpIterRest,
	compiler.OpAsyncClose:           vm.OpAsyncClose,
	compiler.OpGeneratorStart:       vm.OpGeneratorStart,
	compiler.OpYield:                vm.OpYield,
	compiler.OpYieldDrop:            vm.OpYieldDrop,
	compiler.OpYieldStar:            vm.OpYieldStar,
	compiler.OpDelegateCall:         vm.OpDelegateCall,
	compiler.OpDelegateResult:       vm.OpDelegateResult,
	compiler.OpAwait:                vm.OpAwait,
}
