package strbuiltin

import (
	"errors"
	"testing"
)

func TestIsValidLanguageTag(t *testing.T) {
	valid := []string{
		"en", "EN-us", "es-419", "zh-Hant", "zh-Hant-TW", "sr-Latn-RS", "de-DE-1996", "sl-rozaj", "en-1234",
		"en-u-co-phonebk", "en-u-ca-gregory-nu-latn", "en-a-bc-u-kn", "en-x-private", "en-x-a", "en-US-x-a-b",
		"en-Latn-US-valencia-u-ca-gregory-x-abc", "abcdefgh", "abc", "en-u-co-x-12345678",
	}
	for _, tag := range valid {
		if !isValidLanguageTag(tag) {
			t.Errorf("isValidLanguageTag(%q) = false", tag)
		}
	}
	invalid := []string{
		"", "e", "abcd", "abcdefghi", "en_US", "123", "e1", "en-", "en--US", "en-US-", "en-12", "en-1", "en-ab1",
		"en-abc", "en-12a", "en-u", "en-u-a", "en-u-co-u-kn", "en-U-co-u-kn", "en-x", "en-x-", "en-x-abcdefghi",
		"en-x-a_b", "en-abcdefghi", "en-ü", "en-Latn$", "x-private", "en-a-b",
	}
	for _, tag := range invalid {
		if isValidLanguageTag(tag) {
			t.Errorf("isValidLanguageTag(%q) = true", tag)
		}
	}
	for _, c := range []struct {
		s                    string
		alpha, digits, alnum bool
	}{
		{"", false, false, false}, {"az", true, false, true}, {"AZ", true, false, true}, {"09", false, true, true},
		{"a1", false, false, true}, {"a-", false, false, false}, {"@", false, false, false}, {"[", false, false, false},
		{"/", false, false, false}, {":", false, false, false}, {"`", false, false, false}, {"{", false, false, false},
	} {
		if got := isASCIIAlpha(c.s); got != c.alpha {
			t.Errorf("isASCIIAlpha(%q) = %v", c.s, got)
		}
		if got := isASCIIDigits(c.s); got != c.digits {
			t.Errorf("isASCIIDigits(%q) = %v", c.s, got)
		}
		if got := isASCIIAlnum(c.s); got != c.alnum {
			t.Errorf("isASCIIAlnum(%q) = %v", c.s, got)
		}
	}
	for _, c := range []struct {
		s  string
		ok bool
	}{{"phonebk", true}, {"abc-defgh123", true}, {"", false}, {"ab", false}, {"abcdefghi", false}, {"abc-", false},
		{"ab_c", false}} {
		if got := isWellFormedCollation(c.s); got != c.ok {
			t.Errorf("isWellFormedCollation(%q) = %v", c.s, got)
		}
	}
}

