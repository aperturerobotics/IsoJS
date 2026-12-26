package vm

// ArithOp identifies a binary arithmetic or comparison operator used by fused opcodes.
type ArithOp uint8

const (
	// ArithAdd is addition.
	ArithAdd ArithOp = iota
	// ArithSub is subtraction.
	ArithSub
	// ArithMul is multiplication.
	ArithMul
	// ArithDiv is division.
	ArithDiv
	// ArithMod is the remainder.
	ArithMod
	// ArithLt is the less than comparison.
	ArithLt
	// ArithLe is the less than or equal comparison.
	ArithLe
	// ArithGt is the greater than comparison.
	ArithGt
	// ArithGe is the greater than or equal comparison.
	ArithGe
	// ArithStrictEq is strict equality.
	ArithStrictEq
	// ArithStrictNe is strict inequality.
	ArithStrictNe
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
)

// OpCode identifies a stack-machine bytecode instruction.
type OpCode uint8

const (
	// OpNop does nothing.
	OpNop OpCode = iota

	// Constants and literals.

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

	// Stack manipulation.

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

	// Locals, globals, cells, and upvalues.

	// OpGetLocal pushes local A, then undefined with LoadThisUndef in Flags.
	OpGetLocal
	// OpSetLocal stores the top into local A, keeping it, then pushes
	// undefined with LoadThisUndef in Flags.
	OpSetLocal
	// OpGetLocal2 pushes local A, then local B.
	OpGetLocal2
	// OpGetLocalChk pushes local A, throwing a ReferenceError naming atom B while it is uninitialized.
	OpGetLocalChk
	// OpGetGlobal pushes global slot A.
	OpGetGlobal
	// OpSetGlobal pops the value into global slot A, throwing a ReferenceError
	// for an unbound name and a TypeError for a constant.
	OpSetGlobal
	// OpDeclareGlobal declares global slot A as a var; see declareGlobal.
	OpDeclareGlobal
	// OpBindGlobal binds global slot A to local slot B, with the BindingKind
	// in Flags; see bindGlobal.
	OpBindGlobal
	// OpGetUpval pushes upvalue A, then undefined with LoadThisUndef in
	// Flags.
	OpGetUpval
	// OpSetUpval stores the top into upvalue A.
	OpSetUpval
	// OpGetUpvalChk pushes upvalue A, checking initialization against atom B.
	OpGetUpvalChk
	// OpNewCell allocates a fresh closure cell into local slot A; the cell instructions take that slot.
	OpNewCell
	// OpGetCell pushes the cell in local slot A.
	OpGetCell
	// OpSetCell stores the top into the cell in local slot A.
	OpSetCell
	// OpGetCellChk pushes the cell in local slot A, checking initialization against atom B.
	OpGetCellChk

	// Arithmetic, bitwise, and unary operations.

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
	// OpNeg evaluates unary -.
	OpNeg
	// OpInc increments the top.
	OpInc
	// OpDec decrements the top.
	OpDec
	// OpBitNot evaluates ~.
	OpBitNot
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
	// OpNot evaluates !.
	OpNot
	// OpTypeof evaluates typeof.
	OpTypeof
	// OpTypeofGlobal pushes the typeof of global slot A, without failing for an unbound name.
	OpTypeofGlobal
	// OpToNumber evaluates unary +.
	OpToNumber
	// OpToStr converts the top to a string. When A is 1 an OpConcat follows,
	// so it converts only an object and leaves a primitive for OpConcat.
	OpToStr

	// Comparisons.

	// OpLt evaluates <.
	OpLt
	// OpLe evaluates <=.
	OpLe
	// OpGt evaluates >.
	OpGt
	// OpGe evaluates >=.
	OpGe
	// OpEq evaluates ==.
	OpEq
	// OpNe evaluates !=.
	OpNe
	// OpStrictEq evaluates ===.
	OpStrictEq
	// OpStrictNe evaluates !==.
	OpStrictNe
	// OpIn evaluates the in operator.
	OpIn
	// OpInstanceOf evaluates instanceof.
	OpInstanceOf

	// Fused local and immediate operations.

	// OpAddI adds the integer immediate Imm to the top.
	OpAddI
	// OpSubI subtracts the integer immediate Imm from the top.
	OpSubI
	// OpMulI multiplies the top by the integer immediate Imm.
	OpMulI
	// OpDivI divides the top by the integer immediate Imm.
	OpDivI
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
	// OpArithI applies Arith with the integer immediate Imm as the right operand.
	OpArithI
	// OpArithLocalL replaces the top with local[A] Arith top, when the right-hand side does not write local[A].
	OpArithLocalL
	// OpArithLocalR replaces the top with top Arith local[A].
	OpArithLocalR
	// OpArithLocalLJump is an OpArithLocalL comparison whose next
	// instruction is the OpJumpIfFalse that tests it, with that jump's
	// target in B. MarkHotLoops writes it inside hot loops only: runHot
	// runs the comparison and the jump as one dispatch, and anywhere else
	// it is OpArithLocalL, so the OpJumpIfFalse after it still runs. The
	// compiler and bytecode formats keep the pair.
	OpArithLocalLJump
	// OpArithK replaces the top with top Arith string constant A.
	OpArithK
	// OpConstArithLocal pushes string constant A Arith local[B].
	OpConstArithLocal
	// OpArithLocals pushes local[A] Arith local[B].
	OpArithLocals
	// OpArithSetLocal pops the top and stores local[A] Arith top into local A.
	OpArithSetLocal
	// OpForLoopLt increments counter local A and jumps to C while it stays below local B.
	OpForLoopLt
	// OpForLoopLe increments counter local A and jumps to C while it stays at most local B.
	OpForLoopLe

	// Control flow.

	// OpJump jumps to A.
	OpJump
	// OpJumpIfFalse pops the top and jumps to A when it is falsy.
	OpJumpIfFalse
	// OpJumpIfTrue pops the top and jumps to A when it is truthy.
	OpJumpIfTrue
	// OpJumpIfFalseKeep jumps to A keeping the top when it is falsy, and pops it otherwise.
	OpJumpIfFalseKeep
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
	// OpJumpUnlessI pops a and jumps to A when a Arith Imm is false.
	OpJumpUnlessI
	// OpJumpIfFalseLtLocal jumps to B unless local[a] < local[b], with A = a | b<<16.
	OpJumpIfFalseLtLocal
	// OpJumpIfFalseLeLocal jumps to B unless local[a] <= local[b], with A = a | b<<16.
	OpJumpIfFalseLeLocal

	// Objects, arrays, strings, and templates.

	// OpNewObject pushes a new object with room for the A properties its literal names.
	OpNewObject
	// OpNewLiteral replaces the A values on top of the stack with a new
	// object defining them in order, under the keys of the A OpDefineField
	// instructions that follow it, which it skips: they are data, not code.
	OpNewLiteral
	// OpNewArray pushes a new array with room for A elements.
	OpNewArray
	// OpArrayPush appends the top to the array under it.
	OpArrayPush
	// OpGetProp reads property atom A of the top, using inline-cache slot B.
	OpGetProp
	// OpGetPropLocal pushes property atom B of local A, using inline cache slot C.
	OpGetPropLocal
	// OpSetLocalGetProp stores the top into local A and replaces it with its
	// property atom B, using inline cache slot C: v -> v.B.
	OpSetLocalGetProp
	// OpSetProp writes property atom A, using inline-cache slot B: obj v -> v.
	// C=1 drops the value.
	OpSetProp
	// OpDelProp deletes property atom A.
	OpDelProp
	// OpGetElem reads a computed member: obj key -> value.
	OpGetElem
	// OpSetElem writes a computed member: obj key v -> v.
	OpSetElem
	// OpSetElemDrop is SetElem in statement position, discarding the assigned value.
	OpSetElemDrop
	// OpWriteKey validates a computed member key as a write target: obj key -> obj key.
	// It sits beside the element writes, inside runHot's dense case range.
	OpWriteKey
	// OpIterNext steps the iterator in slot A, jumping to B when it is done;
	// with IterNextLoop in Flags it is a loop's back edge, jumping to B with
	// the value and falling through when done.
	// It sits inside runHot's dense case range, which runs a for-of back edge.
	OpIterNext

	// Hot loop opcodes numbered just past OpIterNext, inside the dense
	// range runHot switches on, so its jump table reaches them; see hotOp.

	// OpLocalStore stores into the local in the low half of A the LocalOp result chosen by Flags, reading the local in the high half of A and operand B.
	OpLocalStore
	// OpOptChain replaces a nullish top with undefined and jumps to A.
	OpOptChain
	// OpGetLenLocal is OpGetPropLocal reading the atom "length"; the engine
	// picks it when translating so runHot answers a dense array's length
	// without testing the atom on every other property read.
	OpGetLenLocal

	// OpDelElem deletes a computed member.
	OpDelElem
	// OpDefineField defines data property atom A on the object literal under the value.
	OpDefineField
	// OpDefineElem defines a computed-key data property on an object literal.
	OpDefineElem
	// OpDefineMethod pops a function and defines it as method atom A of the object below; MethodClass flags a class element.
	OpDefineMethod
	// OpConcat concatenates the top A values as strings.
	OpConcat
	// OpTemplate pushes the template object for site A.
	OpTemplate

	// Functions, calls, and returns.

	// OpClosure pushes a new closure of function prototype A.
	OpClosure
	// OpCall calls with A arguments: f this args.. -> result.
	OpCall
	// OpNew constructs with A arguments.
	OpNew
	// OpReturn returns the top.
	OpReturn
	// OpThis pushes the this binding.
	OpThis
	// OpCallee pushes the running function.
	OpCallee
	// OpRest pushes an array of the arguments from index A on; with RestArgs
	// in Flags it pushes the extra arguments themselves and their count.
	// The array takes the frame's extra arguments, so OpArguments runs first.
	OpRest
	// OpArguments pushes the arguments object.
	OpArguments

	// Exceptions.

	// OpPushCatch installs a catch handler at A.
	OpPushCatch
	// OpPushFinally installs a finally handler at A.
	OpPushFinally
	// OpPopTry removes the innermost handler.
	OpPopTry
	// OpThrow throws the top.
	OpThrow
	// OpThrowType throws a TypeError with constant message A, for syntax only rejected when it runs.
	OpThrowType
	// OpThrowRange throws a RangeError with constant message A: a BigInt literal past the size cap.
	OpThrowRange
	// OpThrowReference throws a ReferenceError with constant message A.
	OpThrowReference
	// OpThrowSyntax throws a SyntaxError with constant message A, for syntax only rejected when it runs.
	OpThrowSyntax
	// OpThrowUnsupported throws a SyntaxError with message atom A for syntax that parses but is unsupported.
	OpThrowUnsupported

	// Generators, coroutines, and suspension.

	// OpGeneratorStart suspends a new generator before its body runs.
	OpGeneratorStart
	// OpYield suspends a generator, yielding the popped value: next(v) resumes at A with v pushed;
	// return(v) resumes after the yield, at its inline return path, with v pushed; throw(e) throws at the yield.
	OpYield
	// OpYieldDrop is a yield whose result is unused: next resumes it at A without pushing.
	OpYieldDrop
	// OpYieldStar suspends a yield*, yielding the popped value: next(v) resumes at its OpDelegateCall A with v pushed, return(v) one past it and throw(e) two past it.
	OpYieldStar
	// OpAwait awaits the top.
	OpAwait
	// OpEntryPause suspends a resumable run at a program entry before the first instruction runs.
	OpEntryPause

	// Extended opcodes emitted by compiler (spread, iterators, destructuring,
	// optional chaining, classes, regex, and fused local arithmetic).

	// OpAddMulLocals pushes local[Byte] + local[A] * local[B].
	OpAddMulLocals
	// OpSubMulLocals pushes local[Byte] - local[A] * local[B].
	OpSubMulLocals
	// OpMulAddLocals pushes local[Byte] * local[A] + local[B].
	OpMulAddLocals
	// OpMulSubLocals pushes local[Byte] * local[A] - local[B].
	OpMulSubLocals
	// OpDot2Locals pushes local[a] * local[b] + local[c] * local[d], packed as A = a | b<<16 and B = c | d<<16.
	OpDot2Locals
	// OpGetElemLocalOff pushes local[A][local[B] + I], with I a nonzero signed offset.
	OpGetElemLocalOff
	// OpPrepElemLocalOff pushes array local A and the index local B plus the immediate Imm, preparing an element store.
	OpPrepElemLocalOff
	// OpSetElemLocalOff stores the popped value into local[A][local[B] + Byte] when the right-hand side is pure.
	OpSetElemLocalOff
	// OpArraySpread appends the iterated top to the array under it.
	OpArraySpread
	// OpObjectSpread copies the top's own enumerable properties into the object under it,
	// leaving room for A more properties the literal defines after it.
	OpObjectSpread
	// OpCallSpread calls with the arguments above the callee and receiver,
	// their count on top: f this args.. count -> result.
	OpCallSpread
	// OpNewSpread constructs with the arguments above the callee, their count
	// on top.
	OpNewSpread
	// OpArgPush moves the top below the argument count under it and adds one
	// to the count: args.. count val -> args.. val count+1.
	OpArgPush
	// OpArgSpread pushes the iterated top's values below the argument count
	// under it and adds their number to the count.
	OpArgSpread
	// OpForIn opens a for-in key iterator of the top into slot A.
	OpForIn
	// OpGetIter pops an iterable and pushes an iterator over its values.
	OpGetIter
	// OpGetAsyncIter pops an iterable and opens record A for a for await or an async yield* (context in Flags): its [Symbol.asyncIterator](), or
	// its sync iterator adapted.
	OpGetAsyncIter
	// OpIterStep pushes the next value of the iterator in slot A, or undefined once it is done.
	OpIterStep
	// OpIterClose closes the iterator in slot A.
	OpIterClose
	// OpIterCloseQuiet closes the iterator in slot A, ignoring errors.
	OpIterCloseQuiet
	// OpIterRest pushes an array of the remaining values of the iterator in slot A.
	OpIterRest
	// OpDestructElem is DestructProp with a computed key made by ToKey: obj key -> value.
	OpDestructElem
	// OpDestructProp replaces the top value with its property atom A, using inline cache slot B: obj -> value.
	OpDestructProp
	// OpObjRest collects the rest properties of src not among the A keys above it: src k1..kn -> rest.
	OpObjRest
	// OpOptCall replaces a nullish callee, below its receiver, and the receiver with undefined and jumps to A.
	OpOptCall
	// OpGetMethod reads method atom A for a call, using inline-cache slot B: obj -> f.
	// Compiled code uses OpLoadMethod; snapshots may still hold this op.
	OpGetMethod
	// OpGetPropW pops a value and pushes its property named by atom A, without an inline cache slot.
	OpGetPropW
	// OpThrowConst throws a TypeError for assigning to the constant named by atom A.
	OpThrowConst
	// OpToKey converts the top to a property key, so a key read and written converts once.
	OpToKey
	// OpToNumeric converts the top to a number or BigInt for a postfix
	// update, -- when A is 1, else ++.
	OpToNumeric
	// OpCheckObject throws a TypeError unless the top, an async close's awaited return() result, is an object.
	OpCheckObject
	// OpRequireCoercible throws a TypeError when the top is null or undefined.
	OpRequireCoercible
	// OpRegExp pushes a new regular expression object built from constants A and B (pattern and flags).
	OpRegExp
	// OpClass defines a class: [parent?, ctor] -> [ctor, proto], with a parent when B is nonzero.
	OpClass
	// OpCtorReturn returns from a derived constructor: an object popped, or this for undefined.
	OpCtorReturn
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
	// OpNameByKey is a class metadata hook that names a function by its computed key; the VM treats it as advisory.
	OpNameByKey
	// OpAsyncClose takes the async iterator out of record A and pushes its return() result to await, or jumps to B when it has none.
	OpAsyncClose
	// OpDelegateCall forwards a yield* request (kind in the low bits of Flags) with the popped value to the iterator in slot A, jumping to B with
	// the value when its throw or return is missing.
	OpDelegateCall
	// OpDelegateResult pops a delegated result of request kind B and pushes its value, jumping to A once it is done.
	OpDelegateResult
	// OpSetLocalPop stores the top into local A and pops it.
	OpSetLocalPop
	// OpSetCellPop stores the top into the cell in local slot A and pops it.
	OpSetCellPop
	// OpSetUpvalPop stores the top into upvalue A and pops it.
	OpSetUpvalPop
	// OpLoadMethod reads method atom A for a call, using inline-cache slot B,
	// and keeps the receiver above it: obj -> f obj.
	OpLoadMethod
	// OpLoadMethodLocal is OpLoadMethod on local C: it reads method atom A of
	// the local through inline-cache slot B and pushes [method, receiver].
	OpLoadMethodLocal
	// OpGetPropThis pushes property atom A of the this binding, using inline
	// cache slot B; a derived constructor's uninitialized this throws.
	OpGetPropThis
	// OpSetPropThis writes the top to property atom A of the this binding
	// through inline cache slot B, reading this after the value: v -> v.
	// C=1 drops the value; an uninitialized this throws.
	OpSetPropThis
	// OpSetHome gives the method on top the object A slots below it as its
	// home: [o, .., fn].
	OpSetHome
	// OpRemI is OpArithI for x % Imm with a divisor Imm of 2 or more: A and
	// B hold the low and high words of RemReciprocal(Imm), so a positive
	// int32 dividend takes its remainder by two multiplies, not a divide.
	// Engine translation emits it; the compiler and bytecode formats keep
	// OpArithI.
	OpRemI
	// OpArithLocalI pushes local A Arith the integer immediate Imm: GetLocal
	// then OpArithI in one dispatch.
	OpArithLocalI
	// OpRemIStore is OpRemI that then stores the remainder into local C and
	// pops it: x = y % k in statement position in one dispatch. Engine
	// translation emits it for an OpArithI carrying compiler.RemStoreLocal.
	// Its own opcode keeps OpRemI's runFrames case unchanged: a flag test
	// there doubled array_push_map_filter's branch misses.
	OpRemIStore
	// OpJumpIfUnwalked jumps to A once arraysWalked no longer holds,
	// leaving the stack as it is.
	OpJumpIfUnwalked
	// OpUnpackArray replaces the array on the stack with its first B
	// elements, the first on top, when unpackArray admits it, and
	// otherwise jumps to A leaving the stack as it is.
	OpUnpackArray
	// OpJumpIfEntries opens an entries record in iterator slot B and jumps
	// to A when the method, receiver and argument on top of the stack are
	// a call of Object.entries over a data object (openEntriesRecord), and
	// otherwise leaves the stack as it is.
	OpJumpIfEntries
	// OpGetElemConcat replaces the receiver on the top with its member keyed
	// by string constant A + local[B]. It sits here so adding it renumbered
	// no opcode the run loops' jump tables cover.
	OpGetElemConcat
	// OpPrivate runs the private member operation Flags names; see
	// PrivateNew and those after it.
	OpPrivate
	// OpNewTarget names local A as the one that holds new.target. It is a
	// function's first instruction: constructing the function stores the
	// target there and starts past it (giveTarget), and after any other call
	// the local keeps undefined.
	OpNewTarget
	// OpSetLiteralProto makes the top the prototype of the object literal
	// under it when it is an object or null, and pops it. The literal is new,
	// so no chain can already hold it.
	OpSetLiteralProto
)

// Op represents a single decoded bytecode instruction.
type Op struct {
	// Code is the instruction's opcode.
	Code OpCode
	// A is the first operand, whose meaning depends on the opcode.
	A uint32
	// B is the second operand, whose meaning depends on the opcode.
	B uint32
	// C is the third operand, whose meaning depends on the opcode.
	C uint32
	// Imm is the signed immediate operand.
	Imm int32
	// Arith is the operator of a fused arithmetic or comparison opcode.
	Arith ArithOp
	// Flags is the opcode specific flag bits.
	Flags uint8
}

// Flags of OpDefineAccessor and OpDefineAccessorElem: AccessorSetter defines
// the setter half rather than the getter, and AccessorClass marks a class
// member, which is not enumerable, where an object literal's accessor is.
const (
	// AccessorSetter defines the setter half of an accessor rather than the
	// getter.
	AccessorSetter uint8 = 1 << 0
	// AccessorClass marks a class member, which is not enumerable.
	AccessorClass uint8 = 1 << 1
)
