package strbuiltin

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// stringBody is the work of a String.prototype method once its receiver is text and its arguments converted.
type stringBody func(vm *VM, s string, args []Value) (Value, error)

// Setup installs the String, Number, and Math globals: constructors, constants, static methods, prototype methods,
// fast-path tags, and String.prototype[Symbol.iterator].
func Setup(vm *VM) {
	setupString(vm)
	setupNumber(vm)
	setupMath(vm)
}

// setupString installs the String constructor, its static methods, and String.prototype.
func setupString(vm *VM) {
	// Create the String constructor with its static methods, then install the
	// prototype methods and the iterator.
	sp := vm.Realm.StringProto
	ctor := vm.Ctor("String", 1, stringCtor, sp)
	vm.Methods(ctor, []MethodSpec{
		{"fromCharCode", 1, stringFromCharCode},
		{"fromCodePoint", 1, stringFromCodePoint},
		{"raw", 1, stringRaw},
	})
	vm.Methods(sp, []MethodSpec{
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
	vm.FastMethod(sp, "charCodeAt", 1, sCharCodeAt, FastStrCharCodeAt)
	vm.Methods(sp, []MethodSpec{
		{"codePointAt", 1, sCodePointAt},
		{"concat", 1, sConcat},
	})
	vm.DefineHidden(sp, SymKey(SymbolIterator), vm.NewFunction("[Symbol.iterator]", 0, sIterator))
}

// ---------- shared plumbing ----------

// thisStr returns the receiver's text; null and undefined fail with the method's name.
func thisStr(vm *VM, this Value, callee ObjID) (string, error) {
	switch this.Kind {
	case KindStr:
		return this.Str, nil
	case KindUndef, KindUninit, KindNull:
		name := ""
		if o := vm.Object(callee); o != nil {
			name = o.Name
		}
		return "", vm.TypeError(fmt.Sprintf("String.prototype.%s called on null or undefined.", name))
	}
	return vm.ToString(this)
}

// convertAll converts a copy of values to primitives in order, each with the hint at its position; values past the
// end of hints use the last hint. Promises and namespaces are kept as they are.
func convertAll(vm *VM, hints []Hint, values []Value) ([]Value, error) {
	// Copy the values, extend the hints to one per value, and convert them as one
	// list.
	out := append([]Value(nil), values...)
	if len(hints) == 0 {
		return out, nil
	}
	all := make([]Hint, len(out))
	for i := range all {
		all[i] = hints[min(i, len(hints)-1)]
	}
	if err := vm.convertList(all, out); err != nil {
		return nil, err
	}
	return out, nil
}

// simple runs a String.prototype method: the receiver (with the string hint) and the arguments the method reads
// (one per hint) convert as one list, after the receiver's null check and before body runs.
func simple(vm *VM, callee ObjID, this Value, args []Value, hints []Hint, body stringBody) (Value, error) {
	// Note whether the receiver or any argument the method reads is an object.
	n := min(len(hints), len(args))
	hasObject := this.Kind == KindObj
	for _, a := range args[:n] {
		hasObject = hasObject || a.Kind == KindObj
	}

	// With no objects there is nothing to convert, so call the body directly.
	if !hasObject {
		s, err := thisStr(vm, this, callee)
		if err != nil {
			return Undefined(), err
		}
		return body(vm, s, args)
	}

	// A nullish receiver fails the receiver check before any conversion.
	if this.IsNullish() {
		_, err := thisStr(vm, this, callee)
		return Undefined(), err
	}

	// Convert the receiver and the arguments the method reads as one list.
	list := make([]Value, 0, n+1)
	list = append(append(list, this), args[:n]...)
	kinds := append([]Hint{HintString}, hints[:n]...)
	if err := vm.convertList(kinds, list); err != nil {
		return Undefined(), err
	}

	// Check the converted receiver and pass it to the body with the remaining
	// arguments.
	s, err := thisStr(vm, list[0], callee)
	if err != nil {
		return Undefined(), err
	}
	rest := append(list[1:], args[n:]...)
	return body(vm, s, rest)
}

// dataArg returns argument i, failing when it is a promise or a namespace, which conversions keep and String
// methods do not read as data.
func dataArg(vm *VM, name string, args []Value, i int) (Value, error) {
	v := arg(args, i)
	if vm.IsOpaqueOperand(v) {
		return Undefined(), vm.InvalidData(fmt.Sprintf("String.%s expects argument %d to be a data value.", name, i+1))
	}
	return v, nil
}

// argStr returns argument i as text once it is data.
func argStr(vm *VM, name string, args []Value, i int) (string, error) {
	v, err := dataArg(vm, name, args, i)
	if err != nil {
		return "", err
	}
	return vm.ToString(v)
}

// argNumber returns argument i as a number once it is data.
func argNumber(vm *VM, name string, args []Value, i int) (float64, error) {
	v, err := dataArg(vm, name, args, i)
	if err != nil {
		return 0, err
	}
	return vm.ToNumber(v)
}

// posArg returns argument i as an integer position (ToIntegerOrInfinity) once it is data.
func posArg(vm *VM, name string, args []Value, i int) (float64, error) {
	n, err := argNumber(vm, name, args, i)
	return toInteger(n), err
}

// clampIndex clamps the integer x into [0, limit] and returns it as an int.
func clampIndex(x float64, limit int) int {
	return int(math.Max(0, math.Min(x, float64(limit))))
}

// relativeIndex resolves a slice bound: undefined is def, a negative position counts from the end, and the result
// is clamped into [0, length].
func relativeIndex(vm *VM, v Value, length, def int) (int, error) {
	// Undefined is the default; otherwise convert to an integer, count a negative
	// position from the end, and clamp.
	if v.IsUndefined() {
		return def, nil
	}
	n, err := vm.ToNumber(v)
	if err != nil {
		return 0, err
	}
	i := toInteger(n)
	if i < 0 {
		i += float64(length)
	}
	return clampIndex(i, length), nil
}

// errStringLength is the RangeError for a string longer than the VM allows.
func (vm *VM) errStringLength() error { return vm.RangeError("Invalid string length") }

// errArrayLength is the RangeError for an array longer than the VM allows.
func (vm *VM) errArrayLength() error { return vm.RangeError("Invalid array length") }

// newString returns s as a value, failing when it is longer than MaxStringLength code units.
func (vm *VM) newString(s string) (Value, error) {
	if len(s) > vm.MaxStringLength && len16(s) > vm.MaxStringLength {
		return Undefined(), vm.errStringLength()
	}
	return StringValue(s), nil
}

// ---------- constructor and static methods ----------

func stringCtor(vm *VM, this Value, args []Value, _ ObjID) (Value, error) {
	// Reject construction with new, return the empty string without arguments, and
	// otherwise convert the first argument, spelling a symbol as its description.
	if this.Kind == KindUninit {
		return Undefined(), vm.TypeError("new String(...) is not supported; call String(...) without new instead.")
	}
	if len(args) == 0 {
		return StringValue(""), nil
	}
	v, err := vm.ToPrimitive(args[0], HintString)
	if err != nil {
		return Undefined(), err
	}
	if v.Kind == KindSym {
		return StringValue("Symbol(" + v.Sym.Description + ")"), nil
	}
	s, err := vm.ToString(v)
	if err != nil {
		return Undefined(), err
	}
	return StringValue(s), nil
}

// codeUnitMask keeps the low 16 bits of a ToUint32 result.
const codeUnitMask = 0xFFFF

func stringFromCharCode(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	us := make([]uint16, len(args))
	for i, a := range args {
		// Each argument converts without consulting its own methods.
		n, err := vm.builtinNumber(a)
		if err != nil {
			return Undefined(), err
		}
		us[i] = uint16(toUint32(n) & codeUnitMask)
	}
	return vm.newString(fromUnits(us))
}

func stringFromCodePoint(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	buf := make([]byte, 0, len(args))
	for _, a := range args {
		// Each argument converts without consulting its own methods.
		n, err := vm.builtinNumber(a)
		if err != nil {
			return Undefined(), err
		}
		if n != math.Trunc(n) || n < 0 || n > maxCodePoint {
			return Undefined(), vm.RangeError("Arguments contain a value that is out of range of code points")
		}
		buf = appendWTF8(buf, rune(n))
	}
	return vm.newString(string(buf))
}

func stringRaw(vm *VM, _ Value, args []Value, _ ObjID) (Value, error) {
	// Read the literals and substitutions, convert them as one list, and join
	// their texts.
	parts, err := rawParts(vm, args)
	if err != nil {
		return Undefined(), err
	}
	parts, err = convertAll(vm, []Hint{HintString}, parts)
	if err != nil {
		return Undefined(), err
	}
	texts := make([]string, len(parts))
	for i, p := range parts {
		if texts[i], err = vm.ToString(p); err != nil {
			return Undefined(), err
		}
	}
	return vm.newString(joinStrings(texts...))
}

// rawParts returns String.raw's literals, each but the last followed by its substitution.
func rawParts(vm *VM, args []Value) ([]Value, error) {
	// Read the raw property of the template when it is an object.
	template := arg(args, 0)
	raw := Undefined()
	if template.Kind == KindObj && !vm.isNamespace(template.Obj) {
		v, err := vm.Get(template, Key("raw"))
		if err != nil {
			return nil, err
		}
		raw = v
	}

	// Like other array-likes, a string raw reads its code units.
	if raw.Kind == KindStr {
		us := units(raw.Str)
		items := make([]Value, len(us))
		for i, u := range us {
			items[i] = StringValue(unitString(u))
		}
		raw = vm.NewArray(items)
	}

	// The raw value must be an object by now.
	if raw.Kind != KindObj {
		return nil, vm.TypeError("String.raw expects a template object with a raw array.")
	}

	// Read the length of the raw array-like as a number.
	lenVal, err := vm.Get(raw, Key("length"))
	if err != nil {
		return nil, err
	}
	n, err := vm.ToNumber(lenVal)
	if err != nil {
		return nil, err
	}

	// Bound the count by the array limit.
	count := math.Max(toInteger(n), 0)
	if count > float64(vm.MaxArrayLength) {
		return nil, vm.errArrayLength()
	}

	// Collect each literal followed by its substitution, except after the last
	// literal.
	parts := make([]Value, 0, 2*int(count))
	for i := 0; i < int(count); i++ {
		p, err := vm.GetIndex(raw, i)
		if err != nil {
			return nil, err
		}
		parts = append(parts, p)
		if i+1 < int(count) && i+1 < len(args) {
			parts = append(parts, args[i+1])
		}
	}
	return parts, nil
}

// ---------- character access ----------

func sCharAt(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, []Hint{HintNumber}, func(vm *VM, s string, args []Value) (Value, error) {
		i, err := posArg(vm, "charAt", args, 0)
		if err != nil {
			return Undefined(), err
		}
		if u, ok := unitAt(s, i); ok {
			return StringValue(unitString(u)), nil
		}
		return StringValue(""), nil
	})
}

// unitAt returns the code unit of s at the integer position i, if it is in range.
func unitAt(s string, i float64) (uint16, bool) {
	if i < 0 || i >= float64(len(s))+1 {
		return 0, false
	}
	return codeUnitAt(s, int(i))
}

func sCharCodeAt(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, []Hint{HintNumber}, func(vm *VM, s string, args []Value) (Value, error) {
		i, err := posArg(vm, "charCodeAt", args, 0)
		if err != nil {
			return Undefined(), err
		}
		if u, ok := unitAt(s, i); ok {
			return NumberValue(float64(u)), nil
		}
		return NumberValue(math.NaN()), nil
	})
}

