package builtins

import (
	"math/big"
)

// Engine limits and well-known symbol keys.
const (
	// DefaultMaxStringLen is the default upper bound on string length in UTF-16
	// code units.
	DefaultMaxStringLen = 1 << 28
	// DefaultMaxArrayLen is the default upper bound on array length.
	DefaultMaxArrayLen = 1 << 24
	// DefaultRNGSeed is the default seed of the random number generator.
	DefaultRNGSeed = 0x853c49e6748fea9b

	// SymIterator is the property key of Symbol.iterator.
	SymIterator = "Symbol.iterator"
	// SubSumPrecise selects the Math.sumPrecise operation of a callbacks frame.
	SubSumPrecise = 1
	// ForOfSlotOffset is the index of the frame slot that holds the accumulator
	// array of a for-of loop.
	ForOfSlotOffset = 0
)

// ValueKind discriminates the runtime type of a Value.
type ValueKind uint8

const (
	// KindUndef is the undefined value.
	KindUndef ValueKind = iota
	// KindNull is the null value.
	KindNull
	// KindBool is a boolean.
	KindBool
	// KindNum is a number.
	KindNum
	// KindStr is a string, identified by Str.
	KindStr
	// KindBig is a BigInt, held in Big.
	KindBig
	// KindObj is an object reference.
	KindObj
	// KindUninit is the sentinel receiver of a new constructor invocation.
	KindUninit
)

// ObjectID indexes an object in VM.Heap.
type ObjectID uint32

// Value represents a JavaScript runtime value.
type Value struct {
	// Kind is the tag that selects which other fields are meaningful.
	Kind ValueKind
	// Bool holds the value of a KindBool value.
	Bool bool
	// Num holds the value of a KindNum value.
	Num float64
	// Str identifies the string of a KindStr value.
	Str StrID
	// Big holds the integer of a KindBig value.
	Big *big.Int
	// Obj identifies the object of a KindObj value.
	Obj ObjectID
}

// Hint specifies the preferred primitive type during ToPrimitive conversion.
type Hint uint8

const (
	// HintDefault converts with the default preference.
	HintDefault Hint = iota
	// HintString prefers the string representation.
	HintString
	// HintNumber prefers the numeric representation.
	HintNumber
)

// FastMath tags built-in methods eligible for inline VM fast paths.
type FastMath uint8

const (
	// FastMathNone marks a method with no fast path.
	FastMathNone FastMath = iota
	// FastMathGeneratorNext marks generator next.
	FastMathGeneratorNext
	// FastMathStrCharCodeAt marks String.prototype.charCodeAt.
	FastMathStrCharCodeAt
	// FastMathFloor marks Math.floor.
	FastMathFloor
	// FastMathCeil marks Math.ceil.
	FastMathCeil
	// FastMathTrunc marks Math.trunc.
	FastMathTrunc
	// FastMathRound marks Math.round.
	FastMathRound
	// FastMathAbs marks Math.abs.
	FastMathAbs
	// FastMathSqrt marks Math.sqrt.
	FastMathSqrt
	// FastMathSin marks Math.sin.
	FastMathSin
	// FastMathCos marks Math.cos.
	FastMathCos
	// FastMathLog marks Math.log.
	FastMathLog
	// FastMathFround marks Math.fround.
	FastMathFround
	// FastMathMin marks Math.min.
	FastMathMin
	// FastMathMax marks Math.max.
	FastMathMax
	// FastMathImul marks Math.imul.
	FastMathImul
)

// NativeFn is the signature of a built-in JavaScript function.
type NativeFn func(vm *VM, this Value, args []Value, callee ObjectID) (Value, error)

// ObjectKind discriminates the internal storage of a heap Object.
type ObjectKind uint8

const (
	// ObjPlain is an ordinary object.
	ObjPlain ObjectKind = iota
	// ObjArray is an array, whose elements are in Items.
	ObjArray
	// ObjNative is a built-in function implemented by Fn.
	ObjNative
	// ObjRegExp is a RegExp.
	ObjRegExp
	// ObjNamespace is a namespace object.
	ObjNamespace
	// ObjPromise is a promise.
	ObjPromise
	// ObjFunction is a function object.
	ObjFunction
	// ObjIterator is an iterator over IterItems.
	ObjIterator
)

// RandomProvider supplies host-backed random numbers in [0, 1).
type RandomProvider interface {
	// NextFloat64 returns the next random number in [0, 1).
	NextFloat64() (float64, error)
}

// Usage represents Intl.Collator usage option.
type Usage uint8

const (
	// UsageSort selects comparison for sorting.
	UsageSort Usage = iota
	// UsageSearch selects comparison for searching.
	UsageSearch
)

// CaseFirst represents Intl.Collator caseFirst option.
type CaseFirst uint8

const (
	// CaseFirstUpper sorts upper case before lower case.
	CaseFirstUpper CaseFirst = iota
	// CaseFirstLower sorts lower case before upper case.
	CaseFirstLower
	// CaseFirstFalse leaves the case order to the locale.
	CaseFirstFalse
)

// Sensitivity represents Intl.Collator sensitivity option.
type Sensitivity uint8

const (
	// SensitivityBase treats only differences between base letters as significant.
	SensitivityBase Sensitivity = iota
	// SensitivityAccent treats differences in accents as significant too.
	SensitivityAccent
	// SensitivityCase treats differences in case as significant too.
	SensitivityCase
	// SensitivityVariant treats every difference as significant.
	SensitivityVariant
)

// LocaleProvider implements host-backed collation and locale number formatting.
type LocaleProvider interface {
	// Compare compares a and b for the locale tags and the collator options,
	// returning a negative number, zero, or a positive number.
	Compare(a, b string, tags []string, opts *CollatorOptions) (int, error)
	// FormatNumber formats x for the toLocaleString arguments in args.
	FormatNumber(x float64, args []Value) (string, error)
}

// NativeOp identifies a resumable native frame operation.
type NativeOp uint8

const (
	// NativeOpReplaceWith is the String replace operation that calls a replacement
	// function.
	NativeOpReplaceWith NativeOp = iota + 1
	// NativeOpCallbacks is an operation that a ForOfHandler drives.
	NativeOpCallbacks
)

// FrameInputKind discriminates the input delivered to a resumable native frame.
type FrameInputKind uint8

const (
	// InputStart starts the frame.
	InputStart FrameInputKind = iota
	// InputReturned delivers the value that a call or conversion returned.
	InputReturned
	// InputThrew delivers the error that a call or conversion threw.
	InputThrew
	// InputFinished delivers the end of the frame's work.
	InputFinished
)

// StepKind discriminates the result of a native frame step.
type StepKind uint8

const (
	// StepCall asks for a call or conversion before the frame continues.
	StepCall StepKind = iota
	// StepDone ends the frame with its final value.
	StepDone
)

// ForOfFlow controls iteration in a ForOf handler.
type ForOfFlow uint8

const (
	// FlowNext continues with the next item.
	FlowNext ForOfFlow = iota
	// FlowBreak stops the iteration.
	FlowBreak
)

// ForOfHandler receives items from a resumable for-of native loop.
type ForOfHandler interface {
	// Item receives one iterated item.
	Item(vm *VM, fr *NativeFrame, x Value) (ForOfFlow, error)
	// Finish produces the final result once the iteration ends.
	Finish(vm *VM, fr *NativeFrame) (Value, error)
}
