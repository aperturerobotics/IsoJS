package builtins

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// ReplaceWith native frame slot layout.
const (
	repSlotFunc    = 0
	repSlotOut     = 1
	repSlotIndex   = 2
	repSlotCount   = 3
	repSlotCheck   = 4
	repSlotConv    = 5
	repSlotMatches = 6
)

// Collator option names in the order read by Intl.Collator.
var collatorOptionKeys = [7]string{
	"usage",
	"localeMatcher",
	"collation",
	"numeric",
	"caseFirst",
	"sensitivity",
	"ignorePunctuation",
}

// Setup installs the String, Number, and Math constructors, prototypes, constants,
// and built-in methods onto vm.
func Setup(vm *VM) {
	// Register String constructor, static methods, and String.prototype methods.
	sp := vm.Realm.StringProto
	strCtor := vm.Ctor("String", 1, stringCtor, sp, UndefValue())
	vm.Methods(strCtor, []MethodDef{
		{"fromCharCode", 1, stringFromCharCode},
		{"fromCodePoint", 1, stringFromCodePoint},
		{"raw", 1, stringRaw},
	})
	vm.Methods(sp, []MethodDef{
		{"toString", 0, sToString},
		{"valueOf", 0, sToString},
		{"toLowerCase", 0, sToLower},
		{"toUpperCase", 0, sToUpper},
		{"toLocaleLowerCase", 0, sToLower},
		{"toLocaleUpperCase", 0, sToUpper},
		{"trim", 0, sTrim},
		{"trimStart", 0, sTrimStart},
		{"trimLeft", 0, sTrimStart},
		{"trimEnd", 0, sTrimEnd},
		{"trimRight", 0, sTrimEnd},
		{"localeCompare", 1, sLocaleCompare},
		{"normalize", 0, sNormalize},
		{"split", 2, sSplit},
		{"slice", 2, sSlice},
		{"includes", 1, sIncludes},
		{"startsWith", 1, sStartsWith},
		{"endsWith", 1, sEndsWith},
		{"indexOf", 1, sIndexOf},
		{"lastIndexOf", 1, sLastIndexOf},
		{"replace", 2, sReplace},
		{"replaceAll", 2, sReplaceAll},
		{"match", 1, sMatch},
		{"matchAll", 1, sMatchAll},
		{"search", 1, sSearch},
		{"repeat", 1, sRepeat},
		{"padStart", 2, sPadStart},
		{"padEnd", 2, sPadEnd},
		{"charAt", 1, sCharAt},
		{"at", 1, sAt},
		{"substring", 2, sSubstring},
		{"substr", 2, sSubstr},
		{"isWellFormed", 0, sIsWellFormed},
		{"toWellFormed", 0, sToWellFormed},
	})
	vm.FastMethod(sp, "charCodeAt", 1, sCharCodeAt, FastMathStrCharCodeAt)
	vm.Methods(sp, []MethodDef{
		{"codePointAt", 1, sCodePointAt},
		{"concat", 1, sConcat},
	})
	iterFn := vm.NativeFnObj("[Symbol.iterator]", 0, sIterator)
	vm.DefineHidden(sp, SymIterator, iterFn)

	// Register Number constructor, constants, static methods, and Number.prototype methods.
	setupNumber(vm)

	// Register Math object, constants, fast methods, and global binding.
	setupMath(vm)
}

func thisStr(vm *VM, this Value, callee ObjectID) (StrID, error) {
	// Reject null/undefined receivers using the callee's method name.
	switch this.Kind {
	case KindStr:
		return this.Str, nil
	case KindUndef, KindNull:
		name := ""
		if int(callee) < len(vm.Heap) && vm.Heap[callee].Kind == ObjNative {
			name = vm.Heap[callee].Name
		}
		return 0, vm.TypeError(fmt.Sprintf("String.prototype.%s called on null or undefined.", name))
	default:
		return vm.StringOf(this)
	}
}

func simpleStringMethod(
	vm *VM,
	callee ObjectID,
	this Value,
	args []Value,
	hints []Hint,
	body func(*VM, *Conversions, StrID, []Value) (Value, error),
) (Value, error) {
	// Fast path when neither receiver nor hinted arguments are objects.
	n := min(len(hints), len(args))
	var c Conversions
	hasObjArg := false
	for i := 0; i < n; i++ {
		if args[i].Kind == KindObj {
			hasObjArg = true
			break
		}
	}
	if this.Kind != KindObj && !hasObjArg {
		s, err := thisStr(vm, this, callee)
		if err != nil {
			return UndefValue(), err
		}
		res, err := body(vm, &c, s, args)
		return c.Finish(vm, res, err)
	}

	// Nullish receiver check happens before any argument conversions.
	if this.IsNullish() {
		_, err := thisStr(vm, this, callee)
		return UndefValue(), err
	}

	// Convert receiver (HintString) and hinted arguments in a single pass.
	list := make([]Value, 0, len(args)+1)
	list = append(list, this)
	list = append(list, args[:n]...)
	kinds := make([]Hint, 0, n+1)
	kinds = append(kinds, HintString)
	kinds = append(kinds, hints[:n]...)
	if err := c.Convert(vm, kinds, list); err != nil {
		return UndefValue(), err
	}

	// Resolve the receiver string, append the unconverted trailing arguments to
	// the converted ones, and run the body.
	s, err := thisStr(vm, list[0], callee)
	if err != nil {
		return UndefValue(), err
	}
	rest := make([]Value, 0, len(args))
	rest = append(rest, list[1:]...)
	rest = append(rest, args[n:]...)
	res, err := body(vm, &c, s, rest)
	return c.Finish(vm, res, err)
}

func dataArg(vm *VM, name string, args []Value, i int) (Value, error) {
	v := Arg(args, i)
	if vm.IsOpaqueOperand(v) {
		return UndefValue(), vm.InvalidDataError(
			fmt.Sprintf("String.%s expects argument %d to be a data value.", name, i+1),
		)
	}
	return v, nil
}

func argStr(vm *VM, name string, args []Value, i int) (StrID, error) {
	v, err := dataArg(vm, name, args, i)
	if err != nil {
		return 0, err
	}
	return vm.StringOf(v)
}

func posArg(vm *VM, name string, args []Value, i int) (float64, error) {
	// Validate argument as data and convert to integral position.
	v, err := dataArg(vm, name, args, i)
	if err != nil {
		return 0, err
	}
	n, err := vm.NumberOf(v)
	if err != nil {
		return 0, err
	}
	return ToInteger(n), nil
}

func stringCtor(vm *VM, this Value, args []Value, _ ObjectID) (Value, error) {
	// Reject "new String(...)"; convert first argument to string when called normally.
	if this.Kind == KindUninit {
		return UndefValue(), vm.TypeError("new String(...) is not supported; call String(...) without new instead.")
	}
	if len(args) == 0 {
		return vm.StaticStr(""), nil
	}
	return WithPrimitives(vm, []Hint{HintString}, []Value{args[0]}, func(vm *VM, vals []Value) (Value, error) {
		id, err := vm.StringOf(vals[0])
		if err != nil {
			return UndefValue(), err
		}
		return StrValue(id), nil
	})
}