func sCodePointAt(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, []Hint{HintNumber}, func(vm *VM, s string, args []Value) (Value, error) {
		// Read the position, then return the code unit there, combined with a
		// following low surrogate when it starts a pair.
		i, err := posArg(vm, "codePointAt", args, 0)
		if err != nil {
			return Undefined(), err
		}
		hi, ok := unitAt(s, i)
		if !ok {
			return Undefined(), nil
		}
		if isHighSurrogate(hi) {
			if lo, ok := unitAt(s, i+1); ok && isLowSurrogate(lo) {
				return NumberValue(float64(combineSurrogates(hi, lo))), nil
			}
		}
		return NumberValue(float64(hi)), nil
	})
}

func sAt(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, []Hint{HintNumber}, func(vm *VM, s string, args []Value) (Value, error) {
		// Read the position, count a negative one from the end, and return the
		// code unit there as a string, or undefined.
		n := float64(len16(s))
		i, err := posArg(vm, "at", args, 0)
		if err != nil {
			return Undefined(), err
		}
		if i < 0 {
			i += n
		}
		if u, ok := unitAt(s, i); ok {
			return StringValue(unitString(u)), nil
		}
		return Undefined(), nil
	})
}

// ---------- searching ----------

// find16 returns the first code unit index at or after from where needle occurs in hay, or -1.
func find16(hay, needle string, from int) int {
	if isASCII(hay) && isASCII(needle) {
		if from > len(hay) {
			return -1
		}
		if i := strings.Index(hay[from:], needle); i >= 0 {
			return from + i
		}
		return -1
	}
	return indexUnits(units(hay), units(needle), from)
}

