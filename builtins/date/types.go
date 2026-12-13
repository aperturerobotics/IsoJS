// Package date implements the ECMAScript Date built-in, calendar time model,
// date string parsing and formatting, and locale argument reading.
package date

// ObjID identifies an allocated object on the VM heap.
type ObjID uint32

// ValueKind tags the runtime representation of a JavaScript value.
type ValueKind uint8

const (
	// KindUndef is the undefined value.
	KindUndef ValueKind = iota
	// KindUninit is the uninitialized receiver sentinel passed to constructor
	// calls.
	KindUninit
	// KindNull is the null value.
	KindNull
	// KindBool is a boolean.
	KindBool
	// KindNum is a number.
	KindNum
	// KindStr is a string.
	KindStr
	// KindBig is a BigInt carried as decimal text.
	KindBig
	// KindSym is a symbol.
	KindSym
	// KindObj is an object reference.
	KindObj
)

// Value represents a JavaScript value passed across VM builtin boundaries.
type Value struct {
	// Kind is the representation tag that selects which other fields are
	// meaningful.
	Kind ValueKind
	// Bool holds the value of a KindBool value.
	Bool bool
	// Num holds the value of a KindNum value.
	Num float64
	// Str holds the text of a KindStr value, or the decimal digits of a KindBig
	// value.
	Str string
	// Obj holds the object reference of a KindObj value.
	Obj ObjID
}

// UndefValue returns an undefined Value.
func UndefValue() Value { return Value{Kind: KindUndef} }

// UninitValue returns an uninitialized receiver sentinel used for constructor calls.
func UninitValue() Value { return Value{Kind: KindUninit} }

// NullValue returns a null Value.
func NullValue() Value { return Value{Kind: KindNull} }

