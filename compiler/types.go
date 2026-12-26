// Package compiler parses JavaScript and TypeScript into Isojs bytecode.
package compiler

import (
	"math"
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
	// DiagnosticCanceled indicates that the compile's context ended first.
	DiagnosticCanceled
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
	case DiagnosticCanceled:
		return "Canceled"
	default:
		return "Unknown"
	}
}

// CompileError describes a failure during parsing, validation, or bytecode emission.
type CompileError struct {
	// Kind classifies the failure.
	Kind DiagnosticKind
	// Message is the human-readable description.
	Message string
	// Offset is the source byte offset of the failure, or nil when unknown.
	Offset *uint32
	// Err is the context's error when Kind is DiagnosticCanceled, else nil.
	Err error
}

// Unwrap returns Err, so errors.Is finds context.Canceled in a canceled
// compile's error.
func (e *CompileError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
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

	// MaxNesting is psychoscript's limit on statements, expressions and
	// patterns nested in one another, checked over the parsed tree.
	MaxNesting = 2000
	// MaxCompileLevels is the most levels, by NestingBound, a program is
	// parsed with; Compile refuses a deeper one unparsed, as psychoscript's
	// MAX_COMPILE_LEVELS does.
	MaxCompileLevels = 1 << 16
	// maxParseRecursion bounds the parser's recursion at the same depth.
	maxParseRecursion = MaxCompileLevels

	// SupportedSyntax summarizes the supported language subset for error diagnostics.
	SupportedSyntax = "This is a restricted JavaScript-like language. " +
		"Supported: plain and async functions, data literals, destructuring, standard control flow, " +
		"await and Promise, and built-ins such as Array, Object, Math, JSON, Date, RegExp, Map, Set, and URL. " +
		"Unsupported: private class members and custom Symbols."

	// DelegateAsync marks an async yield* delegation step.
	DelegateAsync uint8 = 4
	// DelegateNoArg marks a yield* delegation step with no forwarded argument.
	DelegateNoArg uint8 = 8

	// ClassBase indicates a class with no extends clause.
	ClassBase uint8 = 1
	// ClassDerived indicates a class with an extends clause.
	ClassDerived uint8 = 2

	// IterForOf marks the iterator of a for-of loop.
	IterForOf uint8 = 0
	// IterForAwait marks the iterator of a for-await-of loop.
	IterForAwait uint8 = 1
	// IterDestructure marks the iterator of an array destructuring pattern.
	IterDestructure uint8 = 2
	// IterDelegate marks the iterator of a yield* delegation.
	IterDelegate uint8 = 3

	// IterNextLoop in OpIterNext's Flags makes it a for-of loop's back edge:
	// it pushes the next value and jumps back to B, or falls through once
	// the iterator is done.
	IterNextLoop uint8 = 1

	// LoadThisUndef in OpGetLocal's, OpTeeLocal's or OpGetUpval's Flags pushes an
	// undefined receiver after the value: a plain call's callee and this in
	// one dispatch.
	LoadThisUndef uint8 = 1

	// RemStoreLocal in a remainder OpArithI's Flags, with an immediate of 2
	// or more, stores the result into local C and pops it: x = y % k in
	// statement position in one dispatch.
	RemStoreLocal uint8 = 1

	// ProgramSourceTag identifies top-level program prototypes.
	ProgramSourceTag uint32 = 0

	// ReqNext resumes a generator with a value, as for next().
	ReqNext uint8 = 0
	// ReqThrow resumes a generator by throwing into it, as for throw().
	ReqThrow uint8 = 1
	// ReqReturn resumes a generator by forcing a return, as for return().
	ReqReturn uint8 = 2

	// LocalOpAdd computes local a plus local B.
	LocalOpAdd uint8 = 0
	// LocalOpSub computes local a minus local B.
	LocalOpSub uint8 = 1
	// LocalOpMul computes local a times local B.
	LocalOpMul uint8 = 2
	// LocalOpDiv computes local a divided by local B.
	LocalOpDiv uint8 = 3
	// LocalOpAddI computes local a plus the signed immediate B.
	LocalOpAddI uint8 = 4
	// LocalOpSubI computes local a minus the signed immediate B.
	LocalOpSubI uint8 = 5
	// LocalOpSubImm computes the signed immediate B minus local a.
	LocalOpSubImm uint8 = 6
	// LocalOpMulI computes local a times the signed immediate B.
	LocalOpMulI uint8 = 7
	// LocalOpDivI computes local a divided by the signed immediate B.
	LocalOpDivI uint8 = 8
	// LocalOpGetElem reads element local a at the index in the local in the low half of B plus the signed 16 bit offset in its high half.
	LocalOpGetElem uint8 = 9

	// maxBigIntBits caps BigInt literal magnitude during compilation, matching builtins/bigint.
	maxBigIntBits = (1 << 20) - 64

	// maxConstFoldDepth and maxConstFoldNodes bound compile-time constant evaluation.
	maxConstFoldDepth = 64
	maxConstFoldNodes = 256
)

