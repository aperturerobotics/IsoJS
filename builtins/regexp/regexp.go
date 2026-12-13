package regexp

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf16"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

const (
	flagOrder  = "dgimsuvy"
	escapeHint = "To match special characters like ( ) [ ] { } + * ? . literally, escape them with a backslash " +
		"(e.g. \"\\\\(\") or test for them with String.includes instead."

	// Canonical bit positions within flagOrder ("dgimsuvy").
	flagIdxIgnoreCase  = 2
	flagIdxMultiline   = 3
	flagIdxDotAll      = 4
	flagIdxUnicode     = 5
	flagIdxUnicodeSets = 6
)

// CompileErrorKind distinguishes invalid flags from invalid pattern syntax.
type CompileErrorKind uint8

const (
	// CompileErrorFlags means the flags were not valid.
	CompileErrorFlags CompileErrorKind = iota
	// CompileErrorPattern means the pattern was not valid.
	CompileErrorPattern
)

// CompileError reports why a regular expression failed to compile.
type CompileError struct {
	// Kind says which part of the call failed.
	Kind CompileErrorKind
	// Reason is the description of the pattern error, set for a
	// CompileErrorPattern.
	Reason string
}

// Error implements the Go error interface.
func (e *CompileError) Error() string {
	if e.Kind == CompileErrorFlags {
		return "Invalid flags supplied to RegExp constructor."
	}
	return e.Reason
}

// Compile validates and canonically orders ECMAScript flags, then compiles pattern.
func Compile(pattern, flags string) (*regexp.Regexp, string, *CompileError) {
	// Validate each flag character against flagOrder without duplicates or u+v conflict.
	var seen [len(flagOrder)]bool
	for i := 0; i < len(flags); i++ {
		idx := strings.IndexByte(flagOrder, flags[i])
		if idx < 0 || seen[idx] {
			return nil, "", &CompileError{Kind: CompileErrorFlags}
		}
		seen[idx] = true
	}
	if seen[flagIdxUnicode] && seen[flagIdxUnicodeSets] {
		return nil, "", &CompileError{Kind: CompileErrorFlags}
	}

	// Build the canonically ordered flag string and Go regexp inline flag prefix.
	var ordered strings.Builder
	var prefix strings.Builder
	for i := 0; i < len(flagOrder); i++ {
		if seen[i] {
			ordered.WriteByte(flagOrder[i])
		}
	}
	if seen[flagIdxIgnoreCase] {
		prefix.WriteByte('i')
	}
	if seen[flagIdxMultiline] {
		prefix.WriteByte('m')
	}
	if seen[flagIdxDotAll] {
		prefix.WriteByte('s')
	}

	// Translate JS named captures (?<name>...) to Go syntax (?P<name>...).
	translated := translateNamedGroups(pattern)
	expr := translated
	if prefix.Len() > 0 {
		expr = "(?" + prefix.String() + ")" + translated
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return nil, "", &CompileError{Kind: CompileErrorPattern, Reason: err.Error()}
	}
	return re, ordered.String(), nil
}

