// Package bytecode defines the VM instruction set, compiled program representation,
// and inline cache slot assignment.
package bytecode

import (
	"math"
)

// Class constructor kind tags.
const (
	// ClassNone is a function that is not a class constructor.
	ClassNone uint8 = 0
	// ClassBase is a base class constructor.
	ClassBase uint8 = 1
	// ClassDerived is a derived class constructor.
	ClassDerived uint8 = 2
)

// Iterator protocol kind tags.
const (
	// IterForOf is a for-of loop.
	IterForOf uint8 = 0
	// IterForAwait is a for-await-of loop.
	IterForAwait uint8 = 1
	// IterDestructure is an array destructuring pattern.
	IterDestructure uint8 = 2
	// IterDelegate is a yield* delegation.
	IterDelegate uint8 = 3
)

// Generator / async-generator delegation request tags.
const (
	// ReqNext resumes the generator as next() does.
	ReqNext uint8 = 0
	// ReqReturn resumes the generator as return() does.
	ReqReturn uint8 = 1
	// ReqThrow resumes the generator as throw() does.
	ReqThrow uint8 = 2
)

// Delegate flags used by DelegateCall and DelegateResult.
const (
	// DelegateAsync marks a delegation step in an async generator.
	DelegateAsync uint8 = 4
	// DelegateNoArg marks a delegation step that forwards no argument.
	DelegateNoArg uint8 = 8
)

// LocalStore fused operation tags.
const (
	// LocalOpAdd stores local[a] + local[b].
	LocalOpAdd uint8 = 0
	// LocalOpSub stores local[a] - local[b].
	LocalOpSub uint8 = 1
	// LocalOpMul stores local[a] * local[b].
	LocalOpMul uint8 = 2
	// LocalOpDiv stores local[a] / local[b].
	LocalOpDiv uint8 = 3
	// LocalOpAddI stores local[src] + k.
	LocalOpAddI uint8 = 4
	// LocalOpSubI stores local[src] - k.
	LocalOpSubI uint8 = 5
	// LocalOpSubImm stores k - local[src].
	LocalOpSubImm uint8 = 6
	// LocalOpMulI stores local[src] * k.
	LocalOpMulI uint8 = 7
	// LocalOpDivI stores local[src] / k.
	LocalOpDivI uint8 = 8
	// LocalOpGetElem stores an element read with a local index and offset.
	LocalOpGetElem uint8 = 9
)

// ProgramSourceTag identifies bytecode compiled from user source.
const ProgramSourceTag uint32 = 0

// Arith identifies arithmetic and comparison operations eligible for immediate/local fusion.
type Arith uint8

const (
	// ArithAdd is addition.
	ArithAdd Arith = iota
	// ArithSub is subtraction.
	ArithSub
	// ArithMul is multiplication.
	ArithMul
	// ArithDiv is division.
	ArithDiv
	// ArithLt is less than.
	ArithLt
	// ArithLe is less than or equal.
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
	// Kind says whether the source is a cell local or an upvalue of the enclosing
	// function.
	Kind CaptureKind
	// Slot is the local slot or upvalue index in the enclosing function.
	Slot uint32
}

// OpKind identifies the opcode of a bytecode instruction.
type OpKind uint16