// indexUnits returns the first index at or after from where n occurs in h, or -1.
func indexUnits(h, n []uint16, from int) int {
	for i := from; i+len(n) <= len(h); i++ {
		if slices.Equal(h[i:i+len(n)], n) {
			return i
		}
	}
	return -1
}

// rfind16 returns the last code unit index at or before from where needle occurs in hay, or -1.
func rfind16(hay, needle string, from int) int {
	// A negative start finds nothing; ASCII text searches bytes, and other text
	// compares code units backward from the start.
	if from < 0 {
		return -1
	}
	if isASCII(hay) && isASCII(needle) {
		if len(needle) > len(hay) {
			return -1
		}
		limit := min(from, len(hay)-len(needle)) + len(needle)
		return strings.LastIndex(hay[:limit], needle)
	}
	h, n := units(hay), units(needle)
	if len(n) > len(h) {
		return -1
	}
	for i := min(from, len(h)-len(n)); i >= 0; i-- {
		if slices.Equal(h[i:i+len(n)], n) {
			return i
		}
	}
	return -1
}

func sIndexOf(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	hints := []Hint{HintString, HintNumber}
	return simple(vm, callee, this, args, hints, func(vm *VM, s string, args []Value) (Value, error) {
		// Read the needle and the position, then search forward from the clamped
		// position.
		needle, err := argStr(vm, "indexOf", args, 0)
		if err != nil {
			return Undefined(), err
		}
		pos, err := posArg(vm, "indexOf", args, 1)
		if err != nil {
			return Undefined(), err
		}
		return NumberValue(float64(find16(s, needle, clampIndex(pos, len16(s))))), nil
	})
}

