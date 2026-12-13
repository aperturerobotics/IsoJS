package regexp

import (
	"fmt"
	"math"
	"strings"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

// NamedGroup holds a named capture's name and optional matched string.
type NamedGroup struct {
	// Name is the group's name.
	Name string
	// Value is the text the group matched, or nil when it did not take part.
	Value *string
}

func patternArg(vm *runtime.VM, pat runtime.Value, defaultFlags string) (runtime.Id, error) {
	// Use a RegExp as it is, and otherwise compile the pattern text with the
	// default flags.
	if id, ok := AsRegExp(vm, pat); ok {
		return id, nil
	}
	src := ""
	if !pat.IsUndef() {
		var err error
		src, err = runtime.StringOf(pat)
		if err != nil {
			return 0, err
		}
	}
	reVal, err := NewRegExp(vm, src, defaultFlags)
	if err != nil {
		return 0, err
	}
	return reVal.Obj, nil
}

// StringMatch implements String.prototype.match against a RegExp or pattern value.
func StringMatch(vm *runtime.VM, s runtime.StrId, pat runtime.Value) (runtime.Value, error) {
	// Match once for a regexp that is not global.
	id, err := patternArg(vm, pat, "")
	if err != nil {
		return runtime.UndefValue(), err
	}
	subject := NewSubject(vm, s)
	r := regexpData(vm, id)
	if !r.Global() {
		m := execRaw(vm, id, subject)
		if m == nil {
			return runtime.NullValue(), nil
		}
		return matchToArray(vm, subject, m, r.Has('d')), nil
	}

	// Collect all non-overlapping global matches, advancing on empty matches.
	r.LastIndex = 0
	unicode := r.FullUnicode()
	var out []runtime.Value
	for {
		m := execRaw(vm, id, subject)
		if m == nil {
			break
		}
		if len(out) >= runtime.MaxArrayLen {
			return runtime.UndefValue(), vm.RangeError("Invalid array length")
		}
		out = append(out, runtime.StrValue(subject.Slice(m.Start, m.End)))
		if m.Start == m.End {
			r.LastIndex = float64(subject.Advance(m.End, unicode))
		}
	}
	if len(out) == 0 {
		return runtime.NullValue(), nil
	}
	return vm.NewArray(out), nil
}

// StringMatchAll implements String.prototype.matchAll, returning an ArrayIterator of match arrays.
func StringMatchAll(vm *runtime.VM, s runtime.StrId, pat runtime.Value) (runtime.Value, error) {
	// Require the global flag, then copy the regexp so that the iteration does not
	// change the caller's lastIndex.
	id, err := patternArg(vm, pat, "g")
	if err != nil {
		return runtime.UndefValue(), err
	}
	r := regexpData(vm, id)
	if !r.Global() {
		return runtime.UndefValue(), vm.TypeError(fmt.Sprintf(
			"String.matchAll requires a regular expression with the global (g) flag: write /%s/%sg, or use String.match for a single match.",
			r.Source, r.Flags,
		))
	}

	// Clone the RegExp so lastIndex mutations do not affect the caller's RegExp.
	clonedVal := CloneRegExp(vm, id)
	cid := clonedVal.Obj
	cr := regexpData(vm, cid)
	cr.LastIndex = r.LastIndex
	subject := NewSubject(vm, s)
	unicode := cr.FullUnicode()
	indices := cr.Has('d')

	// Collect match arrays and wrap them in an ArrayIterator object.
	var out []runtime.Value
	for {
		m := execRaw(vm, cid, subject)
		if m == nil {
			break
		}
		if len(out) >= runtime.MaxArrayLen {
			return runtime.UndefValue(), vm.RangeError("Invalid array length")
		}
		out = append(out, matchToArray(vm, subject, m, indices))
		if m.Start == m.End {
			cr.LastIndex = float64(subject.Advance(m.End, unicode))
		}
	}

	// Wrap the match arrays in an array iterator that yields values.
	target := vm.NewArray(out).Obj
	iterID := vm.Alloc(vm.Realm.IterProto, runtime.ObjArrayIter)
	iterObj := vm.Obj(iterID)
	iterObj.IterTarget = target
	iterObj.IterPos = 0
	iterObj.IterKind = runtime.IterValues
	return runtime.ObjValue(iterID), nil
}

// StringSearch implements String.prototype.search, returning the first match index or -1.
func StringSearch(vm *runtime.VM, s runtime.StrId, pat runtime.Value) (runtime.Value, error) {
	// Find the first match and answer with its index, or -1 when there is none or
	// a sticky regexp did not match at zero.
	id, err := patternArg(vm, pat, "")
	if err != nil {
		return runtime.UndefValue(), err
	}
	subject := NewSubject(vm, s)
	r := regexpData(vm, id)
	m := Find(r.Regex, r.FullUnicode(), subject, 0)
	if m != nil && (!r.Sticky() || m.Start == 0) {
		return runtime.NumValue(float64(m.Start)), nil
	}
	return runtime.NumValue(-1), nil
}

// Substitute implements ECMAScript GetSubstitution for replacement templates,
// expanding $$, $&, pre-match, post-match, $n, $nn, and $<name>.
func Substitute(
	template string,
	subject *Subject,
	start, end int,
	captures []*string,
	groups []NamedGroup,
) string {
	// Return a template with no dollar sign unchanged.
	if !strings.ContainsRune(template, '$') {
		return template
	}

	// Scan the template runes and expand each '$' directive.
	var out strings.Builder
	out.Grow(len(template))
	runes := []rune(template)
	numCaps := len(captures)
	for i := 0; i < len(runes); {
		if runes[i] != '$' || i+1 >= len(runes) {
			out.WriteRune(runes[i])
			i++
			continue
		}
		next := runes[i+1]
		switch {
		case next == '$':
			out.WriteByte('$')
			i += 2
		case next == '&':
			out.WriteString(subject.Slice(start, end))
			i += 2
		case next == 0x60: // backtick: portion before match
			out.WriteString(subject.Slice(0, start))
			i += 2
		case next == '\'':
			out.WriteString(subject.Slice(end, subject.Len()))
			i += 2
		case next >= '0' && next <= '9':
			i += substituteDigits(&out, runes, i, captures, numCaps)
		case next == '<' && groups != nil:
			i += substituteNamed(&out, runes, i, groups)
		default:
			out.WriteByte('$')
			i++
		}
	}
	return out.String()
}

func substituteDigits(out *strings.Builder, runes []rune, i int, captures []*string, numCaps int) int {
	// Prefer two-digit capture $nn when in range, then single-digit $n.
	d1 := int(runes[i+1] - '0')
	if i+2 < len(runes) && runes[i+2] >= '0' && runes[i+2] <= '9' {
		nn := d1*10 + int(runes[i+2]-'0')
		if nn >= 1 && nn <= numCaps {
			if captures[nn-1] != nil {
				out.WriteString(*captures[nn-1])
			}
			return 3
		}
	}
	if d1 >= 1 && d1 <= numCaps {
		if captures[d1-1] != nil {
			out.WriteString(*captures[d1-1])
		}
		return 2
	}
	out.WriteByte('$')
	return 1
}

func substituteNamed(out *strings.Builder, runes []rune, i int, groups []NamedGroup) int {
	// Locate closing '>' and look up the named capture.
	closeIdx := -1
	for j := i + 2; j < len(runes); j++ {
		if runes[j] == '>' {
			closeIdx = j
			break
		}
	}
	if closeIdx < 0 {
		out.WriteByte('$')
		return 1
	}
	name := string(runes[i+2 : closeIdx])
	for _, g := range groups {
		if g.Name == name && g.Value != nil {
			out.WriteString(*g.Value)
			break
		}
	}
	return closeIdx - i + 1
}

type foundMatch struct {
	start    int
	end      int
	captures []*string
	groups   []NamedGroup
}

func collectMatches(vm *runtime.VM, id runtime.Id, subject *Subject, all bool) []foundMatch {
	// Gather one or all matches depending on global flag and caller request.
	r := regexpData(vm, id)
	unicode := r.FullUnicode()
	global := r.Global()
	if global {
		r.LastIndex = 0
	}
	var found []foundMatch
	for {
		m := execRaw(vm, id, subject)
		if m == nil {
			break
		}
		found = append(found, buildFoundMatch(subject, m))
		if !global || !all {
			break
		}
		if m.Start == m.End {
			r.LastIndex = float64(subject.Advance(m.End, unicode))
		}
	}
	return found
}

func buildFoundMatch(subject *Subject, m *Match) foundMatch {
	// Extract capture strings and optional named group bindings.
	caps := make([]*string, len(m.Captures))
	for i, c := range m.Captures {
		if c != nil {
			val := subject.Slice(c.Start, c.End)
			caps[i] = &val
		}
	}
	var groups []NamedGroup
	for i, n := range m.GroupNames {
		if n == "" {
			continue
		}
		var val *string
		if i < len(caps) {
			val = caps[i]
		}
		groups = append(groups, NamedGroup{Name: n, Value: val})
	}
	return foundMatch{start: m.Start, end: m.End, captures: caps, groups: groups}
}

// StringReplace implements String.prototype.replace / replaceAll with a RegExp and
// either a replacement string template or a replacer function.
func StringReplace(vm *runtime.VM, s runtime.StrId, reID runtime.Id, replacement runtime.Value, all bool) (runtime.Value, error) {
	// Find the matches, and return the string unchanged when there are none.
	subject := NewSubject(vm, s)
	matches := collectMatches(vm, reID, subject, all)
	if len(matches) == 0 {
		return runtime.StrValue(subject.Text), nil
	}

	// Take the replacement as a function, or convert it to a template string.
	isFn := replacement.IsObj() && (vm.Obj(replacement.Obj).Kind == runtime.ObjFunction || vm.Obj(replacement.Obj).Kind == runtime.ObjBound)
	var template string
	if !isFn {
		var err error
		template, err = runtime.StringOf(replacement)
		if err != nil {
			return runtime.UndefValue(), err
		}
	}

	// Stitch unmatched slices and substituted replacements into the output string.
	var out strings.Builder
	cursor := 0
	for _, fm := range matches {
		if fm.start < cursor {
			continue
		}
		out.WriteString(subject.Slice(cursor, fm.start))
		rep, err := evalReplacement(vm, subject, fm, isFn, replacement, template)
		if err != nil {
			return runtime.UndefValue(), err
		}
		out.WriteString(rep)
		cursor = fm.end
	}
	out.WriteString(subject.Slice(cursor, subject.Len()))
	return runtime.StrValue(out.String()), nil
}

func evalReplacement(
	vm *runtime.VM,
	subject *Subject,
	fm foundMatch,
	isFn bool,
	fnVal runtime.Value,
	template string,
) (string, error) {
	// Expand the template for a string replacement.
	if !isFn {
		return Substitute(template, subject, fm.start, fm.end, fm.captures, fm.groups), nil
	}

	// Invoke replacer(match, ...captures, offset, string).
	callArgs := make([]runtime.Value, 0, 3+len(fm.captures))
	callArgs = append(callArgs, runtime.StrValue(subject.Slice(fm.start, fm.end)))
	for _, c := range fm.captures {
		if c == nil {
			callArgs = append(callArgs, runtime.UndefValue())
		} else {
			callArgs = append(callArgs, runtime.StrValue(*c))
		}
	}
	callArgs = append(callArgs, runtime.NumValue(float64(fm.start)), runtime.StrValue(subject.Text))
	res, err := vm.Call(fnVal, runtime.UndefValue(), callArgs)
	if err != nil {
		return "", err
	}
	return runtime.StringOf(res)
}

// StringSplit implements String.prototype.split with a RegExp separator and optional limit.
func StringSplit(vm *runtime.VM, s runtime.StrId, reID runtime.Id, limitVal runtime.Value) (runtime.Value, error) {
	// Resolve the uint32 split limit (defaulting to MaxUint32 when undefined).
	limit := uint32(math.MaxUint32)
	if !limitVal.IsUndef() {
		n, err := runtime.NumberOf(limitVal)
		if err != nil {
			return runtime.UndefValue(), err
		}
		limit = runtime.ToUint32(n)
	}
	if limit == 0 {
		return vm.NewArray(nil), nil
	}

	// Convert the limit, and answer with an empty array when it is zero.
	subject := NewSubject(vm, s)
	r := regexpData(vm, reID)
	unicode := r.FullUnicode()
	n := subject.Len()
	if n == 0 {
		if Find(r.Regex, unicode, subject, 0) != nil {
			return vm.NewArray(nil), nil
		}
		return vm.NewArray([]runtime.Value{runtime.StrValue("")}), nil
	}

	// Iteratively split the subject, pushing capture groups after each separator match.
	var out []runtime.Value
	p, q := 0, 0
	for q < n {
		m := Find(r.Regex, unicode, subject, q)
		if m == nil {
			break
		}
		if m.End == p {
			q = subject.Advance(q, unicode)
			continue
		}
		out = append(out, runtime.StrValue(subject.Slice(p, m.Start)))
		if uint32(len(out)) >= limit {
			return vm.NewArray(out), nil
		}
		p = m.End
		for _, c := range m.Captures {
			if c == nil {
				out = append(out, runtime.UndefValue())
			} else {
				out = append(out, runtime.StrValue(subject.Slice(c.Start, c.End)))
			}
			if uint32(len(out)) >= limit {
				return vm.NewArray(out), nil
			}
		}
		q = p
	}
	out = append(out, runtime.StrValue(subject.Slice(p, n)))
	return vm.NewArray(out), nil
}