func TestQuoteString(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", `""`},
		{"plain é 😀", `"plain é 😀"`},
		{`say "hi"`, `"say \"hi\""`},
		{`a\b`, `"a\\b"`},
		{"l1\nl2\r\tx", `"l1\nl2\r\tx"`},
		{wtf(0xD800), `"\uD800"`},
		{"a" + wtf(0xDFFF) + "b", `"a\uDFFFb"`},
		{wtf(0xDBFF, 0x61), `"\uDBFFa"`},
		{"\x00\v", "\"\x00\v\""},
	}
	for _, c := range cases {
		if got := quoteString(c.in); got != c.want {
			t.Errorf("quoteString(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

// plainLocale is a LocaleProvider without collator options.
type plainLocale struct {
	tags []string
	err  error
}

func (p *plainLocale) Compare(a, b string, tags []string) (int, error) {
	p.tags = tags
	if p.err != nil {
		return 0, p.err
	}
	return len(a) - len(b), nil
}

func (p *plainLocale) FormatNumber(float64, []string) (string, error) { return "", p.err }

func TestLocaleCompareProviders(t *testing.T) {
	vm := newSetupVM()
	plain := &plainLocale{}
	vm.Locale = plain
	cmp := func(a, b string, rest ...Value) (Value, error) {
		return callMethod(vm, str(a), "localeCompare", append([]Value{str(b)}, rest...)...)
	}
	v, err := cmp("aaa", "b", str("es-419"))
	wantNum(t, v, 1, "plain provider sign")
	if err != nil || len(plain.tags) != 1 || plain.tags[0] != "es-419" {
		t.Errorf("plain provider tags = %v, %v", plain.tags, err)
	}
	v, _ = cmp("a", "bbbb")
	wantNum(t, v, -1, "plain provider negative")
	v, _ = cmp("ab", "cd")
	wantNum(t, v, 0, "plain provider equal")
	plain.err = errors.New("no collator for that")
	_, err = cmp("a", "b")
	if err == nil || err.Error() != "RangeError: no collator for that" {
		t.Errorf("provider error = %v", err)
	}
	vm.Locale = &recordingCollator{}
	vm.Locale = failingCollator{}
	_, err = cmp("a", "b", str("en"))
	wantError(t, err, RangeErrorName, "collator error")

	vm = newSetupVM()
	cmp = func(a, b string, rest ...Value) (Value, error) {
		return callMethod(vm, str(a), "localeCompare", append([]Value{str(b)}, rest...)...)
	}
	// Locale lists: array-likes are read through length; errors and limits propagate.
	arrayLike := objectWith(vm, map[string]Value{})
	vm.Define(arrayLike.Obj, Key("length"), num(1.9))
	vm.Define(arrayLike.Obj, Key("0"), str("en-u-co-phonebk"))
	if _, err := cmp("a", "b", arrayLike); err != nil {
		t.Errorf("array-like locales: %v", err)
	}
	badLen := ObjectValue(vm.NewObject())
	vm.Define(badLen.Obj, Key("length"), str("3"))
	if _, err := cmp("a", "b", badLen); err != nil {
		t.Errorf("non-numeric length: %v", err)
	}
	throwing := ObjectValue(vm.NewObject())
	vm.DefineGetter(throwing.Obj, Key("length"), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.SyntaxError("length")
	}))
	_, err = cmp("a", "b", throwing)
	wantError(t, err, SyntaxErrorName, "throwing length")
	throwingItem := ObjectValue(vm.NewObject())
	vm.Define(throwingItem.Obj, Key("length"), num(1))
	vm.DefineGetter(throwingItem.Obj, Key("0"), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.SyntaxError("item")
	}))
	_, err = cmp("a", "b", throwingItem)
	wantError(t, err, SyntaxErrorName, "throwing item")
	huge := ObjectValue(vm.NewObject())
	vm.Define(huge.Obj, Key("length"), num(1e12))
	_, err = cmp("a", "b", huge)
	wantError(t, err, RangeErrorName, "huge locale list")
	throwingOpt := ObjectValue(vm.NewObject())
	vm.DefineGetter(throwingOpt.Obj, Key("usage"), nativeFn(vm, func(Value, []Value) (Value, error) {
		return Undefined(), vm.SyntaxError("usage")
	}))
	_, err = cmp("a", "b", Undefined(), throwingOpt)
	wantError(t, err, SyntaxErrorName, "throwing option")
	for _, tag := range []string{"es-419", "zh-Hant-TW", "de-DE-1996", "en-x-a"} {
		if _, err := cmp("a", "b", str(tag)); err != nil {
			t.Errorf("localeCompare with %q: %v", tag, err)
		}
	}
	for _, tag := range []string{"en-", "abcd", "en-u", "x-a"} {
		_, err := cmp("a", "b", str(tag))
		wantError(t, err, RangeErrorName, "localeCompare with "+tag)
	}
	_, err = cmp("a", "b", vm.NewArray([]Value{str("en"), str("en-")}))
	wantError(t, err, RangeErrorName, "invalid tag in a list")
	_, err = callMethod(vm, str("a"), "localeCompare", vm.NewPromise())
	wantError(t, err, InvalidDataValueName, "localeCompare(promise)")
}

// failingCollator is a CollatorProvider whose comparisons fail.
type failingCollator struct{}

func (failingCollator) Compare(string, string, []string) (int, error) {
	return 0, errors.New("compare")
}
func (failingCollator) CompareWithOptions(string, string, []string, *CollatorOptions) (int, error) {
	return 0, errors.New("collator")
}
func (failingCollator) FormatNumber(float64, []string) (string, error) {
	return "", errors.New("format")
}

