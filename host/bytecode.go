package host

import (
	"fmt"
	"math"
	"math/big"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// Operations of LocalStore, held in its Byte operand. The register operands
// pack two 16-bit locals each:
//   - LocalOpAdd/Sub/Mul/Div: local[dst] = local[a] op local[b], with A = dst | a<<16 and B = b.
//   - LocalOpGetElem: local[dst] = local[arr][local[idx] + off], with A = dst | arr<<16 and B = idx | off<<16.
//   - LocalOpAddI/SubI/SubImm/MulI/DivI: local[dst] = local[src] op k (SubImm: k - local[src]),
//     with A = dst | src<<16 and B = uint32(k).
const (
	LocalOpAdd     uint8 = 0
	LocalOpSub     uint8 = 1
	LocalOpMul     uint8 = 2
	LocalOpDiv     uint8 = 3
	LocalOpGetElem uint8 = 4
	LocalOpAddI    uint8 = 5
	LocalOpSubI    uint8 = 6
	LocalOpSubImm  uint8 = 7
	LocalOpMulI    uint8 = 8
	LocalOpDivI    uint8 = 9
)

// Iteration contexts of GetIter and GetAsyncIter, which word the error for a
// value that is not iterable.
const (
	IterForOf       uint8 = 0
	IterDestructure uint8 = 1
	IterDelegate    uint8 = 2
	IterSpread      uint8 = 3
	IterForAwait    uint8 = 4
)

// Class constructor kinds of FuncProto.Class. Only new may call a class constructor.
const (
	ClassNone    uint8 = 0
	ClassBase    uint8 = 1
	ClassDerived uint8 = 2
)

// ProgramSourceTag is the source tag of the VM's main program; a loaded module
// with source index n has tag n + 1. Tag 0 is never used.
const ProgramSourceTag uint32 = 1

// Packing of two 16-bit fields into one operand.
const (
	packShift = 16
	packMask  = 0xffff
)

// OpCode identifies an instruction.
type OpCode uint8

// Instructions. The operand fields of Op each one uses are named in its
// comment; the stack effect reads bottom to top.
const (
	// OpNop does nothing.
	OpNop OpCode = iota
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
	// OpGetLocal pushes local A.
	OpGetLocal
	// OpGetLocal2 pushes local A, then local B.
	OpGetLocal2
	// OpSetLocal stores the top into local A, keeping it.
	OpSetLocal
	// OpGetLocalChk pushes local A, throwing a ReferenceError naming atom B while it is uninitialized.
	OpGetLocalChk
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
	// OpThrowConst throws a TypeError for assigning to the constant named by atom A.
	OpThrowConst
	// OpThrowRef throws a ReferenceError for the uninitialized binding named by atom A.
	OpThrowRef
	// OpThrowType throws a TypeError with constant message A, for syntax only rejected when it runs.
	OpThrowType
	// OpThrowUnsupported throws the UnsupportedSyntax SyntaxError for the syntax whose ESTree node type is
	// string constant A, so code that never reaches it still runs.
	OpThrowUnsupported
	// OpThrowSyntax throws a SyntaxError with constant message A, for syntax only rejected when it runs.
	OpThrowSyntax
	// OpThrowRange throws a RangeError with constant message A: a BigInt literal past the size cap.
	OpThrowRange
	// OpThis pushes the this binding.
	OpThis
	// OpCallee pushes the running function.
	OpCallee
	// OpArguments pushes the arguments object.
	OpArguments
	// OpRest pushes an array of the arguments from index A on.
	OpRest
	// OpGetProp reads property atom A of the top, using inline-cache slot B.
	OpGetProp
	// OpGetPropLocal reads property atom B of local (A & 0xffff) without pushing the receiver; A >> 16 is the
	// inline-cache slot.
	OpGetPropLocal
	// OpSetProp writes property atom A, using inline-cache slot B: obj v -> v.
	OpSetProp
	// OpGetElem reads a computed member: obj key -> value.
	OpGetElem
	// OpGetElemLocalOff pushes local[A][local[B] + Byte] (Byte is 0 for no offset).
	OpGetElemLocalOff
	// OpSetElem writes a computed member: obj key v -> v.
	OpSetElem
	// OpSetElemDrop is SetElem in statement position, discarding the assigned value.
	OpSetElemDrop
	// OpPrepElemLocalOff prepares the target of local[A][local[B] + Byte] = rhs, pushing [arr, key] after key
	// validation so the right-hand side runs after them.
	OpPrepElemLocalOff
	// OpSetElemLocalOff stores the popped value into local[A][local[B] + Byte] when the right-hand side is pure.
	OpSetElemLocalOff
	// OpDestructProp reads property atom A for a destructuring pattern, where a promise's missing key reads as
	// undefined.
	OpDestructProp
	// OpDestructElem is DestructProp with a computed key made by ToKey: obj key -> value.
	OpDestructElem
	// OpGetPropW reads property atom A of a member an assignment then writes, failing first unless the member is
	// writable: obj -> value.
	OpGetPropW
	// OpWriteKey validates a computed member key as a write target: obj key -> obj key.
	OpWriteKey
	// OpGetMethod reads method atom A for a call, using inline-cache slot B: obj -> f obj.
	OpGetMethod
	// OpDelProp deletes property atom A.
	OpDelProp
	// OpDelElem deletes a computed member.
	OpDelElem
	// OpIn evaluates the in operator.
	OpIn
	// OpInstanceOf evaluates instanceof.
	OpInstanceOf
	// OpDefineField defines data property atom A on the object literal under the value.
	OpDefineField
	// OpDefineElem defines a computed-key data property on an object literal.
	OpDefineElem
	// OpDefineAccessor defines the getter (Flag false) or setter (Flag true) on top as accessor atom A of the
	// object under it.
	OpDefineAccessor
	// OpDefineAccessorElem is DefineAccessor with a computed key, which is under the function.
	OpDefineAccessorElem
	// OpNameByKey names the anonymous function on top by the key under it: Byte 0 the key, 1 "get <key>", 2 "set
	// <key>".
	OpNameByKey
	// OpClass makes the constructor on top a class: [ctor] -> [ctor, proto], or with a parent (Flag true)
	// [parent, ctor] -> [ctor, proto].
	OpClass
	// OpDefineMethod defines a hidden method atom A on the prototype, or on the constructor when static: [ctor,
	// proto, (key), fn] -> [ctor, proto]. Byte flags: 1 static, 2 computed key, 4 getter, 8 setter.
	OpDefineMethod
	// OpSetFields records fn as the class's instance-field initializer: [ctor, proto, fn] -> [ctor, proto].
	OpSetFields
	// OpInitFields runs the running constructor's instance-field initializer on this: [this] -> [result].
	OpInitFields
	// OpInitStatic runs a static field initializer with the constructor as this: [ctor, fn] -> [result].
	OpInitStatic
	// OpSuperCall constructs the parent for the new target in local B: [...args] -> [instance] with A arguments,
	// or [argsArr] -> [instance] when A is math.MaxUint32.
	OpSuperCall
	// OpSuperBind binds this to the constructed instance, failing unless it is still unbound: [instance, this]
	// -> [instance].
	OpSuperBind
	// OpGetSuper reads super member atom A: [home, this, (key)] -> [value], or [value, this] to call it. Byte
	// flags: 1 keep the receiver, 2 computed key.
	OpGetSuper
	// OpPutSuper writes super member atom A: [home, this, (key), v] -> [v]. Byte flags: 2 computed key.
	OpPutSuper
	// OpThrowReference throws a ReferenceError with constant message A.
	OpThrowReference
	// OpSetHome gives the method on top the object A slots below it as its home: [o, .., fn].
	OpSetHome
	// OpHome pushes the running method's home object.
	OpHome
	// OpCtorReturn computes a class constructor's result: [v, this] -> [result], v if it is an object, else
	// this; a derived constructor (Flag true) refuses any other value and an unbound this.
	OpCtorReturn
	// OpDefineClassField defines class field atom A as data, or with the key on the stack when Flag: [o, (key),
	// v] -> [o].
	OpDefineClassField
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
	// OpRequireCoercible throws a TypeError when the top is null or undefined.
	OpRequireCoercible
	// OpToKey converts the top to a property key, so a key read and written converts once.
	OpToKey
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
	// OpArithLocals pushes local[A] Arith local[B].
	OpArithLocals
	// OpArithLocalR replaces the top with top Arith local[A].
	OpArithLocalR
	// OpArithLocalL replaces the top with local[A] Arith top, when the right-hand side does not write local[A].
	OpArithLocalL
	// OpAddMulLocals pushes local[Byte] + local[A] * local[B].
	OpAddMulLocals
	// OpMulAddLocals pushes local[Byte] * local[A] + local[B].
	OpMulAddLocals
	// OpSubMulLocals pushes local[Byte] - local[A] * local[B].
	OpSubMulLocals
	// OpMulSubLocals pushes local[Byte] * local[A] - local[B].
	OpMulSubLocals
	// OpDot2Locals pushes local[a] * local[b] + local[c] * local[d], packed as A = a | b<<16 and B = c | d<<16.
	OpDot2Locals
	// OpNeg evaluates unary -.
	OpNeg
	// OpToNumber evaluates unary +.
	OpToNumber
	// OpToNumeric converts the top to a number or BigInt.
	OpToNumeric
	// OpNot evaluates !.
	OpNot
	// OpBitNot evaluates ~.
	OpBitNot
	// OpTypeof evaluates typeof.
	OpTypeof
	// OpRegExp pops the pattern and flags strings and pushes a new RegExp.
	OpRegExp
	// OpInc increments the top.
	OpInc
	// OpDec decrements the top.
	OpDec
	// OpToStr converts the top to a string.
	OpToStr
	// OpConcat concatenates the top A values as strings.
	OpConcat
	// OpTemplate pushes the strings array of tagged template site A, made once per run.
	OpTemplate
	// OpAddLocal appends the popped value to local A in statement position, in place when only that local holds
	// the string.
	OpAddLocal
	// OpAddLocalI adds the integer immediate Imm to plain local A in statement position.
	OpAddLocalI
	// OpSubLocalI subtracts the integer immediate Imm from plain local A in statement position.
	OpSubLocalI
	// OpIncLocal increments plain local A in statement position.
	OpIncLocal
	// OpDecLocal decrements plain local A in statement position.
	OpDecLocal
	// OpForLoopLt is a counted loop footer with A = idx | lim<<16: ticks the back edge, increments local idx,
	// and jumps to B while idx < lim.
	OpForLoopLt
	// OpForLoopLe is a counted loop footer with A = idx | lim<<16: ticks the back edge, increments local idx,
	// and jumps to B while idx <= lim.
	OpForLoopLe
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
	// OpReturn returns the top.
	OpReturn
	// OpGeneratorStart suspends a new generator before its body runs.
	OpGeneratorStart
	// OpAwait awaits the top.
	OpAwait
	// OpYield suspends a generator: next(v) resumes at A with v pushed; return(v) resumes after the yield, at
	// its inline return path, with v pushed; throw(e) throws at the yield.
	OpYield
	// OpYieldDrop is a yield whose result is unused: next resumes it at A without pushing.
	OpYieldDrop
	// OpYieldStar is the yield of a yield*: like Yield, but throw(e) resumes two instructions after it with e
	// pushed.
	OpYieldStar
	// OpThrow throws the top.
	OpThrow
	// OpPushCatch installs a catch handler at A.
	OpPushCatch
	// OpPushFinally installs a finally handler at A.
	OpPushFinally
	// OpPopTry removes the innermost handler.
	OpPopTry
	// OpGetIter opens an iterator of the top into slot A; the iteration context Byte (Iter*) words the error for
	// a value that is not iterable.
	OpGetIter
	// OpIterNext steps the iterator in slot A, jumping to B when it is done.
	OpIterNext
	// OpDelegateCall performs one yield* step on the iterator in slot A: received -> result, calling next, throw
	// or return (Byte low bits 0, 1, 2), jumping to B with received when throw or return is missing.
	OpDelegateCall
	// OpDelegateResult unwraps an iterator result: result -> value, jumping to A when it is done. Byte carries
	// the async flag.
	OpDelegateResult
	// OpGetAsyncIter opens an async iterator of the top into slot A (Symbol.asyncIterator, or a sync iterator
	// adapted); Byte is IterForAwait or IterDelegate.
	OpGetAsyncIter
	// OpAsyncClose pushes the result of calling return() on the iterator in slot A, or jumps to B when it has
	// none.
	OpAsyncClose
	// OpCheckObject throws a TypeError unless the top is an object.
	OpCheckObject
	// OpIterStep pushes the next value of the iterator in slot A, or undefined once it is done.
	OpIterStep
	// OpIterRest pushes an array of the remaining values of the iterator in slot A.
	OpIterRest
	// OpIterClose closes the iterator in slot A.
	OpIterClose
	// OpIterCloseQuiet closes the iterator in slot A, ignoring errors.
	OpIterCloseQuiet
	// OpForIn opens a for-in key iterator of the top into slot A.
	OpForIn
	// OpLocalStore stores into a destination local directly; Byte selects the LocalOp* operation (see the
	// LocalOp constants for the packing of A and B).
	OpLocalStore

	// opCodeCount is the number of instructions.
	opCodeCount
)

// opNames holds each instruction's name.
var opNames = [opCodeCount]string{
	OpNop:                  "Nop",
	OpPop:                  "Pop",
	OpDup:                  "Dup",
	OpDup2:                 "Dup2",
	OpSwap:                 "Swap",
	OpRot3:                 "Rot3",
	OpRot3Back:             "Rot3Back",
	OpUndef:                "Undef",
	OpNull:                 "Null",
	OpTrue:                 "True",
	OpFalse:                "False",
	OpUninit:               "Uninit",
	OpInt:                  "Int",
	OpConst:                "Const",
	OpGetLocal:             "GetLocal",
	OpGetLocal2:            "GetLocal2",
	OpSetLocal:             "SetLocal",
	OpGetLocalChk:          "GetLocalChk",
	OpNewCell:              "NewCell",
	OpGetCell:              "GetCell",
	OpGetCellChk:           "GetCellChk",
	OpSetCell:              "SetCell",
	OpGetUpval:             "GetUpval",
	OpGetUpvalChk:          "GetUpvalChk",
	OpSetUpval:             "SetUpval",
	OpGetGlobal:            "GetGlobal",
	OpTypeofGlobal:         "TypeofGlobal",
	OpThrowConst:           "ThrowConst",
	OpThrowRef:             "ThrowRef",
	OpThrowType:            "ThrowType",
	OpThrowUnsupported:     "ThrowUnsupported",
	OpThrowSyntax:          "ThrowSyntax",
	OpThrowRange:           "ThrowRange",
	OpThis:                 "This",
	OpCallee:               "Callee",
	OpArguments:            "Arguments",
	OpRest:                 "Rest",
	OpGetProp:              "GetProp",
	OpGetPropLocal:         "GetPropLocal",
	OpSetProp:              "SetProp",
	OpGetElem:              "GetElem",
	OpGetElemLocalOff:      "GetElemLocalOff",
	OpSetElem:              "SetElem",
	OpSetElemDrop:          "SetElemDrop",
	OpPrepElemLocalOff:     "PrepElemLocalOff",
	OpSetElemLocalOff:      "SetElemLocalOff",
	OpDestructProp:         "DestructProp",
	OpDestructElem:         "DestructElem",
	OpGetPropW:             "GetPropW",
	OpWriteKey:             "WriteKey",
	OpGetMethod:            "GetMethod",
	OpDelProp:              "DelProp",
	OpDelElem:              "DelElem",
	OpIn:                   "In",
	OpInstanceOf:           "InstanceOf",
	OpDefineField:          "DefineField",
	OpDefineElem:           "DefineElem",
	OpDefineAccessor:       "DefineAccessor",
	OpDefineAccessorElem:   "DefineAccessorElem",
	OpNameByKey:            "NameByKey",
	OpClass:                "Class",
	OpDefineMethod:         "DefineMethod",
	OpSetFields:            "SetFields",
	OpInitFields:           "InitFields",
	OpInitStatic:           "InitStatic",
	OpSuperCall:            "SuperCall",
	OpSuperBind:            "SuperBind",
	OpGetSuper:             "GetSuper",
	OpPutSuper:             "PutSuper",
	OpThrowReference:       "ThrowReference",
	OpSetHome:              "SetHome",
	OpHome:                 "Home",
	OpCtorReturn:           "CtorReturn",
	OpDefineClassField:     "DefineClassField",
	OpNewObject:            "NewObject",
	OpNewArray:             "NewArray",
	OpArrayPush:            "ArrayPush",
	OpArraySpread:          "ArraySpread",
	OpObjectSpread:         "ObjectSpread",
	OpObjRest:              "ObjRest",
	OpRequireCoercible:     "RequireCoercible",
	OpToKey:                "ToKey",
	OpAdd:                  "Add",
	OpSub:                  "Sub",
	OpMul:                  "Mul",
	OpDiv:                  "Div",
	OpMod:                  "Mod",
	OpPow:                  "Pow",
	OpBitAnd:               "BitAnd",
	OpBitOr:                "BitOr",
	OpBitXor:               "BitXor",
	OpShl:                  "Shl",
	OpShr:                  "Shr",
	OpUShr:                 "UShr",
	OpEq:                   "Eq",
	OpNe:                   "Ne",
	OpStrictEq:             "StrictEq",
	OpStrictNe:             "StrictNe",
	OpLt:                   "Lt",
	OpLe:                   "Le",
	OpGt:                   "Gt",
	OpGe:                   "Ge",
	OpAddI:                 "AddI",
	OpSubI:                 "SubI",
	OpMulI:                 "MulI",
	OpDivI:                 "DivI",
	OpArithI:               "ArithI",
	OpArithLocals:          "ArithLocals",
	OpArithLocalR:          "ArithLocalR",
	OpArithLocalL:          "ArithLocalL",
	OpAddMulLocals:         "AddMulLocals",
	OpMulAddLocals:         "MulAddLocals",
	OpSubMulLocals:         "SubMulLocals",
	OpMulSubLocals:         "MulSubLocals",
	OpDot2Locals:           "Dot2Locals",
	OpNeg:                  "Neg",
	OpToNumber:             "ToNumber",
	OpToNumeric:            "ToNumeric",
	OpNot:                  "Not",
	OpBitNot:               "BitNot",
	OpTypeof:               "Typeof",
	OpRegExp:               "RegExp",
	OpInc:                  "Inc",
	OpDec:                  "Dec",
	OpToStr:                "ToStr",
	OpConcat:               "Concat",
	OpTemplate:             "Template",
	OpAddLocal:             "AddLocal",
	OpAddLocalI:            "AddLocalI",
	OpSubLocalI:            "SubLocalI",
	OpIncLocal:             "IncLocal",
	OpDecLocal:             "DecLocal",
	OpForLoopLt:            "ForLoopLt",
	OpForLoopLe:            "ForLoopLe",
	OpJump:                 "Jump",
	OpJumpIfFalse:          "JumpIfFalse",
	OpJumpIfTrue:           "JumpIfTrue",
	OpJumpUnless:           "JumpUnless",
	OpJumpUnlessI:          "JumpUnlessI",
	OpJumpIfFalseLtLocal:   "JumpIfFalseLtLocal",
	OpJumpIfFalseLeLocal:   "JumpIfFalseLeLocal",
	OpJumpIfFalseKeep:      "JumpIfFalseKeep",
	OpJumpIfTrueKeep:       "JumpIfTrueKeep",
	OpJumpIfNotNullishKeep: "JumpIfNotNullishKeep",
	OpJumpIfNotUndef:       "JumpIfNotUndef",
	OpOptChain:             "OptChain",
	OpOptCall:              "OptCall",
	OpClosure:              "Closure",
	OpCall:                 "Call",
	OpCallSpread:           "CallSpread",
	OpNew:                  "New",
	OpNewSpread:            "NewSpread",
	OpReturn:               "Return",
	OpGeneratorStart:       "GeneratorStart",
	OpAwait:                "Await",
	OpYield:                "Yield",
	OpYieldDrop:            "YieldDrop",
	OpYieldStar:            "YieldStar",
	OpThrow:                "Throw",
	OpPushCatch:            "PushCatch",
	OpPushFinally:          "PushFinally",
	OpPopTry:               "PopTry",
	OpGetIter:              "GetIter",
	OpIterNext:             "IterNext",
	OpDelegateCall:         "DelegateCall",
	OpDelegateResult:       "DelegateResult",
	OpGetAsyncIter:         "GetAsyncIter",
	OpAsyncClose:           "AsyncClose",
	OpCheckObject:          "CheckObject",
	OpIterStep:             "IterStep",
	OpIterRest:             "IterRest",
	OpIterClose:            "IterClose",
	OpIterCloseQuiet:       "IterCloseQuiet",
	OpForIn:                "ForIn",
	OpLocalStore:           "LocalStore",
}

// opOperands holds each instruction's operand types in declaration order.
var opOperands = [opCodeCount]string{
	OpNop:                  "",
	OpPop:                  "",
	OpDup:                  "",
	OpDup2:                 "",
	OpSwap:                 "",
	OpRot3:                 "",
	OpRot3Back:             "",
	OpUndef:                "",
	OpNull:                 "",
	OpTrue:                 "",
	OpFalse:                "",
	OpUninit:               "",
	OpInt:                  "i32",
	OpConst:                "u32",
	OpGetLocal:             "u32",
	OpGetLocal2:            "u32,u32",
	OpSetLocal:             "u32",
	OpGetLocalChk:          "u32,atom",
	OpNewCell:              "u32",
	OpGetCell:              "u32",
	OpGetCellChk:           "u32,atom",
	OpSetCell:              "u32",
	OpGetUpval:             "u32",
	OpGetUpvalChk:          "u32,atom",
	OpSetUpval:             "u32",
	OpGetGlobal:            "u32",
	OpTypeofGlobal:         "u32",
	OpThrowConst:           "atom",
	OpThrowRef:             "atom",
	OpThrowType:            "u32",
	OpThrowUnsupported:     "u32",
	OpThrowSyntax:          "u32",
	OpThrowRange:           "u32",
	OpThis:                 "",
	OpCallee:               "",
	OpArguments:            "",
	OpRest:                 "u32",
	OpGetProp:              "atom,u32",
	OpGetPropLocal:         "u32,atom",
	OpSetProp:              "atom,u32",
	OpGetElem:              "",
	OpGetElemLocalOff:      "u8,u32,u32",
	OpSetElem:              "",
	OpSetElemDrop:          "",
	OpPrepElemLocalOff:     "u8,u32,u32",
	OpSetElemLocalOff:      "u8,u32,u32",
	OpDestructProp:         "atom",
	OpDestructElem:         "",
	OpGetPropW:             "atom",
	OpWriteKey:             "",
	OpGetMethod:            "atom,u32",
	OpDelProp:              "atom",
	OpDelElem:              "",
	OpIn:                   "",
	OpInstanceOf:           "",
	OpDefineField:          "atom",
	OpDefineElem:           "",
	OpDefineAccessor:       "atom,bool",
	OpDefineAccessorElem:   "bool",
	OpNameByKey:            "u8",
	OpClass:                "bool",
	OpDefineMethod:         "atom,u8",
	OpSetFields:            "",
	OpInitFields:           "",
	OpInitStatic:           "",
	OpSuperCall:            "u32,u32",
	OpSuperBind:            "",
	OpGetSuper:             "atom,u8",
	OpPutSuper:             "atom,u8",
	OpThrowReference:       "u32",
	OpSetHome:              "u32",
	OpHome:                 "",
	OpCtorReturn:           "bool",
	OpDefineClassField:     "atom,bool",
	OpNewObject:            "u32",
	OpNewArray:             "u32",
	OpArrayPush:            "",
	OpArraySpread:          "",
	OpObjectSpread:         "",
	OpObjRest:              "u32",
	OpRequireCoercible:     "",
	OpToKey:                "",
	OpAdd:                  "",
	OpSub:                  "",
	OpMul:                  "",
	OpDiv:                  "",
	OpMod:                  "",
	OpPow:                  "",
	OpBitAnd:               "",
	OpBitOr:                "",
	OpBitXor:               "",
	OpShl:                  "",
	OpShr:                  "",
	OpUShr:                 "",
	OpEq:                   "",
	OpNe:                   "",
	OpStrictEq:             "",
	OpStrictNe:             "",
	OpLt:                   "",
	OpLe:                   "",
	OpGt:                   "",
	OpGe:                   "",
	OpAddI:                 "i32",
	OpSubI:                 "i32",
	OpMulI:                 "i32",
	OpDivI:                 "i32",
	OpArithI:               "arith,i32",
	OpArithLocals:          "arith,u32,u32",
	OpArithLocalR:          "arith,u32",
	OpArithLocalL:          "arith,u32",
	OpAddMulLocals:         "u8,u32,u32",
	OpMulAddLocals:         "u8,u32,u32",
	OpSubMulLocals:         "u8,u32,u32",
	OpMulSubLocals:         "u8,u32,u32",
	OpDot2Locals:           "u32,u32",
	OpNeg:                  "",
	OpToNumber:             "",
	OpToNumeric:            "",
	OpNot:                  "",
	OpBitNot:               "",
	OpTypeof:               "",
	OpRegExp:               "",
	OpInc:                  "",
	OpDec:                  "",
	OpToStr:                "",
	OpConcat:               "u32",
	OpTemplate:             "u32",
	OpAddLocal:             "u32",
	OpAddLocalI:            "u32,i32",
	OpSubLocalI:            "u32,i32",
	OpIncLocal:             "u32",
	OpDecLocal:             "u32",
	OpForLoopLt:            "u32,u32",
	OpForLoopLe:            "u32,u32",
	OpJump:                 "u32",
	OpJumpIfFalse:          "u32",
	OpJumpIfTrue:           "u32",
	OpJumpUnless:           "arith,u32",
	OpJumpUnlessI:          "arith,i32,u32",
	OpJumpIfFalseLtLocal:   "u32,u32",
	OpJumpIfFalseLeLocal:   "u32,u32",
	OpJumpIfFalseKeep:      "u32",
	OpJumpIfTrueKeep:       "u32",
	OpJumpIfNotNullishKeep: "u32",
	OpJumpIfNotUndef:       "u32",
	OpOptChain:             "u32",
	OpOptCall:              "u32",
	OpClosure:              "u32",
	OpCall:                 "u32",
	OpCallSpread:           "",
	OpNew:                  "u32",
	OpNewSpread:            "",
	OpReturn:               "",
	OpGeneratorStart:       "",
	OpAwait:                "",
	OpYield:                "u32",
	OpYieldDrop:            "u32",
	OpYieldStar:            "u32",
	OpThrow:                "",
	OpPushCatch:            "u32",
	OpPushFinally:          "u32",
	OpPopTry:               "",
	OpGetIter:              "u32,u8",
	OpIterNext:             "u32,u32",
	OpDelegateCall:         "u32,u8,u32",
	OpDelegateResult:       "u32,u8",
	OpGetAsyncIter:         "u32,u8",
	OpAsyncClose:           "u32,u32",
	OpCheckObject:          "",
	OpIterStep:             "u32",
	OpIterRest:             "u32",
	OpIterClose:            "u32",
	OpIterCloseQuiet:       "u32",
	OpForIn:                "u32",
	OpLocalStore:           "u8,u32,u32",
}

// Valid reports whether c is a known instruction.
func (c OpCode) Valid() bool { return c < opCodeCount }

// String returns the instruction's name.
func (c OpCode) String() string {
	if !c.Valid() {
		return fmt.Sprintf("OpCode(%d)", uint8(c))
	}
	return opNames[c]
}

// Operands returns the instruction's operand types in order, comma-separated:
// "u32" and "atom" operands occupy A, B and C in turn, "i32" is Imm, "u8" is
// Byte, "bool" is Flag and "arith" is Arith.
func (c OpCode) Operands() string {
	if !c.Valid() {
		return ""
	}
	return strings.ToLower(opOperands[c])
}

// Op is one instruction with its operands. Index, atom and jump-target
// operands fill A, B and C in the order the instruction lists them; the other
// operand kinds have a field each. Unused fields are zero.
type Op struct {
	Code OpCode
	// Byte is a small flag set, offset or sub-operation.
	Byte uint8
	// Flag is a boolean operand.
	Flag bool
	// Arith is the operator of a fused arithmetic or comparison instruction.
	Arith Arith
	// Imm is a signed integer immediate.
	Imm int32
	A   uint32
	B   uint32
	C   uint32
}

// String renders the instruction as Name(operands...).
func (op Op) String() string {
	shape := op.Code.Operands()
	if shape == "" {
		return op.Code.String()
	}
	regs := []uint32{op.A, op.B, op.C}
	parts := make([]string, 0, 3)
	for _, kind := range strings.Split(shape, ",") {
		switch kind {
		case "u32":
			parts = append(parts, fmt.Sprint(regs[0]))
			regs = regs[1:]
		case "atom":
			parts = append(parts, fmt.Sprintf("atom %d", regs[0]))
			regs = regs[1:]
		case "i32":
			parts = append(parts, fmt.Sprint(op.Imm))
		case "u8":
			parts = append(parts, fmt.Sprint(op.Byte))
		case "bool":
			parts = append(parts, fmt.Sprint(op.Flag))
		case "arith":
			parts = append(parts, op.Arith.String())
		}
	}
	return op.Code.String() + "(" + strings.Join(parts, ", ") + ")"
}

// Arith is the operator of a fused arithmetic or comparison instruction.
type Arith uint8

// Arith operators.
const (
	ArithAdd Arith = iota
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

// arithNames holds each operator's name.
var arithNames = [...]string{
	ArithAdd:      "Add",
	ArithSub:      "Sub",
	ArithMul:      "Mul",
	ArithDiv:      "Div",
	ArithMod:      "Mod",
	ArithLt:       "Lt",
	ArithLe:       "Le",
	ArithGt:       "Gt",
	ArithGe:       "Ge",
	ArithStrictEq: "StrictEq",
	ArithStrictNe: "StrictNe",
}

// IsComparison reports whether the operator compares rather than computes.
func (a Arith) IsComparison() bool {
	switch a {
	case ArithAdd, ArithSub, ArithMul, ArithDiv, ArithMod:
		return false
	default:
		return true
	}
}

// String returns the operator's name.
func (a Arith) String() string {
	if int(a) < len(arithNames) {
		return arithNames[a]
	}
	return fmt.Sprintf("Arith(%d)", uint8(a))
}

// arithOfCode maps the plain binary instructions to their fused operators.
var arithOfCode = map[OpCode]Arith{
	OpAdd:      ArithAdd,
	OpSub:      ArithSub,
	OpMul:      ArithMul,
	OpDiv:      ArithDiv,
	OpMod:      ArithMod,
	OpLt:       ArithLt,
	OpLe:       ArithLe,
	OpGt:       ArithGt,
	OpGe:       ArithGe,
	OpStrictEq: ArithStrictEq,
	OpStrictNe: ArithStrictNe,
}

// ArithOf returns the fused operator a plain binary instruction computes, if
// it has one.
func ArithOf(op Op) (Arith, bool) {
	a, ok := arithOfCode[op.Code]
	return a, ok
}

// CaptureKind tells where a closure finds a captured variable.
type CaptureKind uint8

// Capture kinds.
const (
	// CaptureCell captures a cell of the enclosing frame.
	CaptureCell CaptureKind = iota
	// CaptureUpval captures an upvalue of the enclosing closure.
	CaptureUpval
)

// Capture is one variable a closure captures when it is made.
type Capture struct {
	Kind  CaptureKind
	Index uint32
}

// Site is the part of a member expression an error points at: a base that
// cannot be read at the object, a namespace path's non-string key at the
// key, anything else at the instruction.
type Site uint8

// Sites.
const (
	SiteInstruction Site = iota
	SiteObject
	SiteKey
)

// CallSite is a bytecode source location: a source tag (ProgramSourceTag for
// the main program, source index + 1 for a loaded module) and a byte offset.
type CallSite struct {
	tag    uint32
	offset uint32
}

// NewCallSite returns the site at offset in source (0 for the main program).
// A source index too large for a tag saturates.
func NewCallSite(offset, source uint32) CallSite {
	tag := uint32(math.MaxUint32)
	if source < math.MaxUint32 {
		tag = source + 1
	}
	return CallSite{tag: tag, offset: offset}
}

// CallSiteFromTag returns the site at offset for a source tag. A zero tag,
// which no source has, means the main program.
func CallSiteFromTag(tag, offset uint32) CallSite {
	if tag == 0 {
		tag = ProgramSourceTag
	}
	return CallSite{tag: tag, offset: offset}
}

// IsProgram reports whether the site is in the main program.
func (c CallSite) IsProgram() bool { return c.tag <= ProgramSourceTag }

// Offset returns the site's byte offset.
func (c CallSite) Offset() uint32 { return c.offset }

// Source returns the site's source index: 0 for the main program, n for the
// nth loaded module.
func (c CallSite) Source() uint32 {
	if c.tag == 0 {
		return 0
	}
	return c.tag - 1
}

// Tag returns the site's source tag.
func (c CallSite) Tag() uint32 {
	if c.tag == 0 {
		return ProgramSourceTag
	}
	return c.tag
}

// IC holds one inline-cache word per property-access instruction: where the
// instruction last found its key among the holder's properties. A word is a
// hint, checked on every use, so a stale or shared one is never wrong.
type IC []atomic.Uint32

// NewIC returns n zeroed inline-cache words.
func NewIC(n int) IC { return make(IC, n) }

// Len returns the number of words.
func (ic IC) Len() int { return len(ic) }

// Load returns word i.
func (ic IC) Load(i int) uint32 { return ic[i].Load() }

// Store sets word i.
func (ic IC) Store(i int, v uint32) { ic[i].Store(v) }

// Clone returns a fresh, zeroed cache of the same size: cached hints belong to
// the heap they were learned in.
func (ic IC) Clone() IC { return NewIC(len(ic)) }

// CalleeEntry names the callee of the call or new instruction at PC, as
// errors show it ("o.f", "f(...)").
type CalleeEntry struct {
	PC   uint32
	Name string
}

// MemberSite gives the source offsets of the object and the key of the member
// instruction at PC.
type MemberSite struct {
	PC      uint32
	Offsets [2]uint32
}

// TextSpan is a byte range [Start, End) of program source.
type TextSpan struct {
	Start uint32
	End   uint32
}

// ProtoMeta is the cold, immutable metadata of a FuncProto, shareable by every
// VM that loads it.
type ProtoMeta struct {
	// Pos holds the source offset of each instruction.
	Pos      []uint32
	Captures []Capture
	// Callees names the callee of each nameable call or new instruction, by
	// ascending instruction index.
	Callees []CalleeEntry
	// Sites holds the member sites errors may point at, by ascending
	// instruction index.
	Sites []MemberSite
	// Text is the function's source text as Function.prototype.toString
	// returns it; nil for built-in or compiler-made code.
	Text *TextSpan
	// ICLen is the number of inline-cache words the code uses.
	ICLen uint32
}

// emptyProtoMeta is the shared metadata of functions that have none.
var emptyProtoMeta = sync.OnceValue(func() *ProtoMeta { return &ProtoMeta{} })

// EmptyProtoMeta returns the shared empty metadata. Callers must not modify it.
func EmptyProtoMeta() *ProtoMeta { return emptyProtoMeta() }

// FuncProto is a compiled function: its code, metadata and shape.
type FuncProto struct {
	// IC is the function's inline cache, sized by Meta.ICLen.
	IC   IC
	Code []Op
	Meta *ProtoMeta
	Name Atom
	// NParams is the number of declared parameters; Length is the function's
	// length property.
	NParams uint32
	Length  uint32
	NLocals uint32
	// SourceTag is the source the code came from (see CallSite).
	SourceTag   uint32
	IsAsync     bool
	IsGenerator bool
	IsArrow     bool
	IsProgram   bool
	// IsModuleEntry marks the top-level entry of a synchronous compiled module.
	IsModuleEntry bool
	// Class is ClassNone, ClassBase or ClassDerived.
	Class uint8
	// Home marks an arrow that reads its method's home object, taken when it is made.
	Home bool
	// NeedsExtra keeps arguments beyond NParams, for rest parameters and arguments.
	NeedsExtra bool
	// Implicit marks a class's implicit constructor, whose frame never shows in a stack.
	Implicit bool
}

// Source returns the function's source index: 0 for the main program, n for
// the nth loaded module.
func (p *FuncProto) Source() uint32 { return CallSiteFromTag(p.SourceTag, 0).Source() }

// meta returns the function's metadata, or the empty metadata.
func (p *FuncProto) meta() *ProtoMeta {
	if p.Meta == nil {
		return EmptyProtoMeta()
	}
	return p.Meta
}

// Atoms returns the atoms the function names: its own name, then the keys and
// binding names of its instructions in order.
func (p *FuncProto) Atoms() []Atom {
	atoms := []Atom{p.Name}
	for i := range p.Code {
		if field := atomOperand(&p.Code[i]); field != nil {
			atoms = append(atoms, Atom(*field))
		}
	}
	return atoms
}

// Callee returns the name of the callee of the call or new instruction at at.
func (p *FuncProto) Callee(at int) (string, bool) {
	callees := p.meta().Callees
	i := sort.Search(len(callees), func(i int) bool { return int64(callees[i].PC) >= int64(at) })
	if i == len(callees) || int64(callees[i].PC) != int64(at) {
		return "", false
	}
	return callees[i].Name, true
}

// Site returns where an error the instruction at at raised points, for an
// error that names part site of its member expression. It reports false when
// the instruction has no member site or site is SiteInstruction.
func (p *FuncProto) Site(at int, site Site) (uint32, bool) {
	sites := p.meta().Sites
	i := sort.Search(len(sites), func(i int) bool { return int64(sites[i].PC) >= int64(at) })
	if i == len(sites) || int64(sites[i].PC) != int64(at) {
		return 0, false
	}
	switch site {
	case SiteObject:
		return sites[i].Offsets[0], true
	case SiteKey:
		return sites[i].Offsets[1], true
	default:
		return 0, false
	}
}

// ModuleSource is the source of a named module, kept for diagnostics.
type ModuleSource struct {
	Name       string
	Code       string
	TypeScript bool
	// LineOffset counts wrapper lines before the body, subtracted when
	// reporting a position.
	LineOffset uint32
}

// BigIntConst is a BigInt constant: the Program.Consts index that holds it
// once the program loads, and its value.
type BigIntConst struct {
	Index uint32
	Value *big.Int
}

// TemplateSite is a tagged template's text, as string constants: each part
// cooked (nil for an invalid escape) and raw.
type TemplateSite struct {
	Cooked []*Value
	Raw    []Value
}

// Program is a compiled script or module.
type Program struct {
	Protos  []*FuncProto
	Consts  []Value
	BigInts []BigIntConst
	// Globals holds the global names GetGlobal reads, by slot.
	Globals []Atom
	// Templates holds the strings of each tagged template site.
	Templates []TemplateSite
	// NamesConstructor records whether the code names "constructor", through
	// which it may reach a built-in constructor without its global.
	NamesConstructor bool
}

// atomOperand returns the operand field of op that holds an atom, or nil.
func atomOperand(op *Op) *uint32 {
	switch op.Code {
	case OpGetLocalChk, OpGetCellChk, OpGetUpvalChk, OpGetPropLocal:
		return &op.B
	case OpThrowConst, OpThrowRef, OpGetProp, OpSetProp, OpDestructProp, OpGetPropW, OpGetMethod, OpDelProp,
		OpDefineField, OpDefineAccessor, OpDefineMethod, OpGetSuper, OpPutSuper, OpDefineClassField:
		return &op.A
	default:
		return nil
	}
}

// addBase adds base to *field, reporting false on uint32 overflow.
func addBase(field *uint32, base uint32) bool {
	if *field > math.MaxUint32-base {
		return false
	}
	*field += base
	return true
}

// RebaseOp shifts the table indexes of one instruction and remaps its atom
// when a precompiled module merges into a live VM: function prototypes by
// protoBase, constants by constBase, global slots by globalBase and template
// sites by templateBase. It reports false when an index overflows uint32 or
// the instruction is unknown, leaving the instruction unchanged.
func RebaseOp(op *Op, protoBase, constBase, globalBase, templateBase uint32, remapAtom func(Atom) Atom) bool {
	switch op.Code {
	// Function prototype index.
	case OpClosure:
		return addBase(&op.A, protoBase)

	// Constant pool index.
	case OpConst, OpThrowType, OpThrowUnsupported, OpThrowSyntax, OpThrowRange, OpThrowReference:
		return addBase(&op.A, constBase)

	// Global slot index.
	case OpGetGlobal, OpTypeofGlobal:
		return addBase(&op.A, globalBase)

	// Tagged template site index.
	case OpTemplate:
		return addBase(&op.A, templateBase)

	// Interned property and binding names.
	case OpGetLocalChk, OpGetCellChk, OpGetUpvalChk, OpThrowConst, OpThrowRef, OpGetProp, OpGetPropLocal,
		OpSetProp, OpDestructProp, OpGetPropW, OpGetMethod, OpDelProp, OpDefineField, OpDefineAccessor,
		OpDefineMethod, OpGetSuper, OpPutSuper, OpDefineClassField:
		field := atomOperand(op)
		*field = uint32(remapAtom(Atom(*field)))
		return true

	// Instructions carrying no table indexes or atoms.
	case OpNop, OpPop, OpDup, OpDup2, OpSwap, OpRot3, OpRot3Back, OpUndef, OpNull, OpTrue, OpFalse, OpUninit,
		OpInt, OpGetLocal, OpGetLocal2, OpSetLocal, OpNewCell, OpGetCell, OpSetCell, OpGetUpval, OpSetUpval,
		OpThis, OpCallee, OpArguments, OpRest, OpGetElem, OpGetElemLocalOff, OpSetElem, OpSetElemDrop,
		OpPrepElemLocalOff, OpSetElemLocalOff, OpDestructElem, OpWriteKey, OpDelElem, OpIn, OpInstanceOf,
		OpDefineElem, OpDefineAccessorElem, OpNameByKey, OpClass, OpSetFields, OpInitFields, OpInitStatic,
		OpSuperCall, OpSuperBind, OpSetHome, OpHome, OpCtorReturn, OpNewObject, OpNewArray, OpArrayPush,
		OpArraySpread, OpObjectSpread, OpObjRest, OpRequireCoercible, OpToKey,
		OpAdd, OpSub, OpMul, OpDiv, OpMod, OpPow, OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr,
		OpEq, OpNe, OpStrictEq, OpStrictNe, OpLt, OpLe, OpGt, OpGe,
		OpAddI, OpSubI, OpMulI, OpDivI, OpArithI, OpArithLocals, OpArithLocalR, OpArithLocalL,
		OpAddMulLocals, OpMulAddLocals, OpSubMulLocals, OpMulSubLocals, OpDot2Locals,
		OpNeg, OpToNumber, OpToNumeric, OpNot, OpBitNot, OpTypeof, OpRegExp, OpInc, OpDec, OpToStr, OpConcat,
		OpAddLocal, OpAddLocalI, OpSubLocalI, OpLocalStore, OpIncLocal, OpDecLocal, OpForLoopLt, OpForLoopLe,
		OpJump, OpJumpIfFalse, OpJumpIfTrue, OpJumpUnless, OpJumpUnlessI, OpJumpIfFalseLtLocal,
		OpJumpIfFalseLeLocal, OpJumpIfFalseKeep, OpJumpIfTrueKeep, OpJumpIfNotNullishKeep, OpJumpIfNotUndef,
		OpOptChain, OpOptCall, OpCall, OpCallSpread, OpNew, OpNewSpread, OpReturn, OpGeneratorStart, OpAwait,
		OpYield, OpYieldDrop, OpYieldStar, OpThrow, OpPushCatch, OpPushFinally, OpPopTry,
		OpGetIter, OpIterNext, OpDelegateCall, OpDelegateResult, OpGetAsyncIter, OpAsyncClose, OpCheckObject,
		OpIterStep, OpIterRest, OpIterClose, OpIterCloseQuiet, OpForIn:
		return true

	default:
		return false
	}
}

// Inline-cache slot limits: GetPropLocal packs its slot into 16 bits, and the
// other property instructions keep math.MaxUint32 free.
const (
	maxPackedICSlot = math.MaxUint16
	maxICSlot       = math.MaxUint32 - 1
)

// AssignICSlots gives every property-access instruction (GetProp, SetProp,
// GetMethod, GetPropLocal) a dense inline-cache slot, in code order, and
// returns how many slots the code needs.
//
// GetPropLocal keeps its local in the low 16 bits of A and takes its slot in
// the high 16 bits, saturating at math.MaxUint16 when a function has more
// property sites: cache words are checked hints, so sharing the last one is
// always sound.
func AssignICSlots(code []Op) uint32 {
	var next uint32
	for i := range code {
		op := &code[i]
		switch op.Code {
		case OpGetProp, OpSetProp, OpGetMethod:
			op.B = min(next, maxICSlot)
			if next < math.MaxUint32 {
				next++
			}
		case OpGetPropLocal:
			slot := min(next, maxPackedICSlot)
			op.A = op.A&packMask | slot<<packShift
			if slot == next {
				next++
			}
		}
	}
	return next
}
