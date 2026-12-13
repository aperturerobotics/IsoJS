// Package compiler parses JavaScript and TypeScript into Isojs bytecode.
package compiler

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// DiagnosticKind classifies compilation errors.
type DiagnosticKind uint8

const (
	// DiagnosticParseError indicates a lexical or syntactic error.
	DiagnosticParseError DiagnosticKind = iota
	// DiagnosticUnsupportedSyntax indicates valid JS/TS syntax outside the supported subset.
	DiagnosticUnsupportedSyntax
	// DiagnosticExecutionFailure indicates a static semantic or limit failure.
	DiagnosticExecutionFailure
)

// String returns a human-readable name for the diagnostic kind.
func (k DiagnosticKind) String() string {
	switch k {
	case DiagnosticParseError:
		return "ParseError"
	case DiagnosticUnsupportedSyntax:
		return "UnsupportedSyntax"
	case DiagnosticExecutionFailure:
		return "ExecutionFailure"
	default:
		return "Unknown"
	}
}

// CompileError describes a failure during parsing, validation, or bytecode emission.
type CompileError struct {
	Kind    DiagnosticKind
	Message string
	Offset  *uint32
}

// Error implements the error interface.
func (e *CompileError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

const (
	// DefaultMaxSourceBytes is the default maximum source size (256 KiB).
	DefaultMaxSourceBytes = 256 * 1024

	// MaxNesting bounds the recursion depth of parsing, analysis, and compilation.
	MaxNesting = 2000

	// SupportedSyntax summarizes the supported language subset for error diagnostics.
	SupportedSyntax = "This is a restricted JavaScript-like language. Supported: plain and async functions, data literals, destructuring, standard control flow, await and Promise, and built-ins such as Array, Object, Math, JSON, Date, RegExp, Map, Set, and URL. Unsupported: private class members and custom Symbols."

	// DelegateAsync marks an async yield* delegation step.
	DelegateAsync uint8 = 4
	// DelegateNoArg marks a yield* delegation step with no forwarded argument.
	DelegateNoArg uint8 = 8

	// ClassBase indicates a class with no extends clause.
	ClassBase uint8 = 1
	// ClassDerived indicates a class with an extends clause.
	ClassDerived uint8 = 2

	// Iterator closing / iteration kind flags.
	IterForOf       uint8 = 0
	IterForAwait    uint8 = 1
	IterDestructure uint8 = 2
	IterDelegate    uint8 = 3

	// ProgramSourceTag identifies top-level program prototypes.
	ProgramSourceTag uint32 = 0

	// Generator/iterator protocol request kinds.
	ReqNext   uint8 = 0
	ReqReturn uint8 = 1
	ReqThrow  uint8 = 2

	// Register-destination OpLocalStore operation kinds.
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

	// maxBigIntBits caps BigInt literal magnitude during compilation, matching builtins/bigint.
	maxBigIntBits = (1 << 20) - 64

	// maxConstFoldDepth and maxConstFoldNodes bound compile-time constant evaluation.
	maxConstFoldDepth = 64
	maxConstFoldNodes = 256
)

// Atom is an interned string identifier.
type Atom uint32

// Strings interns identifier and property names into dense Atom IDs.
type Strings struct {
	list  []string
	index map[string]Atom
}

// NewStrings creates an empty string interning table.
func NewStrings() *Strings {
	return &Strings{
		index: make(map[string]Atom),
	}
}

// Intern returns the Atom for s, inserting it if not already present.
func (s *Strings) Intern(str string) Atom {
	// Return existing atom or append a new interned entry.
	if s.index == nil {
		s.index = make(map[string]Atom)
	}
	if a, ok := s.index[str]; ok {
		return a
	}
	a := Atom(len(s.list))
	s.list = append(s.list, str)
	s.index[str] = a
	return a
}

// Text returns the string associated with atom a, or empty string if out of range.
func (s *Strings) Text(a Atom) string {
	if int(a) < 0 || int(a) >= len(s.list) {
		return ""
	}
	return s.list[a]
}

// Len returns the number of interned strings.
func (s *Strings) Len() int {
	return len(s.list)
}

// Atoms returns a copy of all interned strings in Atom order.
func Atoms(s *Strings) []string {
	// Copy interned strings in Atom order.
	if s == nil {
		return nil
	}
	out := make([]string, len(s.list))
	copy(out, s.list)
	return out
}

// ValueKind tags a constant pool Value.
type ValueKind uint8

const (
	ValueUndef ValueKind = iota
	ValueNull
	ValueBool
	ValueNum
	ValueStr
)

// Value represents a compile-time constant stored in Program.Consts.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	Str  string
}

// UndefValue returns an undefined constant Value.
func UndefValue() Value { return Value{Kind: ValueUndef} }

