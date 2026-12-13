package vm

import "math/big"

// ArithOp identifies a binary arithmetic or comparison operator used by fused opcodes.
type ArithOp uint8

const (
	ArithAdd ArithOp = iota
	ArithSub
	ArithMul
	ArithDiv
	ArithMod
	ArithLt
	ArithLe
	ArithGt
	ArithGe
	ArithStrictEq
	ArithStrictNe
)

// OpCode identifies a stack-machine bytecode instruction.
type OpCode uint8

const (
	OpNop OpCode = iota

	// Constants and literals.
	OpUndef
	OpNull
	OpTrue
	OpFalse
	OpUninit
	OpInt
	OpConst

	// Stack manipulation.
	OpPop
	OpDup
	OpDup2
	OpSwap
	OpRot3
	OpRot3Back

	// Locals, globals, cells, and upvalues.
	OpGetLocal
	OpSetLocal
	OpGetLocal2
	OpGetLocalChk
	OpGetGlobal
	OpSetGlobal
	OpGetUpval
	OpSetUpval
	OpGetUpvalChk
	OpNewCell
	OpGetCell
	OpSetCell
	OpGetCellChk

	// Arithmetic, bitwise, and unary operations.
	OpAdd
	OpSub
	OpMul
	OpDiv
	OpMod
	OpPow
	OpNeg
	OpInc
	OpDec
	OpBitNot
	OpBitAnd
	OpBitOr
	OpBitXor
	OpShl
	OpShr
	OpUShr
	OpNot
	OpTypeof
	OpTypeofGlobal
	OpToNumber
	OpToStr

	// Comparisons.
	OpLt
	OpLe
	OpGt
	OpGe
	OpEq
	OpNe
	OpStrictEq
	OpStrictNe
	OpIn
	OpInstanceOf

	// Fused local and immediate operations.
	OpAddI
	OpSubI
	OpMulI
	OpDivI
	OpAddLocal
	OpAddLocalI
	OpSubLocalI
	OpIncLocal
	OpDecLocal
	OpArithI
	OpArithLocalL
	OpArithLocalR
	OpArithLocals
	OpForLoopLt
	OpForLoopLe

	// Control flow.
	OpJump
	OpJumpIfFalse
	OpJumpIfTrue
	OpJumpIfFalseKeep
	OpJumpIfTrueKeep
	OpJumpIfNotNullishKeep
	OpJumpIfNotUndef
	OpJumpUnless
	OpJumpUnlessI
	OpJumpIfFalseLtLocal
	OpJumpIfFalseLeLocal

	// Objects, arrays, strings, and templates.
	OpNewObject
	OpNewArray
	OpArrayPush
	OpGetProp
	OpGetPropLocal
	OpSetProp
	OpDelProp
	OpGetElem
	OpSetElem
	OpSetElemDrop
	OpDelElem
	OpDefineField
	OpDefineElem
	OpDefineMethod
	OpConcat
	OpTemplate

	// Functions, calls, and returns.
	OpClosure
	OpCall
	OpNew
	OpReturn
	OpThis
	OpCallee
	OpRest
	OpArguments

	// Exceptions.
	OpPushCatch
	OpPushFinally
	OpPopTry
	OpThrow
	OpThrowType
	OpThrowRange
	OpThrowReference
	OpThrowSyntax
	OpThrowUnsupported

	// Generators, coroutines, and suspension.
	OpGeneratorStart
	OpYield
	OpYieldDrop
	OpYieldStar
	OpAwait
	OpEntryPause

	// Extended opcodes emitted by compiler (spread, iterators, destructuring,
	// optional chaining, classes, regex, and fused local arithmetic).
	OpLocalStore
	OpAddMulLocals
	OpSubMulLocals
	OpMulAddLocals
	OpMulSubLocals
	OpDot2Locals
	OpGetElemLocalOff
	OpPrepElemLocalOff
	OpSetElemLocalOff
	OpArraySpread
	OpObjectSpread
	OpCallSpread
	OpNewSpread
	OpForIn
	OpGetIter
	OpGetAsyncIter
	OpIterNext
	OpIterStep
	OpIterClose
	OpIterCloseQuiet
	OpIterRest
	OpDestructElem
	OpDestructProp
	OpObjRest
	OpOptChain
	OpOptCall
	OpGetMethod
	OpGetPropW
	OpThrowConst
	OpToKey
	OpToNumeric
	OpCheckObject
	OpRequireCoercible
	OpRegExp
	OpClass
	OpCtorReturn
	OpDefineAccessor
	OpDefineAccessorElem
	OpDefineClassField
	OpInitFields
	OpInitStatic
	OpSetFields
	OpHome
	OpSetHome
	OpSuperBind
	OpSuperCall
	OpGetSuper
	OpPutSuper
	OpNameByKey
	OpWriteKey
	OpAsyncClose
	OpDelegateCall
	OpDelegateResult
	OpSetLocalPop
	OpSetCellPop
	OpSetUpvalPop
)

// Op represents a single decoded bytecode instruction.
type Op struct {
	Code  OpCode
	A     uint32
	B     uint32
	C     uint32
	Imm   int32
	Arith ArithOp
	Flags uint8
}

// Capture describes how a closure captures a variable from its enclosing frame.
type Capture struct {
	Local bool
	Index uint32
}

// ICSlot caches a monomorphic property lookup offset for an object shape.
type ICSlot struct {
	Shape uint32
	Index int32
}

// FuncProto holds the compiled bytecode and metadata for a function.
type FuncProto struct {
	Name     Atom
	Code     []Op
	Params   uint32
	Locals   uint32
	Captures []Capture
	IsAsync  bool
	IsGen    bool
	IsArrow  bool
	IsCtor   bool
	NoExtra  bool
	Source   uint32
	ICSlots  []ICSlot
}

// TemplateSite holds the cooked and raw strings of a tagged template literal.
type TemplateSite struct {
	Cooked []string
	Raw    []string
}

// BigIntConst pairs a constant-pool index with its BigInt value.
type BigIntConst struct {
	Index uint32
	Value *big.Int
}

// Program holds a compiled bytecode module ready to load into a Vm.
type Program struct {
	Consts    []Value
	BigInts   []BigIntConst
	Templates []TemplateSite
	Protos    []*FuncProto
	Globals   []Atom
}

// CallSite describes a source location for stack traces and diagnostics.
type CallSite struct {
	Source uint32
	Offset uint32
}
