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
	// Kind classifies the failure.
	Kind DiagnosticKind
	// Message is the human-readable description.
	Message string
	// Offset is the source byte offset of the failure, or nil when unknown.
	Offset *uint32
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
	// LocalOpGetElem reads element local a at the index in the local in the low half of B plus the offset in its high half.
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

// Value represents a compile-time constant stored in Program.Consts.
type Value struct {
	// Kind selects which of the other fields holds the value.
	Kind ValueKind
	// Bool holds the value when Kind is ValueBool.
	Bool bool
	// Num holds the value when Kind is ValueNum.
	Num float64
	// Str holds the value when Kind is ValueStr.
	Str string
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
	// Kind says whether the source is a cell local or an upvalue of the enclosing function.
	Kind CaptureKind
	// Index is the local slot or upvalue index in the enclosing function.
	Index uint32
}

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

	// OpGetLocal pushes local A.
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
	// OpGetUpval pushes upvalue A.
	OpGetUpval
	// OpGetUpvalChk pushes upvalue A, checking initialization against atom B.
	OpGetUpvalChk
	// OpSetUpval pops the top into upvalue A.
	OpSetUpval
	// OpGetGlobal pushes global slot A.
	OpGetGlobal
	// OpTypeofGlobal pushes the typeof of global slot A, without failing for an unbound name.
	OpTypeofGlobal

	// Properties and elements

	// OpGetProp reads property atom A of the top, using inline-cache slot B.
	OpGetProp
	// OpGetPropLocal pushes property atom B of local A, using inline cache slot C.
	OpGetPropLocal
	// OpGetPropW pops a value and pushes its property named by atom A, without an inline cache slot.
	OpGetPropW
	// OpSetProp writes property atom A, using inline-cache slot B: obj v -> v.
	OpSetProp
	// OpDelProp deletes property atom A.
	OpDelProp
	// OpGetElem reads a computed member: obj key -> value.
	OpGetElem
	// OpGetElemLocalOff pushes local[A][local[B] + Byte] (Byte is 0 for no offset).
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
	// OpGetMethod reads method atom A for a call, using inline-cache slot B: obj -> f obj.
	OpGetMethod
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
	// OpDestructProp replaces the top value with its property atom A: obj -> value.
	OpDestructProp
	// OpDestructElem is DestructProp with a computed key made by ToKey: obj key -> value.
	OpDestructElem
	// OpObjRest collects the rest properties of src not among the A keys above it: src k1..kn -> rest.
	OpObjRest
	// OpObjectSpread copies the top's own enumerable properties into the object under it.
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
	// OpNewObject pushes a new object with room for the A properties its literal names.
	OpNewObject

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
	// OpArithI applies Arith with the integer immediate I as the right operand.
	OpArithI
	// OpArithLocalL replaces the top with local[A] Arith top, when the right-hand side does not write local[A].
	OpArithLocalL
	// OpArithLocalR replaces the top with top Arith local[A].
	OpArithLocalR
	// OpArithLocals pushes local[A] Arith local[B].
	OpArithLocals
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
	// OpToNumeric converts the top to a number or BigInt.
	OpToNumeric
	// OpToStr converts the top to a string.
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
	// OpJumpIfFalseKeep jumps to A keeping the top when it is falsy, else pops it.
	OpJumpIfFalseKeep
	// OpJumpIfTrue pops the top and jumps to A when it is truthy.
	OpJumpIfTrue
	// OpJumpIfTrueKeep jumps to A keeping the top when it is truthy, else pops it.
	OpJumpIfTrueKeep
	// OpJumpIfNotNullishKeep jumps to A keeping the top when it is not nullish, else pops it.
	OpJumpIfNotNullishKeep
	// OpJumpIfNotUndef jumps to A when the top is not undefined.
	OpJumpIfNotUndef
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
	// OpCallSpread calls with an arguments array.
	OpCallSpread
	// OpOptCall replaces a nullish callee, below its receiver, and the receiver with undefined and jumps to A.
	OpOptCall
	// OpOptChain replaces a nullish top with undefined and jumps to A.
	OpOptChain
	// OpCallee pushes the running function.
	OpCallee
	// OpNew constructs with A arguments.
	OpNew
	// OpNewSpread constructs with an arguments array.
	OpNewSpread
	// OpClosure pushes a new closure of function prototype A.
	OpClosure
	// OpClass defines a class: [parent?, ctor] -> [ctor, proto], with a parent when B is nonzero.
	OpClass
	// OpThis pushes the this binding.
	OpThis
	// OpArguments pushes the arguments object.
	OpArguments
	// OpRest pushes an array of the arguments from index A on.
	OpRest
	// OpHome pushes the running method's home object.
	OpHome
	// OpSuperBind pops a value and makes it this; a derived constructor's prologue uninitializes this with it.
	OpSuperBind
	// OpSuperCall pops A arguments, or an array of them when A is MaxUint32, constructs the parent for the new target in local B, binds this and pushes it.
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
	// OpThrowUnsupported throws a SyntaxError with message atom A for syntax that parses but is unsupported.
	OpThrowUnsupported

	// Iterators, generators, async

	// OpForIn opens a for-in key iterator of the top into slot A.
	OpForIn
	// OpGetIter pops an iterable and pushes an iterator over its values.
	OpGetIter
	// OpGetAsyncIter pops an iterable and opens record A for a for await or an async yield* (context in Flags): its [Symbol.asyncIterator](), or its sync iterator adapted.
	OpGetAsyncIter
	// OpIterNext steps the iterator in slot A, jumping to B when it is done.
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
	// OpDelegateCall forwards a yield* request (kind in the low bits of Flags) with the popped value to the iterator in slot A, jumping to B with the value when its throw or return is missing.
	OpDelegateCall
	// OpDelegateResult pops a delegated result of request kind B and pushes its value, jumping to A once it is done.
	OpDelegateResult
	// OpAwait awaits the top.
	OpAwait
)