// NullValue returns a null constant Value.
func NullValue() Value { return Value{Kind: ValueNull} }

// BoolValue returns a boolean constant Value.
func BoolValue(b bool) Value { return Value{Kind: ValueBool, Bool: b} }

// NumValue returns a numeric constant Value with canonical NaN bit pattern.
func NumValue(n float64) Value {
	if math.IsNaN(n) {
		n = math.NaN()
	}
	return Value{Kind: ValueNum, Num: n}
}

// StrValue returns a string constant Value.
func StrValue(s string) Value { return Value{Kind: ValueStr, Str: s} }

// NumToString formats a JavaScript number according to ECMAScript Number::toString.
func NumToString(n float64) string {
	// Handle NaN, signed zero, infinities, and finite floats.
	if math.IsNaN(n) {
		return "NaN"
	}
	if n == 0 {
		return "0"
	}
	if math.IsInf(n, 1) {
		return "Infinity"
	}
	if math.IsInf(n, -1) {
		return "-Infinity"
	}
	return strconv.FormatFloat(n, 'g', -1, 64)
}

// Hint represents a primitive coercion hint (ToPrimitive).
type Hint uint8

const (
	HintDefault Hint = iota
	HintNumber
	HintString
)

// Site identifies which sub-expression of a member or call operation owns an error site.
type Site uint8

const (
	SiteObject Site = iota
	SiteKey
	SiteCallee
	SiteTarget
)

// Arith identifies an arithmetic or comparison operation eligible for fused instructions.
type Arith uint8

const (
	ArithNone Arith = iota
	ArithAdd
	ArithSub
	ArithMul
	ArithDiv
	ArithLt
	ArithLe
)

// IsComparison reports whether a is a relational comparison.
func (a Arith) IsComparison() bool {
	return a == ArithLt || a == ArithLe
}

// ArithOf maps a bytecode OpCode to its corresponding Arith tag, if fusible.
func ArithOf(op OpCode) (Arith, bool) {
	switch op {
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
		return ArithNone, false
	}
}

// CaptureKind describes how a closure captures a binding from its enclosing function.
type CaptureKind uint8

const (
	// CaptureCell captures a cell local directly from the enclosing frame.
	CaptureCell CaptureKind = iota
	// CaptureUpval forwards an upvalue from the enclosing closure.
	CaptureUpval
)

// Capture describes one captured upvalue slot in a function prototype.
type Capture struct {
	Kind  CaptureKind
	Index uint32
}

// OpCode enumerates all bytecode instructions emitted by the compiler.
type OpCode uint16

const (
	OpNop OpCode = iota
	OpUndef
	OpNull
	OpTrue
	OpFalse
	OpUninit
	OpInt
	OpConst
	OpRegExp
	OpTemplate

	// Stack manipulation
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
	OpLocalStore
	OpNewCell
	OpGetCell
	OpGetCellChk
	OpSetCell
	OpGetUpval
	OpGetUpvalChk
	OpSetUpval
	OpGetGlobal
	OpTypeofGlobal

	// Properties and elements
	OpGetProp
	OpGetPropLocal
	OpGetPropW
	OpSetProp
	OpDelProp
	OpGetElem
	OpGetElemLocalOff
	OpPrepElemLocalOff
	OpSetElem
	OpSetElemDrop
	OpSetElemLocalOff
	OpDelElem
	OpGetMethod
	OpDefineField
	OpDefineElem
	OpDefineMethod
	OpDefineAccessor
	OpDefineAccessorElem
	OpDefineClassField
	OpInitFields
	OpInitStatic
	OpSetFields
	OpDestructProp
	OpDestructElem
	OpObjRest
	OpObjectSpread
	OpToKey
	OpWriteKey
	OpNameByKey
	OpCheckObject
	OpRequireCoercible

	// Arrays and objects
	OpNewArray
	OpArrayPush
	OpArraySpread
	OpNewObject

	// Arithmetic, bitwise, comparison, logical, unary
	OpAdd
	OpAddI
	OpAddLocal
	OpAddLocalI
	OpAddMulLocals
	OpSub
	OpSubI
	OpSubLocalI
	OpSubMulLocals
	OpMul
	OpMulI
	OpMulAddLocals
	OpMulSubLocals
	OpDiv
	OpDivI
	OpMod
	OpPow
	OpArithI
	OpArithLocalL
	OpArithLocalR
	OpArithLocals
	OpDot2Locals
	OpBitAnd
	OpBitOr
	OpBitXor
	OpBitNot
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
	OpTypeof
	OpToNumber
	OpToNumeric
	OpToStr
	OpConcat
	OpInc
	OpDec
	OpIncLocal
	OpDecLocal

	// Control flow and loops
	OpJump
	OpJumpIfFalse
	OpJumpIfFalseKeep
	OpJumpIfTrue
	OpJumpIfTrueKeep
	OpJumpIfNotNullishKeep
	OpJumpIfNotUndef
	OpJumpUnless
	OpJumpUnlessI
	OpJumpIfFalseLtLocal
	OpJumpIfFalseLeLocal
	OpForLoopLt
	OpForLoopLe

	// Calls, constructors, closures, classes, super
	OpCall
	OpCallSpread
	OpOptCall
	OpOptChain
	OpCallee
	OpNew
	OpNewSpread
	OpClosure
	OpClass
	OpThis
	OpArguments
	OpRest
	OpHome
	OpSetHome
	OpSuperBind
	OpSuperCall
	OpGetSuper
	OpPutSuper
	OpReturn
	OpCtorReturn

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

	// Iterators, generators, async
	OpForIn
	OpGetIter
	OpGetAsyncIter
	OpIterNext
	OpIterStep
	OpIterRest
	OpIterClose
	OpIterCloseQuiet
	OpAsyncClose
	OpGeneratorStart
	OpYield
	OpYieldDrop
	OpYieldStar
	OpDelegateCall
	OpDelegateResult
	OpAwait
)

