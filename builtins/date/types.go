// Package date implements the ECMAScript Date built-in, calendar time model,
// date string parsing and formatting, and locale argument reading.
package date

// ObjID identifies an allocated object on the VM heap.
type ObjID uint32

// ValueKind tags the runtime representation of a JavaScript value.
type ValueKind uint8

const (
	KindUndef ValueKind = iota
	KindUninit
	KindNull
	KindBool
	KindNum
	KindStr
	KindBig
	KindSym
	KindObj
)

// Value represents a JavaScript value passed across VM builtin boundaries.
type Value struct {
	Kind ValueKind
	Bool bool
	Num  float64
	Str  string
	Obj  ObjID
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
	HintDefault Hint = iota
	HintNumber
	HintString
)

// DateKind selects which portion of a date-time is formatted by toLocale*String.
type DateKind uint8

const (
	DateKindDateTime DateKind = iota
	DateKindDate
	DateKindTime
)

// NativeFn is the signature of a native builtin function registered on a VM.
type NativeFn func(vm VM, this Value, args []Value, callee ObjID) (Value, error)

// MethodSpec describes a native method to attach to an object.
type MethodSpec struct {
	Name   string
	Length int
	Fn     NativeFn
}

// ClockProvider supplies a custom run clock and UTC offset.
type ClockProvider interface {
	NowMS() (float64, error)
	UTCOffsetMS(t float64) (float64, string)
}

// DateLocaleOptions holds the string/boolean/numeric options resolved for Intl.DateTimeFormat.
type DateLocaleOptions struct {
	Calendar               *string
	Hour12                 *bool
	HourCycle              *string
	TimeZone               *string
	Weekday                *string
	Era                    *string
	Year                   *string
	Month                  *string
	Day                    *string
	DayPeriod              *string
	Hour                   *string
	Minute                 *string
	Second                 *string
	FractionalSecondDigits *float64
	TimeZoneName           *string
	DateStyle              *string
	TimeStyle              *string
}

// DateLocaleRequest bundles the kind, locale tags, and options for date locale resolution.
type DateLocaleRequest struct {
	Kind    DateKind
	Tags    []string
	Options DateLocaleOptions
}

// LocaleErrorKind distinguishes RangeError from TypeError in locale option resolution.
type LocaleErrorKind uint8

const (
	LocaleRangeError LocaleErrorKind = iota
	LocaleTypeError
)

// LocaleError represents an ECMAScript RangeError or TypeError raised during locale resolution.
type LocaleError struct {
	Kind    LocaleErrorKind
	Message string
}

func (e *LocaleError) Error() string { return e.Message }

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

// OptionEntry pairs an index in an option-name table with its converted primitive Value.
type OptionEntry struct {
	Index int
	Value Value
}

// LocaleArgs holds the converted locale tag strings and option entries from ReadLocaleArgs.
type LocaleArgs struct {
	Tags    []string
	Options []OptionEntry
}

// MaxArrayLen is the upper bound accepted for array-like locale list lengths.
const MaxArrayLen = 1 << 24

// VM defines the runtime operations required by Date and locale built-ins.
type VM interface {
	ObjectProto() ObjID
	NewPlainObject(proto ObjID) ObjID
	SetDateProto(proto ObjID)
	DateProto() ObjID
	EnsureDate()

	NewCtor(name string, length int, fn NativeFn, proto ObjID, data Value) ObjID
	DefineMethods(obj ObjID, methods []MethodSpec)
	DefineMethod(obj ObjID, name string, length int, fn NativeFn)
	DefineHidden(obj ObjID, name string, val Value)
	NewNativeFn(name string, length int, fn NativeFn, data Value) Value
	NativeData(callee ObjID) Value

	AllocDate(proto ObjID, t float64) ObjID
	DateTime(id ObjID) (float64, bool)
	SetDateTime(id ObjID, t float64)

	StringVal(s string) Value
	StringOf(v Value) (string, error)
	NumberOf(v Value) (float64, error)
	BigText(v Value) string
	Truthy(v Value) bool
	Convert(hints []Hint, values []Value, repeatHint bool) error
	FinishConversion(val Value, err error) (Value, error)

	Reading(fn func() error) error
	ArrayItems(id ObjID) ([]Value, bool)
	GetProp(id ObjID, name string) Value
	HasProp(id ObjID, name string) bool

	RangeError(msg string) error
	TypeError(msg string) error
	Error(msg string) error
	IncompatibleReceiver(method string, this Value) error

	Clock() ClockProvider
	Locale() LocaleProvider
	HasCustomLocale() bool
	ResolveDateLocale(t float64, req *DateLocaleRequest, validateZone bool) (*DateLocaleOptions, bool, error)
}