func stringFromCharCode(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	// Fast path for a single numeric argument.
	if len(args) == 1 && args[0].Kind == KindNum {
		c := uint16(ToUint32(args[0].Num) & CodeUnitMask)
		return vm.CharStr(c), nil
	}

	// Convert each argument without consulting object ToPrimitive hooks.
	units := make([]uint16, 0, len(args))
	for _, a := range args {
		n, err := vm.BuiltinNumber(a)
		if err != nil {
			return UndefValue(), err
		}
		units = append(units, uint16(ToUint32(n)&CodeUnitMask))
	}
	return StrValue(vm.Atoms.AllocUnits(units)), nil
}

func stringFromCodePoint(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	// Validate each argument is an integer in [0, 0x10FFFF] and encode to UTF-8.
	var out strings.Builder
	out.Grow(len(args))
	for _, a := range args {
		n, err := vm.BuiltinNumber(a)
		if err != nil {
			return UndefValue(), err
		}
		if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < 0 || n > MaxCodePoint {
			return UndefValue(), vm.RangeError("Arguments contain a value that is out of range of code points")
		}
		out.WriteRune(rune(uint32(n)))
	}
	return vm.StringVal(out.String()), nil
}

func stringRaw(vm *VM, _ Value, args []Value, _ ObjectID) (Value, error) {
	// Read template raw elements and interleave substitution arguments.
	parts, err := rawParts(vm, args)
	if err != nil {
		return UndefValue(), err
	}
	return WithPrimitives(vm, []Hint{HintString}, parts, func(vm *VM, vals []Value) (Value, error) {
		// Concatenate converted parts while enforcing MaxStringLen.
		var out strings.Builder
		totalUnits := 0
		for _, p := range vals {
			t, err := vm.StringOf(p)
			if err != nil {
				return UndefValue(), err
			}
			totalUnits += vm.Atoms.SRef(t).Len16()
			if totalUnits > vm.MaxStringLen {
				return UndefValue(), vm.RangeError("Invalid string length")
			}
			out.WriteString(vm.Text(t))
		}
		return vm.StringVal(out.String()), nil
	})
}

func rawParts(vm *VM, args []Value) ([]Value, error) {
	// Extract template.raw and materialize string raw into an array of code units.
	template := Arg(args, 0)
	raw := UndefValue()
	if template.Kind == KindObj && !vm.IsNamespace(template.Obj) {
		var err error
		raw, err = vm.GetObj(template.Obj, "raw")
		if err != nil {
			return nil, err
		}
	}
	if raw.Kind == KindStr {
		ref := vm.Atoms.SRef(raw.Str)
		n := ref.Len16()
		units := make([]Value, n)
		for i := 0; i < n; i++ {
			if c, ok := ref.CodeUnit(i); ok {
				units[i] = vm.CharStr(c)
			} else {
				units[i] = UndefValue()
			}
		}
		raw = vm.NewArray(units)
	}
	if raw.Kind != KindObj {
		return nil, vm.TypeError("String.raw expects a template object with a raw array.")
	}

	// Read raw.length and interleave raw[i] with args[i+1].
	lenVal, err := vm.GetProp(raw, "length")
	if err != nil {
		return nil, err
	}
	lenNum, err := vm.NumberOf(lenVal)
	if err != nil {
		return nil, err
	}
	count := math.Max(ToInteger(lenNum), 0)
	if count > float64(vm.MaxArrayLen) {
		return nil, vm.RangeError("Invalid array length")
	}

	// Collect each raw string, followed by its substitution while one remains.
	n := int(count)
	parts := make([]Value, 0, n*2)
	for i := 0; i < n; i++ {
		elem, err := vm.GetElem(raw, NumValue(float64(i)))
		if err != nil {
			return nil, err
		}
		parts = append(parts, elem)
		if i+1 < n && i+1 < len(args) {
			parts = append(parts, args[i+1])
		}
	}
	return parts, nil
}

func sCharAt(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintNumber}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Return the code unit at the index as a one-character string, or the
		// empty string when the index is out of range.
		i, err := posArg(vm, "charAt", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		if i < 0 || i >= float64(vm.Atoms.SRef(s).Len16()) {
			return vm.StaticStr(""), nil
		}
		if c, ok := vm.Atoms.SRef(s).CodeUnit(int(i)); ok {
			return vm.CharStr(c), nil
		}
		return vm.StaticStr(""), nil
	})
}

func sCharCodeAt(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintNumber}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Return the code unit at the index, or NaN when the index is out of
		// range.
		i, err := posArg(vm, "charCodeAt", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		if i < 0 || i >= float64(vm.Atoms.SRef(s).Len16()) {
			return NumValue(math.NaN()), nil
		}
		if c, ok := vm.Atoms.SRef(s).CodeUnit(int(i)); ok {
			return NumValue(float64(c)), nil
		}
		return NumValue(math.NaN()), nil
	})
}

func sCodePointAt(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintNumber}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Return the code point at the index, combining a high and low surrogate
		// pair into one code point, or undefined when out of range.
		i, err := posArg(vm, "codePointAt", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		units := vm.Atoms.SRef(s).UTF16()
		if i < 0 || i >= float64(len(units)) {
			return UndefValue(), nil
		}
		idx := int(i)
		a := units[idx]
		if isHighSurrogate(a) && idx+1 < len(units) && isLowSurrogate(units[idx+1]) {
			cp := ((uint32(a) - HighSurrogateMin) << SurrogateShift) + (uint32(units[idx+1]) - LowSurrogateMin) + SurrogateOffset
			return NumValue(float64(cp)), nil
		}
		return NumValue(float64(a)), nil
	})
}

func sAt(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintNumber}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Count a negative index from the end and return the one-unit string
		// there, or undefined when out of range.
		ref := vm.Atoms.SRef(s)
		length := float64(ref.Len16())
		i, err := posArg(vm, "at", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		if i < 0 {
			i += length
		}
		if i < 0 || i >= length {
			return UndefValue(), nil
		}
		if c, ok := ref.CodeUnit(int(i)); ok {
			return vm.CharStr(c), nil
		}
		return UndefValue(), nil
	})
}

func find16(hay, needle StrRef, from int) int {
	// Use Go's fast byte search when both operands are pure ASCII.
	if hay.ASCII && needle.ASCII {
		if from > len(hay.Text) {
			return -1
		}
		idx := strings.Index(hay.Text[from:], needle.Text)
		if idx < 0 {
			return -1
		}
		return from + idx
	}

	// Search UTF-16 slices directly.
	h := hay.UTF16()
	n := needle.UTF16()
	if len(n) == 0 {
		if from <= len(h) {
			return from
		}
		return -1
	}
	if len(n) > len(h) || from > len(h)-len(n) {
		return -1
	}
	first := n[0]
	limit := len(h) - len(n)
	for i := from; i <= limit; i++ {
		if h[i] == first && slices.Equal(h[i:i+len(n)], n) {
			return i
		}
	}
	return -1
}