const (
	// OpNop does nothing.
	OpNop OpKind = iota
	// Stack & constants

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
	// OpInt pushes the integer Imm.
	OpInt
	// OpConst pushes constant A.
	OpConst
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
	// OpSetLocal stores the top into local A, keeping it.
	OpSetLocal
	// OpNewCell allocates a fresh closure cell into local slot A; the cell instructions take that slot.
	OpNewCell
	// OpGetCell pushes the cell in local slot A.
	OpGetCell
	// OpGetCellChk pushes the cell in local slot A, checking initialization against atom B.
	OpGetCellChk
	// OpSetCell stores the top into the cell in local slot A.
	OpSetCell
	// OpGetUpval pushes upvalue A.
	OpGetUpval
	// OpGetUpvalChk pushes upvalue A, checking initialization against atom B.
	OpGetUpvalChk
	// OpSetUpval stores the top into upvalue A.
	OpSetUpval
	// OpGetGlobal pushes global slot A.
	OpGetGlobal
	// OpTypeofGlobal pushes the typeof of global slot A, without failing for an unbound name.
	OpTypeofGlobal
	// Arithmetic, bitwise, logical, comparison

	// OpAdd evaluates +.
	OpAdd
	// OpSub evaluates -.
	OpSub
	// OpMul evaluates *.
	OpMul
	// OpDiv evaluates /.
	OpDiv
	// OpMod evaluates %.
	OpMod
	// OpPow evaluates **.
	OpPow
	// OpBitAnd evaluates &.
	OpBitAnd
	// OpBitOr evaluates |.
	OpBitOr
	// OpBitXor evaluates ^.
	OpBitXor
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
	// OpBitNot evaluates ~.
	OpBitNot
	// OpTypeof evaluates typeof.
	OpTypeof
	// OpToNumber evaluates unary +.
	OpToNumber
	// OpToNumeric converts the top to a number or BigInt.
	OpToNumeric
	// OpToStr converts the top to a string.
	OpToStr
	// OpToKey converts the top to a property key, so a key read and written converts once.
	OpToKey
	// OpInc increments the top.
	OpInc
	// OpDec decrements the top.
	OpDec
	// Fused arithmetic, local, and loop instructions

	// OpAddI adds the integer immediate Imm to the top.
	OpAddI
	// OpSubI subtracts the integer immediate Imm from the top.
	OpSubI
	// OpMulI multiplies the top by the integer immediate Imm.
	OpMulI
	// OpDivI divides the top by the integer immediate Imm.
	OpDivI
	// OpArithI applies Arith with the integer immediate Imm as the right operand.
	OpArithI
	// OpAddLocal adds local A to the top of the stack, replacing the top.
	OpAddLocal
	// OpAddLocalI adds the integer immediate Imm to plain local A in statement position.
	OpAddLocalI
	// OpSubLocalI subtracts the integer immediate Imm from plain local A in statement position.
	OpSubLocalI
	// OpIncLocal increments plain local A in statement position.
	OpIncLocal
	// OpDecLocal decrements plain local A in statement position.
	OpDecLocal
	// OpArithLocalL replaces the top with local[A] Arith top, when the right-hand side does not write local[A].
	OpArithLocalL
	// OpArithLocalR replaces the top with top Arith local[A].
	OpArithLocalR
	// OpArithLocals pushes local[A] Arith local[B].
	OpArithLocals
	// OpLocalStore stores into the local in the low half of A the LocalOp result chosen by Flags, reading the local in the high half of A and operand B.
	OpLocalStore
	// OpMulAddLocals pushes local[Byte] * local[A] + local[B].
	OpMulAddLocals
	// OpMulSubLocals pushes local[Byte] * local[A] - local[B].
	OpMulSubLocals
	// OpAddMulLocals pushes local[Byte] + local[A] * local[B].
	OpAddMulLocals
	// OpSubMulLocals pushes local[Byte] - local[A] * local[B].
	OpSubMulLocals
	// OpDot2Locals pushes local[a] * local[b] + local[c] * local[d], packed as A = a | b<<16 and B = c | d<<16.
	OpDot2Locals
	// OpGetElemLocalOff pushes local[A][local[B] + Byte] (Byte is 0 for no offset).
	OpGetElemLocalOff
	// OpPrepElemLocalOff pushes array local A and the index local B plus the immediate Imm, preparing an element store.
	OpPrepElemLocalOff
	// OpSetElemLocalOff stores the popped value into local[A][local[B] + Byte] when the right-hand side is pure.
	OpSetElemLocalOff
	// OpForLoopLt increments counter local A and jumps to C while it stays below local B.
	OpForLoopLt
	// OpForLoopLe increments counter local A and jumps to C while it stays at most local B.
	OpForLoopLe
	// Control flow & jumps

	// OpJump jumps to A.
	OpJump
	// OpJumpIfFalse pops the top and jumps to A when it is falsy.
	OpJumpIfFalse
	// OpJumpIfTrue pops the top and jumps to A when it is truthy.
	OpJumpIfTrue
	// OpJumpUnless pops a b and jumps to A when a Arith b is false.
	OpJumpUnless
	// OpJumpUnlessI pops a and jumps to A when a Arith Imm is false.
	OpJumpUnlessI
	// OpJumpIfFalseLtLocal jumps to B unless local[a] < local[b], with A = a | b<<16.
	OpJumpIfFalseLtLocal
	// OpJumpIfFalseLeLocal jumps to B unless local[a] <= local[b], with A = a | b<<16.
	OpJumpIfFalseLeLocal
	// OpJumpIfFalseKeep jumps to A keeping the top when it is falsy, else pops it.
	OpJumpIfFalseKeep
	// OpJumpIfTrueKeep jumps to A keeping the top when it is truthy, else pops it.
	OpJumpIfTrueKeep
	// OpJumpIfNotNullishKeep jumps to A keeping the top when it is not nullish, else pops it.
	OpJumpIfNotNullishKeep
	// OpJumpIfNotUndef jumps to A when the top is not undefined.
	OpJumpIfNotUndef
	// OpOptChain replaces a nullish top with undefined and jumps to A.
	OpOptChain
	// OpOptCall replaces a nullish callee and its receiver with undefined and jumps to A.
	OpOptCall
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
	// Properties, elements, objects, arrays, templates, regex

	// OpNewObject pushes a new object with room for the A properties its literal names.
	OpNewObject
	// OpNewArray pushes a new array with room for A elements.
	OpNewArray
	// OpArrayPush appends the top to the array under it.
	OpArrayPush
	// OpArraySpread appends the iterated top to the array under it.
	OpArraySpread
	// OpObjectSpread copies the top's own enumerable properties into the object under it.
	OpObjectSpread
	// OpObjRest collects the rest properties of src not among the A keys above it: src k1..kn -> rest.
	OpObjRest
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
	// OpSetElem writes a computed member: obj key v -> v.
	OpSetElem
	// OpSetElemDrop is SetElem in statement position, discarding the assigned value.
	OpSetElemDrop
	// OpDelElem deletes a computed member.
	OpDelElem
	// OpDefineField defines data property atom A on the object literal under the value.
	OpDefineField
	// OpDefineElem defines a computed-key data property on an object literal.
	OpDefineElem
	// OpDefineAccessor pops a function and defines it as the getter (Flags 0) or setter of atom A on the object below.
	OpDefineAccessor
	// OpDefineAccessorElem is DefineAccessor with a computed key, which is under the function.
	OpDefineAccessorElem
	// OpDefineMethod pops a function and defines it as method atom A of the object below, on the prototype for a class constructor.
	OpDefineMethod
	// OpDefineClassField pops a value and a key and defines the key as an own field of the object below.
	OpDefineClassField
	// OpDestructProp replaces the top value with its property atom A: obj -> value.
	OpDestructProp
	// OpDestructElem is DestructProp with a computed key made by ToKey: obj key -> value.
	OpDestructElem
	// OpRequireCoercible throws a TypeError when the top is null or undefined.
	OpRequireCoercible
	// OpCheckObject throws a TypeError unless the top, an async close's awaited return() result, is an object.
	OpCheckObject
	// OpNameByKey is a class metadata hook that names a function by its computed key; the VM treats it as advisory.
	OpNameByKey
	// OpWriteKey validates a computed member key as a write target: obj key -> obj key.
	OpWriteKey
	// OpConcat concatenates the top A values as strings.
	OpConcat
	// OpTemplate pushes the template object for site A.
	OpTemplate
	// OpRegExp pushes a new regular expression object built from constants A and B (pattern and flags).
	OpRegExp
	// Functions, calls, closures, this, arguments, classes, super

	// OpClosure pushes a new closure of function prototype A.
	OpClosure
	// OpCall calls with A arguments: f this args.. -> result.
	OpCall
	// OpCallSpread calls with an arguments array.
	OpCallSpread
	// OpNew constructs with A arguments.
	OpNew
	// OpNewSpread constructs with an arguments array.
	OpNewSpread
	// OpGetMethod reads method atom A for a call, using inline-cache slot B: obj -> f obj.
	OpGetMethod
	// OpReturn returns the top.
	OpReturn
	// OpCtorReturn returns the popped value from a constructor if it is an object, otherwise returns this.
	OpCtorReturn
	// OpThis pushes the this binding.
	OpThis
	// OpCallee pushes the running function.
	OpCallee
	// OpArguments pushes the arguments object.
	OpArguments
	// OpRest pushes an array of the arguments from index A on.
	OpRest
	// OpClass pops a constructor and a super class and links the constructor's prototype chain to the super class.
	OpClass
	// OpHome pushes the running method's home object.
	OpHome
	// OpSetHome gives the method on top the object A slots below it as its home: [o, .., fn].
	OpSetHome
	// OpSetFields records fn as the class's instance-field initializer: [ctor, proto, fn] -> [ctor, proto].
	OpSetFields
	// OpInitFields runs the running constructor's instance-field initializer on this: [this] -> [result].
	OpInitFields
	// OpInitStatic runs a static field initializer with the constructor as this: [ctor, fn] -> [result].
	OpInitStatic
	// OpGetSuper pushes property atom A looked up on the prototype of this's prototype.
	OpGetSuper
	// OpPutSuper writes super member atom A: [home, this, (key), v] -> [v]. Byte flags: 2 computed key.
	OpPutSuper
	// OpSuperCall pops A arguments and the parent constructor, constructs it and stores the result as this.
	OpSuperCall
	// OpSuperBind is a class metadata hook that binds super lookups; the VM treats it as advisory.
	OpSuperBind
	// Iterators, generators, async

	// OpForIn opens a for-in key iterator of the top into slot A.
	OpForIn
	// OpGetIter pops an iterable and pushes an iterator over its values.
	OpGetIter
	// OpGetAsyncIter pops an iterable and opens record A for a for await or an async yield* (context in Flags): its [Symbol.asyncIterator](), or
	// its sync iterator adapted.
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
	// OpGeneratorStart suspends a new generator before its body runs.
	OpGeneratorStart
	// OpYield suspends the generator, yielding the popped value.
	OpYield
	// OpYieldDrop is a yield whose result is unused: next resumes it at A without pushing.
	OpYieldDrop
	// OpYieldStar suspends a yield*, yielding the popped value: next(v) resumes at its OpDelegateCall A with v pushed, return(v) one past it and throw(e) two past it.
	OpYieldStar
	// OpAwait awaits the top.
	OpAwait
	// OpDelegateCall forwards a yield* request (kind in the low bits of Flags) with the popped value to the iterator in slot A, jumping to B with
	// the value when its throw or return is missing.
	OpDelegateCall
	// OpDelegateResult pops a delegated result of request kind B and pushes its value, jumping to A once it is done.
	OpDelegateResult
	// OpAsyncClose takes the async iterator out of record A and pushes its return() result to await, or jumps to B when it has none.
	OpAsyncClose
)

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