func TestRegExpSourceEscaping(t *testing.T) {
	cases := []struct{ pattern, want string }{
		{"", "(?:)"},
		{"a/b", "a\\/b"},
		{"[/]", "[/]"},
		{"[a]/", "[a]\\/"},
		{"\\/", "\\/"},
		{"a\nb", "a\\nb"},
		{"a\rb", "a\\rb"},
		{"a\u2028b\u2029", "a\\u2028b\\u2029"},
		{"\\\n", "\\n"},
		{"\\\r", "\\r"},
		{"\\\u2028", "\\u2028"},
		{"\\\u2029", "\\u2029"},
		{"\\d", "\\d"},
		{"\\", "\\"},
		{"é😀", "é😀"},
	}
	for _, c := range cases {
		if got := regexpSource(c.pattern); got != c.want {
			t.Errorf("regexpSource(%q) = %q, want %q", c.pattern, got, c.want)
		}
	}
	for _, c := range []struct {
		r       rune
		escaped bool
		want    string
	}{{'\n', false, "\\n"}, {'\n', true, "n"}, {'\r', false, "\\r"}, {'\r', true, "r"},
		{0x2028, false, "\\u2028"}, {0x2028, true, "u2028"}, {0x2029, false, "\\u2029"}, {0x2029, true, "u2029"},
		{'x', false, "x"}, {'x', true, "x"}, {0xD800, false, wtf(0xD800)}} {
		if got := escapeLineTerminator(c.r, c.escaped); got != c.want {
			t.Errorf("escapeLineTerminator(%U, %v) = %q, want %q", c.r, c.escaped, got, c.want)
		}
	}
	vm := newSetupVM()
	_, err := vm.NewRegExp("a", "x")
	if err == nil || err.Error() != "SyntaxError: new RegExp(...) received invalid flags \"x\" "+
		"(Invalid flags supplied to RegExp constructor.). Valid flags are d, g, i, m, s, u, v, and y." {
		t.Errorf("invalid flags error = %v", err)
	}
	_, err = vm.NewRegExp("a\n(", "")
	if err == nil || err.Error() != "SyntaxError: new RegExp(...) received \"a\\n(\", which is not a valid "+
		"regular expression pattern (missing )). "+regexpEscapeHint {
		t.Errorf("invalid pattern error = %v", err)
	}
}

// spanOf reads a [start, end] pair from an indices array, or nil for undefined.
func spanOf(t *testing.T, vm *VM, v Value) []float64 {
	t.Helper()
	if v.Kind == KindUndef {
		return nil
	}
	a, _ := vm.GetIndex(v, 0)
	b, _ := vm.GetIndex(v, 1)
	return []float64{a.Num, b.Num}
}

func TestRegExpMatchIndices(t *testing.T) {
	vm := newSetupVM()
	re := mustRegExp(t, vm, "(?<word>[a-z]+)(\\d)?-(?<num>\\d+)|(?<alt>z)", "d")
	m := call(t, vm, str("xx abc-42 z"), "match", re)
	wantStrings(t, vm, m, []string{"abc-42", "abc", "<undefined>", "42", "<undefined>"}, "match /d")
	if idx, _ := vm.Get(m, Key("index")); idx.Num != 3 {
		t.Errorf("index = %v", idx.Num)
	}
	if in, _ := vm.Get(m, Key("input")); in.Str != "xx abc-42 z" {
		t.Errorf("input = %q", in.Str)
	}
	groups, _ := vm.Get(m, Key("groups"))
	if w, _ := vm.Get(groups, Key("word")); w.Str != "abc" {
		t.Errorf("groups.word = %#v", w)
	}
	if a, _ := vm.Get(groups, Key("alt")); a.Kind != KindUndef {
		t.Errorf("groups.alt = %#v", a)
	}
	if gp := vm.Object(groups.Obj).Proto; gp != 0 {
		t.Errorf("groups has prototype %d", gp)
	}
	indices, _ := vm.Get(m, Key("indices"))
	want := [][]float64{{3, 9}, {3, 6}, nil, {7, 9}, nil}
	for i, w := range want {
		item, _ := vm.GetIndex(indices, i)
		got := spanOf(t, vm, item)
		if len(got) != len(w) || (w != nil && (got[0] != w[0] || got[1] != w[1])) {
			t.Errorf("indices[%d] = %v, want %v", i, got, w)
		}
	}
	ig, _ := vm.Get(indices, Key("groups"))
	if ig.Kind != KindObj {
		t.Fatalf("indices.groups = %#v", ig)
	}
	if num, _ := vm.Get(ig, Key("num")); len(spanOf(t, vm, num)) != 2 || spanOf(t, vm, num)[0] != 7 {
		t.Errorf("indices.groups.num = %v", spanOf(t, vm, num))
	}
	if alt, _ := vm.Get(ig, Key("alt")); alt.Kind != KindUndef {
		t.Errorf("indices.groups.alt = %#v", alt)
	}
	keys := vm.Object(ig.Obj).Props()
	if len(keys) != 3 || keys[0].Key.Name != "word" || keys[1].Key.Name != "num" || keys[2].Key.Name != "alt" {
		t.Errorf("indices.groups keys = %+v", keys)
	}

	// Without named groups, groups and indices.groups are undefined; without d there are no indices.
	m = call(t, vm, str("a😀b"), "match", mustRegExp(t, vm, "(😀)b", "d"))
	indices, _ = vm.Get(m, Key("indices"))
	if g, _ := vm.Get(indices, Key("groups")); g.Kind != KindUndef {
		t.Errorf("indices.groups without names = %#v", g)
	}
	if g, _ := vm.Get(m, Key("groups")); g.Kind != KindUndef {
		t.Errorf("groups without names = %#v", g)
	}
	first, _ := vm.GetIndex(indices, 0)
	if s := spanOf(t, vm, first); s[0] != 1 || s[1] != 4 {
		t.Errorf("indices[0] in code units = %v", s)
	}
	m = call(t, vm, str("ab"), "match", mustRegExp(t, vm, "(?<x>b)", ""))
	if ind, _ := vm.Get(m, Key("indices")); ind.Kind != KindUndef {
		t.Errorf("indices without d = %#v", ind)
	}
	// Global d matches return plain strings.
	wantStrings(t, vm, call(t, vm, str("a1b2"), "match", mustRegExp(t, vm, "\\d", "dg")), []string{"1", "2"},
		"match /dg")
	// matchAll results carry indices too.
	it := call(t, vm, str("a1b2"), "matchAll", mustRegExp(t, vm, "(?<d>\\d)", "dg"))
	var starts []float64
	err := vm.Iterate(it, func(r Value) error {
		ind, _ := vm.Get(r, Key("indices"))
		ig, _ := vm.Get(ind, Key("groups"))
		d, _ := vm.Get(ig, Key("d"))
		starts = append(starts, spanOf(t, vm, d)[0])
		return nil
	})
	if err != nil || len(starts) != 2 || starts[0] != 1 || starts[1] != 3 {
		t.Errorf("matchAll indices = %v, %v", starts, err)
	}
}