func sLastIndexOf(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	hints := []Hint{HintString, HintNumber}
	return simple(vm, callee, this, args, hints, func(vm *VM, s string, args []Value) (Value, error) {
		// Read the needle and the position; a NaN position searches from the end,
		// and any other searches from the clamped position.
		needle, err := argStr(vm, "lastIndexOf", args, 0)
		if err != nil {
			return Undefined(), err
		}
		pos, err := argNumber(vm, "lastIndexOf", args, 1)
		if err != nil {
			return Undefined(), err
		}
		from := math.MaxInt
		if !math.IsNaN(pos) {
			from = clampIndex(toInteger(pos), math.MaxInt32)
		}
		return NumberValue(float64(rfind16(s, needle, from))), nil
	})
}

// rejectRegExp fails when the first argument of includes, startsWith, or endsWith is a RegExp.
func rejectRegExp(vm *VM, args []Value, name string) error {
	if vm.asRegExp(arg(args, 0)) != nil {
		return vm.TypeError(fmt.Sprintf(
			"String.%s cannot take a regular expression; use regex.test(string) or String.search instead.", name))
	}
	return nil
}

// substringTest runs includes, startsWith, or endsWith: the receiver converts first, then a RegExp argument is
// refused, then the needle and the position convert as one list.
func substringTest(vm *VM, callee ObjID, this Value, args []Value, name string,
	test func(vm *VM, s, needle string, args []Value) (bool, error)) (Value, error) {
	return simple(vm, callee, this, args, nil, func(vm *VM, s string, args []Value) (Value, error) {
		// Refuse a RegExp argument, convert the needle and the position as one
		// list, and run the test.
		if err := rejectRegExp(vm, args, name); err != nil {
			return Undefined(), err
		}
		listed, err := convertAll(vm, []Hint{HintString, HintNumber}, args[:min(len(args), 2)])
		if err != nil {
			return Undefined(), err
		}
		needle, err := argStr(vm, name, listed, 0)
		if err != nil {
			return Undefined(), err
		}
		ok, err := test(vm, s, needle, listed)
		return BoolValue(ok), err
	})
}

func sIncludes(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return substringTest(vm, callee, this, args, "includes", func(vm *VM, s, needle string, args []Value) (bool, error) {
		pos, err := posArg(vm, "includes", args, 1)
		return err == nil && find16(s, needle, clampIndex(pos, len16(s))) >= 0, err
	})
}

func sStartsWith(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return substringTest(vm, callee, this, args, "startsWith", func(vm *VM, s, needle string, args []Value) (bool, error) {
		// Read the position, then compare the needle with the text at that
		// position, as bytes for ASCII and as code units otherwise.
		pos, err := posArg(vm, "startsWith", args, 1)
		if err != nil {
			return false, err
		}
		from := clampIndex(pos, len16(s))
		if isASCII(s) && isASCII(needle) {
			return strings.HasPrefix(s[from:], needle), nil
		}
		h, n := units(s), units(needle)
		return len(h) >= from+len(n) && slices.Equal(h[from:from+len(n)], n), nil
	})
}

func sEndsWith(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return substringTest(vm, callee, this, args, "endsWith", func(vm *VM, s, needle string, args []Value) (bool, error) {
		// Read the optional end position, clamp it to the length, and compare the
		// needle with the text before it, as bytes for ASCII and as code units
		// otherwise.
		end := len16(s)
		v, err := dataArg(vm, "endsWith", args, 1)
		if err != nil {
			return false, err
		}
		if !v.IsUndefined() {
			x, err := vm.ToNumber(v)
			if err != nil {
				return false, err
			}
			end = clampIndex(toInteger(x), end)
		}
		if isASCII(s) && isASCII(needle) {
			return strings.HasSuffix(s[:end], needle), nil
		}
		h, n := units(s), units(needle)
		return end >= len(n) && slices.Equal(h[end-len(n):end], n), nil
	})
}