// translateNamedGroups converts ECMAScript (?<name>...) capture groups to Go (?P<name>...).
func translateNamedGroups(pattern string) string {
	// Scan outside character classes, preserving escapes.
	var b strings.Builder
	b.Grow(len(pattern))
	inClass := false
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		if c == '\\' && i+1 < len(pattern) {
			b.WriteByte(c)
			b.WriteByte(pattern[i+1])
			i++
			continue
		}
		if c == '[' {
			inClass = true
		} else if c == ']' && inClass {
			inClass = false
		}
		if !inClass && c == '(' && i+2 < len(pattern) && pattern[i+1] == '?' && pattern[i+2] == '<' {
			if i+3 < len(pattern) && pattern[i+3] != '=' && pattern[i+3] != '!' {
				b.WriteString("(?P<")
				i += 2
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

// ValidateLiteral checks a regular expression literal's flags and syntax.
func ValidateLiteral(pattern, flags string) error {
	_, _, cerr := Compile(pattern, flags)
	if cerr == nil {
		return nil
	}
	if cerr.Kind == CompileErrorFlags {
		return fmt.Errorf("Invalid regular expression flags '%s'", flags)
	}
	return fmt.Errorf("Invalid regular expression: /%s/%s: %s", pattern, flags, cerr.Reason)
}

// Setup registers the RegExp constructor, RegExp.escape, and RegExp.prototype methods on vm.
func Setup(vm *runtime.VM) {
	// Create RegExp.prototype and register constructor and static methods.
	proto := vm.Alloc(vm.Realm.ObjectProto, runtime.ObjPlain)
	vm.Realm.RegExpProto = proto
	ctor := vm.DefineCtor("RegExp", 2, regexpCtor, proto, runtime.UndefValue())
	vm.DefineMethod(ctor, "escape", 1, regexpEscape)

	// Register prototype methods exec, test, and toString.
	vm.DefineMethod(proto, "exec", 1, reExec)
	vm.DefineMethod(proto, "test", 1, reTest)
	vm.DefineMethod(proto, "toString", 0, reToString)
}

// escapeSource normalizes empty patterns to "(?:)" and escapes unescaped slashes/newlines.
func escapeSource(pattern string) string {
	// Return the empty pattern as (?:), then copy the pattern, escaping a slash
	// and a line break unless a backslash already escapes it.
	if pattern == "" {
		return "(?:)"
	}
	var b strings.Builder
	b.Grow(len(pattern))
	escaped := false
	for _, r := range pattern {
		if escaped {
			escaped = false
			b.WriteRune(r)
			continue
		}
		switch r {
		case '\\':
			escaped = true
			b.WriteRune(r)
		case '/':
			b.WriteString("\\/")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func quoteJSON(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return fmt.Sprintf("%q", s)
	}
	return string(b)
}

// NewRegExp compiles pattern and flags and allocates a RegExp object on vm.
func NewRegExp(vm *runtime.VM, pattern, flags string) (runtime.Value, error) {
	// Compile the pattern and describe a failure as a SyntaxError.
	re, ordered, cerr := Compile(pattern, flags)
	if cerr != nil {
		if cerr.Kind == CompileErrorFlags {
			return runtime.UndefValue(), vm.SyntaxError(fmt.Sprintf(
				"new RegExp(...) received invalid flags %s (Invalid flags supplied to RegExp constructor.). Valid flags are d, g, i, m, s, u, v, and y.",
				quoteJSON(flags),
			))
		}
		return runtime.UndefValue(), vm.SyntaxError(fmt.Sprintf(
			"new RegExp(...) received %s, which is not a valid regular expression pattern (%s). %s",
			quoteJSON(pattern), cerr.Reason, escapeHint,
		))
	}

	// Allocate the RegExp heap object with canonical source and zero lastIndex.
	id := vm.Alloc(vm.Realm.RegExpProto, runtime.ObjRegExp)
	vm.Obj(id).RegExpData = &RegExpData{
		Source:    escapeSource(pattern),
		Flags:     ordered,
		Regex:     re,
		LastIndex: 0,
	}
	return runtime.ObjValue(id), nil
}

// AsRegExp returns the heap Id if v is a RegExp object.
func AsRegExp(vm *runtime.VM, v runtime.Value) (runtime.Id, bool) {
	if !v.IsObj() {
		return 0, false
	}
	o := vm.Obj(v.Obj)
	if o == nil || o.Kind != runtime.ObjRegExp {
		return 0, false
	}
	return v.Obj, true
}

func regexpData(vm *runtime.VM, id runtime.Id) *RegExpData {
	o := vm.Obj(id)
	if o == nil {
		return nil
	}
	d, _ := o.RegExpData.(*RegExpData)
	return d
}

// GetProp reads a built-in RegExp instance property (source, flags, lastIndex, flag booleans).
func GetProp(vm *runtime.VM, id runtime.Id, key string) (runtime.Value, bool) {
	r := regexpData(vm, id)
	if r == nil {
		return runtime.UndefValue(), false
	}
	switch key {
	case "source":
		return runtime.StrValue(r.Source), true
	case "flags":
		return runtime.StrValue(r.Flags), true
	case "lastIndex":
		return runtime.NumValue(r.LastIndex), true
	case "hasIndices":
		return runtime.BoolValue(r.Has('d')), true
	case "global":
		return runtime.BoolValue(r.Has('g')), true
	case "ignoreCase":
		return runtime.BoolValue(r.Has('i')), true
	case "multiline":
		return runtime.BoolValue(r.Has('m')), true
	case "dotAll":
		return runtime.BoolValue(r.Has('s')), true
	case "unicode":
		return runtime.BoolValue(r.Has('u')), true
	case "unicodeSets":
		return runtime.BoolValue(r.Has('v')), true
	case "sticky":
		return runtime.BoolValue(r.Has('y')), true
	default:
		return runtime.UndefValue(), false
	}
}

// PrototypeProp reads the RegExp.prototype accessor values for key.
func PrototypeProp(key string) (runtime.Value, bool) {
	switch key {
	case "source":
		return runtime.StrValue("(?:)"), true
	case "flags":
		return runtime.StrValue(""), true
	case "hasIndices", "global", "ignoreCase", "multiline", "dotAll", "unicode", "unicodeSets", "sticky":
		return runtime.UndefValue(), true
	default:
		return runtime.UndefValue(), false
	}
}

// SetProp updates mutable RegExp instance properties (lastIndex) and rejects read-only accessors.
func SetProp(vm *runtime.VM, id runtime.Id, key string, val runtime.Value) (bool, error) {
	r := regexpData(vm, id)
	if r == nil {
		return false, nil
	}
	switch key {
	case "lastIndex":
		n, err := runtime.NumberOf(val)
		if err != nil {
			return true, err
		}
		r.LastIndex = n
		return true, nil
	case "source", "flags", "hasIndices", "global", "ignoreCase", "multiline", "dotAll", "unicode", "unicodeSets", "sticky":
		return true, vm.TypeError("Cannot set property " + key + " of RegExp which has only a getter")
	default:
		return false, nil
	}
}

// Inspect formats a RegExp object as "/source/flags".
func Inspect(vm *runtime.VM, id runtime.Id) string {
	r := regexpData(vm, id)
	if r == nil {
		return "/(?:)/"
	}
	return "/" + r.Source + "/" + r.Flags
}

// CloneRegExp allocates a fresh RegExp with the same pattern and flags and lastIndex reset to 0.
func CloneRegExp(vm *runtime.VM, id runtime.Id) runtime.Value {
	// Copy the pattern and flags into a new data record with lastIndex 0.
	r := regexpData(vm, id)
	copyData := &RegExpData{
		Source:    r.Source,
		Flags:     r.Flags,
		Regex:     r.Regex,
		LastIndex: 0,
	}
	newID := vm.Alloc(vm.Realm.RegExpProto, runtime.ObjRegExp)
	vm.Obj(newID).RegExpData = copyData
	return runtime.ObjValue(newID)
}

func regexpCtor(vm *runtime.VM, this runtime.Value, args []runtime.Value, callee runtime.Id) (runtime.Value, error) {
	// Resolve pattern and flags from either an existing RegExp or string arguments.
	patArg := runtime.Arg(args, 0)
	flagsArg := runtime.Arg(args, 1)
	if id, ok := AsRegExp(vm, patArg); ok {
		// RegExp(r) without 'new' and without flags returns r itself when its constructor matches.
		if this.Kind != runtime.KindUninit && flagsArg.IsUndef() {
			ctorVal, err := vm.GetProp(id, "constructor")
			if err != nil {
				return runtime.UndefValue(), err
			}
			if ctorVal.IsObj() && ctorVal.Obj == callee {
				return patArg, nil
			}
		}
		r := regexpData(vm, id)
		pattern := r.Source
		if pattern == "(?:)" {
			pattern = ""
		}
		flags := r.Flags
		if !flagsArg.IsUndef() {
			var err error
			flags, err = runtime.StringOf(flagsArg)
			if err != nil {
				return runtime.UndefValue(), err
			}
		}
		return NewRegExp(vm, pattern, flags)
	}

	// Convert the arguments to text, and build a RegExp from them.
	pattern := ""
	if !patArg.IsUndef() {
		var err error
		pattern, err = runtime.StringOf(patArg)
		if err != nil {
			return runtime.UndefValue(), err
		}
	}
	flags := ""
	if !flagsArg.IsUndef() {
		var err error
		flags, err = runtime.StringOf(flagsArg)
		if err != nil {
			return runtime.UndefValue(), err
		}
	}
	return NewRegExp(vm, pattern, flags)
}

func regexpEscape(vm *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Escape the string as RegExp.escape does: a leading letter or digit and the
	// punctuation of the grammar become escapes, and whitespace becomes a hex or
	// Unicode escape.
	v := runtime.Arg(args, 0)
	if v.Kind != runtime.KindStr {
		return runtime.UndefValue(), vm.TypeError("RegExp.escape requires a string argument")
	}
	var out strings.Builder
	out.Grow(len(v.Str) + 8)
	first := true
	for _, r := range v.Str {
		if first {
			first = false
			if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
				fmt.Fprintf(&out, "\\x%x", r)
				continue
			}
		}
		switch r {
		case '^', '$', '\\', '.', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|', '/':
			out.WriteByte('\\')
			out.WriteRune(r)
		case '\t':
			out.WriteString("\\t")
		case '\n':
			out.WriteString("\\n")
		case '\v':
			out.WriteString("\\v")
		case '\f':
			out.WriteString("\\f")
		case '\r':
			out.WriteString("\\r")
		case ',', '-', '=', '<', '>', '#', '&', '!', '%', ':', ';', '@', '~', '\'', 0x60, '"':
			fmt.Fprintf(&out, "\\x%x", r)
		default:
			if runtime.IsJSWhitespace(r) {
				if r <= 0xff {
					fmt.Fprintf(&out, "\\x%x", r)
				} else {
					for _, u := range utf16.Encode([]rune{r}) {
						fmt.Fprintf(&out, "\\u%04x", u)
					}
				}
			} else {
				out.WriteRune(r)
			}
		}
	}
	return runtime.StrValue(out.String()), nil
}

func execRaw(vm *runtime.VM, id runtime.Id, subject *Subject) *Match {
	// Compute starting lastIndex and run Find honoring global and sticky semantics.
	r := regexpData(vm, id)
	global := r.Global()
	sticky := r.Sticky()
	start := 0
	if global || sticky {
		li := runtime.ToInteger(r.LastIndex)
		if li < 0 {
			li = 0
		}
		if math.IsInf(li, 1) || li > float64(subject.Len()) {
			r.LastIndex = 0
			return nil
		}
		start = int(li)
	}

	// Run the search from the start index, and update lastIndex for a global or
	// sticky regexp: to the end of the match, or to zero when it failed or a
	// sticky match was not at the start.
	m := Find(r.Regex, r.FullUnicode(), subject, start)
	if m == nil || (sticky && m.Start != start) {
		if global || sticky {
			r.LastIndex = 0
		}
		return nil
	}
	if global || sticky {
		r.LastIndex = float64(m.End)
	}
	return m
}

func matchToArray(vm *runtime.VM, subject *Subject, m *Match, includeIndices bool) runtime.Value {
	// Build the result array containing the full match followed by capture groups.
	items := make([]runtime.Value, 1+len(m.Captures))
	items[0] = runtime.StrValue(subject.Slice(m.Start, m.End))
	for i, c := range m.Captures {
		if c == nil {
			items[i+1] = runtime.UndefValue()
		} else {
			items[i+1] = runtime.StrValue(subject.Slice(c.Start, c.End))
		}
	}
	arr := vm.NewArray(items)
	arrObj := vm.Obj(arr.Obj)
	arrObj.SetOwn("index", runtime.NumValue(float64(m.Start)), runtime.PropDefault)
	arrObj.SetOwn("input", runtime.StrValue(subject.Text), runtime.PropDefault)

	// Populate named groups object when the pattern defines named captures.
	hasNamed := false
	for _, n := range m.GroupNames {
		if n != "" {
			hasNamed = true
			break
		}
	}
	if hasNamed {
		groups := vm.Alloc(0, runtime.ObjPlain)
		for i, n := range m.GroupNames {
			if n == "" {
				continue
			}
			val := runtime.UndefValue()
			if i < len(m.Captures) && m.Captures[i] != nil {
				val = runtime.StrValue(subject.Slice(m.Captures[i].Start, m.Captures[i].End))
			}
			vm.Obj(groups).SetOwn(n, val, runtime.PropDefault)
		}
		arrObj.SetOwn("groups", runtime.ObjValue(groups), runtime.PropDefault)
	} else {
		arrObj.SetOwn("groups", runtime.UndefValue(), runtime.PropDefault)
	}

	// Populate match indices array (including indices.groups) when the 'd' flag is set.
	if includeIndices {
		idxItems := make([]runtime.Value, 1+len(m.Captures))
		idxItems[0] = vm.NewArray([]runtime.Value{runtime.NumValue(float64(m.Start)), runtime.NumValue(float64(m.End))})
		for i, c := range m.Captures {
			if c == nil {
				idxItems[i+1] = runtime.UndefValue()
			} else {
				idxItems[i+1] = vm.NewArray([]runtime.Value{runtime.NumValue(float64(c.Start)), runtime.NumValue(float64(c.End))})
			}
		}
		indicesArr := vm.NewArray(idxItems)
		if hasNamed {
			idxGroups := vm.Alloc(0, runtime.ObjPlain)
			for i, n := range m.GroupNames {
				if n == "" {
					continue
				}
				val := runtime.UndefValue()
				if i < len(m.Captures) && m.Captures[i] != nil {
					val = vm.NewArray([]runtime.Value{
						runtime.NumValue(float64(m.Captures[i].Start)),
						runtime.NumValue(float64(m.Captures[i].End)),
					})
				}
				vm.Obj(idxGroups).SetOwn(n, val, runtime.PropDefault)
			}
			vm.Obj(indicesArr.Obj).SetOwn("groups", runtime.ObjValue(idxGroups), runtime.PropDefault)
		} else {
			vm.Obj(indicesArr.Obj).SetOwn("groups", runtime.UndefValue(), runtime.PropDefault)
		}
		arrObj.SetOwn("indices", indicesArr, runtime.PropDefault)
	}
	return arr
}

func reExec(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a RegExp receiver and a string argument, and answer with the match
	// array or null.
	id, ok := AsRegExp(vm, this)
	if !ok {
		return runtime.UndefValue(), vm.TypeError("RegExp.prototype.exec requires a RegExp receiver")
	}
	s, err := runtime.StringOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	subject := NewSubjectFromString(s)
	m := execRaw(vm, id, subject)
	if m == nil {
		return runtime.NullValue(), nil
	}
	return matchToArray(vm, subject, m, regexpData(vm, id).Has('d')), nil
}

func reTest(vm *runtime.VM, this runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	// Require a RegExp receiver and a string argument, and answer whether it
	// matches.
	id, ok := AsRegExp(vm, this)
	if !ok {
		return runtime.UndefValue(), vm.TypeError("RegExp.prototype.test requires a RegExp receiver")
	}
	s, err := runtime.StringOf(runtime.Arg(args, 0))
	if err != nil {
		return runtime.UndefValue(), err
	}
	subject := NewSubjectFromString(s)
	return runtime.BoolValue(execRaw(vm, id, subject) != nil), nil
}

func reToString(vm *runtime.VM, this runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
	id, ok := AsRegExp(vm, this)
	if !ok {
		return runtime.UndefValue(), vm.TypeError("RegExp.prototype.toString requires a RegExp receiver")
	}
	return runtime.StrValue(Inspect(vm, id)), nil
}