// Atom is an interned string identifier.
type Atom uint32

// NewStrings creates an empty string interning table.
func NewStrings() *Strings {
	return &Strings{
		index: make(map[string]Atom),
	}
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
	// ValueUndef is the undefined constant.
	ValueUndef ValueKind = iota
	// ValueNull is the null constant.
	ValueNull
	// ValueBool is a boolean constant held in Value.Bool.
	ValueBool
	// ValueNum is a numeric constant held in Value.Num.
	ValueNum
	// ValueStr is a string constant held in Value.Str.
	ValueStr
)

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
	// HintDefault lets the operand choose, as for the + operator.
	HintDefault Hint = iota
	// HintNumber prefers a numeric primitive.
	HintNumber
	// HintString prefers a string primitive.
	HintString
)

// Site identifies which sub-expression of a member or call operation owns an error site.
type Site uint8

const (
	// SiteObject is the object expression of a member access.
	SiteObject Site = iota
	// SiteKey is the computed key expression of a member access.
	SiteKey
	// SiteCallee is the callee expression of a call.
	SiteCallee
	// SiteTarget is the assignment or update target.
	SiteTarget
)

// Arith identifies an arithmetic or comparison operation eligible for fused instructions.
type Arith uint8

const (
	// ArithNone marks an instruction with no fused arithmetic.
	ArithNone Arith = iota
	// ArithAdd is addition.
	ArithAdd
	// ArithSub is subtraction.
	ArithSub
	// ArithMul is multiplication.
	ArithMul
	// ArithDiv is division.
	ArithDiv
	// ArithLt is the less-than comparison.
	ArithLt
	// ArithLe is the less-than-or-equal comparison.
	ArithLe
	// ArithMod is the remainder.
	ArithMod
	// ArithBitAnd is the bitwise and.
	ArithBitAnd
	// ArithBitOr is the bitwise or.
	ArithBitOr
	// ArithBitXor is the bitwise exclusive or.
	ArithBitXor
	// ArithShl is the left shift.
	ArithShl
	// ArithShr is the sign-propagating right shift.
	ArithShr
	// ArithUShr is the zero-filling right shift.
	ArithUShr
	// ArithGt is the greater-than comparison.
	ArithGt
	// ArithGe is the greater-than-or-equal comparison.
	ArithGe
	// ArithStrictEq is strict equality.
	ArithStrictEq
	// ArithStrictNe is strict inequality.
	ArithStrictNe
)

// IsComparison reports whether a is a relational or strict equality
// comparison, whose result is a boolean.
func (a Arith) IsComparison() bool {
	switch a {
	case ArithLt, ArithLe, ArithGt, ArithGe, ArithStrictEq, ArithStrictNe:
		return true
	}
	return false
}