// ---------- extraction ----------

func sSlice(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	hints := []Hint{HintNumber, HintNumber}
	return simple(vm, callee, this, args, hints, func(vm *VM, s string, args []Value) (Value, error) {
		// Read the start bound relative to the length.
		n := len16(s)
		startArg, err := dataArg(vm, "slice", args, 0)
		if err != nil {
			return Undefined(), err
		}
		start, err := relativeIndex(vm, startArg, n, 0)
		if err != nil {
			return Undefined(), err
		}

		// Read the end bound the same way, defaulting to the length.
		endArg, err := dataArg(vm, "slice", args, 1)
		if err != nil {
			return Undefined(), err
		}
		end, err := relativeIndex(vm, endArg, n, n)
		if err != nil {
			return Undefined(), err
		}

		// Return the whole text without slicing when the bounds cover it.
		if start == 0 && end >= n {
			return StringValue(s), nil
		}
		return StringValue(slice16(s, start, end)), nil
	})
}

func sSubstring(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	hints := []Hint{HintNumber, HintNumber}
	return simple(vm, callee, this, args, hints, func(vm *VM, s string, args []Value) (Value, error) {
		// Read the start position, then the optional end position, clamping both
		// to the length.
		n := len16(s)
		a, err := posArg(vm, "substring", args, 0)
		if err != nil {
			return Undefined(), err
		}
		start, end := clampIndex(a, n), n
		v, err := dataArg(vm, "substring", args, 1)
		if err != nil {
			return Undefined(), err
		}
		if !v.IsUndefined() {
			b, err := vm.ToNumber(v)
			if err != nil {
				return Undefined(), err
			}
			end = clampIndex(toInteger(b), n)
		}
		return StringValue(slice16(s, min(start, end), max(start, end))), nil
	})
}

func sSubstr(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	hints := []Hint{HintNumber, HintNumber}
	return simple(vm, callee, this, args, hints, func(vm *VM, s string, args []Value) (Value, error) {
		// Read the start bound relative to the length.
		n := len16(s)
		startArg, err := dataArg(vm, "substr", args, 0)
		if err != nil {
			return Undefined(), err
		}
		start, err := relativeIndex(vm, startArg, n, 0)
		if err != nil {
			return Undefined(), err
		}

		// Read the optional count, which defaults to the rest of the text.
		count := n
		v, err := dataArg(vm, "substr", args, 1)
		if err != nil {
			return Undefined(), err
		}
		if !v.IsUndefined() {
			c, err := vm.ToNumber(v)
			if err != nil {
				return Undefined(), err
			}
			count = clampIndex(toInteger(c), n)
		}
		return StringValue(slice16(s, start, min(start+count, n))), nil
	})
}

// ---------- case, whitespace, and padding ----------

// mapText runs a method that maps the receiver's text and reads no arguments.
func mapText(vm *VM, callee ObjID, this Value, f func(string) string) (Value, error) {
	return simple(vm, callee, this, nil, nil, func(vm *VM, s string, _ []Value) (Value, error) {
		return StringValue(f(s)), nil
	})
}

func sToUpper(vm *VM, this Value, _ []Value, callee ObjID) (Value, error) {
	return mapText(vm, callee, this, toUpperFull)
}

func sToLower(vm *VM, this Value, _ []Value, callee ObjID) (Value, error) {
	return mapText(vm, callee, this, toLowerFull)
}

func sTrim(vm *VM, this Value, _ []Value, callee ObjID) (Value, error) {
	return mapText(vm, callee, this, func(s string) string { return trimJS(s, true, true) })
}

func sTrimStart(vm *VM, this Value, _ []Value, callee ObjID) (Value, error) {
	return mapText(vm, callee, this, func(s string) string { return trimJS(s, true, false) })
}

func sTrimEnd(vm *VM, this Value, _ []Value, callee ObjID) (Value, error) {
	return mapText(vm, callee, this, func(s string) string { return trimJS(s, false, true) })
}