// BoolValue returns a boolean Value.
func BoolValue(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// NumValue returns a numeric Value.
func NumValue(n float64) Value { return Value{Kind: KindNum, Num: n} }

// StrValue returns a string Value.
func StrValue(s string) Value { return Value{Kind: KindStr, Str: s} }

// BigValue returns a BigInt Value represented by its decimal text.
func BigValue(digits string) Value { return Value{Kind: KindBig, Str: digits} }

// SymValue returns a symbol Value.
func SymValue() Value { return Value{Kind: KindSym} }

// ObjValue returns an object reference Value.
func ObjValue(id ObjID) Value { return Value{Kind: KindObj, Obj: id} }

// Hint controls ToPrimitive conversion order.
type Hint uint8

const (
	// HintDefault converts with the default preference, in which a Date acts as a
	// string.
	HintDefault Hint = iota
	// HintNumber prefers the numeric representation.
	HintNumber
	// HintString prefers the string representation.
	HintString
)

// DateKind selects which portion of a date-time is formatted by toLocale*String.
type DateKind uint8

const (
	// DateKindDateTime formats both the date and the time, as toLocaleString does.
	DateKindDateTime DateKind = iota
	// DateKindDate formats the date only, as toLocaleDateString does.
	DateKindDate
	// DateKindTime formats the time only, as toLocaleTimeString does.
	DateKindTime
)

// NativeFn is the signature of a native builtin function registered on a VM.
type NativeFn func(vm VM, this Value, args []Value, callee ObjID) (Value, error)

// ClockProvider supplies a custom run clock and UTC offset.
type ClockProvider interface {
	// NowMS returns the current time in milliseconds since the Unix epoch.
	NowMS() (float64, error)
	// UTCOffsetMS returns the UTC offset in milliseconds at time t, with the zone
	// designation.
	UTCOffsetMS(t float64) (float64, string)
}

// LocaleErrorKind distinguishes RangeError from TypeError in locale option resolution.
type LocaleErrorKind uint8

const (
	// LocaleRangeError reports an invalid option value, thrown as a RangeError.
	LocaleRangeError LocaleErrorKind = iota
	// LocaleTypeError reports an option of the wrong type, thrown as a TypeError.
	LocaleTypeError
)

// NewRangeError creates a LocaleError with LocaleRangeError kind.
func NewRangeError(msg string) *LocaleError {
	return &LocaleError{Kind: LocaleRangeError, Message: msg}
}

// NewTypeError creates a LocaleError with LocaleTypeError kind.
func NewTypeError(msg string) *LocaleError {
	return &LocaleError{Kind: LocaleTypeError, Message: msg}
}

// LocaleProvider formats dates and numbers according to locale tags and resolved options.
type LocaleProvider interface {
	// FormatDate formats time value t for the locale tags and resolved Intl.DateTimeFormat options.
	FormatDate(t float64, tags []string, opts *DateLocaleOptions) (string, error)
	// FormatNumber formats input for the locale tags and resolved Intl.NumberFormat options.
	FormatNumber(input Numeric, tags []string, opts *NumberOptions) (string, error)
}

// MaxArrayLen is the upper bound accepted for array-like locale list lengths.
const MaxArrayLen = 1 << 24

// VM defines the runtime operations required by Date and locale built-ins.
type VM interface {
	// ObjectProto returns the Object prototype.
	ObjectProto() ObjID
	// NewPlainObject allocates an ordinary object with the given prototype.
	NewPlainObject(proto ObjID) ObjID
	// SetDateProto records proto as the prototype of Date objects.
	SetDateProto(proto ObjID)
	// DateProto returns the prototype of Date objects.
	DateProto() ObjID
	// EnsureDate makes sure the Date object class exists before a Date is
	// allocated.
	EnsureDate()

	// NewCtor creates a constructor function with the given prototype and native
	// data.
	NewCtor(name string, length int, fn NativeFn, proto ObjID, data Value) ObjID
	// DefineMethods defines non-enumerable methods on obj.
	DefineMethods(obj ObjID, methods []MethodSpec)
	// DefineMethod defines one non-enumerable method on obj.
	DefineMethod(obj ObjID, name string, length int, fn NativeFn)
	// DefineHidden defines a non-enumerable property on obj.
	DefineHidden(obj ObjID, name string, val Value)
	// NewNativeFn creates a native function value carrying data for NativeData.
	NewNativeFn(name string, length int, fn NativeFn, data Value) Value
	// NativeData returns the data a native function was created with.
	NativeData(callee ObjID) Value

	// AllocDate allocates a Date object with the internal time value t.
	AllocDate(proto ObjID, t float64) ObjID
	// DateTime returns the time value of a Date object, and false when id is not a
	// Date.
	DateTime(id ObjID) (float64, bool)
	// SetDateTime replaces the time value of the Date object id.
	SetDateTime(id ObjID, t float64)

	// StringVal returns a string value holding s.
	StringVal(s string) Value
	// StringOf converts v to a string.
	StringOf(v Value) (string, error)
	// NumberOf converts v to a number.
	NumberOf(v Value) (float64, error)
	// BigText returns the decimal text of a BigInt value.
	BigText(v Value) string
	// Truthy reports whether v is truthy.
	Truthy(v Value) bool
	// Convert applies ToPrimitive to values in place, using hints[i] for
	// values[i], or hints[0] for every value when repeatHint is set.
	Convert(hints []Hint, values []Value, repeatHint bool) error
	// FinishConversion returns val and err after a call that converted values.
	FinishConversion(val Value, err error) (Value, error)

	// Reading runs fn so that the side effects of getters it triggers stay
	// ordered.
	Reading(fn func() error) error
	// ArrayItems returns the elements of an array object, and false when id is not
	// an array.
	ArrayItems(id ObjID) ([]Value, bool)
	// GetProp reads the property name of id.
	GetProp(id ObjID, name string) Value
	// HasProp reports whether id has the property name.
	HasProp(id ObjID, name string) bool

	// RangeError creates a RangeError with msg.
	RangeError(msg string) error
	// TypeError creates a TypeError with msg.
	TypeError(msg string) error
	// Error creates an Error with msg.
	Error(msg string) error
	// IncompatibleReceiver creates the error for calling the method with an
	// incompatible receiver.
	IncompatibleReceiver(method string, this Value) error

	// Clock returns the run clock.
	Clock() ClockProvider
	// Locale returns the locale provider, or nil when there is none.
	Locale() LocaleProvider
	// HasCustomLocale reports whether the locale provider is a custom one.
	HasCustomLocale() bool
	// ResolveDateLocale resolves the date options for req at time t, with valid
	// false when t is not a valid date, and checks the zone when validateZone is
	// set.
	ResolveDateLocale(t float64, req *DateLocaleRequest, validateZone bool) (*DateLocaleOptions, bool, error)
}