func rfind16(hay, needle StrRef, from int) int {
	// Use Go's fast reverse byte search when both operands are pure ASCII.
	if hay.ASCII && needle.ASCII {
		if len(needle.Text) > len(hay.Text) {
			return -1
		}
		start := min(from, len(hay.Text)-len(needle.Text))
		return strings.LastIndex(hay.Text[:start+len(needle.Text)], needle.Text)
	}

	// Scan backwards through UTF-16 code units.
	h := hay.UTF16()
	n := needle.UTF16()
	if len(n) > len(h) {
		return -1
	}
	start := min(from, len(h)-len(n))
	if len(n) == 0 {
		return start
	}
	first := n[0]
	for i := start; i >= 0; i-- {
		if h[i] == first && slices.Equal(h[i:i+len(n)], n) {
			return i
		}
	}
	return -1
}

func sIndexOf(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintString, HintNumber}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Convert the search string and start position, then return the first
		// match at or after the clamped start.
		n, err := argStr(vm, "indexOf", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		length := float64(vm.Atoms.SRef(s).Len16())
		pos, err := posArg(vm, "indexOf", args, 1)
		if err != nil {
			return UndefValue(), err
		}
		from := int(clampFloat(pos, 0, length))
		return NumValue(float64(find16(vm.Atoms.SRef(s), vm.Atoms.SRef(n), from))), nil
	})
}

func sLastIndexOf(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintString, HintNumber}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Read the search string and the position argument.
		n, err := argStr(vm, "lastIndexOf", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		v, err := dataArg(vm, "lastIndexOf", args, 1)
		if err != nil {
			return UndefValue(), err
		}
		pos, err := vm.NumberOf(v)
		if err != nil {
			return UndefValue(), err
		}

		// Default the start to the string end, clamp a given position into range,
		// and return the last match at or before it.
		from := vm.Atoms.SRef(s).Len16()
		if !math.IsNaN(pos) {
			from = int(clampFloat(ToInteger(pos), 0, float64(from)))
		}
		return NumValue(float64(rfind16(vm.Atoms.SRef(s), vm.Atoms.SRef(n), from))), nil
	})
}

func rejectRegexp(vm *VM, args []Value, name string) error {
	if AsRegExp(vm, Arg(args, 0)) != nil {
		return vm.TypeError(fmt.Sprintf(
			"String.%s cannot take a regular expression; use regex.test(string) or String.search instead.",
			name,
		))
	}
	return nil
}

func sIncludes(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(vm *VM, c *Conversions, s StrID, args []Value) (Value, error) {
		// Reject a regular expression search and convert the search string and
		// position.
		if err := rejectRegexp(vm, args, "includes"); err != nil {
			return UndefValue(), err
		}
		listed := args[:min(len(args), 2)]
		conv, err := c.Converted(vm, []Hint{HintString, HintNumber}, listed)
		if err != nil {
			return UndefValue(), err
		}

		// Read the search string and position, clamp the position into range, and
		// report whether the string occurs at or after it.
		n, err := argStr(vm, "includes", conv, 0)
		if err != nil {
			return UndefValue(), err
		}
		length := float64(vm.Atoms.SRef(s).Len16())
		pos, err := posArg(vm, "includes", conv, 1)
		if err != nil {
			return UndefValue(), err
		}
		from := int(clampFloat(pos, 0, length))
		return BoolValue(find16(vm.Atoms.SRef(s), vm.Atoms.SRef(n), from) >= 0), nil
	})
}

func sStartsWith(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(vm *VM, c *Conversions, s StrID, args []Value) (Value, error) {
		// Reject a regular expression search and convert the search string and
		// position.
		if err := rejectRegexp(vm, args, "startsWith"); err != nil {
			return UndefValue(), err
		}
		listed := args[:min(len(args), 2)]
		conv, err := c.Converted(vm, []Hint{HintString, HintNumber}, listed)
		if err != nil {
			return UndefValue(), err
		}

		// Read the search string and position, and clamp the position into range.
		n, err := argStr(vm, "startsWith", conv, 0)
		if err != nil {
			return UndefValue(), err
		}
		hRef, nRef := vm.Atoms.SRef(s), vm.Atoms.SRef(n)
		pos, err := posArg(vm, "startsWith", conv, 1)
		if err != nil {
			return UndefValue(), err
		}
		from := int(clampFloat(pos, 0, float64(hRef.Len16())))

		// Compare the bytes when both are ASCII, otherwise compare UTF-16 units at
		// the position.
		if hRef.ASCII && nRef.ASCII {
			return BoolValue(strings.HasPrefix(hRef.Text[from:], nRef.Text)), nil
		}
		h, nu := hRef.UTF16(), nRef.UTF16()
		return BoolValue(len(h) >= from+len(nu) && slices.Equal(h[from:from+len(nu)], nu)), nil
	})
}

func sEndsWith(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(vm *VM, c *Conversions, s StrID, args []Value) (Value, error) {
		// Reject a regular expression search and convert the search string and end
		// position.
		if err := rejectRegexp(vm, args, "endsWith"); err != nil {
			return UndefValue(), err
		}
		listed := args[:min(len(args), 2)]
		conv, err := c.Converted(vm, []Hint{HintString, HintNumber}, listed)
		if err != nil {
			return UndefValue(), err
		}

		// Read the search string and the end position argument.
		n, err := argStr(vm, "endsWith", conv, 0)
		if err != nil {
			return UndefValue(), err
		}
		hRef, nRef := vm.Atoms.SRef(s), vm.Atoms.SRef(n)
		length := hRef.Len16()
		endVal, err := dataArg(vm, "endsWith", conv, 1)
		if err != nil {
			return UndefValue(), err
		}

		// Default the end to the string length, clamp a given end into range, and
		// compare the suffix.
		end := length
		if endVal.Kind != KindUndef {
			num, err := vm.NumberOf(endVal)
			if err != nil {
				return UndefValue(), err
			}
			end = int(clampFloat(ToInteger(num), 0, float64(length)))
		}
		if hRef.ASCII && nRef.ASCII {
			return BoolValue(strings.HasSuffix(hRef.Text[:end], nRef.Text)), nil
		}
		h, nu := hRef.UTF16(), nRef.UTF16()
		return BoolValue(end >= len(nu) && slices.Equal(h[end-len(nu):end], nu)), nil
	})
}

func sSlice(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintNumber, HintNumber}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Read the start index argument.
		ref := vm.Atoms.SRef(s)
		length := ref.Len16()
		startVal, err := dataArg(vm, "slice", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		start, err := ToIndex(vm, startVal, length, 0)
		if err != nil {
			return UndefValue(), err
		}

		// Read the end index argument, defaulting to the string length.
		endVal, err := dataArg(vm, "slice", args, 1)
		if err != nil {
			return UndefValue(), err
		}
		end, err := ToIndex(vm, endVal, length, length)
		if err != nil {
			return UndefValue(), err
		}

		// Return the whole string when nothing is cut, otherwise slice by bytes
		// for ASCII or by UTF-16 units.
		if start == 0 && end >= length {
			return StrValue(s), nil
		}
		if ref.ASCII {
			if start >= end {
				return vm.StaticStr(""), nil
			}
			return vm.StringVal(ref.Text[start:end]), nil
		}
		return StrValue(vm.Atoms.AllocUnits(ref.Slice16(start, end))), nil
	})
}