// Op is a single bytecode instruction with its operands.
type Op struct {
	Code  OpCode
	A     uint32
	B     uint32
	C     uint32
	I     int32
	Arith Arith
	Flags uint8
}

// Ic stores inline-cache slot indices allocated for a prototype.
type Ic struct {
	Slots []uint32
}

// NewIc allocates an inline-cache table of size n.
func NewIc(n int) Ic {
	if n <= 0 {
		return Ic{}
	}
	return Ic{Slots: make([]uint32, n)}
}

// AssignICSlots assigns sequential inline-cache slot indices to property-access instructions
// in code and returns the total number of slots allocated.
func AssignICSlots(code []Op) uint32 {
	var next uint32
	for i := range code {
		switch code[i].Code {
		case OpGetProp, OpGetPropW, OpSetProp, OpGetMethod:
			code[i].B = next
			next++
		case OpGetPropLocal:
			code[i].C = next
			next++
		}
	}
	return next
}

// TemplateSite holds the cooked and raw strings for a tagged template literal.
type TemplateSite struct {
	Cooked      []string
	CookedValid []bool
	Raw         []string
}

// ProtoMeta holds out-of-line metadata for a compiled function prototype.
type ProtoMeta struct {
	Pos      []uint32
	Captures []Capture
	Callees  [][2]uint32
	Sites    [][3]uint32
	Text     *[2]uint32
	ICLen    uint32
}

