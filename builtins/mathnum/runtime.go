package builtins

import (
	"math"
	"math/big"
	"strconv"
	"strings"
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

// UndefValue returns the JavaScript undefined value.
func UndefValue() Value { return Value{Kind: KindUndef} }

// NullValue returns the JavaScript null value.
func NullValue() Value { return Value{Kind: KindNull} }

// UninitValue returns the sentinel value indicating a "new" constructor invocation.
func UninitValue() Value { return Value{Kind: KindUninit} }

// BoolValue returns a boolean Value.
func BoolValue(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// NumValue returns a numeric Value.
func NumValue(n float64) Value { return Value{Kind: KindNum, Num: n} }

// StrValue returns a string Value referencing id.
func StrValue(id StrID) Value { return Value{Kind: KindStr, Str: id} }

// BigValue returns a BigInt Value.
func BigValue(b *big.Int) Value { return Value{Kind: KindBig, Big: b} }

// ObjValue returns an object Value referencing id.
func ObjValue(id ObjectID) Value { return Value{Kind: KindObj, Obj: id} }

// IsNullish reports whether v is null or undefined.
func (v Value) IsNullish() bool {
	return v.Kind == KindUndef || v.Kind == KindNull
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

func stringToNumber(s string) float64 {
	// Trim JS whitespace and parse signed Infinity, radix prefixes, or decimal float.
	s = strings.TrimFunc(s, IsJSWhitespace)
	if s == "" {
		return 0
	}
	switch s {
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		n, err := strconv.ParseUint(s[2:], 16, 64)
		if err != nil {
			return math.NaN()
		}
		return float64(n)
	}
	if strings.HasPrefix(s, "0b") || strings.HasPrefix(s, "0B") {
		n, err := strconv.ParseUint(s[2:], 2, 64)
		if err != nil {
			return math.NaN()
		}
		return float64(n)
	}
	if strings.HasPrefix(s, "0o") || strings.HasPrefix(s, "0O") {
		n, err := strconv.ParseUint(s[2:], 8, 64)
		if err != nil {
			return math.NaN()
		}
		return float64(n)
	}

	// Parse the text as a decimal floating point number, giving NaN when it is not
	// one.
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return math.NaN()
	}
	return f
}

// WithPrimitives converts a list of values with hints and invokes body.
func WithPrimitives(vm *VM, hints []Hint, vals []Value, body func(*VM, []Value) (Value, error)) (Value, error) {
	// Convert all values once before invoking body, then finalize conversion fuel.
	var c Conversions
	converted, err := c.Converted(vm, hints, vals)
	if err != nil {
		return UndefValue(), err
	}
	res, err := body(vm, converted)
	return c.Finish(vm, res, err)
}

// Arg returns args[i] or undefined if i is out of bounds.
func Arg(args []Value, i int) Value {
	if i < 0 || i >= len(args) {
		return UndefValue()
	}
	return args[i]
}

// ToIndex converts an index argument relative to length, applying defaultIdx when undefined.
func ToIndex(vm *VM, v Value, length, defaultIdx int) (int, error) {
	// Clamp negative indices from the end and positive indices to length.
	if v.Kind == KindUndef {
		return defaultIdx, nil
	}
	n, err := vm.NumberOf(v)
	if err != nil {
		return 0, err
	}
	i := ToInteger(n)
	if i < 0 {
		i += float64(length)
		if i < 0 {
			return 0, nil
		}
	}
	if i > float64(length) {
		return length, nil
	}
	return int(i), nil
}

// AsRegExp returns the RegExp Object if v is a RegExp object, else nil.
func AsRegExp(vm *VM, v Value) *Object {
	if v.Kind != KindObj || int(v.Obj) >= len(vm.Heap) {
		return nil
	}
	obj := vm.Heap[v.Obj]
	if obj.Kind == ObjRegExp {
		return obj
	}
	return nil
}

// RegExpSplit splits subject s by regular expression re up to limit.
func RegExpSplit(vm *VM, s StrID, re *Object, limitVal Value) (Value, error) {
	// Resolve limit per ECMA-262 RegExp.prototype[@@split].
	limit := int(math.MaxUint32)
	if limitVal.Kind != KindUndef {
		n, err := vm.NumberOf(limitVal)
		if err != nil {
			return UndefValue(), err
		}
		limit = int(ToUint32(n))
	}
	if limit == 0 {
		return vm.NewArray(nil), nil
	}

	// Find every match, returning the subject whole when there are none, then cut
	// the subject between the matches.
	text := vm.Text(s)
	locs := re.RegExp.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		return vm.NewArray([]Value{StrValue(s)}), nil
	}
	parts := make([]Value, 0, len(locs)+1)
	last := 0
	for _, loc := range locs {
		if len(parts) >= limit {
			break
		}
		parts = append(parts, vm.StringVal(text[last:loc[0]]))

		// Include capturing groups if present.
		for g := 2; g < len(loc) && len(parts) < limit; g += 2 {
			if loc[g] < 0 {
				parts = append(parts, UndefValue())
			} else {
				parts = append(parts, vm.StringVal(text[loc[g]:loc[g+1]]))
			}
		}
		last = loc[1]
	}
	if len(parts) < limit {
		parts = append(parts, vm.StringVal(text[last:]))
	}
	return vm.NewArray(parts), nil
}

// RegExpMatch executes String.prototype.match against a RegExp or string pattern.
func RegExpMatch(vm *VM, s StrID, pat Value) (Value, error) {
	// Convert non-RegExp pattern to a RegExp.
	reObj, err := toRegExpObj(vm, pat, "")
	if err != nil {
		return UndefValue(), err
	}
	text := vm.Text(s)
	if strings.Contains(reObj.RegExpFlag, "g") {
		matches := reObj.RegExp.FindAllString(text, -1)
		if len(matches) == 0 {
			return NullValue(), nil
		}
		items := make([]Value, len(matches))
		for i, m := range matches {
			items[i] = vm.StringVal(m)
		}
		return vm.NewArray(items), nil
	}
	loc := reObj.RegExp.FindStringSubmatchIndex(text)
	if loc == nil {
		return NullValue(), nil
	}
	return buildMatchArray(vm, text, loc), nil
}

// RegExpMatchAll executes String.prototype.matchAll and returns an iterator of match arrays.
func RegExpMatchAll(vm *VM, s StrID, pat Value) (Value, error) {
	// Require the global flag when a RegExp is passed directly.
	reObj := AsRegExp(vm, pat)
	if reObj != nil {
		if !strings.Contains(reObj.RegExpFlag, "g") {
			return UndefValue(), vm.TypeError("String.prototype.matchAll called with a non-global RegExp argument")
		}
	} else {
		var err error
		reObj, err = toRegExpObj(vm, pat, "g")
		if err != nil {
			return UndefValue(), err
		}
	}
	text := vm.Text(s)
	locs := reObj.RegExp.FindAllStringSubmatchIndex(text, -1)
	items := make([]Value, len(locs))
	for i, loc := range locs {
		items[i] = buildMatchArray(vm, text, loc)
	}
	id := vm.allocObj(&Object{Kind: ObjIterator, IterItems: items})
	return ObjValue(id), nil
}

// RegExpSearch executes String.prototype.search and returns the UTF-16 offset or -1.
func RegExpSearch(vm *VM, s StrID, pat Value) (Value, error) {
	// Compile pattern and convert the byte offset of the first match to UTF-16 code units.
	reObj, err := toRegExpObj(vm, pat, "")
	if err != nil {
		return UndefValue(), err
	}
	text := vm.Text(s)
	loc := reObj.RegExp.FindStringIndex(text)
	if loc == nil {
		return NumValue(-1), nil
	}
	offset := len(UnitsOf(text[:loc[0]]))
	return NumValue(float64(offset)), nil
}

// RegExpReplace executes String.prototype.replace / replaceAll with a RegExp pattern.
func RegExpReplace(vm *VM, c *Conversions, s StrID, reObj *Object, rep Value, all bool) (Value, error) {
	// replaceAll requires a global RegExp.
	if all && !strings.Contains(reObj.RegExpFlag, "g") {
		return UndefValue(), vm.TypeError("String.prototype.replaceAll called with a non-global RegExp argument")
	}

	// Find the matches, all of them for a global RegExp and otherwise the first.
	global := all || strings.Contains(reObj.RegExpFlag, "g")
	text := vm.Text(s)
	var locs [][]int
	if global {
		locs = reObj.RegExp.FindAllStringSubmatchIndex(text, -1)
	} else if loc := reObj.RegExp.FindStringSubmatchIndex(text); loc != nil {
		locs = [][]int{loc}
	}

	// Hand off the conversion state when the replacement is a supported function,
	// and return the subject unchanged when nothing matched.
	callable := vm.SupportedCallback(rep)
	if callable {
		c.Handoff(vm)
	}
	if len(locs) == 0 {
		if callable {
			vm.BytecodeBuiltins++
		}
		return StrValue(s), nil
	}

	// Replace through the callback, passing each match with its groups, its offset
	// and the subject.
	if callable {
		gaps := make([]Value, 0, len(locs))
		calls := make([][]Value, 0, len(locs))
		last := 0
		for _, loc := range locs {
			gaps = append(gaps, vm.StringVal(text[last:loc[0]]))
			callArgs := make([]Value, 0, len(loc)/2+2)
			callArgs = append(callArgs, vm.StringVal(text[loc[0]:loc[1]]))
			for g := 2; g < len(loc); g += 2 {
				if loc[g] < 0 {
					callArgs = append(callArgs, UndefValue())
				} else {
					callArgs = append(callArgs, vm.StringVal(text[loc[g]:loc[g+1]]))
				}
			}
			offset := float64(len(UnitsOf(text[:loc[0]])))
			callArgs = append(callArgs, NumValue(offset), StrValue(s))
			calls = append(calls, callArgs)
			last = loc[1]
		}
		tail := vm.StringVal(text[last:])
		return EnterReplaceWith(vm, rep, gaps, calls, tail, true)
	}

	// Read the replacement text as a template.
	repID, err := vm.StringOf(rep)
	if err != nil {
		return UndefValue(), err
	}
	tmpl := vm.Text(repID)

	// Build the result from the text between the matches and the expanded
	// replacements.
	var out strings.Builder
	out.Grow(len(text))
	last := 0
	for _, loc := range locs {
		out.WriteString(text[last:loc[0]])
		out.WriteString(expandReplacement(tmpl, text[loc[0]:loc[1]], loc[0], text))
		last = loc[1]
	}
	out.WriteString(text[last:])
	return vm.StringVal(out.String()), nil
}

func toRegExpObj(vm *VM, pat Value, defaultFlags string) (*Object, error) {
	// Return a RegExp object as is, otherwise compile the pattern text, empty when
	// undefined, with the default flags.
	if re := AsRegExp(vm, pat); re != nil {
		return re, nil
	}
	patStr := ""
	if pat.Kind != KindUndef {
		id, err := vm.StringOf(pat)
		if err != nil {
			return nil, err
		}
		patStr = vm.Text(id)
	}
	reVal, err := vm.NewRegExp(patStr, defaultFlags)
	if err != nil {
		return nil, err
	}
	return vm.Heap[reVal.Obj], nil
}

func buildMatchArray(vm *VM, text string, loc []int) Value {
	// Collect the match and its groups, with undefined for groups that did not
	// take part, then add the index and input properties.
	items := make([]Value, 0, len(loc)/2)
	for g := 0; g < len(loc); g += 2 {
		if loc[g] < 0 {
			items = append(items, UndefValue())
		} else {
			items = append(items, vm.StringVal(text[loc[g]:loc[g+1]]))
		}
	}
	arr := vm.NewArray(items)
	vm.Heap[arr.Obj].Props["index"] = NumValue(float64(len(UnitsOf(text[:loc[0]]))))
	vm.Heap[arr.Obj].Props["input"] = vm.StringVal(text)
	return arr
}