func sSubstring(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintNumber, HintNumber}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Read the first bound and clamp it into range.
		ref := vm.Atoms.SRef(s)
		length := ref.Len16()
		aPos, err := posArg(vm, "substring", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		a := int(clampFloat(aPos, 0, float64(length)))

		// Read the second bound, defaulting to the string length, and clamp it
		// into range.
		bVal, err := dataArg(vm, "substring", args, 1)
		if err != nil {
			return UndefValue(), err
		}
		b := length
		if bVal.Kind != KindUndef {
			bn, err := vm.NumberOf(bVal)
			if err != nil {
				return UndefValue(), err
			}
			b = int(clampFloat(ToInteger(bn), 0, float64(length)))
		}

		// Order the two bounds and slice by bytes for ASCII or by UTF-16 units.
		lo, hi := min(a, b), max(a, b)
		if ref.ASCII {
			return vm.StringVal(ref.Text[lo:hi]), nil
		}
		return StrValue(vm.Atoms.AllocUnits(ref.Slice16(lo, hi))), nil
	})
}

func sSubstr(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintNumber, HintNumber}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Read the start index argument.
		ref := vm.Atoms.SRef(s)
		length := ref.Len16()
		startVal, err := dataArg(vm, "substr", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		start, err := ToIndex(vm, startVal, length, 0)
		if err != nil {
			return UndefValue(), err
		}

		// Read the count, defaulting to the rest of the string and clamping a
		// negative count to zero.
		countVal, err := dataArg(vm, "substr", args, 1)
		if err != nil {
			return UndefValue(), err
		}
		count := length
		if countVal.Kind != KindUndef {
			cn, err := vm.NumberOf(countVal)
			if err != nil {
				return UndefValue(), err
			}
			c := math.Max(ToInteger(cn), 0)
			if c >= float64(length) {
				count = length
			} else {
				count = int(c)
			}
		}

		// Clip the end to the string length and slice by bytes for ASCII or by
		// UTF-16 units.
		end := min(start+count, length)
		if ref.ASCII {
			if start >= end {
				return vm.StaticStr(""), nil
			}
			return vm.StringVal(ref.Text[start:end]), nil
		}
		return StrValue(vm.Atoms.AllocUnits(ref.Slice16(start, end))), nil
	})
}

func mapText(vm *VM, callee ObjectID, this Value, f func(string) string) (Value, error) {
	return simpleStringMethod(vm, callee, this, nil, nil, func(vm *VM, _ *Conversions, s StrID, _ []Value) (Value, error) {
		return vm.StringVal(f(vm.Text(s))), nil
	})
}

func sToUpper(vm *VM, this Value, _ []Value, callee ObjectID) (Value, error) {
	return mapText(vm, callee, this, strings.ToUpper)
}

func sToLower(vm *VM, this Value, _ []Value, callee ObjectID) (Value, error) {
	return mapText(vm, callee, this, strings.ToLower)
}

func sTrim(vm *VM, this Value, _ []Value, callee ObjectID) (Value, error) {
	return mapText(vm, callee, this, func(s string) string {
		return strings.TrimFunc(s, IsJSWhitespace)
	})
}

func sTrimStart(vm *VM, this Value, _ []Value, callee ObjectID) (Value, error) {
	return mapText(vm, callee, this, func(s string) string {
		return strings.TrimLeftFunc(s, IsJSWhitespace)
	})
}

func sTrimEnd(vm *VM, this Value, _ []Value, callee ObjectID) (Value, error) {
	return mapText(vm, callee, this, func(s string) string {
		return strings.TrimRightFunc(s, IsJSWhitespace)
	})
}

func padString(vm *VM, callee ObjectID, this Value, args []Value, atStart bool) (Value, error) {
	// Resolve method name and perform padStart or padEnd.
	name := "padEnd"
	if atStart {
		name = "padStart"
	}
	return simpleStringMethod(vm, callee, this, args, []Hint{HintNumber, HintString}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Read the target length and reject one beyond the maximum string length.
		target, err := posArg(vm, name, args, 0)
		if err != nil {
			return UndefValue(), err
		}
		if target > float64(vm.MaxStringLen) {
			return UndefValue(), vm.RangeError("Invalid string length")
		}

		// Read the fill string, defaulting to a single space.
		fillID := vm.Atoms.InternStatic(" ")
		if Arg(args, 1).Kind != KindUndef {
			fillID, err = argStr(vm, name, args, 1)
			if err != nil {
				return UndefValue(), err
			}
		}

		// Return the string unchanged when no padding is needed, otherwise compute
		// how many units to add.
		sRef := vm.Atoms.SRef(s)
		fRef := vm.Atoms.SRef(fillID)
		sLen := sRef.Len16()
		fLen := fRef.Len16()
		if target <= float64(sLen) || fLen == 0 {
			return StrValue(s), nil
		}
		need := int(target) - sLen

		// Fast path for ASCII strings and ASCII fill.
		if sRef.ASCII && fRef.ASCII {
			var b strings.Builder
			b.Grow(sLen + need)
			if !atStart {
				b.WriteString(sRef.Text)
			}
			full := need / fLen
			rem := need % fLen
			for i := 0; i < full; i++ {
				b.WriteString(fRef.Text)
			}
			b.WriteString(fRef.Text[:rem])
			if atStart {
				b.WriteString(sRef.Text)
			}
			return vm.StringVal(b.String()), nil
		}

		// General UTF-16 path preserving surrogate pairs and lone surrogates.
		sUnits := sRef.UTF16()
		fUnits := fRef.UTF16()
		out := make([]uint16, 0, sLen+need)
		if !atStart {
			out = append(out, sUnits...)
		}

		// Append fill units up to the pad target, cutting the last repeat short,
		// and place the string before or after them.
		padTarget := need
		if !atStart {
			padTarget = sLen + need
		}
		for len(out) < padTarget {
			take := min(padTarget-len(out), len(fUnits))
			out = append(out, fUnits[:take]...)
		}
		if atStart {
			out = append(out, sUnits...)
		}
		return StrValue(vm.Atoms.AllocUnits(out)), nil
	})
}

func sPadStart(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return padString(vm, callee, this, args, true)
}

func sPadEnd(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return padString(vm, callee, this, args, false)
}