// Op is a single bytecode instruction with its operands.
type Op struct {
	// Code selects the instruction.
	Code OpCode
	// A is the first operand; its meaning depends on Code.
	A uint32
	// B is the second operand; its meaning depends on Code.
	B uint32
	// C is the third operand; its meaning depends on Code.
	C uint32
	// I is the signed immediate operand.
	I int32
	// Arith selects the fused arithmetic or comparison for arithmetic-immediate instructions.
	Arith Arith
	// Flags holds small per-instruction options such as the LocalOp kind or the accessor kind.
	Flags uint8
}

// Flags of OpDefineAccessor and OpDefineAccessorElem: AccessorSetter defines
// the setter half rather than the getter, and AccessorClass marks a class
// member, which is not enumerable, where an object literal's accessor is.
const (
	AccessorSetter uint8 = 1 << 0
	AccessorClass  uint8 = 1 << 1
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

// Ic stores inline-cache slot indices allocated for a prototype.
type Ic struct {
	// Slots holds one cache entry per property-access instruction, indexed by the slot number assigned in the code.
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
	// Cooked holds the cooked text of each string part.
	Cooked []string
	// CookedValid reports per part whether the cooked text is defined; a part with an invalid escape cooks to undefined.
	CookedValid []bool
	// Raw holds the raw source text of each string part.
	Raw []string
}

// ProtoMeta holds out-of-line metadata for a compiled function prototype.
type ProtoMeta struct {
	// Pos holds the source offset of each instruction, parallel to the code.
	Pos []uint32
	// Captures lists how the closure captures bindings from the enclosing function.
	Captures []Capture
	// Callees pairs the code index of each call with the atom of its callee name, for error messages.
	Callees [][2]uint32
	// Sites records, for each member access, its code index and the source offsets of the object and key expressions.
	Sites [][3]uint32
	// Text is the start and end source offsets of the function text, or nil when it is not retained.
	Text *[2]uint32
	// ICLen is the number of inline-cache slots the code uses.
	ICLen uint32
}

// FuncProto is a compiled function, method, arrow, or top-level program prototype.
type FuncProto struct {
	// IC is the inline-cache table for the property accesses in Code.
	IC Ic
	// Code is the instruction sequence.
	Code []Op
	// Meta holds out-of-line metadata, or nil when none was recorded.
	Meta *ProtoMeta
	// Name is the atom of the function's name.
	Name Atom
	// NParams is the number of declared parameter slots.
	NParams uint32
	// Length is the value of the function's length property.
	Length uint32
	// NLocals is the number of local slots the frame needs.
	NLocals uint32
	// SourceTag identifies the source unit; it is ProgramSourceTag for top-level programs.
	SourceTag uint32
	// IsAsync reports an async function.
	IsAsync bool
	// IsGenerator reports a generator function.
	IsGenerator bool
	// IsArrow reports an arrow function, which has no own this or arguments.
	IsArrow bool
	// IsProgram reports a top-level program prototype.
	IsProgram bool
	// IsModuleEntry reports the entry prototype of a module.
	IsModuleEntry bool
	// Class is ClassBase or ClassDerived for a class constructor, otherwise zero.
	Class uint8
	// Home reports that the function uses super and needs a home object.
	Home bool
	// NeedsExtra reports that the function reads arguments or new.target and needs the extra frame state.
	NeedsExtra bool
	// Implicit marks a synthesized prototype that is not shown in stack traces.
	Implicit bool
}

// Program is the output of compiling a JavaScript or TypeScript source unit.
type Program struct {
	// Source is the compiled text; each prototype's Meta.Text indexes it.
	Source string
	// Protos lists the function prototypes; index 0 is the top-level program.
	Protos []*FuncProto
	// Consts is the constant pool referenced by OpConst and OpRegExp.
	Consts []Value
	// BigInts lists the BigInt literals in order of appearance.
	BigInts []*big.Int
	// BigIntSlots holds, for each BigInts entry, the Consts slot reserved for
	// it; the loader replaces that placeholder with the BigInt value.
	BigIntSlots []uint32
	// Globals lists the global names referenced by global slot instructions, indexed by slot.
	Globals []Atom
	// Templates lists the tagged-template sites referenced by OpTemplate.
	Templates []TemplateSite
	// NamesConstructor reports that compilation interned the name constructor, for example by defining a class constructor.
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