func TestRegExpMatchAnchorsAndUnicode(t *testing.T) {
	vm := newSetupVM()
	wantStrings(t, vm, call(t, vm, str("a\nb\r\nc"), "match", mustRegExp(t, vm, "^\\w$", "gm")),
		[]string{"a", "b", "c"}, "multiline anchors")
	if got := call(t, vm, str("a\nb"), "match", mustRegExp(t, vm, "^b", "g")); got.Kind != KindNull {
		t.Errorf("non-multiline ^ = %#v", got)
	}
	// Empty matches advance by code points in Unicode mode and by code units otherwise.
	wantStrings(t, vm, call(t, vm, str("😀"), "match", mustRegExp(t, vm, "", "gu")), []string{"", ""},
		"empty matches with u")
	wantStrings(t, vm, call(t, vm, str("😀"), "match", mustRegExp(t, vm, "", "g")), []string{"", "", ""},
		"empty matches without u")
	vm.MaxArrayLength = 2
	callError(t, vm, str("aaa"), "match", RangeErrorName, mustRegExp(t, vm, "a", "g"))
	vm.MaxArrayLength = DefaultMaxArrayLength
	re := mustRegExp(t, vm, "a", "y")
	vm.asRegExp(re).LastIndex = 1
	if got := call(t, vm, str("ba"), "match", re); got.Kind != KindObj {
		t.Errorf("sticky match at lastIndex = %#v", got)
	}
	if li := vm.asRegExp(re).LastIndex; li != 2 {
		t.Errorf("lastIndex after sticky match = %v", li)
	}
	vm.asRegExp(re).LastIndex = 5
	if got := call(t, vm, str("ba"), "match", re); got.Kind != KindNull || vm.asRegExp(re).LastIndex != 0 {
		t.Errorf("sticky past the end = %#v, lastIndex %v", got, vm.asRegExp(re).LastIndex)
	}
	vm.asRegExp(re).LastIndex = -3
	if got := call(t, vm, str("ab"), "match", re); got.Kind != KindObj {
		t.Errorf("negative lastIndex = %#v", got)
	}
	sub := newSubject("abc")
	if sub.find(vm.asRegExp(re).Regex, -1) != nil || sub.find(vm.asRegExp(re).Regex, 4) != nil {
		t.Error("find out of range")
	}
	if sub.slice(2, 1) != "" || sub.slice(0, 9) != "abc" || sub.slice(1, 2) != "b" {
		t.Error("slice")
	}
}