// pad runs padStart or padEnd.
func pad(vm *VM, callee ObjID, this Value, args []Value, atStart bool) (Value, error) {
	name := "padEnd"
	if atStart {
		name = "padStart"
	}
	hints := []Hint{HintNumber, HintString}
	return simple(vm, callee, this, args, hints, func(vm *VM, s string, args []Value) (Value, error) {
		// Read the target length and refuse one past the string limit.
		target, err := posArg(vm, name, args, 0)
		if err != nil {
			return Undefined(), err
		}
		if target > float64(vm.MaxStringLength) {
			return Undefined(), vm.errStringLength()
		}

		// The fill defaults to a space when undefined.
		fill := " "
		if !arg(args, 1).IsUndefined() {
			if fill, err = argStr(vm, name, args, 1); err != nil {
				return Undefined(), err
			}
		}

		// Return the text unchanged when it already reaches the target or the fill
		// is empty.
		n := len16(s)
		if target <= float64(n) || fill == "" {
			return StringValue(s), nil
		}

		// Repeat the fill's code units to make the padding, then put it before or
		// after the text.
		fillUnits := units(fill)
		need := int(target) - n
		var padding wtf8Builder
		for i := 0; i < need; i++ {
			padding.WriteUnit(fillUnits[i%len(fillUnits)])
		}
		if atStart {
			return StringValue(joinStrings(padding.String(), s)), nil
		}
		return StringValue(joinStrings(s, padding.String())), nil
	})
}

func sPadStart(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return pad(vm, callee, this, args, true)
}

func sPadEnd(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return pad(vm, callee, this, args, false)
}

func sRepeat(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, []Hint{HintNumber}, func(vm *VM, s string, args []Value) (Value, error) {
		// The count as a number, not an integer: NaN (undefined too) is no count, as a negative fraction is not.
		n, err := argNumber(vm, "repeat", args, 0)
		if err != nil {
			return Undefined(), err
		}
		if math.IsNaN(n) || math.IsInf(n, 0) || n < 0 {
			return Undefined(), vm.RangeError("String.repeat expects a finite non-negative count.")
		}
		n = math.Trunc(n)
		if s == "" || n == 0 {
			return StringValue(""), nil
		}
		if float64(len(s))*n > float64(vm.MaxStringLength) {
			return Undefined(), vm.errStringLength()
		}
		if !containsSurrogate(s) {
			return StringValue(strings.Repeat(s, int(n))), nil
		}

		// A lone low surrogate at the start may pair with a lone high surrogate at the end of the copy before it.
		var b wtf8Builder
		for i := 0; i < int(n); i++ {
			b.WriteString(s)
		}
		return StringValue(b.String()), nil
	})
}

// ---------- split ----------

func sSplit(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, nil, split)
}

// split is the body of split: the limit, then a separator that is not a RegExp, convert as one list.
func split(vm *VM, s string, args []Value) (Value, error) {
	// Convert the limit and a separator that is not a RegExp as one list.
	re := vm.asRegExp(arg(args, 0))
	sepArg := arg(args, 0)
	if re != nil {
		sepArg = Undefined()
	}
	listed, err := convertAll(vm, []Hint{HintNumber, HintString}, []Value{arg(args, 1), sepArg})
	if err != nil {
		return Undefined(), err
	}

	// Whether there is a limit is the argument's question; a limit that converts to undefined is NaN, so zero.
	limit := Undefined()
	switch {
	case arg(args, 1).IsUndefined():
	case listed[0].IsUndefined():
		limit = NumberValue(math.NaN())
	default:
		if limit, err = dataArg(vm, "split", []Value{Undefined(), listed[0]}, 1); err != nil {
			return Undefined(), err
		}
	}

	// A RegExp separator splits through the regex engine.
	if re != nil {
		return vm.regexpSplit(s, re, limit)
	}

	// Convert the limit with ToUint32, where no limit means the maximum.
	lim := math.MaxUint32
	if !limit.IsUndefined() {
		n, err := vm.ToNumber(limit)
		if err != nil {
			return Undefined(), err
		}
		lim = int(toUint32(n))
	}

	// An undefined separator yields the whole text, or nothing for a limit of
	// zero.
	if arg(args, 0).IsUndefined() {
		if lim == 0 {
			return vm.NewArray(nil), nil
		}
		return vm.NewArray([]Value{StringValue(s)}), nil
	}

	// Convert the separator to text.
	sep, err := argStr(vm, "split", listed[1:], 0)
	if err != nil {
		return Undefined(), err
	}

	// Split into at most lim pieces: an empty separator gives code units, text
	// with surrogates splits by code units, and other text splits on bytes.
	var pieces []string
	switch {
	case sep == "":
		us := units(s)
		pieces = make([]string, 0, min(lim, len(us)))
		for _, u := range us[:min(lim, len(us))] {
			pieces = append(pieces, unitString(u))
		}
	case containsSurrogate(s) || containsSurrogate(sep):
		// A separator can cut a pair, so text with lone surrogates splits by code units.
		pieces = splitUnits(units(s), units(sep), lim)
	default:
		for from := 0; len(pieces) < lim; {
			at := strings.Index(s[from:], sep)
			if at < 0 {
				pieces = append(pieces, s[from:])
				break
			}
			pieces = append(pieces, s[from:from+at])
			from += at + len(sep)
		}
	}

	// Refuse more pieces than the array limit, then wrap each piece as a string
	// value.
	if len(pieces) > vm.MaxArrayLength {
		return Undefined(), vm.errArrayLength()
	}
	items := make([]Value, len(pieces))
	for i, p := range pieces {
		items[i] = StringValue(p)
	}
	return vm.NewArray(items), nil
}