// FuncProto is a compiled function, method, arrow, or top-level program prototype.
type FuncProto struct {
	IC            Ic
	Code          []Op
	Meta          *ProtoMeta
	Name          Atom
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

// Program is the output of compiling a JavaScript or TypeScript source unit.
type Program struct {
	Protos  []*FuncProto
	Consts  []Value
	BigInts []*big.Int
	// BigIntSlots holds, for each BigInts entry, the Consts slot reserved for
	// it; the loader replaces that placeholder with the BigInt value.
	BigIntSlots      []uint32
	Globals          []Atom
	Templates        []TemplateSite
	NamesConstructor bool
}

// --- Exported capability-contract helpers ---

// Add emits an addition or constant-folded add instruction onto code.
func Add(code *[]Op, imm *int32) int {
	if imm != nil {
		*code = append(*code, Op{Code: OpAddI, I: *imm})
	} else {
		*code = append(*code, Op{Code: OpAdd})
	}
	return len(*code) - 1
}

// ArithOp emits a fused arithmetic/comparison instruction for the given Arith kind.
func ArithOp(code *[]Op, kind Arith, imm *int32) int {
	if imm != nil {
		switch kind {
		case ArithAdd:
			*code = append(*code, Op{Code: OpAddI, I: *imm})
		case ArithSub:
			*code = append(*code, Op{Code: OpSubI, I: *imm})
		case ArithMul:
			*code = append(*code, Op{Code: OpMulI, I: *imm})
		case ArithDiv:
			*code = append(*code, Op{Code: OpDivI, I: *imm})
		default:
			*code = append(*code, Op{Code: OpArithI, Arith: kind, I: *imm})
		}
		return len(*code) - 1
	}
	var op OpCode
	switch kind {
	case ArithAdd:
		op = OpAdd
	case ArithSub:
		op = OpSub
	case ArithMul:
		op = OpMul
	case ArithDiv:
		op = OpDiv
	case ArithLt:
		op = OpLt
	case ArithLe:
		op = OpLe
	default:
		op = OpNop
	}
	*code = append(*code, Op{Code: op})
	return len(*code) - 1
}

// ArrayLen returns the static element count of an array literal slice (0 if spread is present).
func ArrayLen(elements []Expr) (uint32, bool) {
	for _, el := range elements {
		if el != nil {
			if _, isSpread := el.(*SpreadExpr); isSpread {
				return 0, false
			}
		}
	}
	return uint32(len(elements)), true
}

// AsyncClose emits an OpAsyncClose instruction for the given iterator local slot.
func AsyncClose(code *[]Op, slot uint32) int {
	*code = append(*code, Op{Code: OpAsyncClose, A: slot})
	return len(*code) - 1
}

// Callee extracts a human-readable callee name from an expression for call-site metadata.
func Callee(e Expr) string {
	switch n := unwrapParens(e).(type) {
	case *IdentExpr:
		return n.Name
	case *MemberExpr:
		if !n.Computed {
			if id, ok := n.Property.(*IdentExpr); ok {
				return id.Name
			}
		}
		return ""
	default:
		return ""
	}
}

// CheckAssignment validates that target is a legal assignment target.
func CheckAssignment(target Expr) *CompileError {
	return CheckAssignmentAt(target, target.Span().Start)
}

// CheckAssignmentAt validates that target is a legal assignment target, reporting errors at offset.
func CheckAssignmentAt(target Expr, offset uint32) *CompileError {
	if target == nil {
		return parseErrorAt("Invalid left-hand side in assignment", offset)
	}
	switch t := unwrapParens(target).(type) {
	case *IdentExpr:
		if t.Name == "eval" || t.Name == "arguments" {
			return parseErrorAt(fmt.Sprintf("Assigning to %s in strict mode", t.Name), offset)
		}
		return nil
	case *MemberExpr:
		return nil
	case *ArrayExpr, *ObjectExpr:
		return nil
	default:
		return parseErrorAt("Invalid left-hand side in assignment", offset)
	}
}

// CopyProps emits an OpObjectSpread instruction to copy enumerable own properties.
func CopyProps(code *[]Op) int {
	*code = append(*code, Op{Code: OpObjectSpread})
	return len(*code) - 1
}

// DataOperand returns the primary data operand of an instruction, if any.
func DataOperand(op Op) (uint32, bool) {
	switch op.Code {
	case OpConst, OpGetLocal, OpGetLocalChk, OpSetLocal, OpLocalStore,
		OpGetCell, OpGetCellChk, OpSetCell, OpGetUpval, OpGetUpvalChk, OpSetUpval,
		OpGetGlobal, OpTypeofGlobal, OpClosure, OpGetProp, OpSetProp, OpDelProp,
		OpCall, OpNew, OpNewArray, OpTemplate, OpRegExp:
		return op.A, true
	default:
		return 0, false
	}
}

// DataOperands returns all data operands carried by an instruction.
func DataOperands(op Op) []uint32 {
	switch op.Code {
	case OpGetLocal2, OpGetPropLocal, OpArithLocals, OpForLoopLt, OpForLoopLe,
		OpAddLocal, OpAddLocalI, OpSubLocalI, OpArithLocalL, OpArithLocalR:
		return []uint32{op.A, op.B}
	case OpAddMulLocals, OpSubMulLocals, OpMulAddLocals, OpMulSubLocals, OpDot2Locals:
		return []uint32{op.A, op.B, op.C}
	default:
		if v, ok := DataOperand(op); ok {
			return []uint32{v}
		}
		return nil
	}
}

// Define emits an enumerable property definition instruction (OpDefineField).
func Define(code *[]Op, key Atom) int {
	*code = append(*code, Op{Code: OpDefineField, A: uint32(key)})
	return len(*code) - 1
}

// DefineHidden emits a non-enumerable method definition instruction (OpDefineMethod).
func DefineHidden(code *[]Op, key Atom) int {
	*code = append(*code, Op{Code: OpDefineMethod, A: uint32(key)})
	return len(*code) - 1
}

// DelegateCall emits a yield* delegation call instruction (OpDelegateCall).
func DelegateCall(code *[]Op, slot uint32, flags uint8) int {
	*code = append(*code, Op{Code: OpDelegateCall, A: slot, Flags: flags})
	return len(*code) - 1
}

func parseErrorAt(reason string, offset uint32) *CompileError {
	off := offset
	return &CompileError{
		Kind:    DiagnosticParseError,
		Message: parseMessage(reason),
		Offset:  &off,
	}
}

func parseMessage(reason string) string {
	if strings.HasPrefix(reason, "SyntaxError:") {
		return reason
	}
	return "SyntaxError: " + reason
}

func unsupportedAt(what string, offset uint32) *CompileError {
	off := offset
	return &CompileError{
		Kind:    DiagnosticUnsupportedSyntax,
		Message: fmt.Sprintf("%s is not supported. This is a restricted JavaScript-like language: use plain functions and data objects instead.", what),
		Offset:  &off,
	}
}