func sRepeat(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintNumber}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Read the count and reject a negative, infinite or NaN value.
		v, err := dataArg(vm, "repeat", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		n, err := vm.NumberOf(v)
		if err != nil {
			return UndefValue(), err
		}
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return UndefValue(), vm.RangeError("String.repeat expects a finite non-negative count.")
		}

		// Reject a result longer than the maximum string length and return the
		// empty string for a zero count.
		count := math.Trunc(n)
		ref := vm.Atoms.SRef(s)
		if float64(ref.Len16())*count > float64(vm.MaxStringLen) {
			return UndefValue(), vm.RangeError("Invalid string length")
		}
		k := int(count)
		if k == 0 || ref.Len16() == 0 {
			return vm.StaticStr(""), nil
		}

		// Repeat the UTF-16 units when the string has lone surrogates, otherwise
		// repeat the text.
		if ref.wtf {
			units := ref.UTF16()
			out := make([]uint16, 0, len(units)*k)
			for i := 0; i < k; i++ {
				out = append(out, units...)
			}
			return StrValue(vm.Atoms.AllocUnits(out)), nil
		}
		return vm.StringVal(strings.Repeat(ref.Text, k)), nil
	})
}

func sSplit(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, splitBody)
}

func splitBody(vm *VM, c *Conversions, s StrID, args []Value) (Value, error) {
	// Convert limit and non-RegExp separator in ECMA-262 order.
	re := AsRegExp(vm, Arg(args, 0))
	sepArg := Arg(args, 0)
	if re != nil {
		sepArg = UndefValue()
	}
	listed := []Value{Arg(args, 1), sepArg}
	if err := c.Convert(vm, []Hint{HintNumber, HintString}, listed); err != nil {
		return UndefValue(), err
	}
	limitVal := UndefValue()
	if Arg(args, 1).Kind != KindUndef {
		if listed[0].Kind == KindUndef {
			limitVal = NumValue(math.NaN())
		} else {
			var err error
			limitVal, err = dataArg(vm, "split", []Value{UndefValue(), listed[0]}, 1)
			if err != nil {
				return UndefValue(), err
			}
		}
	}
	if re != nil {
		return RegExpSplit(vm, s, re, limitVal)
	}

	// Parse the limit, then return early for an undefined separator or a zero
	// limit.
	limit := int(math.MaxUint32)
	if limitVal.Kind != KindUndef {
		n, err := vm.NumberOf(limitVal)
		if err != nil {
			return UndefValue(), err
		}
		limit = int(ToUint32(n))
	}
	if Arg(args, 0).Kind == KindUndef {
		if limit == 0 {
			return vm.NewArray(nil), nil
		}
		return vm.NewArray([]Value{StrValue(s)}), nil
	}
	sep, err := argStr(vm, "split", listed[1:], 0)
	if err != nil {
		return UndefValue(), err
	}
	if limit == 0 {
		return vm.NewArray(nil), nil
	}

	// Handle empty separator by splitting into individual UTF-16 code units.
	sRef, sepRef := vm.Atoms.SRef(s), vm.Atoms.SRef(sep)
	if sepRef.Len16() == 0 {
		units := sRef.UTF16()
		take := min(len(units), limit)
		parts := make([]Value, take)
		for i := 0; i < take; i++ {
			parts[i] = vm.CharStr(units[i])
		}
		return vm.NewArray(parts), nil
	}

	// Split by UTF-16 code units if either string contains lone surrogates.
	if sRef.wtf || sepRef.wtf {
		h, n := sRef.UTF16(), sepRef.UTF16()
		var parts []Value
		start, i := 0, 0
		for len(parts) < limit && i+len(n) <= len(h) {
			if slices.Equal(h[i:i+len(n)], n) {
				parts = append(parts, StrValue(vm.Atoms.AllocUnits(h[start:i])))
				i += len(n)
				start = i
			} else {
				i++
			}
		}
		if len(parts) < limit {
			parts = append(parts, StrValue(vm.Atoms.AllocUnits(h[start:])))
		}
		return vm.NewArray(parts), nil
	}

	// Fast UTF-8 byte split.
	text, sepText := sRef.Text, sepRef.Text
	var parts []Value
	from := 0
	for len(parts) < limit {
		idx := strings.Index(text[from:], sepText)
		if idx < 0 {
			parts = append(parts, vm.StringVal(text[from:]))
			break
		}
		parts = append(parts, vm.StringVal(text[from:from+idx]))
		from += idx + len(sepText)
	}
	return vm.NewArray(parts), nil
}

func expandReplacement(template, matched string, pos int, subject string) string {
	// Fast path when template contains no '$' substitution tokens.
	if !strings.ContainsRune(template, '$') {
		return template
	}
	var out strings.Builder
	out.Grow(len(template))
	for i := 0; i < len(template); i++ {
		if template[i] != '$' || i+1 >= len(template) {
			out.WriteByte(template[i])
			continue
		}
		switch template[i+1] {
		case '$':
			out.WriteByte('$')
			i++
		case '&':
			out.WriteString(matched)
			i++
		case '\x60':
			out.WriteString(subject[:pos])
			i++
		case '\'':
			out.WriteString(subject[pos+len(matched):])
			i++
		default:
			out.WriteByte('$')
		}
	}
	return out.String()
}

func expandReplacement16(out *[]uint16, template, matched []uint16, pos int, subject []uint16) {
	// Expand $$, $&, $backtick, and $' substitution patterns directly on UTF-16 units.
	const dollar = uint16('$')
	for i := 0; i < len(template); i++ {
		c := template[i]
		if c != dollar || i+1 >= len(template) {
			*out = append(*out, c)
			continue
		}
		next := template[i+1]
		switch next {
		case uint16('$'):
			*out = append(*out, dollar)
			i++
		case uint16('&'):
			*out = append(*out, matched...)
			i++
		case uint16('\x60'):
			*out = append(*out, subject[:pos]...)
			i++
		case uint16('\''):
			*out = append(*out, subject[pos+len(matched):]...)
			i++
		default:
			*out = append(*out, dollar)
		}
	}
}

func sReplace(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return replaceCommon(vm, callee, this, args, false)
}

func sReplaceAll(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return replaceCommon(vm, callee, this, args, true)
}

func replaceCommon(vm *VM, callee ObjectID, this Value, args []Value, all bool) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(vm *VM, c *Conversions, s StrID, args []Value) (Value, error) {
		return replaceBody(vm, c, s, args, all)
	})
}