// splitUnits splits h at each occurrence of the non-empty n, keeping at most limit pieces.
func splitUnits(h, n []uint16, limit int) []string {
	// Scan for the separator, cutting a piece at each occurrence until there are
	// limit pieces, and keep the rest as the last piece when there is room.
	var pieces []string
	start, i := 0, 0
	for len(pieces) < limit && i+len(n) <= len(h) {
		if slices.Equal(h[i:i+len(n)], n) {
			pieces = append(pieces, fromUnits(h[start:i]))
			i += len(n)
			start = i
		} else {
			i++
		}
	}
	if len(pieces) < limit {
		pieces = append(pieces, fromUnits(h[start:]))
	}
	return pieces
}

// ---------- replace ----------

func sReplace(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return replace(vm, callee, this, args, false)
}

func sReplaceAll(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return replace(vm, callee, this, args, true)
}

func replace(vm *VM, callee ObjID, this Value, args []Value, all bool) (Value, error) {
	return simple(vm, callee, this, args, nil, func(vm *VM, s string, args []Value) (Value, error) {
		return replaceIn(vm, s, args, all)
	})
}

// replaceIn is the body of replace and replaceAll: a pattern that is not a RegExp, then a replacement that is not a
// callback, convert as one list.
func replaceIn(vm *VM, s string, args []Value, all bool) (Value, error) {
	// Name the method for messages and note whether the pattern is a RegExp and
	// the replacement a callback.
	name := "replace"
	if all {
		name = "replaceAll"
	}
	re := vm.asRegExp(arg(args, 0))
	rep := arg(args, 1)
	callable := vm.SupportedCallback(rep)

	// A function callback sites don't admit fails once the pattern converted; a RegExp pattern and a callback skip conversion, and the rest convert as one list.
	refused := !callable && vm.TypeOf(rep) == "function"
	listed := []Value{arg(args, 0), rep}
	if re != nil {
		listed[0] = Undefined()
	}
	if callable {
		listed[1] = Undefined()
	}
	listed, err := convertAll(vm, []Hint{HintString}, listed)
	if err != nil {
		return Undefined(), err
	}

	// Report a refused function now that the pattern has converted.
	if refused {
		return Undefined(), vm.UnsupportedCallable("String."+name, "replacer", "(match) => fn(match)")
	}

	// A RegExp pattern replaces through the regex engine, with the replacement as
	// text unless it is a callback.
	if re != nil {
		if !callable {
			if rep, err = dataArg(vm, name, listed, 1); err != nil {
				return Undefined(), err
			}
		}
		return vm.regexpReplace(s, re, rep, all)
	}

	// Read the pattern and, unless the replacement is a callback, the template as
	// text.
	pat, err := argStr(vm, name, listed, 0)
	if err != nil {
		return Undefined(), err
	}
	template := ""
	if !callable {
		if template, err = argStr(vm, name, listed, 1); err != nil {
			return Undefined(), err
		}
	}

	// Find where the pattern occurs; with no occurrence the text is unchanged.
	subject, needle := units(s), units(pat)
	positions := matchPositions(subject, needle, all)
	if len(positions) == 0 {
		return StringValue(s), nil
	}

	// Build the result from the text between matches and each match's replacement,
	// which is the callback's result or the expanded template.
	tmpl := units(template)
	var out []uint16
	last := 0
	for _, pos := range positions {
		out = append(out, subject[last:pos]...)
		if callable {
			v, err := vm.Call(rep, Undefined(), StringValue(pat), NumberValue(float64(pos)), StringValue(s))
			if err != nil {
				return Undefined(), err
			}
			text, err := vm.ToString(v)
			if err != nil {
				return Undefined(), err
			}
			out = append(out, units(text)...)
		} else {
			out = expandReplacement(out, tmpl, needle, pos, subject)
		}
		if len(out) > vm.MaxStringLength {
			return Undefined(), vm.errStringLength()
		}
		last = pos + len(needle)
	}
	out = append(out, subject[last:]...)
	return vm.newString(fromUnits(out))
}