// ComparisonOf maps a relational or strict equality OpCode to its Arith
// kind, for fusing it into the branch that tests it. ArithOf leaves out >,
// >=, === and !==: as values they run inline in the VM's plain ops, which
// beat ArithI and the local operand ops on a boolean result.
func ComparisonOf(op OpCode) (Arith, bool) {
	switch op {
	case OpLt:
		return ArithLt, true
	case OpLe:
		return ArithLe, true
	case OpGt:
		return ArithGt, true
	case OpGe:
		return ArithGe, true
	case OpStrictEq:
		return ArithStrictEq, true
	case OpStrictNe:
		return ArithStrictNe, true
	}
	return ArithNone, false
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
	case OpMod:
		return ArithMod, true
	case OpBitAnd:
		return ArithBitAnd, true
	case OpBitOr:
		return ArithBitOr, true
	case OpBitXor:
		return ArithBitXor, true
	case OpShl:
		return ArithShl, true
	case OpShr:
		return ArithShr, true
	case OpUShr:
		return ArithUShr, true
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

// OpCode enumerates all bytecode instructions emitted by the compiler.
type OpCode uint16

const (
	// OpNop does nothing.
	OpNop OpCode = iota
	// OpUndef pushes undefined.
	OpUndef
	// OpNull pushes null.
	OpNull
	// OpTrue pushes true.
	OpTrue
	// OpFalse pushes false.
	OpFalse
	// OpUninit pushes the uninitialized-binding sentinel.
	OpUninit
	// OpInt pushes the integer I.
	OpInt
	// OpConst pushes constant A.
	OpConst
	// OpRegExp pushes a new regular expression object built from constants A and B (pattern and flags).
	OpRegExp
	// OpTemplate pushes the template object for site A.
	OpTemplate

	// Stack manipulation

	// OpPop discards the top of the stack.
	OpPop
	// OpDup duplicates the top of the stack.
	OpDup
	// OpDup2 duplicates the top two values: a b -> a b a b.
	OpDup2
	// OpSwap swaps the top two values: a b -> b a.
	OpSwap
	// OpRot3 rotates the top three values: a b c -> c a b.
	OpRot3
	// OpRot3Back rotates the top three values back: a b c -> b c a.
	OpRot3Back

	// Locals, cells, upvalues, globals

	// OpGetLocal pushes local A, then undefined with LoadThisUndef in Flags.
	OpGetLocal
	// OpGetLocal2 pushes local A, then local B.
	OpGetLocal2
	// OpGetLocalChk pushes local A, throwing a ReferenceError naming atom B while it is uninitialized.
	OpGetLocalChk
	// OpSetLocal pops the top into local A.
	OpSetLocal
	// OpLocalStore stores into the local in the low half of A the LocalOp result chosen by Flags, reading the local in the high half of A and operand B.
	OpLocalStore
	// OpNewCell allocates a fresh closure cell into local slot A; the cell instructions take that slot.
	OpNewCell
	// OpGetCell pushes the cell in local slot A.
	OpGetCell
	// OpGetCellChk pushes the cell in local slot A, checking initialization against atom B.
	OpGetCellChk
	// OpSetCell pops the top into the cell in local slot A.
	OpSetCell
	// OpGetUpval pushes upvalue A, then undefined with LoadThisUndef in
	// Flags.
	OpGetUpval
	// OpGetUpvalChk pushes upvalue A, checking initialization against atom B.
	OpGetUpvalChk
	// OpSetUpval pops the top into upvalue A.
	OpSetUpval
	// OpGetGlobal pushes global slot A.
	OpGetGlobal
	// OpTypeofGlobal pushes the typeof of global slot A, without failing for an unbound name.
	OpTypeofGlobal
	// OpSetGlobal pops the value into global slot A, throwing as a read does for
	// an unbound name and a TypeError for a constant.
	OpSetGlobal
	// OpDeclareGlobal declares global slot A as a var: undefined unless it is
	// bound already.
	OpDeclareGlobal
	// OpBindGlobal binds global slot A to the variable in local slot B, sharing
	// its cell when closures captured it. Flags holds GlobalLet, GlobalConst or
	// GlobalVar.
	OpBindGlobal

	// Properties and elements

	// OpGetProp reads property atom A of the top, using inline-cache slot B.
	OpGetProp
	// OpGetPropLocal pushes property atom B of local A, using inline cache slot C.
	OpGetPropLocal
	// OpTeeGetProp stores the top into local A and replaces it with its
	// property atom B, using inline cache slot C: TeeLocal(A) then GetProp(B).
	OpTeeGetProp
	// OpGetPropW pops a value and pushes its property named by atom A, without an inline cache slot.
	OpGetPropW
	// OpSetProp writes property atom A, using inline-cache slot B: obj v -> v.
	// C=1 drops the value, as a statement-position store followed by OpPop.
	OpSetProp
	// OpDelProp deletes property atom A.
	OpDelProp
	// OpGetElem reads a computed member: obj key -> value.
	OpGetElem
	// OpGetElemLocalOff pushes local[A][local[B] + I], with I a nonzero signed offset.
	OpGetElemLocalOff
	// OpPrepElemLocalOff pushes array local A and the index local B plus the immediate I, preparing an element store.
	OpPrepElemLocalOff
	// OpSetElem writes a computed member: obj key v -> v.
	OpSetElem
	// OpSetElemDrop is SetElem in statement position, discarding the assigned value.
	OpSetElemDrop
	// OpSetElemLocalOff stores the popped value into local[A][local[B] + Byte] when the right-hand side is pure.
	OpSetElemLocalOff
	// OpDelElem deletes a computed member.
	OpDelElem
	// OpGetMethod reads method atom A for a call, using inline-cache slot B,
	// and keeps the receiver above it: obj -> f obj.
	OpGetMethod
	// OpGetMethodLocal reads method atom A of local C for a call, using
	// inline-cache slot B, and pushes it under the local's value: -> f obj.
	// It is GetLocal(C) then GetMethod(A) in one instruction.
	OpGetMethodLocal
	// OpDefineField defines data property atom A on the object literal under the value.
	OpDefineField
	// OpDefineElem defines a computed-key data property on an object literal.
	OpDefineElem
	// OpDefineMethod pops a function and defines it as method atom A of the object below; MethodClass flags a class element.
	OpDefineMethod
	// OpDefineAccessor pops a function and defines it as the getter (Flags 0) or setter of atom A on the object below.
	OpDefineAccessor
	// OpDefineAccessorElem is DefineAccessor with a computed key, which is under the function.
	OpDefineAccessorElem
	// OpDefineClassField pops a value and a key and defines the key as an own field of the object below.
	OpDefineClassField
	// OpInitStatic runs a static field initializer with the constructor as this: [ctor, fn] -> [result].
	OpInitStatic
	// OpSetFields records fn as the class's instance-field initializer: [ctor, proto, fn] -> [ctor, proto].
	OpSetFields
	// OpDestructProp replaces the top value with its property atom A, using inline cache slot B: obj -> value.
	OpDestructProp
	// OpDestructElem is DestructProp with a computed key made by ToKey: obj key -> value.
	OpDestructElem
	// OpObjRest collects the rest properties of src not among the A keys above it: src k1..kn -> rest.
	OpObjRest
	// OpObjectSpread copies the top's own enumerable properties into the object under it,
	// leaving room for A more properties the literal defines after it.
	OpObjectSpread
	// OpToKey converts the top to a property key, so a key read and written converts once.
	OpToKey
	// OpWriteKey validates a computed member key as a write target: obj key -> obj key.
	OpWriteKey
	// OpNameByKey is a class metadata hook that names a function by its computed key; the VM treats it as advisory.
	OpNameByKey
	// OpCheckObject throws a TypeError unless the top, an async close's awaited return() result, is an object.
	OpCheckObject
	// OpRequireCoercible throws a TypeError when the top is null or undefined.
	OpRequireCoercible

	// Arrays and objects

	// OpNewArray pushes a new array with room for A elements.
	OpNewArray
	// OpArrayPush appends the top to the array under it.
	OpArrayPush
	// OpArraySpread appends the iterated top to the array under it.
	OpArraySpread
	// OpArgPush moves the top below the argument count under it and adds one
	// to the count: args.. count val -> args.. val count+1.
	OpArgPush
	// OpArgSpread pushes the iterated top's values below the argument count
	// under it and adds their number to the count.
	OpArgSpread
	// OpNewObject pushes a new object with room for the A properties its literal names.
	OpNewObject
	// OpNewLiteral replaces the A values on top of the stack with a new
	// object defining them in order, under the keys of the A OpDefineField
	// instructions that follow it, which it skips: they are data, not code.
	OpNewLiteral

	// Arithmetic, bitwise, comparison, logical, unary

	// OpAdd evaluates +.
	OpAdd
	// OpAddI adds the integer immediate I to the top.
	OpAddI
	// OpAddLocal adds local A to the top of the stack, replacing the top.
	OpAddLocal
	// OpAddLocalI adds the integer immediate I to plain local A in statement position.
	OpAddLocalI
	// OpAddMulLocals pushes local[Byte] + local[A] * local[B].
	OpAddMulLocals
	// OpSub evaluates -.
	OpSub
	// OpSubI subtracts the integer immediate I from the top.
	OpSubI
	// OpSubLocalI subtracts the integer immediate I from plain local A in statement position.
	OpSubLocalI
	// OpSubMulLocals pushes local[Byte] - local[A] * local[B].
	OpSubMulLocals
	// OpMul evaluates *.
	OpMul
	// OpMulI multiplies the top by the integer immediate I.
	OpMulI
	// OpMulAddLocals pushes local[Byte] * local[A] + local[B].
	OpMulAddLocals
	// OpMulSubLocals pushes local[Byte] * local[A] - local[B].
	OpMulSubLocals
	// OpDiv evaluates /.
	OpDiv
	// OpDivI divides the top by the integer immediate I.
	OpDivI
	// OpMod evaluates %.
	OpMod
	// OpPow evaluates **.
	OpPow
	// OpArithI applies Arith with the integer immediate I as the right
	// operand; a remainder with RemStoreLocal in Flags stores it into local C
	// and pops it.
	OpArithI
	// OpArithLocalL replaces the top with local[A] Arith top, when the right-hand side does not write local[A].
	OpArithLocalL
	// OpArithLocalR replaces the top with top Arith local[A].
	OpArithLocalR
	// OpArithK replaces the top with top Arith constant A: Const(A) then an
	// arithmetic op, for a string constant.
	OpArithK
	// OpConstArithLocal pushes constant A Arith local[B]: Const(A) then
	// ArithLocalR(B), for a string constant, as 'k' + i.
	OpConstArithLocal
	// OpGetElemConcat replaces the receiver on the top with its member keyed
	// by string constant A + local[B]: ConstArithLocal(A, B) with ArithAdd
	// then GetElem, as o['k' + i].
	OpGetElemConcat
	// OpArithLocals pushes local[A] Arith local[B].
	OpArithLocals
	// OpArithSetLocal pops the top and stores local[A] Arith top into local A,
	// when the right-hand side does not write local[A]: ArithLocalL then
	// SetLocal of the same local, as a compound assignment statement emits.
	OpArithSetLocal
	// OpDot2Locals pushes local[a] * local[b] + local[c] * local[d], packed as A = a | b<<16 and B = c | d<<16.
	OpDot2Locals
	// OpBitAnd evaluates &.
	OpBitAnd
	// OpBitOr evaluates |.
	OpBitOr
	// OpBitXor evaluates ^.
	OpBitXor
	// OpBitNot evaluates ~.
	OpBitNot
	// OpShl evaluates <<.
	OpShl
	// OpShr evaluates >>.
	OpShr
	// OpUShr evaluates >>>.
	OpUShr
	// OpEq evaluates ==.
	OpEq
	// OpNe evaluates !=.
	OpNe
	// OpStrictEq evaluates ===.
	OpStrictEq
	// OpStrictNe evaluates !==.
	OpStrictNe
	// OpLt evaluates <.
	OpLt
	// OpLe evaluates <=.
	OpLe
	// OpGt evaluates >.
	OpGt
	// OpGe evaluates >=.
	OpGe
	// OpIn evaluates the in operator.
	OpIn
	// OpInstanceOf evaluates instanceof.
	OpInstanceOf
	// OpNeg evaluates unary -.
	OpNeg
	// OpNot evaluates !.
	OpNot
	// OpTypeof evaluates typeof.
	OpTypeof
	// OpToNumber evaluates unary +.
	OpToNumber
	// OpToNumeric converts the top to a number or BigInt for a postfix
	// update, -- when A is 1, else ++.
	OpToNumeric
	// OpToStr converts the top to a string. When A is 1 an OpConcat follows,
	// so it converts only an object and leaves a primitive for OpConcat.
	OpToStr
	// OpConcat concatenates the top A values as strings.
	OpConcat
	// OpInc increments the top.
	OpInc
	// OpDec decrements the top.
	OpDec
	// OpIncLocal increments plain local A in statement position.
	OpIncLocal
	// OpDecLocal decrements plain local A in statement position.
	OpDecLocal

	// Control flow and loops

	// OpJump jumps to A.
	OpJump
	// OpJumpIfFalse pops the top and jumps to A when it is falsy.
	OpJumpIfFalse
	// OpJumpIfFalseKeep jumps to A keeping the top when it is falsy, and pops it otherwise.
	OpJumpIfFalseKeep
	// OpJumpIfTrue pops the top and jumps to A when it is truthy.
	OpJumpIfTrue
	// OpJumpIfTrueKeep jumps to A keeping the top when it is truthy, and pops it otherwise.
	OpJumpIfTrueKeep
	// OpJumpIfNotNullishKeep jumps to A keeping the top when it is not nullish, and pops it otherwise.
	OpJumpIfNotNullishKeep
	// OpJumpIfNotUndef jumps to A when the top is not undefined.
	OpJumpIfNotUndef
	// OpJumpNullish pops the top and jumps to A when it is null or
	// undefined, or with B set when it is neither: x == null and x != null
	// before a branch, which no other value loosely equals.
	OpJumpNullish
	// OpJumpUnless pops a b and jumps to A when a Arith b is false.
	OpJumpUnless
	// OpJumpUnlessI pops a and jumps to A when a Arith I is false.
	OpJumpUnlessI
	// OpJumpIfFalseLtLocal jumps to B unless local[a] < local[b], with A = a | b<<16.
	OpJumpIfFalseLtLocal
	// OpJumpIfFalseLeLocal jumps to B unless local[a] <= local[b], with A = a | b<<16.
	OpJumpIfFalseLeLocal
	// OpForLoopLt increments counter local A and jumps to C while it stays below local B.
	OpForLoopLt
	// OpForLoopLe increments counter local A and jumps to C while it stays at most local B.
	OpForLoopLe

	// Calls, constructors, closures, classes, super

	// OpCall calls with A arguments: f this args.. -> result.
	OpCall
	// OpCallSpread calls with the arguments above the callee and receiver,
	// their count on top: f this args.. count -> result.
	OpCallSpread
	// OpOptCall replaces a nullish callee, below its receiver, and the receiver with undefined and jumps to A.
	OpOptCall
	// OpOptChain replaces a nullish top with undefined and jumps to A.
	OpOptChain
	// OpCallee pushes the running function.
	OpCallee
	// OpNew constructs with A arguments.
	OpNew
	// OpNewSpread constructs with the arguments above the callee, their count
	// on top.
	OpNewSpread
	// OpClosure pushes a new closure of function prototype A.
	OpClosure
	// OpClass defines a class: [parent?, ctor] -> [ctor, proto], with a parent when B is nonzero.
	OpClass
	// OpThis pushes the this binding.
	OpThis
	// OpArguments pushes the arguments object.
	OpArguments
	// OpRest pushes an array of the arguments from index A on; with RestArgs
	// in Flags it pushes the extra arguments themselves and their count.
	// The array takes the frame's extra arguments, so OpArguments runs first.
	OpRest
	// OpHome pushes the running method's home object.
	OpHome
	// OpSuperBind pops a value and makes it this; a derived constructor's prologue uninitializes this with it.
	OpSuperBind
	// OpSuperCall pops A arguments, or a count and that many when A is MaxUint32, constructs the parent for the new target in local B, binds this and pushes it.
	OpSuperCall
	// OpGetSuper reads super member atom A: [home, this, (key)] -> [v, (this)]. Byte flags: SuperKeep, SuperComputed.
	OpGetSuper
	// OpPutSuper writes super member atom A: [home, this, (key), v] -> [v]. Byte flags: 2 computed key.
	OpPutSuper
	// OpReturn returns the top.
	OpReturn
	// OpCtorReturn returns from a derived constructor: an object popped, or this for undefined.
	OpCtorReturn

	// Exceptions

	// OpPushCatch installs a catch handler at A.
	OpPushCatch
	// OpPushFinally installs a finally handler at A.
	OpPushFinally
	// OpPopTry removes the innermost handler.
	OpPopTry
	// OpThrow throws the top.
	OpThrow
	// OpThrowConst throws a TypeError for assigning to the constant named by atom A.
	OpThrowConst
	// OpThrowRange throws a RangeError with constant message A: a BigInt literal past the size cap.
	OpThrowRange
	// OpThrowReference throws a ReferenceError with constant message A.
	OpThrowReference
	// OpThrowSyntax throws a SyntaxError with constant message A, for syntax only rejected when it runs.
	OpThrowSyntax
	// OpThrowType throws a TypeError with constant message A, for syntax only rejected when it runs.
	OpThrowType
	// OpPrivate runs one private member operation, which Flags names; see
	// PrivateNew and those after it.
	OpPrivate
	// OpNewTarget names local A as the one that holds new.target. It is a
	// function's first instruction: constructing the function stores the
	// target there and starts past it, and after any other call the local
	// keeps undefined.
	OpNewTarget
	// OpSetLiteralProto makes the top the prototype of the object literal
	// under it when it is an object or null, and pops it.
	OpSetLiteralProto
	// OpThrowUnsupported throws a SyntaxError with message atom A for syntax that parses but is unsupported.
	OpThrowUnsupported

	// Iterators, generators, async

	// OpForIn opens a for-in key iterator of the top into slot A.
	OpForIn
	// OpGetIter pops an iterable and pushes an iterator over its values.
	OpGetIter
	// OpGetAsyncIter pops an iterable and opens record A for a for await or an async yield* (context in Flags): its [Symbol.asyncIterator](), or its sync
	// iterator adapted.
	OpGetAsyncIter
	// OpIterNext steps the iterator in slot A, jumping to B when it is done;
	// with IterNextLoop in Flags it jumps to B with the value and falls
	// through when done.
	OpIterNext
	// OpIterStep pushes the next value of the iterator in slot A, or undefined once it is done.
	OpIterStep
	// OpIterRest pushes an array of the remaining values of the iterator in slot A.
	OpIterRest
	// OpIterClose closes the iterator in slot A.
	OpIterClose
	// OpIterCloseQuiet closes the iterator in slot A, ignoring errors.
	OpIterCloseQuiet
	// OpAsyncClose takes the async iterator out of record A and pushes its return() result to await, or jumps to B when it has none.
	OpAsyncClose
	// OpGeneratorStart suspends a new generator before its body runs.
	OpGeneratorStart
	// OpYield suspends a generator, yielding the popped value: next(v) resumes at A with v pushed;
	// return(v) resumes after the yield, at its inline return path, with v pushed; throw(e) throws at the yield.
	OpYield
	// OpYieldDrop is a yield whose result is unused: next resumes it at A without pushing.
	OpYieldDrop
	// OpYieldStar suspends a yield*, yielding the popped value: next(v) resumes at its OpDelegateCall A with v pushed, return(v) one past it and throw(e) two past it.
	OpYieldStar
	// OpDelegateCall forwards a yield* request (kind in the low bits of Flags) with the popped value to the iterator in slot A, jumping to B with the value
	// when its throw or return is missing.
	OpDelegateCall
	// OpDelegateResult pops a delegated result of request kind B and pushes its value, jumping to A once it is done.
	OpDelegateResult
	// OpAwait awaits the top.
	OpAwait
	// OpTeeLocal stores the top into local A, keeping it, then pushes
	// undefined with LoadThisUndef in Flags.
	OpTeeLocal
	// OpGetPropThis pushes property atom A of the this binding, using inline
	// cache slot B; it fuses OpThis and OpGetProp.
	OpGetPropThis
	// OpSetPropThis writes the top to property atom A of the this binding,
	// using inline cache slot B: v -> v. It reads this after the value, as
	// OpThis between the value and OpSetProp would. C=1 drops the value.
	OpSetPropThis
	// OpSetHome gives the method on top the object A slots below it as its
	// home: [o, .., fn]. It follows an object literal's accessor or
	// computed-key method whose body reads super.
	OpSetHome
	// OpArithLocalI pushes local A Arith the integer immediate I. It fuses
	// GetLocal and an immediate arithmetic op other than a comparison.
	OpArithLocalI
	// OpJumpIfUnwalked jumps to A once the array iteration protocol is
	// patched: Array.prototype[Symbol.iterator] or the built-in iterators'
	// next no longer holds the realm's original. It leaves the stack as it
	// is. An array pattern bound from an array literal binds the elements
	// straight from the stack until then, as walking the literal would.
	OpJumpIfUnwalked
	// OpUnpackArray replaces the array on the stack with its first B
	// elements, the first on top, undefined past its end, when it is a
	// plain array the VM walks; otherwise it jumps to A and leaves the
	// stack as it is. An array pattern of plain names binds from it.
	OpUnpackArray
	// OpJumpIfEntries opens a for-of loop's record in iterator slot B over
	// the entries a call of Object.entries would list and jumps to A when
	// the method, receiver and one argument on the stack are that call over
	// a data object whose entries one pass over its table reads, popping
	// the three; the loop then binds each key and value without making the
	// pair. Otherwise it leaves the stack as it is for the call and the
	// OpGetIter that follow it.
	OpJumpIfEntries
)

// RestArgs in OpRest's Flags pushes the extra arguments and their count, as
// compileSpreadArgs leaves a spread argument list, for a default derived
// constructor's super call.
const RestArgs uint8 = 1

// Flags of OpDefineAccessor and OpDefineAccessorElem: AccessorSetter defines
// the setter half rather than the getter, and AccessorClass marks a class
// member, which is not enumerable, where an object literal's accessor is.
const (
	// AccessorSetter marks an accessor that is a setter and not a getter.
	AccessorSetter uint8 = 1 << 0
	// AccessorClass marks an accessor defined by a class member, which is not
	// enumerable.
	AccessorClass uint8 = 1 << 1
)

// Flags of OpDefineMethod, matching the VM's. MethodClass marks a class
// element: the stack holds [ctor, proto, (key), fn], and the method is
// defined hidden on the prototype, or on the constructor when MethodStatic.
const (
	// MethodStatic defines the element on the constructor.
	MethodStatic uint8 = 1 << 0
	// MethodComputed takes the key from the stack below the function.
	MethodComputed uint8 = 1 << 1
	// MethodGetter defines the getter half of an accessor.
	MethodGetter uint8 = 1 << 2
	// MethodSetter defines the setter half of an accessor.
	MethodSetter uint8 = 1 << 3
	// MethodClass marks a class element.
	MethodClass uint8 = 1 << 4
)

// Flags of OpGetSuper and OpPutSuper, matching the VM's.
const (
	// SuperKeep pushes this after the value read, as a call's receiver.
	SuperKeep uint8 = 1 << 0
	// SuperComputed takes the key from the stack.
	SuperComputed uint8 = 1 << 1
)

// Flags of OpGetProp, matching the VM's.
const (
	// GetPropUpdate marks the read of a member an assignment or update then
	// writes.
	GetPropUpdate uint8 = 1 << 0
)

// NewIc allocates an inline-cache table of size n.
func NewIc(n int) Ic {
	if n <= 0 {
		return Ic{}
	}
	return Ic{Slots: make([]uint32, n)}
}

// Flags of OpBindGlobal, which say how the program declared the variable.
const (
	// GlobalLet is a let or class.
	GlobalLet uint8 = iota
	// GlobalConst is a const.
	GlobalConst
	// GlobalVar is a var or function.
	GlobalVar
)

// AssignICSlots assigns sequential inline-cache slot indices to property-access instructions
// in code and returns the total number of slots allocated.
func AssignICSlots(code []Op) uint32 {
	var next uint32
	for i := range code {
		switch code[i].Code {
		case OpGetProp, OpGetPropW, OpSetProp, OpGetMethod, OpGetMethodLocal, OpGetPropThis, OpSetPropThis, OpNewLiteral, OpDestructProp:
			code[i].B = next
			next++
		case OpGetPropLocal, OpTeeGetProp:
			code[i].C = next
			next++
		}
	}
	return next
}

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
	// Fold an immediate operand into the dedicated immediate instruction for the kind.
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
	case ArithGt:
		op = OpGt
	case ArithGe:
		op = OpGe
	case ArithStrictEq:
		op = OpStrictEq
	case ArithStrictNe:
		op = OpStrictNe
	case ArithMod:
		op = OpMod
	case ArithBitAnd:
		op = OpBitAnd
	case ArithBitOr:
		op = OpBitOr
	case ArithBitXor:
		op = OpBitXor
	case ArithShl:
		op = OpShl
	case ArithShr:
		op = OpShr
	case ArithUShr:
		op = OpUShr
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

// CheckAssignment validates that target is a legal assignment target.
func CheckAssignment(target Expr) *CompileError {
	return CheckAssignmentAt(target, target.Span().Start)
}

// CheckAssignmentAt validates that target is a legal assignment target, reporting errors at offset.
func CheckAssignmentAt(target Expr, offset uint32) *CompileError {
	switch unwrapParens(target).(type) {
	case *IdentExpr, *MemberExpr, *ArrayExpr, *ObjectExpr:
		return nil
	case *ChainExpr:
		return parseErrorAt("Optional chaining cannot appear in left-hand side", offset)
	default:
		return parseErrorAt("Assigning to rvalue", offset)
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
	case OpConst, OpArithK, OpGetLocal, OpGetLocalChk, OpSetLocal, OpTeeLocal, OpLocalStore,
		OpGetCell, OpGetCellChk, OpSetCell, OpGetUpval, OpGetUpvalChk, OpSetUpval,
		OpGetGlobal, OpTypeofGlobal, OpSetGlobal, OpDeclareGlobal, OpClosure, OpGetProp, OpSetProp, OpDelProp,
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
		OpAddLocal, OpAddLocalI, OpSubLocalI, OpArithLocalL, OpArithLocalR, OpArithSetLocal,
		OpConstArithLocal, OpGetElemConcat, OpBindGlobal:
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

// unsupportedAt is psychoscript's compile error for syntax it parses but
// does not compile, what naming the syntax.
func unsupportedAt(what string, offset uint32) *CompileError {
	off := offset
	return &CompileError{
		Kind:    DiagnosticUnsupportedSyntax,
		Message: what + " is not supported. This is a restricted JavaScript-like language: use plain functions and data objects instead.",
		Offset:  &off,
	}
}

// privateRefused refuses a member keyed by a private name the program has no
// binding for, which psychoscript's compiler names what.
func (c *bytecodeCompiler) privateRefused(target Expr, what string) *CompileError {
	t := unwrapParens(target)
	if m, ok := t.(*MemberExpr); ok {
		if name, priv := m.Property.(*PrivateNameExpr); priv {
			if _, bound := c.sem.nodeSym[name]; !bound {
				return unsupportedAt(what, t.Span().Start)
			}
		}
	}
	return nil
}

func parseErrorAt(reason string, offset uint32) *CompileError {
	off := offset
	return &CompileError{
		Kind:    DiagnosticParseError,
		Message: parseMessage(reason),
		Offset:  &off,
	}
}

// parseMessage words a parse error as psychoscript's parse_message: the
// reason with the hint that code must be a plain program body, except for
// the class features it names as refused. A reason already worded as a
// SyntaxError stays as it is.
func parseMessage(reason string) string {
	switch {
	case strings.HasPrefix(reason, "SyntaxError:"):
		return reason
	case reason == "Unexpected character '@'":
		return "SyntaxError: Decorators are not supported."
	case strings.HasPrefix(reason, "Private field '#"):
		return "SyntaxError: " + privateUnsupported
	}
	dot := "."
	if strings.HasSuffix(reason, ".") {
		dot = ""
	}
	return "SyntaxError: " + reason + dot + " Code must be plain JavaScript written as a program body."
}
