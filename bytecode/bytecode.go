// Package bytecode defines the VM instruction set, compiled program representation,
// and inline cache slot assignment.
package bytecode

import (
	"math"
	"math/big"

	psstrings "github.com/aperturerobotics/isojs/strings"
	"github.com/aperturerobotics/isojs/value"
)

// Class constructor kind tags.
const (
	ClassNone    uint8 = 0
	ClassBase    uint8 = 1
	ClassDerived uint8 = 2
)

// Iterator protocol kind tags.
const (
	IterForOf       uint8 = 0
	IterForAwait    uint8 = 1
	IterDestructure uint8 = 2
	IterDelegate    uint8 = 3
)

// Generator / async-generator delegation request tags.
const (
	ReqNext   uint8 = 0
	ReqReturn uint8 = 1
	ReqThrow  uint8 = 2
)

// Delegate flags used by DelegateCall and DelegateResult.
const (
	DelegateAsync uint8 = 4
	DelegateNoArg uint8 = 8
)

// LocalStore fused operation tags.
const (
	LocalOpAdd     uint8 = 0
	LocalOpSub     uint8 = 1
	LocalOpMul     uint8 = 2
	LocalOpDiv     uint8 = 3
	LocalOpAddI    uint8 = 4
	LocalOpSubI    uint8 = 5
	LocalOpSubImm  uint8 = 6
	LocalOpMulI    uint8 = 7
	LocalOpDivI    uint8 = 8
	LocalOpGetElem uint8 = 9
)

// ProgramSourceTag identifies bytecode compiled from user source.
const ProgramSourceTag uint32 = 0

// Arith identifies arithmetic and comparison operations eligible for immediate/local fusion.
type Arith uint8

const (
	ArithAdd Arith = iota
	ArithSub
	ArithMul
	ArithDiv
	ArithLt
	ArithLe
)

// IsComparison reports whether a is a relational comparison (Lt or Le).
func (a Arith) IsComparison() bool {
	return a == ArithLt || a == ArithLe
}

// ArithOf maps a binary opcode to its corresponding Arith tag, if fusible.
func ArithOf(kind OpKind) (Arith, bool) {
	switch kind {
	case OpAdd:
		return ArithAdd, true
	case OpSub:
		return ArithSub, true
	case OpMul:
		return ArithMul, true
	case OpDiv:
		return ArithDiv, true
	case OpLt:
		return ArithLt, true
	case OpLe:
		return ArithLe, true
	default:
		return 0, false
	}
}

// CaptureKind distinguishes whether a closure captures a parent local cell or parent upvalue.
type CaptureKind uint8

const (
	// CaptureCell captures a heap cell slot from the enclosing function frame.
	CaptureCell CaptureKind = iota
	// CaptureUpval captures an upvalue slot from the enclosing closure.
	CaptureUpval
)

// Capture describes one captured variable in a function prototype.
type Capture struct {
	Kind CaptureKind
	Slot uint32
}

// OpKind identifies the opcode of a bytecode instruction.
type OpKind uint16

const (
	OpNop OpKind = iota
	// Stack & constants
	OpUndef
	OpNull
	OpTrue
	OpFalse
	OpUninit
	OpInt
	OpConst
	OpPop
	OpDup
	OpDup2
	OpSwap
	OpRot3
	OpRot3Back
	// Locals, cells, upvalues, globals
	OpGetLocal
	OpGetLocal2
	OpGetLocalChk
	OpSetLocal
	OpNewCell
	OpGetCell
	OpGetCellChk
	OpSetCell
	OpGetUpval
	OpGetUpvalChk
	OpSetUpval
	OpGetGlobal
	OpTypeofGlobal
	// Arithmetic, bitwise, logical, comparison
	OpAdd
	OpSub
	OpMul
	OpDiv
	OpMod
	OpPow
	OpBitAnd
	OpBitOr
	OpBitXor
	OpShl
	OpShr
	OpUShr
	OpEq
	OpNe
	OpStrictEq
	OpStrictNe
	OpLt
	OpLe
	OpGt
	OpGe
	OpIn
	OpInstanceOf
	OpNeg
	OpNot
	OpBitNot
	OpTypeof
	OpToNumber
	OpToNumeric
	OpToStr
	OpToKey
	OpInc
	OpDec
	// Fused arithmetic, local, and loop instructions
	OpAddI
	OpSubI
	OpMulI
	OpDivI
	OpArithI
	OpAddLocal
	OpAddLocalI
	OpSubLocalI
	OpIncLocal
	OpDecLocal
	OpArithLocalL
	OpArithLocalR
	OpArithLocals
	OpLocalStore
	OpMulAddLocals
	OpMulSubLocals
	OpAddMulLocals
	OpSubMulLocals
	OpDot2Locals
	OpGetElemLocalOff
	OpPrepElemLocalOff
	OpSetElemLocalOff
	OpForLoopLt
	OpForLoopLe
	// Control flow & jumps
	OpJump
	OpJumpIfFalse
	OpJumpIfTrue
	OpJumpUnless
	OpJumpUnlessI
	OpJumpIfFalseLtLocal
	OpJumpIfFalseLeLocal
	OpJumpIfFalseKeep
	OpJumpIfTrueKeep
	OpJumpIfNotNullishKeep
	OpJumpIfNotUndef
	OpOptChain
	OpOptCall
	// Exceptions
	OpPushCatch
	OpPushFinally
	OpPopTry
	OpThrow
	OpThrowConst
	OpThrowRange
	OpThrowReference
	OpThrowSyntax
	OpThrowType
	OpThrowUnsupported
	// Properties, elements, objects, arrays, templates, regex
	OpNewObject
	OpNewArray
	OpArrayPush
	OpArraySpread
	OpObjectSpread
	OpObjRest
	OpGetProp
	OpGetPropLocal
	OpGetPropW
	OpSetProp
	OpDelProp
	OpGetElem
	OpSetElem
	OpSetElemDrop
	OpDelElem
	OpDefineField
	OpDefineElem
	OpDefineAccessor
	OpDefineAccessorElem
	OpDefineMethod
	OpDefineClassField
	OpDestructProp
	OpDestructElem
	OpRequireCoercible
	OpCheckObject
	OpNameByKey
	OpWriteKey
	OpConcat
	OpTemplate
	OpRegExp
	// Functions, calls, closures, this, arguments, classes, super
	OpClosure
	OpCall
	OpCallSpread
	OpNew
	OpNewSpread
	OpGetMethod
	OpReturn
	OpCtorReturn
	OpThis
	OpCallee
	OpArguments
	OpRest
	OpClass
	OpHome
	OpSetHome
	OpSetFields
	OpInitFields
	OpInitStatic
	OpGetSuper
	OpPutSuper
	OpSuperCall
	OpSuperBind
	// Iterators, generators, async
	OpForIn
	OpGetIter
	OpGetAsyncIter
	OpIterNext
	OpIterStep
	OpIterRest
	OpIterClose
	OpIterCloseQuiet
	OpGeneratorStart
	OpYield
	OpYieldDrop
	OpYieldStar
	OpAwait
	OpDelegateCall
	OpDelegateResult
	OpAsyncClose
)

