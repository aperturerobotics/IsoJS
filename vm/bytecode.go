package vm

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