func replaceBody(vm *VM, c *Conversions, s StrID, args []Value, all bool) (Value, error) {
	// Choose which pattern and replacement values need string conversion.
	re := AsRegExp(vm, Arg(args, 0))
	rep := Arg(args, 1)
	callable := vm.SupportedCallback(rep)
	refused := !callable && vm.TypeOf(rep) == "function"
	patArg := Arg(args, 0)
	if re != nil {
		patArg = UndefValue()
	}
	repArg := rep
	if callable {
		repArg = UndefValue()
	}

	// Convert the pattern and replacement in one pass, name the method, and refuse
	// an unsupported callback.
	listed := []Value{patArg, repArg}
	if err := c.Convert(vm, []Hint{HintString}, listed); err != nil {
		return UndefValue(), err
	}
	name := "replace"
	if all {
		name = "replaceAll"
	}
	if refused {
		return UndefValue(), vm.UnsupportedCallableError("String."+name, "replacer", "(match) => fn(match)")
	}

	// Hand a RegExp pattern to RegExpReplace.
	if re != nil {
		repVal := rep
		if !callable {
			var err error
			repVal, err = dataArg(vm, name, listed, 1)
			if err != nil {
				return UndefValue(), err
			}
		}
		return RegExpReplace(vm, c, s, re, repVal, all)
	}

	// Read the string pattern and the template, and take the UTF-16 path unless
	// both strings are ASCII.
	pat, err := argStr(vm, name, listed, 0)
	if err != nil {
		return UndefValue(), err
	}
	var tmpl string
	if !callable {
		tID, err := argStr(vm, name, listed, 1)
		if err != nil {
			return UndefValue(), err
		}
		tmpl = vm.Text(tID)
	}
	sRef, pRef := vm.Atoms.SRef(s), vm.Atoms.SRef(pat)
	if !(sRef.ASCII && pRef.ASCII) {
		return replace16(vm, c, s, pat, rep, tmpl, callable, all)
	}

	// Collect match byte positions for ASCII subject and pattern.
	subject, needle := sRef.Text, pRef.Text
	var positions []int
	if len(needle) == 0 {
		if all {
			positions = make([]int, len(subject)+1)
			for i := 0; i <= len(subject); i++ {
				positions[i] = i
			}
		} else {
			positions = []int{0}
		}
	} else {
		from := 0
		for {
			idx := strings.Index(subject[from:], needle)
			if idx < 0 {
				break
			}
			positions = append(positions, from+idx)
			from += idx + len(needle)
			if !all {
				break
			}
		}
	}

	// Hand off to the callback path when one is given, and return the string
	// unchanged when nothing matched.
	if callable {
		c.Handoff(vm)
	}
	if len(positions) == 0 {
		if callable {
			vm.BytecodeBuiltins++
		}
		return StrValue(s), nil
	}

	// With a callback, pass the gaps and call arguments to EnterReplaceWith.
	if callable {
		gaps := make([]Value, 0, len(positions))
		calls := make([][]Value, 0, len(positions))
		last := 0
		for _, pos := range positions {
			gaps = append(gaps, vm.StringVal(subject[last:pos]))
			calls = append(calls, []Value{StrValue(pat), NumValue(float64(pos)), StrValue(s)})
			last = pos + len(needle)
		}
		tail := vm.StringVal(subject[last:])
		return EnterReplaceWith(vm, rep, gaps, calls, tail, false)
	}

	// Without a callback, expand the replacement template at each match.
	var out strings.Builder
	out.Grow(len(subject))
	last := 0
	for _, pos := range positions {
		out.WriteString(subject[last:pos])
		out.WriteString(expandReplacement(tmpl, needle, pos, subject))
		last = pos + len(needle)
	}
	out.WriteString(subject[last:])
	return vm.StringVal(out.String()), nil
}

func replace16(vm *VM, c *Conversions, s, pat StrID, rep Value, tmpl string, callable, all bool) (Value, error) {
	// Find match positions directly in UTF-16 code units.
	subject := vm.Atoms.SRef(s).UTF16()
	needle := vm.Atoms.SRef(pat).UTF16()
	var positions []int
	if len(needle) == 0 {
		if all {
			positions = make([]int, len(subject)+1)
			for i := 0; i <= len(subject); i++ {
				positions[i] = i
			}
		} else {
			positions = []int{0}
		}
	} else {
		i := 0
		for i+len(needle) <= len(subject) {
			if slices.Equal(subject[i:i+len(needle)], needle) {
				positions = append(positions, i)
				if !all {
					break
				}
				i += len(needle)
			} else {
				i++
			}
		}
	}

	// Hand off to the callback path when one is given, and return the string
	// unchanged when nothing matched.
	if callable {
		c.Handoff(vm)
	}
	if len(positions) == 0 {
		if callable {
			vm.BytecodeBuiltins++
		}
		return StrValue(s), nil
	}

	// With a callback, pass the gaps and call arguments to EnterReplaceWith.
	if callable {
		gaps := make([]Value, 0, len(positions))
		calls := make([][]Value, 0, len(positions))
		last := 0
		for _, pos := range positions {
			gaps = append(gaps, StrValue(vm.Atoms.AllocUnits(subject[last:pos])))
			calls = append(calls, []Value{StrValue(pat), NumValue(float64(pos)), StrValue(s)})
			last = pos + len(needle)
		}
		tail := StrValue(vm.Atoms.AllocUnits(subject[last:]))
		return EnterReplaceWith(vm, rep, gaps, calls, tail, false)
	}

	// Without a callback, expand the replacement template at each match.
	tmplUnits := UnitsOf(tmpl)
	out := make([]uint16, 0, len(subject))
	last := 0
	for _, pos := range positions {
		out = append(out, subject[last:pos]...)
		expandReplacement16(&out, tmplUnits, needle, pos, subject)
		last = pos + len(needle)
	}
	out = append(out, subject[last:]...)
	return StrValue(vm.Atoms.AllocUnits(out)), nil
}

// EnterReplaceWith pushes and runs a resumable native frame that invokes f for each match.
func EnterReplaceWith(vm *VM, f Value, gaps []Value, calls [][]Value, tail Value, check bool) (Value, error) {
	// Pack callback, accumulator, counters, and interleaved (gap, args) slots.
	empty := vm.StaticStr("")
	n := len(calls)
	slots := make([]Value, 0, repSlotMatches+2*n+1)
	slots = append(slots, f, empty, NumValue(0), NumValue(float64(n)), BoolValue(check), NumValue(0))
	for i := 0; i < n; i++ {
		slots = append(slots, gaps[i], vm.NewArray(calls[i]))
	}
	slots = append(slots, tail)

	// Use the callback object as the frame callee and enter the native frame.
	var callee ObjectID
	if f.Kind == KindObj {
		callee = f.Obj
	}
	return vm.EnterNative(NativeOpReplaceWith, callee, UndefValue(), slots)
}