// Op is a compact bytecode instruction with up to three scalar operands.
// Field meanings depend on Kind:
//   - Jump targets are stored in A (or B/C when preceding operands exist).
//   - Signed immediates (Int, AddI, SubI, MulI, DivI, ArithI, JumpUnlessI, AddLocalI, SubLocalI,
//     GetElemLocalOff, PrepElemLocalOff, SetElemLocalOff) use Imm (int32).
//   - Arith / flags / sub-opcodes use Tag (uint8) and Flag (bool).
//   - Atoms, slot indices, and counts use A, B, C (uint32).
type Op struct {
	Kind OpKind
	Tag  uint8
	Flag bool
	Imm  int32
	A    uint32
	B    uint32
	C    uint32
}

// IC stores inline cache slots for property/method lookups in a FuncProto.
type IC struct {
	Slots []uint64
}

// NewIC allocates an inline cache with n slots.
func NewIC(n int) IC {
	if n == 0 {
		return IC{}
	}
	return IC{Slots: make([]uint64, n)}
}

// TemplateSite holds the cooked and raw constant values for a tagged template literal.
type TemplateSite struct {
	Cooked []value.Value
	Raw    []value.Value
}

// CalleeInfo records the source name of a call site at a bytecode offset.
type CalleeInfo struct {
	PC   uint32
	Name string
}

// MemberSite records the object and key source offsets for a member access instruction.
type MemberSite struct {
	PC     uint32
	Object uint32
	Key    uint32
}

// SourceRange records a [Start, End) byte range in the original source text.
type SourceRange struct {
	Start uint32
	End   uint32
}

// ProtoMeta holds cold metadata for a compiled function prototype.
type ProtoMeta struct {
	Pos      []uint32
	Captures []Capture
	Callees  []CalleeInfo
	Sites    []MemberSite
	Text     *SourceRange
	ICLen    uint32
}

// FuncProto is a compiled function, method, class initializer, or top-level program prototype.
type FuncProto struct {
	IC            IC
	Code          []Op
	Meta          *ProtoMeta
	Name          psstrings.Atom
	NParams       uint32
	Length        uint32
	NLocals       uint32
	SourceTag     uint32
	IsAsync       bool
	IsGenerator   bool
	IsArrow       bool
	IsProgram     bool
	IsModuleEntry bool
	Class         uint8
	Home          bool
	NeedsExtra    bool
	Implicit      bool
}

// BigIntConst binds a constant pool index to its parsed arbitrary-precision integer value.
type BigIntConst struct {
	Index uint32
	Value *big.Int
}

// Program is the compiled bytecode bundle returned by Compile.
type Program struct {
	Protos           []*FuncProto
	Consts           []value.Value
	BigInts          []BigIntConst
	Globals          []psstrings.Atom
	Templates        []TemplateSite
	NamesConstructor bool
}

// AssignICSlots assigns sequential inline cache slot indices to property and method
// access instructions in code, returning the total number of slots assigned.
func AssignICSlots(code []Op) uint32 {
	// Walk instructions and stamp each inline-cached access with a unique slot index.
	var next uint32
	for i := range code {
		switch code[i].Kind {
		case OpGetProp, OpSetProp, OpGetMethod:
			code[i].B = next
			next++
		}
	}
	return next
}

// JSRem computes the ECMAScript floating-point remainder (a % b).
func JSRem(a, b float64) float64 {
	return math.Mod(a, b)
}