// matchPositions returns where needle occurs in subject without overlap: the first only, or every one. An empty
// needle occurs at the start, or (for all) between every pair of code units and at both ends.
func matchPositions(subject, needle []uint16, all bool) []int {
	if len(needle) == 0 {
		if !all {
			return []int{0}
		}
		positions := make([]int, len(subject)+1)
		for i := range positions {
			positions[i] = i
		}
		return positions
	}
	var positions []int
	for i := indexUnits(subject, needle, 0); i >= 0; i = indexUnits(subject, needle, i+len(needle)) {
		positions = append(positions, i)
		if !all {
			break
		}
	}
	return positions
}

// expandReplacement appends template to out with the substitutions a string pattern admits: $$, $&, $`, and $'.
func expandReplacement(out, template, matched []uint16, pos int, subject []uint16) []uint16 {
	for i := 0; i < len(template); i++ {
		c := template[i]
		if c != '$' || i+1 >= len(template) {
			out = append(out, c)
			continue
		}
		switch template[i+1] {
		case '$':
			out = append(out, '$')
		case '&':
			out = append(out, matched...)
		case '`':
			out = append(out, subject[:pos]...)
		case '\'':
			out = append(out, subject[pos+len(matched):]...)
		default:
			out = append(out, c)
			continue
		}
		i++
	}
	return out
}

// ---------- concatenation and conversion ----------

func sConcat(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, nil, func(vm *VM, s string, args []Value) (Value, error) {
		// Convert the arguments as one list, check that each is data, and join
		// them after the receiver.
		converted, err := convertAll(vm, []Hint{HintString}, args)
		if err != nil {
			return Undefined(), err
		}
		parts := make([]string, 0, len(converted)+1)
		parts = append(parts, s)
		for i := range converted {
			t, err := argStr(vm, "concat", converted, i)
			if err != nil {
				return Undefined(), err
			}
			parts = append(parts, t)
		}
		return vm.newString(joinStrings(parts...))
	})
}

func sToString(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, nil, func(_ *VM, s string, _ []Value) (Value, error) {
		return StringValue(s), nil
	})
}

// ---------- pattern methods ----------

// patternValue returns a RegExp argument as is and converts anything else with the string hint.
func patternValue(vm *VM, args []Value) (Value, error) {
	// Keep a RegExp as is and convert anything else to a string.
	p := arg(args, 0)
	if vm.asRegExp(p) != nil {
		return p, nil
	}
	converted, err := convertAll(vm, []Hint{HintString}, []Value{p})
	if err != nil {
		return Undefined(), err
	}
	return converted[0], nil
}

// patternMethod runs match, matchAll, or search with the pattern argument.
func patternMethod(vm *VM, callee ObjID, this Value, args []Value,
	run func(vm *VM, s string, pat Value) (Value, error)) (Value, error) {
	return simple(vm, callee, this, args, nil, func(vm *VM, s string, args []Value) (Value, error) {
		p, err := patternValue(vm, args)
		if err != nil {
			return Undefined(), err
		}
		return run(vm, s, p)
	})
}

func sMatch(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return patternMethod(vm, callee, this, args, (*VM).regexpMatch)
}

func sMatchAll(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return patternMethod(vm, callee, this, args, (*VM).regexpMatchAll)
}

func sSearch(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return patternMethod(vm, callee, this, args, (*VM).regexpSearch)
}

// ---------- Unicode ----------

func sNormalize(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, []Hint{HintString}, func(vm *VM, s string, args []Value) (Value, error) {
		// Read the normalization form, defaulting to NFC, reject unknown forms,
		// and normalize.
		name := "NFC"
		if !arg(args, 0).IsUndefined() {
			var err error
			if name, err = argStr(vm, "normalize", args, 0); err != nil {
				return Undefined(), err
			}
		}
		form, ok := parseNormalForm(name)
		if !ok {
			return Undefined(), vm.RangeError(fmt.Sprintf(
				"String.normalize expects the form \"NFC\", \"NFD\", \"NFKC\", or \"NFKD\" (got %s).", quoteString(name)))
		}
		return StringValue(normalize(s, form)), nil
	})
}

func sIsWellFormed(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, nil, func(_ *VM, s string, _ []Value) (Value, error) {
		return BoolValue(!containsSurrogate(s)), nil
	})
}

func sToWellFormed(vm *VM, this Value, args []Value, callee ObjID) (Value, error) {
	return simple(vm, callee, this, args, nil, func(_ *VM, s string, _ []Value) (Value, error) {
		return StringValue(toWellFormed(s)), nil
	})
}

// sIterator returns an iterator over the code points of the receiver, which converts without consulting its own
// methods.
func sIterator(vm *VM, this Value, _ []Value, callee ObjID) (Value, error) {
	if this.Kind == KindObj {
		return vm.NewStringIterator(vm.builtinString(this)), nil
	}
	s, err := thisStr(vm, this, callee)
	if err != nil {
		return Undefined(), err
	}
	return vm.NewStringIterator(s), nil
}
