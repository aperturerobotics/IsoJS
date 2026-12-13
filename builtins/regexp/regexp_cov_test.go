package regexp

import (
	"strings"
	"testing"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

func mustRe(t *testing.T, vm *runtime.VM, pattern, flags string) runtime.Value {
	t.Helper()
	v, err := NewRegExp(vm, pattern, flags)
	if err != nil {
		t.Fatalf("NewRegExp(%q, %q) failed: %v", pattern, flags, err)
	}
	return v
}

func items(vm *runtime.VM, v runtime.Value) []string {
	var out []string
	for _, it := range vm.Obj(v.Obj).ArrayItems {
		if it.IsUndef() {
			out = append(out, "<undef>")
			continue
		}
		out = append(out, it.Str)
	}
	return out
}

func protoCall(t *testing.T, vm *runtime.VM, recv runtime.Value, method string, args ...runtime.Value) (runtime.Value, error) {
	t.Helper()
	fn, err := vm.GetProp(vm.Realm.RegExpProto, method)
	if err != nil {
		t.Fatalf("lookup %s failed: %v", method, err)
	}
	return vm.Call(fn, recv, args)
}

func TestCompileErrorsAndValidateLiteral(t *testing.T) {
	for _, flags := range []string{"x", "gg", "uv"} {
		_, _, cerr := Compile("a", flags)
		if cerr == nil || cerr.Kind != CompileErrorFlags || !strings.Contains(cerr.Error(), "flags") {
			t.Fatalf("Compile(%q) error = %v", flags, cerr)
		}
		if err := ValidateLiteral("a", flags); err == nil || !strings.Contains(err.Error(), "flags") {
			t.Fatalf("ValidateLiteral flags %q = %v", flags, err)
		}
	}
	_, _, cerr := Compile("(", "")
	if cerr == nil || cerr.Kind != CompileErrorPattern || cerr.Error() == "" {
		t.Fatalf("Compile('(') error = %v", cerr)
	}
	if err := ValidateLiteral("a)", "ims"); err == nil || !strings.Contains(err.Error(), "/a)/ims") {
		t.Fatalf("ValidateLiteral pattern error = %v", err)
	}
	re, ordered, cerr := Compile("A.B", "sim")
	if cerr != nil || ordered != "ims" || !re.MatchString("a\nb") {
		t.Fatalf("Compile with ims = %v %q %v", re, ordered, cerr)
	}
}

func TestRegExpObjectsAndProperties(t *testing.T) {
	vm := setupVM()
	if _, err := NewRegExp(vm, "a", "q"); err == nil || !strings.Contains(err.Error(), "invalid flags") {
		t.Fatalf("bad flags error = %v", err)
	}
	if _, err := NewRegExp(vm, "[", ""); err == nil || !strings.Contains(err.Error(), "not a valid regular expression") {
		t.Fatalf("bad pattern error = %v", err)
	}

	re := mustRe(t, vm, "a/b\\/c\n", "dgimsuy")
	id := re.Obj
	want := map[string]bool{
		"hasIndices": true, "global": true, "ignoreCase": true, "multiline": true,
		"dotAll": true, "unicode": true, "unicodeSets": false, "sticky": true,
	}
	for key, w := range want {
		v, ok := GetProp(vm, id, key)
		if !ok || v.Bool != w {
			t.Fatalf("GetProp(%s) = %+v, %v", key, v, ok)
		}
		if p, ok := PrototypeProp(key); !ok || !p.IsUndef() {
			t.Fatalf("PrototypeProp(%s) = %+v, %v", key, p, ok)
		}
		if handled, err := SetProp(vm, id, key, runtime.BoolValue(false)); !handled || err == nil {
			t.Fatalf("SetProp(%s) should be rejected", key)
		}
	}
	if v, _ := GetProp(vm, id, "source"); v.Str != "a\\/b\\/c\\n" {
		t.Fatalf("source = %q", v.Str)
	}
	if v, _ := GetProp(vm, id, "flags"); v.Str != "dgimsuy" {
		t.Fatalf("flags = %q", v.Str)
	}
	if _, ok := GetProp(vm, id, "nope"); ok {
		t.Fatal("GetProp(nope) should be unhandled")
	}
	if _, ok := GetProp(vm, vm.NewPlainObject(), "source"); ok {
		t.Fatal("GetProp on non-RegExp should be unhandled")
	}
	if p, ok := PrototypeProp("flags"); !ok || p.Str != "" {
		t.Fatalf("PrototypeProp(flags) = %+v", p)
	}
	if _, ok := PrototypeProp("nope"); ok {
		t.Fatal("PrototypeProp(nope) should be unhandled")
	}
	if handled, _ := SetProp(vm, id, "custom", runtime.NumValue(1)); handled {
		t.Fatal("SetProp(custom) should be unhandled")
	}
	if handled, _ := SetProp(vm, vm.NewPlainObject(), "lastIndex", runtime.NumValue(1)); handled {
		t.Fatal("SetProp on non-RegExp should be unhandled")
	}
	if handled, err := SetProp(vm, id, "lastIndex", runtime.SymValue(runtime.SymIterator)); !handled || err == nil {
		t.Fatal("SetProp(lastIndex, symbol) should fail conversion")
	}
	if got := Inspect(vm, vm.NewPlainObject()); got != "/(?:)/" {
		t.Fatalf("Inspect(non-RegExp) = %q", got)
	}
	empty := mustRe(t, vm, "", "")
	if got := Inspect(vm, empty.Obj); got != "/(?:)/" {
		t.Fatalf("Inspect(empty) = %q", got)
	}
	if _, ok := AsRegExp(vm, runtime.NumValue(1)); ok {
		t.Fatal("AsRegExp(1) should be false")
	}
	if _, ok := AsRegExp(vm, runtime.ObjValue(vm.NewPlainObject())); ok {
		t.Fatal("AsRegExp(plain) should be false")
	}

	// CloneRegExp shares pattern and flags but resets lastIndex.
	SetProp(vm, id, "lastIndex", runtime.NumValue(3))
	clone := CloneRegExp(vm, id)
	if Inspect(vm, clone.Obj) != Inspect(vm, id) {
		t.Fatal("clone should share source and flags")
	}
	if li, _ := GetProp(vm, clone.Obj, "lastIndex"); li.Num != 0 {
		t.Fatalf("clone lastIndex = %v", li.Num)
	}
}

func TestRegExpConstructorAndPrototype(t *testing.T) {
	vm := setupVM()
	undef := runtime.UndefValue()
	ctor := vm.GetGlobal("RegExp")
	construct := func(args ...runtime.Value) (runtime.Value, error) { return vm.Construct(ctor, args) }

	r1, err := construct(runtime.StrValue("b+"), runtime.StrValue("g"))
	if err != nil || Inspect(vm, r1.Obj) != "/b+/g" {
		t.Fatalf("new RegExp('b+', 'g') = %v, %v", r1, err)
	}
	r2, err := construct(r1)
	if err != nil || Inspect(vm, r2.Obj) != "/b+/g" || r2.Obj == r1.Obj {
		t.Fatalf("new RegExp(re) = %v, %v", r2, err)
	}
	r3, err := construct(r1, runtime.StrValue("i"))
	if err != nil || Inspect(vm, r3.Obj) != "/b+/i" {
		t.Fatalf("new RegExp(re, 'i') = %v, %v", r3, err)
	}
	r4, err := construct()
	if err != nil || Inspect(vm, r4.Obj) != "/(?:)/" {
		t.Fatalf("new RegExp() = %v, %v", r4, err)
	}
	sym := runtime.SymValue(runtime.SymIterator)
	for _, args := range [][]runtime.Value{{sym}, {runtime.StrValue("a"), sym}, {r1, sym}, {runtime.StrValue("a"), runtime.StrValue("zz")}} {
		if _, err := construct(args...); err == nil {
			t.Fatalf("new RegExp(%v) should fail", args)
		}
	}

	// Calling RegExp(r) without new returns r directly when no flags are passed.
	if same, err := vm.Call(ctor, runtime.UndefValue(), []runtime.Value{r1}); err != nil || same.Obj != r1.Obj {
		t.Fatalf("RegExp(r1) without new = %+v, %v (want %v)", same, err, r1)
	}
	if emptyClone, err := construct(r4); err != nil || Inspect(vm, emptyClone.Obj) != "/(?:)/" {
		t.Fatalf("new RegExp(/(?:)/) = %+v, %v", emptyClone, err)
	}

	// RegExp.escape (TC39 escaping rules).
	escFn, _ := vm.GetProp(ctor.Obj, "escape")
	if v, err := vm.Call(escFn, ctor, []runtime.Value{runtime.StrValue("a.b*")}); err != nil || v.Str != "\\x61\\.b\\*" {
		t.Fatalf("RegExp.escape(a.b*) = %+v, %v", v, err)
	}
	if v, err := vm.Call(escFn, ctor, []runtime.Value{runtime.StrValue(" \t\n\v\f\r,-\u2028")}); err != nil || v.Str != "\\x20\\t\\n\\v\\f\\r\\x2c\\x2d\\u2028" {
		t.Fatalf("RegExp.escape(ws/punct) = %+v, %v", v, err)
	}
	if _, err := vm.Call(escFn, ctor, []runtime.Value{runtime.NumValue(1)}); err == nil {
		t.Fatal("RegExp.escape(1) should fail")
	}

	// 'd' flag with named captures populates indices.groups.
	rd := mustRe(t, vm, "(?<word>[a-z]+)(?<opt>[0-9]+)?", "d")
	if md, err := protoCall(t, vm, rd, "exec", runtime.StrValue("abc")); err != nil || md.IsNull() {
		t.Fatalf("d-flag exec = %+v, %v", md, err)
	} else {
		indices, _ := vm.GetProp(md.Obj, "indices")
		groups, _ := vm.GetProp(indices.Obj, "groups")
		wordSpan, _ := vm.GetProp(groups.Obj, "word")
		optSpan, _ := vm.GetProp(groups.Obj, "opt")
		if len(vm.Obj(wordSpan.Obj).ArrayItems) != 2 || vm.Obj(wordSpan.Obj).ArrayItems[1].Num != 3 || !optSpan.IsUndef() {
			t.Fatalf("indices.groups unexpected: word=%+v opt=%+v", wordSpan, optSpan)
		}
	}

	// Huge lastIndex does not overflow.
	ghuge := mustRe(t, vm, "a", "g")
	SetProp(vm, ghuge.Obj, "lastIndex", runtime.NumValue(1e25))
	if v, _ := protoCall(t, vm, ghuge, "exec", runtime.StrValue("a")); !v.IsNull() {
		t.Fatal("huge lastIndex should return null")
	}

	// test / exec / toString with global, sticky and receivers.
	g := mustRe(t, vm, "o", "g")
	subj := runtime.StrValue("foo")
	for _, want := range []bool{true, true, false, true} {
		if v, err := protoCall(t, vm, g, "test", subj); err != nil || v.Bool != want {
			t.Fatalf("test = %+v, %v (want %v)", v, err, want)
		}
	}
	SetProp(vm, g.Obj, "lastIndex", runtime.NumValue(99))
	if v, _ := protoCall(t, vm, g, "exec", subj); !v.IsNull() {
		t.Fatal("exec past end should be null")
	}
	SetProp(vm, g.Obj, "lastIndex", runtime.NumValue(-5))
	if v, _ := protoCall(t, vm, g, "exec", subj); v.IsNull() {
		t.Fatal("negative lastIndex should clamp to 0")
	}
	y := mustRe(t, vm, "o", "y")
	if v, _ := protoCall(t, vm, y, "test", subj); v.Bool {
		t.Fatal("sticky test at 0 should fail on 'foo'")
	}
	SetProp(vm, y.Obj, "lastIndex", runtime.NumValue(1))
	if v, _ := protoCall(t, vm, y, "test", subj); !v.Bool {
		t.Fatal("sticky test at 1 should match")
	}
	if v, _ := protoCall(t, vm, mustRe(t, vm, "z", ""), "exec", subj); !v.IsNull() {
		t.Fatal("exec without match should be null")
	}
	plainRe := mustRe(t, vm, "(x)?(o)", "d")
	res, _ := protoCall(t, vm, plainRe, "exec", subj)
	if got := items(vm, res); len(got) != 3 || got[1] != "<undef>" || got[2] != "o" {
		t.Fatalf("exec captures = %v", got)
	}
	if idx, _ := vm.GetProp(res.Obj, "indices"); !idx.IsObj() {
		t.Fatal("d flag should populate indices")
	}
	if v, _ := protoCall(t, vm, g, "toString"); v.Str != "/o/g" {
		t.Fatalf("toString = %q", v.Str)
	}
	for _, m := range []string{"exec", "test", "toString"} {
		if _, err := protoCall(t, vm, undef, m, subj); err == nil {
			t.Fatalf("%s on undefined should fail", m)
		}
		if _, err := protoCall(t, vm, g, m, sym); err == nil && m != "toString" {
			t.Fatalf("%s(symbol) should fail", m)
		}
	}
}

func TestStringOpsEdgeCases(t *testing.T) {
	vm := setupVM()
	sid := func(s string) runtime.StrId { return vm.InternString(s) }

	// StringMatch: non-global, no match, global empty matches, string pattern.
	m, _ := StringMatch(vm, sid("abc"), runtime.StrValue("b"))
	if got := items(vm, m); len(got) != 1 || got[0] != "b" {
		t.Fatalf("match('b') = %v", got)
	}
	if m, _ := StringMatch(vm, sid("abc"), runtime.StrValue("z")); !m.IsNull() {
		t.Fatal("match without hit should be null")
	}
	if m, _ := StringMatch(vm, sid("abc"), mustRe(t, vm, "z", "g")); !m.IsNull() {
		t.Fatal("global match without hit should be null")
	}
	m, _ = StringMatch(vm, sid("a\U0001F600"), mustRe(t, vm, "", "gu"))
	if got := items(vm, m); len(got) != 3 {
		t.Fatalf("global empty unicode match = %v", got)
	}
	if m, _ := StringMatch(vm, sid("ab"), runtime.UndefValue()); m.IsNull() {
		t.Fatal("match(undefined) should match the empty string")
	}
	if _, err := StringMatch(vm, sid("a"), runtime.StrValue("(")); err == nil {
		t.Fatal("match with invalid pattern should fail")
	}
	if _, err := StringMatch(vm, sid("a"), runtime.SymValue(runtime.SymIterator)); err == nil {
		t.Fatal("match with symbol pattern should fail")
	}

	// StringMatchAll: requires the global flag, handles empty matches and string patterns.
	if _, err := StringMatchAll(vm, sid("a"), mustRe(t, vm, "a", "")); err == nil {
		t.Fatal("matchAll without g should fail")
	}
	it, err := StringMatchAll(vm, sid("aXbX"), runtime.StrValue("X"))
	if err != nil || len(vm.Obj(vm.Obj(it.Obj).IterTarget).ArrayItems) != 2 {
		t.Fatalf("matchAll(string) = %v, %v", it, err)
	}
	it, err = StringMatchAll(vm, sid("ab"), mustRe(t, vm, "x*", "gd"))
	if err != nil || len(vm.Obj(vm.Obj(it.Obj).IterTarget).ArrayItems) != 3 {
		t.Fatalf("matchAll(empty) = %v, %v", it, err)
	}
	if _, err := StringMatchAll(vm, sid("a"), runtime.StrValue("[")); err == nil {
		t.Fatal("matchAll with invalid pattern should fail")
	}

	// StringSearch: sticky and no-match.
	if v, _ := StringSearch(vm, sid("abc"), mustRe(t, vm, "c", "y")); v.Num != -1 {
		t.Fatalf("sticky search = %v", v.Num)
	}
	if v, _ := StringSearch(vm, sid("abc"), mustRe(t, vm, "a", "y")); v.Num != 0 {
		t.Fatalf("sticky search at 0 = %v", v.Num)
	}
	if v, _ := StringSearch(vm, sid("abc"), runtime.StrValue("z")); v.Num != -1 {
		t.Fatalf("search(z) = %v", v.Num)
	}
	if _, err := StringSearch(vm, sid("abc"), runtime.StrValue("(")); err == nil {
		t.Fatal("search with invalid pattern should fail")
	}

	// Substitute: every directive.
	subj := NewSubjectFromString("xxABCyy")
	one, named := "B", "C"
	caps := []*string{&one, nil, &named}
	groups := []NamedGroup{{Name: "n", Value: &named}, {Name: "missing"}}
	for _, c := range []struct{ tpl, want string }{
		{"plain", "plain"},
		{"[$&]", "[ABC]"},
		{"[$`]", "[xx]"},
		{"[$']", "[yy]"},
		{"$1-$2-$3", "B--C"},
		{"$01$03", "BC"},
		{"$9", "$9"},
		{"$0", "$0"},
		{"$<n>", "C"},
		{"$<missing>", ""},
		{"$<unterminated", "$<unterminated"},
		{"$$", "$"},
		{"$x", "$x"},
		{"end$", "end$"},
		{"$13", "B3"},
	} {
		if got := Substitute(c.tpl, subj, 2, 5, caps, groups); got != c.want {
			t.Fatalf("Substitute(%q) = %q, want %q", c.tpl, got, c.want)
		}
	}
	if got := Substitute("$<n>", subj, 2, 5, caps, nil); got != "$<n>" {
		t.Fatalf("Substitute without groups = %q", got)
	}

	// StringReplace with a function replacer, no match, first-only and errors.
	upper := vm.NewNativeFn("up", 3, func(_ *runtime.VM, _ runtime.Value, args []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		cap := "?"
		if !args[1].IsUndef() {
			cap = args[1].Str
		}
		return runtime.StrValue(strings.ToUpper(args[0].Str) + cap + runtime.FormatNumber(args[len(args)-2].Num)), nil
	}, runtime.UndefValue())
	re := mustRe(t, vm, "(a)?b", "g")
	if v, err := StringReplace(vm, sid("ab-b"), re.Obj, upper, true); err != nil || v.Str != "ABa0-B?3" {
		t.Fatalf("replace(fn) = %q, %v", v.Str, err)
	}
	if v, _ := StringReplace(vm, sid("ab-b"), mustRe(t, vm, "b", "").Obj, runtime.StrValue("[$`]"), false); v.Str != "a[a]-b" {
		t.Fatalf("replace first = %q", v.Str)
	}
	if v, _ := StringReplace(vm, sid("none"), re.Obj, runtime.StrValue("x"), true); v.Str != "none" {
		t.Fatalf("replace(no match) = %q", v.Str)
	}
	if v, _ := StringReplace(vm, sid("ab"), mustRe(t, vm, "", "g").Obj, runtime.StrValue("-"), true); v.Str != "-a-b-" {
		t.Fatalf("replace(empty global) = %q", v.Str)
	}
	failing := vm.NewNativeFn("fail", 1, func(vm *runtime.VM, _ runtime.Value, _ []runtime.Value, _ runtime.Id) (runtime.Value, error) {
		return runtime.UndefValue(), vm.TypeError("boom")
	}, runtime.UndefValue())
	if _, err := StringReplace(vm, sid("ab"), re.Obj, failing, true); err == nil {
		t.Fatal("replace should propagate replacer errors")
	}
	symRet := vm.NewNativeFn("sym", 1, func(*runtime.VM, runtime.Value, []runtime.Value, runtime.Id) (runtime.Value, error) {
		return runtime.SymValue(runtime.SymIterator), nil
	}, runtime.UndefValue())
	if _, err := StringReplace(vm, sid("ab"), re.Obj, symRet, true); err == nil {
		t.Fatal("replace should reject symbol replacer results")
	}
	if _, err := StringReplace(vm, sid("ab"), re.Obj, runtime.SymValue(runtime.SymIterator), true); err == nil {
		t.Fatal("replace should reject a symbol template")
	}

	// StringSplit: limits, empty input, captures and empty matches.
	comma := mustRe(t, vm, "(,)", "")
	for _, c := range []struct {
		in    string
		re    runtime.Value
		limit runtime.Value
		want  string
	}{
		{"a,b,c", comma, runtime.NumValue(0), ""},
		{"a,b,c", comma, runtime.NumValue(1), "a"},
		{"a,b,c", comma, runtime.NumValue(2), "a|,"},
		{"a,b,c", mustRe(t, vm, "(;)?,", ""), runtime.UndefValue(), "a|<undef>|b|<undef>|c"},
		{"", comma, runtime.UndefValue(), ""},
		{"", mustRe(t, vm, "x", ""), runtime.UndefValue(), ""},
		{"abc", mustRe(t, vm, "", ""), runtime.UndefValue(), "a|b|c"},
		{"a\U0001F600", mustRe(t, vm, "", "u"), runtime.UndefValue(), "a|\U0001F600"},
	} {
		v, err := StringSplit(vm, sid(c.in), c.re.Obj, c.limit)
		if err != nil {
			t.Fatalf("split(%q) failed: %v", c.in, err)
		}
		if got := strings.Join(items(vm, v), "|"); got != c.want {
			t.Fatalf("split(%q, %v) = %q, want %q", c.in, c.limit, got, c.want)
		}
	}
	if v, _ := StringSplit(vm, sid(""), mustRe(t, vm, "x", "").Obj, runtime.UndefValue()); len(vm.Obj(v.Obj).ArrayItems) != 1 {
		t.Fatal("split('') without match should return ['']")
	}
	if _, err := StringSplit(vm, sid("a"), comma.Obj, runtime.SymValue(runtime.SymIterator)); err == nil {
		t.Fatal("split with symbol limit should fail")
	}
}