// ReplaceWithStep advances a ReplaceWith native frame by one step.
func ReplaceWithStep(vm *VM, fr *NativeFrame, input FrameInput) (StepResult, error) {
	// Helper to append a string piece onto the frame's output slot.
	appendPiece := func(piece Value) {
		cur := fr.Get(repSlotOut)
		if cur.Kind == KindStr && piece.Kind == KindStr {
			fr.Set(repSlotOut, vm.ConcatStrs(cur.Str, piece.Str))
		}
	}

	// Apply the callback result to the output and advance the match index, or
	// propagate an error thrown by the callback.
	k := fr.Index(repSlotIndex)
	switch input.Kind {
	case InputReturned:
		r := input.Value
		converted := fr.Index(repSlotConv) == 1
		fr.SetIndex(repSlotConv, 0)
		if !converted && vm.ConvertsByCall(r, HintString) {
			fr.SetIndex(repSlotConv, 1)
			return StepResult{
				Kind:      StepCall,
				IsConvert: true,
				ConvHint:  HintString,
				ConvValue: r,
			}, nil
		}
		strID, err := vm.StringOf(r)
		if err != nil {
			return StepResult{}, err
		}
		vm.FuelNativeCalls++
		vm.FuelSteps++
		appendPiece(StrValue(strID))
		if fr.Get(repSlotCheck).Kind == KindBool && fr.Get(repSlotCheck).Bool {
			if out := fr.Get(repSlotOut); out.Kind == KindStr && vm.Atoms.SRef(out.Str).Len16() > vm.MaxStringLen {
				return StepResult{}, vm.RangeError("Invalid string length")
			}
		}
		k++
		fr.SetIndex(repSlotIndex, k)
	case InputThrew:
		return StepResult{}, input.Err
	case InputStart, InputFinished:
	}

	// Finish with trailing text once all matches have been replaced.
	n := fr.Index(repSlotCount)
	if k >= n {
		appendPiece(fr.Get(repSlotMatches + 2*n))
		vm.BytecodeBuiltins++
		return StepResult{Kind: StepDone, Value: fr.Get(repSlotOut)}, nil
	}

	// Append the gap before match k and issue the next callback invocation.
	appendPiece(fr.Get(repSlotMatches + 2*k))
	var callArgs []Value
	argsVal := fr.Get(repSlotMatches + 2*k + 1)
	if argsVal.Kind == KindObj && int(argsVal.Obj) < len(vm.Heap) && vm.Heap[argsVal.Obj].Kind == ObjArray {
		callArgs = vm.Heap[argsVal.Obj].Items
	}
	return StepResult{
		Kind:   StepCall,
		Callee: fr.Get(repSlotFunc),
		Args:   callArgs,
	}, nil
}

func sConcat(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(vm *VM, c *Conversions, s StrID, args []Value) (Value, error) {
		// Convert every argument to a string and concatenate them after the
		// receiver.
		conv, err := c.Converted(vm, []Hint{HintString}, args)
		if err != nil {
			return UndefValue(), err
		}
		ids := make([]StrID, 0, len(conv)+1)
		ids = append(ids, s)
		for i := range conv {
			t, err := argStr(vm, "concat", conv, i)
			if err != nil {
				return UndefValue(), err
			}
			ids = append(ids, t)
		}
		return vm.ConcatStrs(ids...), nil
	})
}

func sToString(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(_ *VM, _ *Conversions, s StrID, _ []Value) (Value, error) {
		return StrValue(s), nil
	})
}

// NFCOrder compares two strings by the UTF-16 code units of their NFC normalizations.
func NFCOrder(a, b string) int {
	// Fast path for pure ASCII strings.
	if isASCII(a) && isASCII(b) {
		return strings.Compare(a, b)
	}
	na, _ := NormalizeUnicode(a, "NFC")
	nb, _ := NormalizeUnicode(b, "NFC")
	return slices.Compare(UnitsOf(na), UnitsOf(nb))
}

func orderValue(cmp int) Value {
	if cmp < 0 {
		return NumValue(-1)
	}
	if cmp > 0 {
		return NumValue(1)
	}
	return NumValue(0)
}

func sLocaleCompare(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintString}, func(vm *VM, c *Conversions, s StrID, args []Value) (Value, error) {
		// Read the comparison string and the collator arguments, then compare with
		// the installed locale or by NFC code units.
		o, err := argStr(vm, "localeCompare", args, 0)
		if err != nil {
			return UndefValue(), err
		}
		tags, opts, err := collatorArgs(vm, c, args)
		if err != nil {
			return UndefValue(), err
		}
		if vm.Locale == nil {
			return orderValue(NFCOrder(vm.Text(s), vm.Text(o))), nil
		}
		cmp, err := vm.Locale.Compare(vm.Text(s), vm.Text(o), tags, opts)
		if err != nil {
			return UndefValue(), vm.RangeError(err.Error())
		}
		return orderValue(cmp), nil
	})
}

func collatorArgs(vm *VM, c *Conversions, args []Value) ([]string, *CollatorOptions, error) {
	// Skip option parsing when both locales and options are undefined.
	locales, options := Arg(args, 1), Arg(args, 2)
	if locales.Kind == KindUndef && options.Kind == KindUndef {
		return nil, nil, nil
	}
	tags, opts, err := collatorOptions(vm, c, locales, options)
	if err != nil {
		return nil, nil, err
	}
	return tags, &opts, nil
}

func collatorOptions(vm *VM, c *Conversions, locales, options Value) ([]string, CollatorOptions, error) {
	// Reject null locales or options before reading getters.
	if locales.Kind == KindNull || options.Kind == KindNull {
		return nil, CollatorOptions{}, vm.TypeError(
			"String.localeCompare cannot take null locales or options; pass undefined for the defaults.",
		)
	}
	hasLocaleList := locales.Kind == KindObj && !vm.IsNamespace(locales.Obj)
	hasOptionObj := options.Kind == KindObj && !vm.IsNamespace(options.Obj)

	// Read the locale list and the option values into one list so that they
	// convert in a single pass.
	var read []Value
	if hasLocaleList {
		lenVal, err := vm.GetObj(locales.Obj, "length")
		if err != nil {
			return nil, CollatorOptions{}, err
		}
		listLen := 0.0
		if lenVal.Kind == KindNum && !math.IsNaN(lenVal.Num) && lenVal.Num > 0 {
			listLen = math.Trunc(lenVal.Num)
		}
		if listLen > float64(vm.MaxArrayLen) {
			return nil, CollatorOptions{}, vm.RangeError("Invalid array length")
		}
		for i := 0; i < int(listLen); i++ {
			elem, err := vm.GetElem(locales, NumValue(float64(i)))
			if err != nil {
				return nil, CollatorOptions{}, err
			}
			read = append(read, elem)
		}
	}
	if hasOptionObj {
		for i, key := range collatorOptionKeys {
			v, err := vm.GetObj(options.Obj, key)
			if err != nil {
				return nil, CollatorOptions{}, err
			}

			// Boolean options (numeric, ignorePunctuation) coerce objects to true.
			if (i == 3 || i == 6) && v.Kind == KindObj {
				read = append(read, BoolValue(true))
			} else {
				read = append(read, v)
			}
		}
	}
	converted, err := c.Converted(vm, []Hint{HintString}, read)
	if err != nil {
		return nil, CollatorOptions{}, err
	}

	// Partition converted values into locale tags and the 7 option slots.
	tagCount := 0
	if hasLocaleList {
		tagCount = len(converted)
		if hasOptionObj {
			tagCount -= len(collatorOptionKeys)
		}
	}
	var tagVals []Value
	if hasLocaleList {
		tagVals = converted[:tagCount]
	} else if locales.Kind == KindStr {
		tagVals = []Value{locales}
	}
	opts := make([]Value, len(collatorOptionKeys))
	if hasOptionObj {
		copy(opts, converted[tagCount:])
	} else {
		for i := range opts {
			opts[i] = UndefValue()
		}
	}
	return resolveCollator(vm, tagVals, opts)
}

