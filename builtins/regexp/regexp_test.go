package regexp

import (
	"testing"

	runtime "github.com/aperturerobotics/isojs/builtins/rt"
)

func setupVM() *runtime.VM {
	vm := runtime.NewVM()
	Setup(vm)
	return vm
}

func TestCompileFlagsAndValidateLiteral(t *testing.T) {
	// Verify canonical flag ordering and rejection of invalid/duplicate/conflicting flags.
	_, ordered, cerr := Compile("abc", "mig")
	if cerr != nil || ordered != "gim" {
		t.Fatalf("expected canonical 'gim', got %q, err=%v", ordered, cerr)
	}
	if _, _, cerr := Compile("abc", "gg"); cerr == nil || cerr.Kind != CompileErrorFlags {
		t.Fatalf("expected CompileErrorFlags for duplicate flag, got %v", cerr)
	}
	if _, _, cerr := Compile("abc", "uv"); cerr == nil || cerr.Kind != CompileErrorFlags {
		t.Fatalf("expected CompileErrorFlags for u+v conflict, got %v", cerr)
	}
	if err := ValidateLiteral("[unclosed", "g"); err == nil {
		t.Fatal("expected ValidateLiteral error for invalid pattern")
	}
	if err := ValidateLiteral("(?<word>\\w+)", "gi"); err != nil {
		t.Fatalf("expected valid literal, got %v", err)
	}
}

func TestSubjectUTF16IndexingAndFind(t *testing.T) {
	// Verify UTF-16 code unit length, slicing, surrogate advancement, and Find offsets.
	subj := NewSubjectFromString("a\U0001F600b")
	if subj.Len() != 4 {
		t.Fatalf("expected UTF-16 len 4, got %d", subj.Len())
	}
	if got := subj.Slice(1, 3); got != "\U0001F600" {
		t.Fatalf("expected surrogate slice, got %q", got)
	}
	if next := subj.Advance(1, true); next != 3 {
		t.Fatalf("expected unicode advance across surrogate pair to 3, got %d", next)
	}
	if next := subj.Advance(1, false); next != 2 {
		t.Fatalf("expected non-unicode advance by 1 to 2, got %d", next)
	}

	re, _, cerr := Compile("b", "u")
	if cerr != nil {
		t.Fatalf("compile failed: %v", cerr)
	}
	m := Find(re, true, subj, 0)
	if m == nil || m.Start != 3 || m.End != 4 {
		t.Fatalf("expected match at UTF-16 [3,4), got %+v", m)
	}
}

func TestRegExpPropsInspectCloneExecTest(t *testing.T) {
	// Verify NewRegExp, AsRegExp, GetProp, SetProp, PrototypeProp, Inspect, CloneRegExp, exec, test.
	vm := setupVM()
	reVal, err := NewRegExp(vm, "(?<num>\\d+)", "gd")
	if err != nil {
		t.Fatalf("NewRegExp failed: %v", err)
	}
	id, ok := AsRegExp(vm, reVal)
	if !ok {
		t.Fatal("AsRegExp returned false")
	}
	if Inspect(vm, id) != "/(?<num>\\d+)/dg" {
		t.Fatalf("unexpected Inspect: %s", Inspect(vm, id))
	}

	// Verify GetProp, PrototypeProp, and SetProp behavior.
	if g, _ := GetProp(vm, id, "global"); !g.Bool {
		t.Fatal("expected global=true")
	}
	if ps, ok := PrototypeProp("source"); !ok || ps.Str != "(?:)" {
		t.Fatalf("unexpected PrototypeProp(source): %+v, %v", ps, ok)
	}
	if _, err := SetProp(vm, id, "global", runtime.BoolValue(false)); err == nil {
		t.Fatal("expected read-only error for setting global")
	}
	if _, err := SetProp(vm, id, "lastIndex", runtime.NumValue(2)); err != nil {
		t.Fatalf("setting lastIndex failed: %v", err)
	}

	clone := CloneRegExp(vm, id)
	if li, _ := GetProp(vm, clone.Obj, "lastIndex"); li.Num != 0 {
		t.Fatalf("expected cloned lastIndex=0, got %v", li.Num)
	}

	// Verify exec advances lastIndex and populates named groups and indices.
	execFn, _ := vm.GetProp(id, "exec")
	res, err := vm.Call(execFn, reVal, []runtime.Value{runtime.StrValue("x=12, y=345")})
	if err != nil || res.IsNull() {
		t.Fatalf("exec failed: %+v, %v", res, err)
	}
	groups, _ := vm.GetProp(res.Obj, "groups")
	numVal, _ := vm.GetProp(groups.Obj, "num")
	if numVal.Str != "12" {
		t.Fatalf("expected named group num='12', got %q", numVal.Str)
	}
	if li, _ := GetProp(vm, id, "lastIndex"); li.Num != 4 {
		t.Fatalf("expected lastIndex=4 after first match, got %v", li.Num)
	}
}

func TestStringMatchMatchAllSearchReplaceSplit(t *testing.T) {
	// Verify StringMatch, StringMatchAll, StringSearch, Substitute, StringReplace, and StringSplit.
	vm := setupVM()
	sid := vm.InternString("cat 12, dog 34")
	reVal, _ := NewRegExp(vm, "(?<word>[a-z]+) (\\d+)", "g")

	matched, err := StringMatch(vm, sid, reVal)
	if err != nil {
		t.Fatalf("StringMatch failed: %v", err)
	}
	if items := vm.Obj(matched.Obj).ArrayItems; len(items) != 2 || items[0].Str != "cat 12" || items[1].Str != "dog 34" {
		t.Fatalf("unexpected StringMatch result: %+v", items)
	}

	iterVal, err := StringMatchAll(vm, sid, reVal)
	if err != nil {
		t.Fatalf("StringMatchAll failed: %v", err)
	}
	target := vm.Obj(iterVal.Obj).IterTarget
	if len(vm.Obj(target).ArrayItems) != 2 {
		t.Fatalf("expected 2 matchAll entries, got %d", len(vm.Obj(target).ArrayItems))
	}

	pos, err := StringSearch(vm, sid, runtime.StrValue("dog"))
	if err != nil || pos.Num != 8 {
		t.Fatalf("expected StringSearch=8, got %+v, %v", pos, err)
	}

	replaced, err := StringReplace(vm, sid, reVal.Obj, runtime.StrValue("$2:$<word>$$"), true)
	if err != nil || replaced.Str != "12:cat$, 34:dog$" {
		t.Fatalf("unexpected StringReplace result: %q, err=%v", replaced.Str, err)
	}

	sepRe, _ := NewRegExp(vm, "(,\\s*)", "")
	splitVal, err := StringSplit(vm, sid, sepRe.Obj, runtime.UndefValue())
	if err != nil {
		t.Fatalf("StringSplit failed: %v", err)
	}
	parts := vm.Obj(splitVal.Obj).ArrayItems
	if len(parts) != 3 || parts[0].Str != "cat 12" || parts[1].Str != ", " || parts[2].Str != "dog 34" {
		t.Fatalf("unexpected StringSplit parts: %+v", parts)
	}
}