func resolveCollator(vm *VM, tags, opts []Value) ([]string, CollatorOptions, error) {
	// Validate each locale tag as a well-formed BCP-47 language tag.
	rangeErr := func(msg string) error {
		return vm.RangeError("String.localeCompare: " + msg)
	}
	texts := make([]string, 0, len(tags))
	for _, t := range tags {
		if t.Kind != KindStr {
			return nil, CollatorOptions{}, vm.TypeError("String.localeCompare: locale value must be a string or object")
		}
		text := vm.Text(t.Str)
		if !IsValidLanguageTag(text) {
			return nil, CollatorOptions{}, rangeErr("invalid language tag: " + text)
		}
		texts = append(texts, text)
	}

	// Define helpers that read an option as text and check it against its allowed
	// values.
	optText := func(v Value) (string, bool, error) {
		if v.Kind == KindUndef {
			return "", false, nil
		}
		id, err := vm.StringOf(v)
		if err != nil {
			return "", false, err
		}
		return vm.Text(id), true, nil
	}
	choose := func(v Value, key string, allowed []string, said string) (string, bool, error) {
		t, ok, err := optText(v)
		if err != nil || !ok {
			return "", false, err
		}
		if !slices.Contains(allowed, t) {
			return "", false, rangeErr(fmt.Sprintf("%s must be either %s", key, said))
		}
		return t, true, nil
	}

	// Validate usage, localeMatcher and the collation value.
	usageStr, _, err := choose(opts[0], "usage", []string{"sort", "search"}, "\"sort\" or \"search\"")
	if err != nil {
		return nil, CollatorOptions{}, err
	}
	if _, _, err := choose(opts[1], "localeMatcher", []string{"lookup", "best fit"}, "\"lookup\" or \"best fit\""); err != nil {
		return nil, CollatorOptions{}, err
	}
	collStr, hasColl, err := optText(opts[2])
	if err != nil {
		return nil, CollatorOptions{}, err
	}
	if hasColl && !isValidCollationValue(collStr) {
		return nil, CollatorOptions{}, rangeErr("collation is not a well-formed collation value")
	}

	// Read the numeric flag, validate caseFirst and sensitivity, and read the
	// ignorePunctuation flag.
	var numeric *bool
	if opts[3].Kind != KindUndef {
		b := vm.Truthy(opts[3])
		numeric = &b
	}
	cfStr, hasCF, err := choose(opts[4], "caseFirst", []string{"upper", "lower", "false"}, "\"upper\", \"lower\", or \"false\"")
	if err != nil {
		return nil, CollatorOptions{}, err
	}
	sensStr, hasSens, err := choose(opts[5], "sensitivity", []string{"base", "accent", "case", "variant"}, "\"base\", \"accent\", \"case\", or \"variant\"")
	if err != nil {
		return nil, CollatorOptions{}, err
	}
	ignorePunct := false
	if opts[6].Kind != KindUndef {
		ignorePunct = vm.Truthy(opts[6])
	}

	// Build the resolved options, setting only the options that were present.
	resolved := CollatorOptions{
		Usage:             UsageSort,
		Numeric:           numeric,
		IgnorePunctuation: ignorePunct,
	}
	if usageStr == "search" {
		resolved.Usage = UsageSearch
	}
	if hasColl {
		resolved.Collation = &collStr
	}
	if hasCF {
		cf := CaseFirstFalse
		if cfStr == "upper" {
			cf = CaseFirstUpper
		} else if cfStr == "lower" {
			cf = CaseFirstLower
		}
		resolved.CaseFirst = &cf
	}
	if hasSens {
		sens := SensitivityVariant
		switch sensStr {
		case "base":
			sens = SensitivityBase
		case "accent":
			sens = SensitivityAccent
		case "case":
			sens = SensitivityCase
		}
		resolved.Sensitivity = &sens
	}
	return texts, resolved, nil
}

func isValidCollationValue(co string) bool {
	if co == "" {
		return false
	}
	for _, p := range strings.Split(co, "-") {
		if len(p) < 3 || len(p) > 8 || !isASCIIAlnum(p) {
			return false
		}
	}
	return true
}

func patternValue(vm *VM, c *Conversions, args []Value) (Value, error) {
	// Keep RegExp patterns as-is; convert all other patterns with HintString.
	p := []Value{Arg(args, 0)}
	if AsRegExp(vm, p[0]) != nil {
		return p[0], nil
	}
	if err := c.Convert(vm, []Hint{HintString}, p); err != nil {
		return UndefValue(), err
	}
	return p[0], nil
}

func sMatch(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(vm *VM, c *Conversions, s StrID, args []Value) (Value, error) {
		p, err := patternValue(vm, c, args)
		if err != nil {
			return UndefValue(), err
		}
		return RegExpMatch(vm, s, p)
	})
}

func sMatchAll(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(vm *VM, c *Conversions, s StrID, args []Value) (Value, error) {
		p, err := patternValue(vm, c, args)
		if err != nil {
			return UndefValue(), err
		}
		return RegExpMatchAll(vm, s, p)
	})
}

func sSearch(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(vm *VM, c *Conversions, s StrID, args []Value) (Value, error) {
		p, err := patternValue(vm, c, args)
		if err != nil {
			return UndefValue(), err
		}
		return RegExpSearch(vm, s, p)
	})
}

func sNormalize(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, []Hint{HintString}, func(vm *VM, _ *Conversions, s StrID, args []Value) (Value, error) {
		// Default the form to NFC, normalize the text, and reject an unknown form.
		form := "NFC"
		if Arg(args, 0).Kind != KindUndef {
			fID, err := argStr(vm, "normalize", args, 0)
			if err != nil {
				return UndefValue(), err
			}
			form = vm.Text(fID)
		}
		text := vm.Text(s)
		out, ok := NormalizeUnicode(text, form)
		if !ok {
			return UndefValue(), vm.RangeError(fmt.Sprintf(
				"String.normalize expects the form \"NFC\", \"NFD\", \"NFKC\", or \"NFKD\" (got %s).",
				QuoteString(form),
			))
		}
		if out == text {
			return StrValue(s), nil
		}
		return vm.StringVal(out), nil
	})
}

func sIsWellFormed(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(vm *VM, _ *Conversions, s StrID, _ []Value) (Value, error) {
		return BoolValue(vm.Atoms.SRef(s).WellFormed()), nil
	})
}

func sToWellFormed(vm *VM, this Value, args []Value, callee ObjectID) (Value, error) {
	return simpleStringMethod(vm, callee, this, args, nil, func(vm *VM, _ *Conversions, s StrID, _ []Value) (Value, error) {
		ref := vm.Atoms.SRef(s)
		if ref.WellFormed() {
			return StrValue(s), nil
		}
		return vm.StringVal(FromUnitsLossy(ref.UTF16())), nil
	})
}

func sIterator(vm *VM, this Value, _ []Value, callee ObjectID) (Value, error) {
	// Convert object receivers via BuiltinString without consulting user ToPrimitive hooks.
	var s StrID
	if this.Kind == KindObj {
		text, err := vm.BuiltinString(this)
		if err != nil {
			return UndefValue(), err
		}
		s = vm.Atoms.Alloc(text)
	} else {
		var err error
		s, err = thisStr(vm, this, callee)
		if err != nil {
			return UndefValue(), err
		}
	}
	return vm.GetIterator(StrValue(s))
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
