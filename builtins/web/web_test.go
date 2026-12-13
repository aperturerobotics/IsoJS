package web

import (
	"errors"
	"math"
	"regexp"
	"strings"
	"testing"
)

func setupTestVM() *VM {
	vm := NewVM()
	Setup(vm)
	SetupGlobals(vm)
	return vm
}

func assertJSError(t *testing.T, err error, name, substr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s containing %q, got nil", name, substr)
	}
	var jsErr *JSError
	if !errors.As(err, &jsErr) {
		t.Fatalf("expected *JSError, got %T: %v", err, err)
	}
	if jsErr.Name != name {
		t.Fatalf("expected error name %q, got %q (%s)", name, jsErr.Name, jsErr.Message)
	}
	if substr != "" && !strings.Contains(jsErr.Message, substr) {
		t.Fatalf("expected error message containing %q, got %q", substr, jsErr.Message)
	}
}

func TestURLConstructAndStaticMethods(t *testing.T) {
	vm := setupTestVM()
	urlCtor := vm.GetGlobal("URL")

	// Construct absolute URL and check all standard getters.
	u, err := vm.Construct(urlCtor, StrVal("https://alice:secret@Example.COM:443/a/b?x=1&y=2#frag"))
	if err != nil {
		t.Fatalf("new URL failed: %v", err)
	}
	wantFields := map[string]string{
		"href":     "https://alice:secret@example.com/a/b?x=1&y=2#frag",
		"origin":   "https://example.com",
		"protocol": "https:",
		"username": "alice",
		"password": "secret",
		"host":     "example.com",
		"hostname": "example.com",
		"port":     "",
		"pathname": "/a/b",
		"search":   "?x=1&y=2",
		"hash":     "#frag",
	}
	for k, want := range wantFields {
		got, ok := UrlGet(vm, u.Obj, vm.Intern(k))
		if !ok || got.Str != want {
			t.Errorf("UrlGet(%q) = (%v, %v), want %q", k, got, ok, want)
		}
	}
	if got := UrlHref(vm, u.Obj); got != wantFields["href"] {
		t.Errorf("UrlHref = %q, want %q", got, wantFields["href"])
	}

	// Construct relative URL using a URL instance as base.
	rel, err := vm.Construct(urlCtor, StrVal("../c?k=v"), u)
	if err != nil {
		t.Fatalf("relative new URL failed: %v", err)
	}
	if got := UrlHref(vm, rel.Obj); got != "https://alice:secret@example.com/c?k=v" {
		t.Errorf("relative href = %q", got)
	}

	// Verify URL.canParse and URL.parse static methods.
	canOK, err := vm.CallMethod(urlCtor, "canParse", StrVal("/x"), StrVal("https://example.com"))
	if err != nil || !canOK.Bool {
		t.Fatalf("URL.canParse valid = (%v, %v)", canOK, err)
	}
	canBad, err := vm.CallMethod(urlCtor, "canParse", StrVal("not a url"))
	if err != nil || canBad.Bool {
		t.Fatalf("URL.canParse invalid = (%v, %v)", canBad, err)
	}
	parsed, err := vm.CallMethod(urlCtor, "parse", StrVal("https://example.com:8080"))
	if err != nil || parsed.Kind != ValObj || UrlHref(vm, parsed.Obj) != "https://example.com:8080/" {
		t.Fatalf("URL.parse valid = (%v, %v)", parsed, err)
	}
	parsedNil, err := vm.CallMethod(urlCtor, "parse", StrVal(":::"))
	if err != nil || parsedNil.Kind != ValNull {
		t.Fatalf("URL.parse invalid = (%v, %v)", parsedNil, err)
	}

	// Verify toString and toJSON.
	ts, err := vm.CallMethod(u, "toString")
	if err != nil || ts.Str != wantFields["href"] {
		t.Errorf("toString = (%v, %v)", ts, err)
	}
	tj, err := vm.CallMethod(u, "toJSON")
	if err != nil || tj.Str != wantFields["href"] {
		t.Errorf("toJSON = (%v, %v)", tj, err)
	}

	// Verify constructor and static error paths.
	_, err = vm.Call(urlCtor, Undef(), StrVal("https://example.com"))
	assertJSError(t, err, "TypeError", "requires 'new'")
	_, err = vm.Construct(urlCtor)
	assertJSError(t, err, "TypeError", "requires a URL string")
	_, err = vm.Construct(urlCtor, StrVal("bad"))
	assertJSError(t, err, "TypeError", "invalid URL.")
	_, err = vm.Construct(urlCtor, StrVal("/a"), StrVal("bad-base"))
	assertJSError(t, err, "TypeError", "invalid URL or base URL.")
	_, err = vm.CallMethod(urlCtor, "canParse")
	assertJSError(t, err, "TypeError", "requires a URL argument")
	_, err = vm.CallMethod(urlCtor, "parse")
	assertJSError(t, err, "TypeError", "requires a URL argument")
}

func TestURLSettersAndParamsSync(t *testing.T) {
	vm := setupTestVM()
	p, err := ParseURL("http://example.com:8080/old?a=1", "")
	if err != nil {
		t.Fatalf("ParseURL failed: %v", err)
	}
	u := NewUrl(vm, p)

	// Read-only properties must fail.
	err, handled := UrlSet(vm, u.Obj, vm.Intern("origin"), StrVal("https://evil.com"))
	if !handled {
		t.Fatal("origin setter not handled")
	}
	assertJSError(t, err, "TypeError", "only a getter")

	err, handled = UrlSet(vm, u.Obj, vm.Intern("searchParams"), Undef())
	if !handled {
		t.Fatal("searchParams setter not handled")
	}
	assertJSError(t, err, "TypeError", "only a getter")

	// Unknown property is not handled.
	if err, handled := UrlSet(vm, u.Obj, vm.Intern("custom"), StrVal("x")); handled || err != nil {
		t.Fatalf("unknown property should not be handled: (%v, %v)", err, handled)
	}

	// Mutate each writable URL field.
	mutations := [][2]string{
		{"protocol", "https:"},
		{"username", "bob"},
		{"password", "pw"},
		{"hostname", "api.example.org"},
		{"port", "443"}, // default for https -> stripped
		{"pathname", "v1/items"},
		{"search", "?k=1&k=2"},
		{"hash", "top"},
	}
	for _, m := range mutations {
		if err, handled := UrlSet(vm, u.Obj, vm.Intern(m[0]), StrVal(m[1])); !handled || err != nil {
			t.Fatalf("UrlSet(%s=%s) failed: (%v, %v)", m[0], m[1], err, handled)
		}
	}
	wantHref := "https://bob:pw@api.example.org/v1/items?k=1&k=2#top"
	if got := UrlHref(vm, u.Obj); got != wantHref {
		t.Errorf("after mutations href = %q, want %q", got, wantHref)
	}

	// Verify linked searchParams reflects updated search.
	sp, ok := UrlGet(vm, u.Obj, vm.Intern("searchParams"))
	if !ok {
		t.Fatal("searchParams getter failed")
	}
	if got := ParamsSize(vm, sp.Obj); got != 2 {
		t.Errorf("linked ParamsSize = %d, want 2", got)
	}

	// Mutate searchParams and verify URL.search updates automatically.
	if _, err := vm.CallMethod(sp, "set", StrVal("k"), StrVal("9")); err != nil {
		t.Fatalf("searchParams.set failed: %v", err)
	}
	if got, _ := UrlGet(vm, u.Obj, vm.Intern("search")); got.Str != "?k=9" {
		t.Errorf("URL.search after searchParams.set = %q, want ?k=9", got.Str)
	}

	// Setting invalid href must throw TypeError.
	err, _ = UrlSet(vm, u.Obj, vm.Intern("href"), StrVal("not a valid url"))
	assertJSError(t, err, "TypeError", "invalid value")
}

func TestURLSearchParams(t *testing.T) {
	vm := setupTestVM()
	ctor := vm.GetGlobal("URLSearchParams")

	// Serialize follows WHATWG form-urlencoded rules (* unescaped, ~ encoded, space as +).
	ser := Serialize([]Pair{{Name: "a b", Value: "c*d~e"}, {Name: "k", Value: "v"}})
	if ser != "a+b=c*d%7Ee&k=v" {
		t.Errorf("Serialize = %q, want %q", ser, "a+b=c*d%7Ee&k=v")
	}

	// Construct from query string, record object, iterable pairs, and another URLSearchParams.
	sp, err := vm.Construct(ctor, StrVal("?b=2&a=1&b=3&empty"))
	if err != nil {
		t.Fatalf("new URLSearchParams(string) failed: %v", err)
	}
	if ParamsSize(vm, sp.Obj) != 4 {
		t.Errorf("ParamsSize = %d, want 4", ParamsSize(vm, sp.Obj))
	}

	// get, getAll, has, append, set, delete, sort.
	if v, _ := vm.CallMethod(sp, "get", StrVal("b")); v.Str != "2" {
		t.Errorf("get(b) = %v, want 2", v)
	}
	if v, _ := vm.CallMethod(sp, "get", StrVal("missing")); v.Kind != ValNull {
		t.Errorf("get(missing) = %v, want null", v)
	}
	all, _ := vm.CallMethod(sp, "getAll", StrVal("b"))
	if len(vm.Obj(all.Obj).Items) != 2 {
		t.Errorf("getAll(b) len = %d, want 2", len(vm.Obj(all.Obj).Items))
	}
	if v, _ := vm.CallMethod(sp, "has", StrVal("b"), StrVal("3")); !v.Bool {
		t.Error("has(b, 3) should be true")
	}
	if v, _ := vm.CallMethod(sp, "has", StrVal("b"), StrVal("99")); v.Bool {
		t.Error("has(b, 99) should be false")
	}
	_, _ = vm.CallMethod(sp, "delete", StrVal("b"), StrVal("2"))
	if v, _ := vm.CallMethod(sp, "get", StrVal("b")); v.Str != "3" {
		t.Errorf("after delete(b, 2), get(b) = %v, want 3", v)
	}
	_, _ = vm.CallMethod(sp, "append", StrVal("b"), StrVal("4"))
	_, _ = vm.CallMethod(sp, "set", StrVal("b"), StrVal("only"))
	if got := ParamsText(vm, sp.Obj); got != "a=1&b=only&empty=" {
		t.Errorf("after set, ParamsText = %q", got)
	}
	_, _ = vm.CallMethod(sp, "append", StrVal("0"), StrVal("first"))
	_, _ = vm.CallMethod(sp, "sort")
	if got := ParamsText(vm, sp.Obj); got != "0=first&a=1&b=only&empty=" {
		t.Errorf("after sort, ParamsText = %q", got)
	}

	// Construct from plain record object.
	rec := vm.NewObject()
	vm.Define(rec, vm.Intern("foo"), StrVal("bar"))
	vm.Define(rec, vm.Intern("num"), NumVal(42))
	spRec, err := vm.Construct(ctor, ObjVal(rec))
	if err != nil || ParamsText(vm, spRec.Obj) != "foo=bar&num=42" {
		t.Fatalf("from record = (%q, %v)", ParamsText(vm, spRec.Obj), err)
	}

	// Construct from iterable pairs and verify forEach + live IterStep.
	pairsArr := vm.NewArray([]Value{
		vm.NewArray([]Value{StrVal("x"), StrVal("1")}),
		vm.NewArray([]Value{StrVal("y"), StrVal("2")}),
	})
	spIter, err := vm.Construct(ctor, pairsArr)
	if err != nil || ParamsText(vm, spIter.Obj) != "x=1&y=2" {
		t.Fatalf("from iterable = (%q, %v)", ParamsText(vm, spIter.Obj), err)
	}
	var seen []string
	cb := vm.NativeFn("cb", func(_ *VM, _ Value, args []Value, _ ObjID) (Value, error) {
		seen = append(seen, args[1].Str+"="+args[0].Str)
		return Undef(), nil
	}, Undef())
	if _, err := vm.CallMethod(spIter, "forEach", cb); err != nil {
		t.Fatalf("forEach failed: %v", err)
	}
	if strings.Join(seen, ",") != "x=1,y=2" {
		t.Errorf("forEach visited %v", seen)
	}

	// Verify IterStep for Keys, Values, and Entries.
	k0, ok := IterStep(vm, spIter.Obj, 0, IterKeys)
	if !ok || k0.Str != "x" {
		t.Errorf("IterStep keys[0] = (%v, %v)", k0, ok)
	}
	v1, ok := IterStep(vm, spIter.Obj, 1, IterValues)
	if !ok || v1.Str != "2" {
		t.Errorf("IterStep values[1] = (%v, %v)", v1, ok)
	}
	e0, ok := IterStep(vm, spIter.Obj, 0, IterEntries)
	if !ok || len(vm.Obj(e0.Obj).Items) != 2 {
		t.Errorf("IterStep entries[0] = (%v, %v)", e0, ok)
	}
	if _, ok := IterStep(vm, spIter.Obj, 2, IterKeys); ok {
		t.Error("IterStep past end should return false")
	}

	// Verify bad iterable pair length fails with TypeError.
	badPairs := vm.NewArray([]Value{vm.NewArray([]Value{StrVal("only-one")})})
	_, err = vm.Construct(ctor, badPairs)
	assertJSError(t, err, "TypeError", "iterable [name, value] pairs")
}

func TestHeaders(t *testing.T) {
	vm := setupTestVM()
	ctor := vm.GetGlobal("Headers")

	// HeaderEntries sorts non-set-cookie names, combines duplicates, and appends set-cookie separately.
	entries := HeaderEntries([]Pair{
		{Name: "x-b", Value: "1"},
		{Name: "set-cookie", Value: "a=1"},
		{Name: "x-a", Value: "first"},
		{Name: "x-a", Value: "second"},
		{Name: "set-cookie", Value: "b=2"},
	})
	wantEntries := []Pair{
		{Name: "x-a", Value: "first, second"},
		{Name: "x-b", Value: "1"},
		{Name: "set-cookie", Value: "a=1"},
		{Name: "set-cookie", Value: "b=2"},
	}
	if len(entries) != len(wantEntries) {
		t.Fatalf("HeaderEntries len = %d, want %d", len(entries), len(wantEntries))
	}
	for i := range wantEntries {
		if entries[i] != wantEntries[i] {
			t.Errorf("HeaderEntries[%d] = %+v, want %+v", i, entries[i], wantEntries[i])
		}
	}

	// Construct from record object and test append/get/set/delete/has/getSetCookie.
	initObj := vm.NewObject()
	vm.Define(initObj, vm.Intern("Content-Type"), StrVal("  text/plain \t"))
	h, err := vm.Construct(ctor, ObjVal(initObj))
	if err != nil {
		t.Fatalf("new Headers failed: %v", err)
	}
	if got, _ := vm.CallMethod(h, "get", StrVal("content-type")); got.Str != "text/plain" {
		t.Errorf("get(content-type) = %v, want text/plain", got)
	}
	_, _ = vm.CallMethod(h, "append", StrVal("X-Custom"), StrVal("one"))
	_, _ = vm.CallMethod(h, "append", StrVal("x-custom"), StrVal("two"))
	if got, _ := vm.CallMethod(h, "get", StrVal("X-CUSTOM")); got.Str != "one, two" {
		t.Errorf("get(X-CUSTOM) = %v, want 'one, two'", got)
	}
	_, _ = vm.CallMethod(h, "set", StrVal("x-custom"), StrVal("replaced"))
	if got, _ := vm.CallMethod(h, "get", StrVal("x-custom")); got.Str != "replaced" {
		t.Errorf("after set, get(x-custom) = %v, want replaced", got)
	}
	_, _ = vm.CallMethod(h, "append", StrVal("Set-Cookie"), StrVal("s1=1"))
	_, _ = vm.CallMethod(h, "append", StrVal("Set-Cookie"), StrVal("s2=2"))
	cookies, _ := vm.CallMethod(h, "getSetCookie")
	if len(vm.Obj(cookies.Obj).Items) != 2 {
		t.Errorf("getSetCookie len = %d, want 2", len(vm.Obj(cookies.Obj).Items))
	}

	// HeadersObject and HeadersInspect.
	ho := HeadersObject(vm, h.Obj)
	if v := vm.GetObj(ho.Obj, vm.Intern("x-custom")); v.Str != "replaced" {
		t.Errorf("HeadersObject x-custom = %v", v)
	}
	insp := HeadersInspect(vm, h.Obj)
	wantInsp := "Headers {\"content-type\":\"text/plain\",\"x-custom\":\"replaced\",\"set-cookie\":\"s2=2\"}"
	if insp != wantInsp {
		t.Errorf("HeadersInspect = %q, want %q", insp, wantInsp)
	}

	// Delete and has.
	_, _ = vm.CallMethod(h, "delete", StrVal("content-type"))
	if has, _ := vm.CallMethod(h, "has", StrVal("content-type")); has.Bool {
		t.Error("has(content-type) should be false after delete")
	}

	// Validation errors for invalid header names and values.
	_, err = vm.CallMethod(h, "append", StrVal("Bad Name"), StrVal("v"))
	assertJSError(t, err, "TypeError", "Invalid header name")
	_, err = vm.CallMethod(h, "append", StrVal("X-Test"), StrVal("bad\nval"))
	assertJSError(t, err, "TypeError", "invalid value")
	_, err = vm.CallMethod(h, "append", StrVal("X-Test"), StrVal("unicode-\u0100"))
	assertJSError(t, err, "TypeError", "invalid value")
}

func TestCryptoAndStructuredClone(t *testing.T) {
	vm := setupTestVM()
	cryptoObj := vm.GetGlobal("crypto")
	cloneFn := vm.GetGlobal("structuredClone")

	// crypto.randomUUID matches RFC 4122 v4 pattern.
	uuidVal, err := vm.CallMethod(cryptoObj, "randomUUID")
	if err != nil {
		t.Fatalf("randomUUID failed: %v", err)
	}
	uuidRe := regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
	if !uuidRe.MatchString(uuidVal.Str) {
		t.Errorf("randomUUID = %q does not match UUIDv4 format", uuidVal.Str)
	}

	// crypto.getRandomValues fills integer typed array using host RandomProvider.
	vm.RandomProvider = func(buf []byte) error {
		for i := range buf {
			buf[i] = byte(i + 10)
		}
		return nil
	}
	u8ID := vm.Alloc(&Obj{
		Proto: vm.Std.TypedArrayProto,
		Kind:  KindBytes,
		Bytes: &BytesData{Store: make([]byte, 4), Offset: 0, Length: 4, Elem: ElemU8},
	})
	ret, err := vm.CallMethod(cryptoObj, "getRandomValues", ObjVal(u8ID))
	if err != nil || ret.Obj != u8ID {
		t.Fatalf("getRandomValues failed: (%v, %v)", ret, err)
	}
	for i, b := range vm.Obj(u8ID).Bytes.Store {
		if b != byte(i+10) {
			t.Errorf("byte[%d] = %d, want %d", i, b, i+10)
		}
	}

	// Reject float typed array and non-typed-array.
	f32ID := vm.Alloc(&Obj{
		Proto: vm.Std.TypedArrayProto,
		Kind:  KindBytes,
		Bytes: &BytesData{Store: make([]byte, 8), Offset: 0, Length: 8, Elem: ElemF32},
	})
	_, err = vm.CallMethod(cryptoObj, "getRandomValues", ObjVal(f32ID))
	assertJSError(t, err, "TypeError", "an integer typed array")
	_, err = vm.CallMethod(cryptoObj, "getRandomValues", ObjVal(vm.NewObject()))
	assertJSError(t, err, "TypeError", "a Uint8Array")

	// structuredClone: cyclic object, Date, RegExp, DataView + ArrayBuffer, Map, Set, Error.
	root := vm.NewObject()
	vm.Define(root, vm.Intern("self"), ObjVal(root))
	vm.Define(root, vm.Intern("n"), NumVal(math.Pi))

	dateID := vm.Alloc(&Obj{Proto: vm.Std.DateProto, Kind: KindDate, Date: 1700000000000})
	reID := vm.Alloc(&Obj{Proto: vm.Std.RegExpProto, Kind: KindRegExp, RegExp: &RegExpData{Source: "abc", Flags: "gi", LastIndex: 3}})
	abID := vm.Alloc(&Obj{Proto: vm.Std.TypedArrayProto, Kind: KindBytes, Bytes: &BytesData{Store: []byte{1, 2, 3, 4}, Offset: 0, Length: 4, Elem: ElemArrayBuffer}})
	dvID := vm.Alloc(&Obj{Proto: vm.Std.DataViewProto, Kind: KindBytes, Bytes: &BytesData{Store: vm.Obj(abID).Bytes.Store, Offset: 1, Length: 2, Elem: ElemDataView, Buffer: abID}})
	mapID := vm.Alloc(&Obj{Proto: vm.Std.MapProto, Kind: KindMap, Map: &MapData{}})
	vm.Obj(mapID).Map.Set(StrVal("k"), ObjVal(root))

	errID := vm.Alloc(&Obj{Proto: vm.Std.TypeErrorProto, Kind: KindError})
	vm.DefineHidden(errID, vm.Intern("name"), StrVal("TypeError"))
	vm.DefineHidden(errID, vm.Intern("message"), StrVal("boom"))
	vm.DefineHidden(errID, vm.Intern("cause"), StrVal("root-cause"))

	vm.Define(root, vm.Intern("date"), ObjVal(dateID))
	vm.Define(root, vm.Intern("re"), ObjVal(reID))
	vm.Define(root, vm.Intern("dv"), ObjVal(dvID))
	vm.Define(root, vm.Intern("m"), ObjVal(mapID))
	vm.Define(root, vm.Intern("err"), ObjVal(errID))

	cloned, err := vm.Call(cloneFn, Undef(), ObjVal(root))
	if err != nil {
		t.Fatalf("structuredClone failed: %v", err)
	}
	if cloned.Obj == root {
		t.Fatal("cloned root should be a distinct object")
	}
	if self := vm.GetObj(cloned.Obj, vm.Intern("self")); self.Obj != cloned.Obj {
		t.Error("cyclic self reference not preserved")
	}
	clonedRE := vm.GetObj(cloned.Obj, vm.Intern("re")).Obj
	if vm.Obj(clonedRE).RegExp.Source != "abc" || vm.Obj(clonedRE).RegExp.LastIndex != 0 {
		t.Errorf("cloned RegExp = %+v", vm.Obj(clonedRE).RegExp)
	}
	clonedDV := vm.GetObj(cloned.Obj, vm.Intern("dv")).Obj
	if vm.Obj(clonedDV).Bytes.Buffer == abID || len(vm.Obj(clonedDV).Bytes.Slice()) != 2 {
		t.Errorf("cloned DataView not isolated properly")
	}
	clonedErr := vm.GetObj(cloned.Obj, vm.Intern("err")).Obj
	if vm.Obj(clonedErr).Proto != vm.Std.TypeErrorProto || vm.GetObj(clonedErr, vm.Intern("cause")).Str != "root-cause" {
		t.Errorf("cloned Error metadata mismatch")
	}

	// Reject Symbol and missing argument.
	_, err = vm.Call(cloneFn, Undef(), SymVal("s"))
	assertJSError(t, err, "TypeError", "DataCloneError")
	_, err = vm.Call(cloneFn, Undef())
	assertJSError(t, err, "TypeError", "requires 1 argument")

	// Stack depth limit triggers RangeError.
	vm.MaxCloneDepth = 2
	deep := vm.NewObject()
	mid := vm.NewObject()
	leaf := vm.NewObject()
	vm.Define(deep, vm.Intern("a"), ObjVal(mid))
	vm.Define(mid, vm.Intern("b"), ObjVal(leaf))
	_, err = vm.Call(cloneFn, Undef(), ObjVal(deep))
	assertJSError(t, err, "RangeError", "Maximum call stack size exceeded")
}

func TestIteratorsAndEdgeCases(t *testing.T) {
	vm := setupTestVM()
	paramsCtor := vm.GetGlobal("URLSearchParams")
	headersCtor := vm.GetGlobal("Headers")

	// Live iterator next() over URLSearchParams keys, values, and entries.
	sp := NewParams(vm, []Pair{{Name: "k1", Value: "v1"}, {Name: "k2", Value: "v2"}})
	it, err := vm.CallMethod(sp, "entries")
	if err != nil {
		t.Fatalf("entries() failed: %v", err)
	}
	var got []string
	for {
		step, err := vm.CallMethod(it, "next")
		if err != nil {
			t.Fatalf("next() failed: %v", err)
		}
		done, _ := vm.GetProp(step.Obj, vm.Intern("done"))
		if done.IsTruthy() {
			break
		}
		val, _ := vm.GetProp(step.Obj, vm.Intern("value"))
		items := vm.Obj(val.Obj).Items
		got = append(got, items[0].Str+"="+items[1].Str)
	}
	if strings.Join(got, ",") != "k1=v1,k2=v2" {
		t.Errorf("entries iterator yielded %v", got)
	}

	// Copy URLSearchParams from another URLSearchParams and from primitives.
	spCopy, err := vm.Construct(paramsCtor, sp)
	if err != nil || ParamsText(vm, spCopy.Obj) != "k1=v1&k2=v2" {
		t.Fatalf("URLSearchParams copy = (%q, %v)", ParamsText(vm, spCopy.Obj), err)
	}
	spNum, err := vm.Construct(paramsCtor, NumVal(123))
	if err != nil || ParamsText(vm, spNum.Obj) != "123=" {
		t.Fatalf("URLSearchParams(123) = (%q, %v)", ParamsText(vm, spNum.Obj), err)
	}

	// Headers constructed from another Headers and iterated via forEach and keys/values.
	h1 := NewHeaders(vm, []Pair{{Name: "x-b", Value: "2"}, {Name: "x-a", Value: "1"}})
	h2, err := vm.Construct(headersCtor, h1)
	if err != nil {
		t.Fatalf("new Headers(h1) failed: %v", err)
	}
	var hSeen []string
	cb := vm.NativeFn("hcb", func(_ *VM, _ Value, args []Value, _ ObjID) (Value, error) {
		hSeen = append(hSeen, args[1].Str+":"+args[0].Str)
		return Undef(), nil
	}, Undef())
	if _, err := vm.CallMethod(h2, "forEach", cb); err != nil {
		t.Fatalf("Headers.forEach failed: %v", err)
	}
	if strings.Join(hSeen, ",") != "x-a:1,x-b:2" {
		t.Errorf("Headers.forEach visited %v", hSeen)
	}

	// Non-special URL has opaque "null" origin and preserves path.
	mailto, err := ParseURL("mailto:user@example.com", "")
	if err != nil {
		t.Fatalf("ParseURL(mailto) failed: %v", err)
	}
	if mailto.Origin() != "null" || mailto.Protocol() != "mailto:" {
		t.Errorf("mailto origin=%q protocol=%q", mailto.Origin(), mailto.Protocol())
	}

	// structuredClone preserves Set entries and sparse Array length.
	cloneFn := vm.GetGlobal("structuredClone")
	setID := vm.Alloc(&Obj{Proto: vm.Std.SetProto, Kind: KindSet, Map: &MapData{}})
	vm.Obj(setID).Map.Set(StrVal("one"), StrVal("one"))
	vm.Obj(setID).Map.Set(NumVal(2), NumVal(2))
	clonedSet, err := vm.Call(cloneFn, Undef(), ObjVal(setID))
	if err != nil || len(vm.Obj(clonedSet.Obj).Map.Entries) != 2 {
		t.Fatalf("cloned Set failed: (%v, %v)", clonedSet, err)
	}

	sparseID := vm.Alloc(&Obj{
		Proto:     vm.Std.ArrayProto,
		Kind:      KindArray,
		Items:     []Value{StrVal("a"), Uninit(), StrVal("c")},
		Sparse:    true,
		SparseLen: 10,
	})
	clonedArr, err := vm.Call(cloneFn, Undef(), ObjVal(sparseID))
	if err != nil {
		t.Fatalf("cloned sparse array failed: %v", err)
	}
	ao := vm.Obj(clonedArr.Obj)
	if !ao.Sparse || ao.SparseLen != 10 || ao.Items[0].Str != "a" || ao.Items[1].Kind != ValUninit || ao.Items[2].Str != "c" {
		t.Errorf("cloned sparse array = %+v", ao)
	}
}

func drainIter(t *testing.T, vm *VM, it Value) []string {
	t.Helper()
	var out []string
	for {
		step, err := vm.CallMethod(it, "next")
		if err != nil {
			t.Fatalf("next() failed: %v", err)
		}
		if done, _ := vm.GetProp(step.Obj, vm.Intern("done")); done.IsTruthy() {
			return out
		}
		val, _ := vm.GetProp(step.Obj, vm.Intern("value"))
		out = append(out, val.Str)
	}
}

func TestKeyValueIteratorsAndQueryDecoding(t *testing.T) {
	vm := setupTestVM()

	// Headers keys()/values() iterate sorted, combined entries.
	h := NewHeaders(vm, []Pair{{Name: "x-b", Value: "2"}, {Name: "x-a", Value: "1"}, {Name: "x-a", Value: "3"}})
	for _, tc := range []struct{ method, want string }{
		{"keys", "x-a,x-b"},
		{"values", "1, 3,2"},
	} {
		it, err := vm.CallMethod(h, tc.method)
		if err != nil {
			t.Fatalf("Headers.%s() failed: %v", tc.method, err)
		}
		if got := strings.Join(drainIter(t, vm, it), ","); got != tc.want {
			t.Errorf("Headers.%s() yielded %q, want %q", tc.method, got, tc.want)
		}
	}

	// URLSearchParams decodes '+', valid percent escapes, and keeps malformed escapes.
	sp, err := vm.Construct(vm.GetGlobal("URLSearchParams"), StrVal("?a+b=%20x%C3%A9&%ZZ=1%2&c=%e2%82%ac"))
	if err != nil {
		t.Fatalf("new URLSearchParams failed: %v", err)
	}
	for _, tc := range []struct {
		method string
		want   []string
	}{
		{"keys", []string{"a b", "%ZZ", "c"}},
		{"values", []string{" xé", "1%2", "€"}},
	} {
		it, err := vm.CallMethod(sp, tc.method)
		if err != nil {
			t.Fatalf("URLSearchParams.%s() failed: %v", tc.method, err)
		}
		if got := drainIter(t, vm, it); strings.Join(got, "|") != strings.Join(tc.want, "|") {
			t.Errorf("URLSearchParams.%s() yielded %q, want %q", tc.method, got, tc.want)
		}
	}
	str, err := vm.CallMethod(sp, "toString")
	if want := "a+b=+x%C3%A9&%25ZZ=1%252&c=%E2%82%AC"; err != nil || str.Str != want {
		t.Errorf("toString = (%q, %v), want %q", str.Str, err, want)
	}

	// Direct helper coverage for hex digits and form decoding.
	for _, c := range []byte("09afAF") {
		if _, ok := fromHex(c); !ok {
			t.Errorf("fromHex(%q) should succeed", c)
		}
	}
	if _, ok := fromHex('g'); ok {
		t.Error("fromHex('g') should fail")
	}
	for in, want := range map[string]string{"plain": "plain", "a+b": "a b", "%41%zz%": "A%zz%", "%FF": "\uFFFD"} {
		if got := decodeFormComponent(in); got != want {
			t.Errorf("decodeFormComponent(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestURLIPv6AndHostSetter(t *testing.T) {
	vm := setupTestVM()
	for _, tc := range []struct{ in, href, host, hostname string }{
		{"http://[2001:db8:0:0:1:0:0:1]:8080/", "http://[2001:db8::1:0:0:1]:8080/", "[2001:db8::1:0:0:1]:8080", "[2001:db8::1:0:0:1]"},
		{"http://[::1]/", "http://[::1]/", "[::1]", "[::1]"},
		{"http://[::ffff:1.2.3.4]/", "http://[::ffff:102:304]/", "[::ffff:102:304]", "[::ffff:102:304]"},
		{"http://[0:0:1:0:0:0:0:0]/", "http://[0:0:1::]/", "[0:0:1::]", "[0:0:1::]"},
	} {
		p, err := ParseURL(tc.in, "")
		if err != nil {
			t.Fatalf("ParseURL(%q) failed: %v", tc.in, err)
		}
		if p.Href() != tc.href || p.Host() != tc.host || p.Hostname() != tc.hostname {
			t.Errorf("ParseURL(%q) = href %q host %q hostname %q", tc.in, p.Href(), p.Host(), p.Hostname())
		}
	}
	for _, bad := range []string{"http://[::1/", "http://[1.2.3.4]/", "http://[zz::1]/"} {
		if _, err := ParseURL(bad, ""); err == nil {
			t.Errorf("ParseURL(%q) should fail", bad)
		}
	}

	// Host setter: updates host+port, elides default port, ignores invalid host, keeps port on invalid port.
	p, err := ParseURL("http://example.com:8080/p", "")
	if err != nil {
		t.Fatalf("ParseURL failed: %v", err)
	}
	u := NewUrl(vm, p)
	for _, tc := range []struct{ set, wantHost string }{
		{"other.com:9090", "other.com:9090"},
		{"[::1]:81", "[::1]:81"},
		{"default.com:80", "default.com"},
		{"bad host:1", "default.com"},
		{"[::1:443", "default.com"},
		{"keep.com:99999", "keep.com"},
		{"next.com:7000/ignored?q", "next.com:7000"},
		{"x.com:abc", "x.com:7000"},
	} {
		if err, handled := UrlSet(vm, u.Obj, vm.Intern("host"), StrVal(tc.set)); !handled || err != nil {
			t.Fatalf("UrlSet(host=%q) = (%v, %v)", tc.set, err, handled)
		}
		if got, _ := UrlGet(vm, u.Obj, vm.Intern("host")); got.Str != tc.wantHost {
			t.Errorf("after host=%q, host = %q, want %q", tc.set, got.Str, tc.wantHost)
		}
	}
	if got := UrlHref(vm, u.Obj); got != "http://x.com:7000/p" {
		t.Errorf("final href = %q", got)
	}
}

func TestIncompatibleReceiversAndRandomUUIDProvider(t *testing.T) {
	// Verify incompatible-receiver TypeErrors and custom crypto.randomUUID providers.
	vm := setupTestVM()
	plain := ObjVal(vm.NewObject())
	for _, tc := range []struct{ ctor, method string }{
		{"URL", "toString"},
		{"URLSearchParams", "get"},
		{"URLSearchParams", "toString"},
		{"URLSearchParams", "keys"},
		{"Headers", "get"},
		{"Headers", "values"},
	} {
		proto := vm.GetObj(vm.GetGlobal(tc.ctor).Obj, vm.Intern("prototype"))
		fn := vm.GetObj(proto.Obj, vm.Intern(tc.method))
		_, err := vm.Call(fn, plain, StrVal("x"))
		assertJSError(t, err, "TypeError", tc.ctor+".prototype."+tc.method+" called on incompatible receiver Object")
	}

	// randomUUID uses the host RandomProvider and applies version/variant bits.
	cryptoObj := vm.GetGlobal("crypto")
	vm.RandomProvider = func(buf []byte) error {
		for i := range buf {
			buf[i] = 0xff
		}
		return nil
	}
	uuid, err := vm.CallMethod(cryptoObj, "randomUUID")
	if want := "ffffffff-ffff-4fff-bfff-ffffffffffff"; err != nil || uuid.Str != want {
		t.Errorf("randomUUID = (%q, %v), want %q", uuid.Str, err, want)
	}
	vm.RandomProvider = func([]byte) error { return errors.New("entropy unavailable") }
	_, err = vm.CallMethod(cryptoObj, "randomUUID")
	assertJSError(t, err, "Error", "entropy unavailable")
}

// ---------------------------------------------------------------------------
// Shared helpers for the table-driven tests below.
// ---------------------------------------------------------------------------

func mustParseURL(t *testing.T, raw string) *ParsedURL {
	// Parse raw URL and fail the test immediately on error.
	t.Helper()
	p, err := ParseURL(raw, "")
	if err != nil {
		t.Fatalf("ParseURL(%q) failed: %v", raw, err)
	}
	return p
}

// makeIterable returns an object whose Symbol.iterator yields items through a native next().
func makeIterable(vm *VM, items []Value) Value {
	return iterableWithNext(vm, func() NativeFunc {
		pos := 0
		return func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
			// Emit the next item or signal completion.
			res := vm.NewObject()
			if pos >= len(items) {
				vm.Define(res, vm.Intern("done"), BoolVal(true))
				return ObjVal(res), nil
			}
			vm.Define(res, vm.Intern("value"), items[pos])
			vm.Define(res, vm.Intern("done"), BoolVal(false))
			pos++
			return ObjVal(res), nil
		}
	})
}

// iterableWithNext returns an object whose Symbol.iterator creates an iterator using newNext().
func iterableWithNext(vm *VM, newNext func() NativeFunc) Value {
	// Attach a Symbol.iterator factory that returns a fresh iterator object.
	obj := vm.NewObject()
	iterFn := vm.NativeFn("[Symbol.iterator]", func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
		it := vm.NewObject()
		vm.DefineHidden(it, vm.Intern("next"), vm.NativeFn("next", newNext(), Undef()))
		return ObjVal(it), nil
	}, Undef())
	vm.DefineHidden(obj, SymIterator, iterFn)
	return ObjVal(obj)
}

// pairRows builds an Array of [name, value] Arrays from alternating names and values.
func pairRows(vm *VM, kv ...string) Value {
	rows := make([]Value, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		rows = append(rows, vm.NewArray([]Value{StrVal(kv[i]), StrVal(kv[i+1])}))
	}
	return vm.NewArray(rows)
}

func newCollection(vm *VM, kind ObjKind, entries ...[2]Value) ObjID {
	proto := vm.Std.MapProto
	if kind == KindSet {
		proto = vm.Std.SetProto
	}
	id := vm.Alloc(&Obj{Proto: proto, Kind: kind, Map: &MapData{}})
	for _, e := range entries {
		vm.Obj(id).Map.Set(e[0], e[1])
	}
	return id
}

func setEntry(v Value) [2]Value { return [2]Value{v, v} }

// ---------------------------------------------------------------------------
// 1. URL parsing, resolution, and setters.
// ---------------------------------------------------------------------------

func TestParseURLComponents(t *testing.T) {
	type parts struct {
		href, origin, username, password, host, hostname, port, pathname, search, hash string
	}
	for _, tc := range []struct {
		name string
		in   string
		want parts
	}{
		{"userinfo percent-encoding uses last @", "http://us er:p@ss@h/",
			parts{"http://us%20er:p%40ss@h/", "http://h", "us%20er", "p%40ss", "h", "h", "", "/", "", ""}},
		{"userinfo set encodes delimiters", "http://a;b=c[d]:x|y^z@h/",
			parts{"http://a%3Bb%3Dc%5Bd%5D:x%7Cy%5Ez@h/", "http://h", "a%3Bb%3Dc%5Bd%5D", "x%7Cy%5Ez", "h", "h", "", "/", "", ""}},
		{"path, special query and fragment encoding", "https://h/a b/{x}?q='\"<#f\x60<",
			parts{"https://h/a%20b/%7Bx%7D?q=%27%22%3C#f%60%3C", "https://h", "", "", "h", "h", "", "/a%20b/%7Bx%7D", "?q=%27%22%3C", "#f%60%3C"}},
		{"existing escapes are preserved", "http://h/%41%zz?%20#%3C",
			parts{"http://h/%41%zz?%20#%3C", "http://h", "", "", "h", "h", "", "/%41%zz", "?%20", "#%3C"}},
		{"non-ASCII path is UTF-8 encoded", "http://h/\u00e9",
			parts{"http://h/%C3%A9", "http://h", "", "", "h", "h", "", "/%C3%A9", "", ""}},
		{"non-special query keeps apostrophe", "foo://h/p?q='",
			parts{"foo://h/p?q='", "null", "", "", "h", "h", "", "/p", "?q='", ""}},
		{"http default port stripped", "http://h:80/",
			parts{"http://h/", "http://h", "", "", "h", "h", "", "/", "", ""}},
		{"wss default port stripped", "wss://h:443",
			parts{"wss://h/", "wss://h", "", "", "h", "h", "", "/", "", ""}},
		{"ftp default port stripped", "ftp://h:21/x",
			parts{"ftp://h/x", "ftp://h", "", "", "h", "h", "", "/x", "", ""}},
		{"leading zeros normalize then strip default", "https://h:00443/",
			parts{"https://h/", "https://h", "", "", "h", "h", "", "/", "", ""}},
		{"other scheme's default port kept", "http://h:443/",
			parts{"http://h:443/", "http://h:443", "", "", "h:443", "h", "443", "/", "", ""}},
		{"non-special scheme keeps port 80", "foo://h:80/",
			parts{"foo://h:80/", "null", "", "", "h:80", "h", "80", "/", "", ""}},
		{"port 0 is valid", "http://h:0/",
			parts{"http://h:0/", "http://h:0", "", "", "h:0", "h", "0", "/", "", ""}},
		{"empty port is ignored", "http://h:/",
			parts{"http://h/", "http://h", "", "", "h", "h", "", "/", "", ""}},
		{"special host lowercased and percent-decoded", "HTTP://EX%41mple.COM/",
			parts{"http://example.com/", "http://example.com", "", "", "example.com", "example.com", "", "/", "", ""}},
		{"non-special opaque host keeps case", "foo://Host/p",
			parts{"foo://Host/p", "null", "", "", "Host", "Host", "", "/p", "", ""}},
		{"backslashes and extra slashes in special scheme", "http:\\\\\\h\\a",
			parts{"http://h/a", "http://h", "", "", "h", "h", "", "/a", "", ""}},
		{"dot segments incl. encoded forms", "http://h/a/./b/../%2e%2E/c/.",
			parts{"http://h/c/", "http://h", "", "", "h", "h", "", "/c/", "", ""}},
		{"dot-dot above root clamps", "http://h/../../x/..",
			parts{"http://h/", "http://h", "", "", "h", "h", "", "/", "", ""}},
		{"opaque mailto path", "mailto:A B@x.com?s=1#h",
			parts{"mailto:A B@x.com?s=1#h", "null", "", "", "", "", "", "A B@x.com", "?s=1", "#h"}},
		{"opaque path encodes controls", "javascript:a\x7fb",
			parts{"javascript:a%7Fb", "null", "", "", "", "", "", "a%7Fb", "", ""}},
		{"non-special path-only URL", "foo:/a/../b",
			parts{"foo:/b", "null", "", "", "", "", "", "/b", "", ""}},
		{"non-special empty authority", "foo://",
			parts{"foo://", "null", "", "", "", "", "", "", "", ""}},
		{"empty host with double-slash path", "foo:////x",
			parts{"foo:////x", "null", "", "", "", "", "", "//x", "", ""}},
		{"hostless path starting with // is guarded", "foo:/.//x",
			parts{"foo:/.//x", "null", "", "", "", "", "", "//x", "", ""}},
		{"empty query and fragment are kept in href only", "http://h/?#",
			parts{"http://h/?#", "http://h", "", "", "h", "h", "", "/", "", ""}},
		{"surrounding controls trimmed, tabs/newlines removed", " \x01http://h/a\tb\nc\r ",
			parts{"http://h/abc", "http://h", "", "", "h", "h", "", "/abc", "", ""}},
		{"scheme with digits, plus, dash and dot", "A1+-.b:x",
			parts{"a1+-.b:x", "null", "", "", "", "", "", "x", "", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := mustParseURL(t, tc.in)
			got := parts{p.Href(), p.Origin(), p.Username(), p.Password(), p.Host(), p.Hostname(), p.Port(), p.Pathname(), p.Search(), p.Hash()}
			if got != tc.want {
				t.Errorf("ParseURL(%q)\n got %+v\nwant %+v", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseURLIPv6Serialization(t *testing.T) {
	for _, tc := range []struct{ in, host string }{
		{"http://[1:0:0:2:0:0:0:3]/", "[1:0:0:2::3]"},      // longest zero run wins
		{"http://[1:0:0:2:0:0:3:4]/", "[1::2:0:0:3:4]"},    // first of equal runs wins
		{"http://[1:2:3:4:5:6:7:0]/", "[1:2:3:4:5:6:7:0]"}, // a single zero piece is not compressed
		{"http://[0:0:0:0:0:0:0:0]/", "[::]"},
		{"http://[ABCD:EF::1]/", "[abcd:ef::1]"},
		{"http://[0001:0db8::0001]:81/", "[1:db8::1]:81"},
		{"foo://[::1]/", "[::1]"},
	} {
		if got := mustParseURL(t, tc.in).Host(); got != tc.host {
			t.Errorf("ParseURL(%q).Host() = %q, want %q", tc.in, got, tc.host)
		}
	}
}

func TestParseURLInvalid(t *testing.T) {
	for _, tc := range []struct {
		in      string
		wantErr error
	}{
		{"", errInvalidScheme},
		{"no-scheme", errInvalidScheme},
		{"1http://h/", errInvalidScheme},
		{"ht tp://h/", errInvalidScheme},
		{":foo", errInvalidScheme},
		{"http://", errInvalidHost},
		{"http:///", errInvalidHost},
		{"http://a b/", errInvalidHost},
		{"http://h%25/", errInvalidHost}, // decodes to forbidden '%'
		{"http://%ff/", errInvalidHost},  // decodes to invalid UTF-8
		{"http://h%00/", errInvalidHost}, // decodes to NUL
		{"http://h^/", errInvalidHost},
		{"foo://a b/", errInvalidHost},
		{"foo://a<b/", errInvalidHost},
		{"foo://u@/", errInvalidHost}, // credentials without a host
		{"foo://:5/", errInvalidHost}, // port without a host
		{"http://[::1/", errInvalidHost},
		{"http://[1.2.3.4]/", errInvalidHost},
		{"http://h:65536/", errInvalidPort},
		{"http://h:8a/", errInvalidPort}, // the parser requires digits only
		{"http://h:-1/", errInvalidPort},
		{"http://h:99999999999999999999/", errInvalidPort},
	} {
		if _, err := ParseURL(tc.in, ""); !errors.Is(err, tc.wantErr) {
			t.Errorf("ParseURL(%q) error = %v, want %v", tc.in, err, tc.wantErr)
		}
	}
}

func TestParseURLResolve(t *testing.T) {
	const base = "http://u:p@h:81/a/b?q#f"
	for _, tc := range []struct {
		base, in, want string
		wantErr        error
	}{
		{base, "", "http://u:p@h:81/a/b?q", nil},
		{base, "?x", "http://u:p@h:81/a/b?x", nil},
		{base, "#g", "http://u:p@h:81/a/b?q#g", nil},
		{base, "c", "http://u:p@h:81/a/c", nil},
		{base, "c d?e f#g h", "http://u:p@h:81/a/c%20d?e%20f#g%20h", nil},
		{base, "/c", "http://u:p@h:81/c", nil},
		{base, "../../../x", "http://u:p@h:81/x", nil},
		{base, "./", "http://u:p@h:81/a/", nil},
		{base, "\\c\\d", "http://u:p@h:81/c/d", nil},
		{base, "//other/x", "http://other/x", nil},
		{base, "\\\\other\\x", "http://other/x", nil},
		{base, "///other", "http://other/", nil},
		{base, "http:c", "http://u:p@h:81/a/c", nil}, // same special scheme stays relative
		{base, "HTTP:/c", "http://u:p@h:81/c", nil},
		{base, "http://x/", "http://x/", nil},
		{base, "http:\\\\x", "http://x/", nil},
		{base, "https:c", "https://c/", nil}, // a different scheme parses as absolute
		{base, "foo:bar", "foo:bar", nil},
		{base, "//", "", errInvalidHost},
		{base, "//h:x", "", errInvalidPort},
		{"foo://h/a/b", "c", "foo://h/a/c", nil},
		{"foo://h/a/b", "\\c", "foo://h/a/\\c", nil}, // backslash is not a separator
		{"foo://h/a/b", "//o/p", "foo://o/p", nil},
		{"foo://h/a/b", "foo:c", "foo:c", nil}, // a non-special scheme never stays relative
		{"foo://h", "x", "foo://h/x", nil},     // an empty base path resolves from the root
		{"mailto:x@y", "#frag", "mailto:x@y#frag", nil},
		{"mailto:x@y#old", "#a b", "mailto:x@y#a%20b", nil},
		{"mailto:x@y", "rel", "", errOpaqueBase},
		{"mailto:x@y", "?q", "", errOpaqueBase},
		{"not a base", "x", "", errInvalidScheme},
	} {
		got, err := ParseURL(tc.in, tc.base)
		if tc.wantErr != nil {
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ParseURL(%q, %q) error = %v, want %v", tc.in, tc.base, err, tc.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseURL(%q, %q) failed: %v", tc.in, tc.base, err)
			continue
		}
		if got.Href() != tc.want {
			t.Errorf("ParseURL(%q, %q) = %q, want %q", tc.in, tc.base, got.Href(), tc.want)
		}
	}
}

func TestURLSetterTable(t *testing.T) {
	vm := setupTestVM()
	for _, tc := range []struct {
		start, field, value, wantHref string
	}{
		// protocol: switches between special and non-special schemes are ignored.
		{"http://h:443/", "protocol", "https", "https://h/"},
		{"https://h:80/", "protocol", "http:", "http://h/"},
		{"http://h/", "protocol", "WS:ignored", "ws://h/"},
		{"http://h/", "protocol", "ht\ttps", "https://h/"},
		{"http://h/", "protocol", "foo", "http://h/"},
		{"foo://h/", "protocol", "http", "foo://h/"},
		{"foo://h/", "protocol", "bar:junk", "bar://h/"},
		{"http://h/", "protocol", "1abc", "http://h/"},
		{"http://h/", "protocol", "a b", "http://h/"},
		{"http://h/", "protocol", "", "http://h/"},
		// username / password percent-encode the userinfo set and require a host.
		{"http://h/", "username", "a b:@/", "http://a%20b%3A%40%2F@h/"},
		{"http://h/", "password", "p w", "http://:p%20w@h/"},
		{"http://u:p@h/", "username", "", "http://:p@h/"},
		{"http://u:p@h/", "password", "", "http://u@h/"},
		{"mailto:x", "username", "u", "mailto:x"},
		{"file:///x", "username", "u", "file:///x"},
		{"foo:///x", "password", "p", "foo:///x"},
		// hostname keeps the port, cuts at delimiters, and rejects invalid hosts.
		{"http://h:81/p", "hostname", "NEW.com:99/x", "http://new.com:81/p"},
		{"http://h/", "hostname", "a\\b", "http://a/"},
		{"http://h/", "hostname", "[::1]", "http://[::1]/"},
		{"http://h/", "hostname", "", "http://h/"},
		{"http://h/", "hostname", "a b", "http://h/"},
		{"foo://h/", "hostname", "a\\b", "foo://h/"},
		{"foo://h/p", "hostname", "", "foo:///p"},
		{"foo://u@h/p", "hostname", "", "foo://u@h/p"},
		{"mailto:x", "hostname", "h", "mailto:x"},
		// host: leading-digit port parsing, default stripping, and empty-host rules.
		{"http://h/", "host", "x:12ab", "http://x:12/"},
		{"http://h:81/", "host", "x:", "http://x:81/"},
		{"https://h/", "host", "x:443", "https://x/"},
		{"foo://h:5/", "host", "", "foo://h:5/"},
		{"foo://h/", "host", "", "foo:///"},
		{"mailto:x", "host", "h", "mailto:x"},
		// port: leading digits, default stripping, invalid or oversized values ignored.
		{"http://h/", "port", "8080", "http://h:8080/"},
		{"http://h/", "port", "8080abc", "http://h:8080/"},
		{"http://h/", "port", "\t81", "http://h:81/"},
		{"http://h:81/", "port", "abc", "http://h:81/"},
		{"http://h:81/", "port", "", "http://h/"},
		{"http://h:81/", "port", "80", "http://h/"},
		{"http://h:81/", "port", "65536", "http://h:81/"},
		{"file:///x", "port", "1", "file:///x"},
		{"foo:///x", "port", "1", "foo:///x"},
		// pathname.
		{"http://h/a", "pathname", "b c", "http://h/b%20c"},
		{"http://h/a", "pathname", "\\x\\y", "http://h/x/y"},
		{"http://h/a", "pathname", "/x/../y/.", "http://h/y/"},
		{"foo://h/a", "pathname", "b", "foo://h/b"},
		{"foo://h/a", "pathname", "/\\b", "foo://h/\\b"},
		{"mailto:x", "pathname", "y", "mailto:x"},
		// search: empty removes, a lone "?" keeps an empty query, encoding depends on scheme.
		{"http://h/p?a", "search", "", "http://h/p"},
		{"http://h/p?a", "search", "?", "http://h/p?"},
		{"http://h/p", "search", "a b'#", "http://h/p?a%20b%27%23"},
		{"foo://h/p", "search", "?'", "foo://h/p?'"},
		// hash: empty removes, a lone "#" keeps an empty fragment.
		{"http://h/p#a", "hash", "", "http://h/p"},
		{"http://h/p", "hash", "#", "http://h/p#"},
		{"http://h/p", "hash", "a b\x60", "http://h/p#a%20b%60"},
		{"mailto:x", "hash", "f", "mailto:x#f"},
		// href replaces the whole URL.
		{"http://h/", "href", "foo:bar", "foo:bar"},
	} {
		u := NewUrl(vm, mustParseURL(t, tc.start))
		if err, handled := UrlSet(vm, u.Obj, vm.Intern(tc.field), StrVal(tc.value)); !handled || err != nil {
			t.Errorf("%s: set %s=%q = (%v, %v)", tc.start, tc.field, tc.value, err, handled)
			continue
		}
		if got := UrlHref(vm, u.Obj); got != tc.wantHref {
			t.Errorf("%s: set %s=%q -> href %q, want %q", tc.start, tc.field, tc.value, got, tc.wantHref)
		}
	}
}

func TestURLSetterSearchParamsSyncAndErrors(t *testing.T) {
	vm := setupTestVM()
	u := NewUrl(vm, mustParseURL(t, "http://h/?a=1"))
	sp, _ := UrlGet(vm, u.Obj, vm.Intern("searchParams"))

	// Setting href and search re-derives the linked URLSearchParams list.
	for _, tc := range []struct{ field, value, want string }{
		{"href", "http://x/?b=2&c=3", "b=2&c=3"},
		{"search", "?d=4", "d=4"},
		{"search", "", ""},
		{"hash", "x", ""},
	} {
		if err, _ := UrlSet(vm, u.Obj, vm.Intern(tc.field), StrVal(tc.value)); err != nil {
			t.Fatalf("set %s failed: %v", tc.field, err)
		}
		if got := ParamsText(vm, sp.Obj); got != tc.want {
			t.Errorf("after %s=%q, params = %q, want %q", tc.field, tc.value, got, tc.want)
		}
	}

	// Symbol values cannot be converted to strings.
	err, handled := UrlSet(vm, u.Obj, vm.Intern("hash"), SymVal("s"))
	if !handled {
		t.Fatal("hash setter with Symbol not handled")
	}
	assertJSError(t, err, "TypeError", "Symbol")

	// Lone surrogates in setter input become U+FFFD before encoding.
	if err, _ := UrlSet(vm, u.Obj, vm.Intern("hash"), StrVal("\xed\xa0\x80")); err != nil {
		t.Fatalf("hash setter failed: %v", err)
	}
	if got, _ := UrlGet(vm, u.Obj, vm.Intern("hash")); got.Str != "#%EF%BF%BD" {
		t.Errorf("hash with lone surrogate = %q, want #%%EF%%BF%%BD", got.Str)
	}

	// The constructor accepts URL objects as input and base, and rejects Symbols.
	ctor := vm.GetGlobal("URL")
	base := NewUrl(vm, mustParseURL(t, "https://b.example/dir/"))
	rel, err := vm.Construct(ctor, StrVal("f"), base)
	if err != nil || UrlHref(vm, rel.Obj) != "https://b.example/dir/f" {
		t.Errorf("new URL(f, URL) = (%v, %v)", rel, err)
	}
	cp, err := vm.Construct(ctor, base)
	if err != nil || UrlHref(vm, cp.Obj) != "https://b.example/dir/" {
		t.Errorf("new URL(URL) = (%v, %v)", cp, err)
	}
	for _, args := range [][]Value{{SymVal("s")}, {StrVal("x"), SymVal("s")}} {
		_, err := vm.Construct(ctor, args...)
		assertJSError(t, err, "TypeError", "Symbol")
		_, err = vm.CallMethod(ctor, "canParse", args...)
		assertJSError(t, err, "TypeError", "Symbol")
		_, err = vm.CallMethod(ctor, "parse", args...)
		assertJSError(t, err, "TypeError", "Symbol")
	}
}

func TestPortAndHostSplitHelpers(t *testing.T) {
	for _, tc := range []struct {
		in               string
		strict, lead     int
		strictOK, leadOK bool
	}{
		{"", 0, 0, false, false},
		{"0", 0, 0, true, true},
		{"65535", 65535, 65535, true, true},
		{"65536", 0, 0, false, false},
		{"0000080", 80, 80, true, true},
		{"12ab", 0, 12, false, true},
		{"ab12", 0, 0, false, false},
		{"99999999999999999999", 0, 0, false, false},
	} {
		if n, ok := parsePort(tc.in); n != tc.strict || ok != tc.strictOK {
			t.Errorf("parsePort(%q) = (%d, %v), want (%d, %v)", tc.in, n, ok, tc.strict, tc.strictOK)
		}
		if n, ok := leadingPort(tc.in); n != tc.lead || ok != tc.leadOK {
			t.Errorf("leadingPort(%q) = (%d, %v), want (%d, %v)", tc.in, n, ok, tc.lead, tc.leadOK)
		}
	}
	for _, tc := range []struct{ in, host, port string }{
		{"h", "h", ""},
		{"h:1", "h", "1"},
		{"h:1:2", "h", "1:2"},
		{"[::1]:8", "[::1]", "8"},
		{"[::1]", "[::1]", ""},
		{"[::1", "[", ":1"},
	} {
		if h, p := splitHostPort(tc.in); h != tc.host || p != tc.port {
			t.Errorf("splitHostPort(%q) = (%q, %q), want (%q, %q)", tc.in, h, p, tc.host, tc.port)
		}
	}
}

// ---------------------------------------------------------------------------
// 2. URLSearchParams and Headers argument validation.
// ---------------------------------------------------------------------------

func TestRequiresArgsAndReceivers(t *testing.T) {
	vm := setupTestVM()
	sp := NewParams(vm, nil)
	h := NewHeaders(vm, nil)
	for _, tc := range []struct {
		target Value
		ctor   string
		method string
		count  int
		want   string
	}{
		{sp, "URLSearchParams", "append", 2, "URLSearchParams.append requires 2 arguments."},
		{sp, "URLSearchParams", "set", 2, "URLSearchParams.set requires 2 arguments."},
		{sp, "URLSearchParams", "delete", 1, "URLSearchParams.delete requires 1 argument."},
		{sp, "URLSearchParams", "get", 1, "URLSearchParams.get requires 1 argument."},
		{sp, "URLSearchParams", "getAll", 1, "URLSearchParams.getAll requires 1 argument."},
		{sp, "URLSearchParams", "has", 1, "URLSearchParams.has requires 1 argument."},
		{sp, "URLSearchParams", "forEach", 1, "URLSearchParams.forEach requires 1 argument."},
		{h, "Headers", "append", 2, "Headers.append requires 2 arguments."},
		{h, "Headers", "set", 2, "Headers.set requires 2 arguments."},
		{h, "Headers", "delete", 1, "Headers.delete requires 1 argument."},
		{h, "Headers", "get", 1, "Headers.get requires 1 argument."},
		{h, "Headers", "has", 1, "Headers.has requires 1 argument."},
		{h, "Headers", "forEach", 1, "Headers.forEach requires 1 argument."},
	} {
		// One argument short of the requirement fails; the count check precedes the receiver check.
		args := make([]Value, tc.count-1)
		for i := range args {
			args[i] = StrVal("x")
		}
		_, err := vm.CallMethod(tc.target, tc.method, args...)
		assertJSError(t, err, "TypeError", tc.want)
		fn := vm.GetObj(tc.target.Obj, vm.Intern(tc.method))
		_, err = vm.Call(fn, NumVal(1), args...)
		assertJSError(t, err, "TypeError", tc.want)
	}
	if err := requiresArgs(vm, []Value{Undef(), Undef(), Undef()}, "X", "y", 2); err != nil {
		t.Errorf("requiresArgs with extra args = %v, want nil", err)
	}
	assertJSError(t, requiresArgs(vm, nil, "X", "y", 3), "TypeError", "X.y requires 3 arguments.")

	// Every method rejects incompatible receivers once enough arguments are supplied.
	for _, tc := range []struct{ ctor, method string }{
		{"URLSearchParams", "append"}, {"URLSearchParams", "delete"}, {"URLSearchParams", "getAll"},
		{"URLSearchParams", "has"}, {"URLSearchParams", "set"}, {"URLSearchParams", "forEach"},
		{"URLSearchParams", "sort"}, {"URLSearchParams", "values"}, {"URLSearchParams", "entries"},
		{"Headers", "append"}, {"Headers", "delete"}, {"Headers", "has"}, {"Headers", "set"},
		{"Headers", "forEach"}, {"Headers", "getSetCookie"}, {"Headers", "keys"}, {"Headers", "entries"},
	} {
		proto := vm.GetObj(vm.GetGlobal(tc.ctor).Obj, vm.Intern("prototype"))
		fn := vm.GetObj(proto.Obj, vm.Intern(tc.method))
		_, err := vm.Call(fn, NumVal(1), StrVal("a"), StrVal("b"))
		assertJSError(t, err, "TypeError", tc.ctor+".prototype."+tc.method+" called on incompatible receiver 1.")
	}

	// Iterator next() rejects foreign receivers.
	it, _ := vm.CallMethod(sp, "keys")
	next := vm.GetObj(it.Obj, vm.Intern("next"))
	for _, recv := range []Value{Undef(), ObjVal(vm.NewObject())} {
		_, err := vm.Call(next, recv)
		assertJSError(t, err, "TypeError", "Iterator.prototype.next called on incompatible receiver.")
	}

	// Constructors require new.
	for _, name := range []string{"URLSearchParams", "Headers"} {
		_, err := vm.Call(vm.GetGlobal(name), Undef())
		assertJSError(t, err, "TypeError", "Constructor "+name+" requires 'new'.")
	}
}

func TestForEachCallbacks(t *testing.T) {
	vm := setupTestVM()
	sp := NewParams(vm, []Pair{{Name: "a", Value: "1"}})
	h := NewHeaders(vm, []Pair{{Name: "a", Value: "1"}})
	boom := vm.NativeFn("boom", func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
		return Undef(), vm.RangeError("boom")
	}, Undef())
	for _, tc := range []struct {
		target Value
		label  string
	}{
		{sp, "URLSearchParams.forEach"},
		{h, "Headers.forEach"},
	} {
		// Non-callable callbacks are rejected.
		for _, bad := range []Value{StrVal("nope"), ObjVal(vm.NewObject()), Undef()} {
			_, err := vm.CallMethod(tc.target, "forEach", bad)
			assertJSError(t, err, "TypeError", tc.label+" callback must be a function.")
		}
		// Errors thrown by the callback propagate.
		_, err := vm.CallMethod(tc.target, "forEach", boom)
		assertJSError(t, err, "RangeError", "boom")

		// The callback receives (value, name, container) with the supplied thisArg.
		thisArg := ObjVal(vm.NewObject())
		calls := 0
		cb := vm.NativeFn("cb", func(_ *VM, this Value, args []Value, _ ObjID) (Value, error) {
			calls++
			if this.Obj != thisArg.Obj || len(args) != 3 || args[0].Str != "1" || args[1].Str != "a" || args[2].Obj != tc.target.Obj {
				t.Errorf("%s callback this=%v args=%v", tc.label, this, args)
			}
			return Undef(), nil
		}, Undef())
		if _, err := vm.CallMethod(tc.target, "forEach", cb, thisArg); err != nil || calls != 1 {
			t.Errorf("%s with thisArg = (%v), calls=%d", tc.label, err, calls)
		}
	}
}

func TestParamsSymbolAndUSVArguments(t *testing.T) {
	vm := setupTestVM()
	sp := NewParams(vm, []Pair{{Name: "a", Value: "1"}})
	for _, tc := range []struct {
		method string
		args   []Value
	}{
		{"append", []Value{SymVal("k"), StrVal("v")}},
		{"append", []Value{StrVal("k"), SymVal("v")}},
		{"set", []Value{SymVal("k"), StrVal("v")}},
		{"set", []Value{StrVal("k"), SymVal("v")}},
		{"delete", []Value{SymVal("k")}},
		{"delete", []Value{StrVal("a"), SymVal("v")}},
		{"get", []Value{SymVal("k")}},
		{"getAll", []Value{SymVal("k")}},
		{"has", []Value{SymVal("k")}},
		{"has", []Value{StrVal("a"), SymVal("v")}},
	} {
		_, err := vm.CallMethod(sp, tc.method, tc.args...)
		assertJSError(t, err, "TypeError", "Cannot convert a Symbol value to a string")
	}
	if got := ParamsText(vm, sp.Obj); got != "a=1" {
		t.Errorf("params mutated by failing calls: %q", got)
	}

	// A lone surrogate becomes U+FFFD; a WTF-8 surrogate pair joins into one code point.
	if _, err := vm.CallMethod(sp, "append", StrVal("\xed\xa0\x80"), StrVal("\xed\xa0\xbd\xed\xb8\x80")); err != nil {
		t.Fatalf("append failed: %v", err)
	}
	if v, _ := vm.CallMethod(sp, "get", StrVal("\uFFFD")); v.Str != "\U0001F600" {
		t.Errorf("get(U+FFFD) = %q, want U+1F600", v.Str)
	}
	if got := ParamsText(vm, sp.Obj); got != "a=1&%EF%BF%BD=%F0%9F%98%80" {
		t.Errorf("ParamsText = %q", got)
	}

	// Non-string arguments are stringified.
	_, _ = vm.CallMethod(sp, "set", NumVal(1.5), BoolVal(true))
	if v, _ := vm.CallMethod(sp, "get", StrVal("1.5")); v.Str != "true" {
		t.Errorf("get(1.5) = %v, want true", v)
	}
	if v := vm.GetObj(sp.Obj, vm.Intern("size")); v.Num != 3 {
		t.Errorf("size = %v, want 3", v)
	}

	// Helpers on non-params/headers objects return zero values.
	plain := vm.NewObject()
	if ParamsText(vm, plain) != "" || ParamsSize(vm, plain) != 0 || HeadersInspect(vm, plain) != "" {
		t.Error("helpers on a plain object should return zero values")
	}
	for _, tc := range []struct {
		target ObjID
		pos    int
	}{{plain, 0}, {sp.Obj, -1}, {0, 0}} {
		if _, ok := IterStep(vm, tc.target, tc.pos, IterKeys); ok {
			t.Errorf("IterStep(%d, %d) should be false", tc.target, tc.pos)
		}
	}
}

func TestHeaderNameAndValueValidation(t *testing.T) {
	vm := setupTestVM()
	h := NewHeaders(vm, nil)

	// Every HTTP token character is accepted and the name is lowercased.
	token := "Az09!#$%&'*+-.^_|~\x60"
	if _, err := vm.CallMethod(h, "append", StrVal(token), StrVal("v")); err != nil {
		t.Fatalf("append(token) failed: %v", err)
	}
	if v, _ := vm.CallMethod(h, "get", StrVal(strings.ToLower(token))); v.Str != "v" {
		t.Errorf("get(token) = %v", v)
	}

	for _, name := range []string{"", "a b", "a:b", "a/b", "a\"b", "(a)", "a@b", "a\x7fb", "\u00e9", "a\tb", "a,b"} {
		for _, tc := range []struct {
			method string
			args   []Value
		}{
			{"append", []Value{StrVal(name), StrVal("v")}},
			{"set", []Value{StrVal(name), StrVal("v")}},
			{"get", []Value{StrVal(name)}},
			{"has", []Value{StrVal(name)}},
			{"delete", []Value{StrVal(name)}},
		} {
			_, err := vm.CallMethod(h, tc.method, tc.args...)
			assertJSError(t, err, "TypeError", "Invalid header name: '"+name+"'")
		}
	}

	for _, value := range []string{"a\x00b", "a\rb", "a\nb", "\u0100", "\U0001F600"} {
		for _, method := range []string{"append", "set"} {
			_, err := vm.CallMethod(h, method, StrVal("X-V"), StrVal(value))
			assertJSError(t, err, "TypeError", "Header 'X-V' has invalid value")
		}
	}

	// HTTP whitespace is trimmed; interior whitespace and Latin-1 code points are allowed.
	for _, tc := range []struct{ in, want string }{
		{" \t a b \r\n", "a b"},
		{"\n\nx\ty\n", "x\ty"},
		{"caf\u00e9\u00ff", "caf\u00e9\u00ff"},
		{"", ""},
	} {
		if _, err := vm.CallMethod(h, "set", StrVal("X-W"), StrVal(tc.in)); err != nil {
			t.Fatalf("set(X-W, %q) failed: %v", tc.in, err)
		}
		if v, _ := vm.CallMethod(h, "get", StrVal("x-w")); v.Str != tc.want {
			t.Errorf("set(X-W, %q) -> get = %q, want %q", tc.in, v.Str, tc.want)
		}
	}

	for _, tc := range []struct {
		method string
		args   []Value
	}{
		{"append", []Value{SymVal("n"), StrVal("v")}},
		{"append", []Value{StrVal("n"), SymVal("v")}},
		{"set", []Value{SymVal("n"), StrVal("v")}},
		{"set", []Value{StrVal("n"), SymVal("v")}},
		{"get", []Value{SymVal("n")}},
		{"has", []Value{SymVal("n")}},
		{"delete", []Value{SymVal("n")}},
	} {
		_, err := vm.CallMethod(h, tc.method, tc.args...)
		assertJSError(t, err, "TypeError", "Cannot convert a Symbol value to a string")
	}

	// Missing headers: get returns null, has returns false, getSetCookie returns an empty array.
	if v, _ := vm.CallMethod(h, "get", StrVal("missing")); v.Kind != ValNull {
		t.Errorf("get(missing) = %v, want null", v)
	}
	if v, _ := vm.CallMethod(h, "has", StrVal("missing")); v.Bool {
		t.Error("has(missing) should be false")
	}
	if v, _ := vm.CallMethod(h, "getSetCookie"); len(vm.Obj(v.Obj).Items) != 0 {
		t.Errorf("getSetCookie = %v, want empty", vm.Obj(v.Obj).Items)
	}
}

func TestHeadersConstructorInputs(t *testing.T) {
	vm := setupTestVM()
	ctor := vm.GetGlobal("Headers")

	mapID := newCollection(vm, KindMap, [2]Value{StrVal("X-M"), StrVal("1")}, [2]Value{NumVal(2), NumVal(3)})
	setID := newCollection(vm, KindSet, setEntry(vm.NewArray([]Value{StrVal("X-S"), StrVal("v")})))
	innerSet := newCollection(vm, KindSet, setEntry(StrVal("X-I")), setEntry(StrVal("w")))
	setOfSets := newCollection(vm, KindSet, setEntry(ObjVal(innerSet)))

	// An Array with an own Symbol.iterator uses it instead of the Array fast path.
	overridden := vm.NewArray([]Value{StrVal("ignored")})
	custom := makeIterable(vm, []Value{vm.NewArray([]Value{StrVal("X-C"), StrVal("c")})})
	vm.DefineHidden(overridden.Obj, SymIterator, vm.GetObj(custom.Obj, SymIterator))

	record := vm.NewObject()
	vm.Define(record, vm.Intern("X-R"), NumVal(7))
	vm.DefineHidden(record, vm.Intern("hidden"), StrVal("skip"))

	for _, tc := range []struct {
		name string
		init Value
		want string
	}{
		{"undefined", Undef(), "Headers {}"},
		{"empty array", vm.NewArray(nil), "Headers {}"},
		{"record", ObjVal(record), "Headers {\"x-r\":\"7\"}"},
		{"Map", ObjVal(mapID), "Headers {\"2\":\"3\",\"x-m\":\"1\"}"},
		{"Set of pairs", ObjVal(setID), "Headers {\"x-s\":\"v\"}"},
		{"Set of Sets", ObjVal(setOfSets), "Headers {\"x-i\":\"w\"}"},
		{"custom iterator", makeIterable(vm, []Value{vm.NewArray([]Value{StrVal("X-A"), StrVal(" a ")})}), "Headers {\"x-a\":\"a\"}"},
		{"array with own Symbol.iterator", overridden, "Headers {\"x-c\":\"c\"}"},
		{"nested custom iterables", makeIterable(vm, []Value{makeIterable(vm, []Value{StrVal("X-N"), NumVal(1)})}), "Headers {\"x-n\":\"1\"}"},
		{"pair with hole", vm.NewArray([]Value{vm.NewArray([]Value{StrVal("X-H"), Uninit()})}), "Headers {\"x-h\":\"undefined\"}"},
	} {
		h, err := vm.Construct(ctor, tc.init)
		if err != nil {
			t.Errorf("new Headers(%s) failed: %v", tc.name, err)
			continue
		}
		if got := HeadersInspect(vm, h.Obj); got != tc.want {
			t.Errorf("new Headers(%s) = %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestPairsConstructorErrors(t *testing.T) {
	vm := setupTestVM()
	const (
		headersRecord = "new Headers(...) expects a record of names to values, iterable [name, value] pairs, or Headers."
		headersPairs  = "new Headers(...) expects iterable [name, value] pairs."
		paramsInit    = "new URLSearchParams(...) expects a query string, data object, iterable pairs, or URLSearchParams."
		paramsSync    = "new URLSearchParams(...) expects a query string, data object, or synchronous iterable pairs."
		paramsPairs   = "new URLSearchParams(...) expects iterable [name, value] pairs."
	)
	dateVal := ObjVal(vm.Alloc(&Obj{Proto: vm.Std.DateProto, Kind: KindDate}))
	symRecord := vm.NewObject()
	vm.Define(symRecord, vm.Intern("k"), SymVal("v"))
	notCallableIter := vm.NewObject()
	vm.DefineHidden(notCallableIter, SymIterator, StrVal("not callable"))
	throwingIter := iterableWithNext(vm, func() NativeFunc {
		return func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
			return Undef(), vm.RangeError("next exploded")
		}
	})
	primitiveStep := iterableWithNext(vm, func() NativeFunc {
		return func(_ *VM, _ Value, _ []Value, _ ObjID) (Value, error) { return NumVal(1), nil }
	})
	throwingIterFn := vm.NewObject()
	vm.DefineHidden(throwingIterFn, SymIterator, vm.NativeFn("it", func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
		return Undef(), vm.RangeError("iterator exploded")
	}, Undef()))
	doneGetter := iterableWithNext(vm, func() NativeFunc {
		return func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
			res := vm.NewObject()
			vm.DefineAccessor(res, vm.Intern("done"), func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
				return Undef(), vm.RangeError("done getter")
			}, nil)
			return ObjVal(res), nil
		}
	})
	valueGetter := iterableWithNext(vm, func() NativeFunc {
		return func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
			res := vm.NewObject()
			vm.Define(res, vm.Intern("done"), BoolVal(false))
			vm.DefineAccessor(res, vm.Intern("value"), func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
				return Undef(), vm.RangeError("value getter")
			}, nil)
			return ObjVal(res), nil
		}
	})

	for _, tc := range []struct {
		name       string
		init       Value
		headersErr string // expected TypeError (or RangeError if prefixed with "!") for Headers
		paramsErr  string // expected error for URLSearchParams; "" means success
	}{
		{"number", NumVal(42), headersRecord, ""},
		{"null", Null(), headersRecord, ""},
		{"boolean", BoolVal(true), headersRecord, ""},
		{"string", StrVal("a=b"), headersRecord, ""},
		{"symbol", SymVal("s"), headersRecord, paramsInit},
		{"non-iterable runtime object", dateVal, headersRecord, paramsSync},
		{"URL object", NewUrl(vm, mustParseURL(t, "http://h/?u=1")), headersRecord, paramsSync},
		{"row is a string", vm.NewArray([]Value{StrVal("ab")}), headersPairs, paramsPairs},
		{"row is a number", vm.NewArray([]Value{NumVal(1)}), headersPairs, paramsPairs},
		{"row has one item", vm.NewArray([]Value{vm.NewArray([]Value{StrVal("a")})}), headersPairs, paramsPairs},
		{"row has three items", vm.NewArray([]Value{vm.NewArray([]Value{StrVal("a"), StrVal("b"), StrVal("c")})}), headersPairs, paramsPairs},
		{"symbol name in pair", vm.NewArray([]Value{vm.NewArray([]Value{SymVal("n"), StrVal("v")})}), "Cannot convert a Symbol", "Cannot convert a Symbol"},
		{"symbol value in pair", vm.NewArray([]Value{vm.NewArray([]Value{StrVal("n"), SymVal("v")})}), "Cannot convert a Symbol", "Cannot convert a Symbol"},
		{"symbol value in record", ObjVal(symRecord), "Cannot convert a Symbol", "Cannot convert a Symbol"},
		{"Symbol.iterator not callable", ObjVal(notCallableIter), "Value is not callable.", "Value is not callable."},
		{"iterator step not an object", primitiveStep, "Iterator result is not an object.", "Iterator result is not an object."},
		{"row iterator step not an object", vm.NewArray([]Value{primitiveStep}), "Iterator result is not an object.", "Iterator result is not an object."},
		{"Symbol.iterator throws", ObjVal(throwingIterFn), "!iterator exploded", "!iterator exploded"},
		{"next throws", throwingIter, "!next exploded", "!next exploded"},
		{"done getter throws", doneGetter, "!done getter", "!done getter"},
		{"value getter throws", valueGetter, "!value getter", "!value getter"},
	} {
		for _, target := range []struct {
			ctor string
			want string
		}{{"Headers", tc.headersErr}, {"URLSearchParams", tc.paramsErr}} {
			_, err := vm.Construct(vm.GetGlobal(target.ctor), tc.init)
			switch {
			case target.want == "":
				if err != nil {
					t.Errorf("new %s(%s) failed: %v", target.ctor, tc.name, err)
				}
			case strings.HasPrefix(target.want, "!"):
				assertJSError(t, err, "RangeError", target.want[1:])
			default:
				assertJSError(t, err, "TypeError", target.want)
			}
		}
	}

	// Record names that are invalid header tokens are rejected by Headers but kept by URLSearchParams.
	badRecord := vm.NewObject()
	vm.Define(badRecord, vm.Intern("bad name"), StrVal("v"))
	_, err := vm.Construct(vm.GetGlobal("Headers"), ObjVal(badRecord))
	assertJSError(t, err, "TypeError", "Invalid header name: 'bad name'")
	badValue := vm.NewObject()
	vm.Define(badValue, vm.Intern("x"), StrVal("a\nb"))
	_, err = vm.Construct(vm.GetGlobal("Headers"), ObjVal(badValue))
	assertJSError(t, err, "TypeError", "Header 'x' has invalid value")
	sp, err := vm.Construct(vm.GetGlobal("URLSearchParams"), ObjVal(badRecord))
	if err != nil || ParamsText(vm, sp.Obj) != "bad+name=v" {
		t.Errorf("new URLSearchParams(record) = (%q, %v)", ParamsText(vm, sp.Obj), err)
	}
}

func TestURLSearchParamsConstructorInputs(t *testing.T) {
	vm := setupTestVM()
	ctor := vm.GetGlobal("URLSearchParams")

	mapID := newCollection(vm, KindMap, [2]Value{StrVal("m"), NumVal(1)}, [2]Value{BoolVal(false), Null()})
	setID := newCollection(vm, KindSet, setEntry(vm.NewArray([]Value{StrVal("s"), StrVal("v")})))
	record := vm.NewObject()
	vm.Define(record, vm.Intern("\xed\xa0\x80"), StrVal("lone"))
	headers := NewHeaders(vm, []Pair{{Name: "b", Value: "2"}, {Name: "a", Value: "1"}})

	for _, tc := range []struct {
		name string
		init Value
		want string
	}{
		{"undefined", Undef(), ""},
		{"empty string", StrVal(""), ""},
		{"lone question mark", StrVal("?"), ""},
		{"empty segments skipped", StrVal("&&a=1&&=&b"), "a=1&=&b="},
		{"only first '=' splits", StrVal("a=b=c"), "a=b%3Dc"},
		{"string with lone surrogate", StrVal("k=\xed\xb0\x80"), "k=%EF%BF%BD"},
		{"null", Null(), "null="},
		{"false", BoolVal(false), "false="},
		{"number", NumVal(1.5), "1.5="},
		{"Map", ObjVal(mapID), "m=1&false=null"},
		{"Set of pairs", ObjVal(setID), "s=v"},
		{"custom iterator", makeIterable(vm, []Value{vm.NewArray([]Value{StrVal("c"), StrVal("3")})}), "c=3"},
		{"record with lone surrogate key", ObjVal(record), "%EF%BF%BD=lone"},
		{"Headers (iterable)", headers, "a=1&b=2"},
	} {
		sp, err := vm.Construct(ctor, tc.init)
		if err != nil {
			t.Errorf("new URLSearchParams(%s) failed: %v", tc.name, err)
			continue
		}
		if got := ParamsText(vm, sp.Obj); got != tc.want {
			t.Errorf("new URLSearchParams(%s) = %q, want %q", tc.name, got, tc.want)
		}
	}

	// Copy construction is independent of the source.
	src := NewParams(vm, []Pair{{Name: "a", Value: "1"}})
	cp, _ := vm.Construct(ctor, src)
	_, _ = vm.CallMethod(src, "append", StrVal("b"), StrVal("2"))
	if got := ParamsText(vm, cp.Obj); got != "a=1" {
		t.Errorf("copy after source mutation = %q, want a=1", got)
	}

	// collectIterable yields one string per code point for string inputs.
	got, err := collectIterable(vm, StrVal("a\U0001F600"))
	if err != nil || len(got) != 2 || got[0].Str != "a" || got[1].Str != "\U0001F600" {
		t.Errorf("collectIterable(string) = (%v, %v)", got, err)
	}
	for _, v := range []Value{NumVal(1), ObjVal(9999)} {
		_, err := collectIterable(vm, v)
		assertJSError(t, err, "TypeError", "Value is not iterable.")
	}
	if isIterable(vm, ObjVal(9999)) || isRuntimeReference(vm, ObjVal(9999)) || isRuntimeReference(vm, NumVal(1)) {
		t.Error("dangling object IDs and primitives are neither iterable nor runtime references")
	}
}

func TestCompareUTF16AndSort(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"a", "a", 0},
		{"a", "b", -1},
		{"b", "a", 1},
		{"a", "ab", -1},
		{"ab", "a", 1},
		{"Z", "a", -1},
		// U+FFFF (BMP) vs U+1F600 (surrogates D83D DE00): code unit order puts the astral one first,
		// even though its code point is larger.
		{"\uFFFF", "\U0001F600", 1},
		{"\U0001F600", "\uFFFF", -1},
		{"\uE000", "\U00010000", 1},
		{"\uD7FF", "\U00010000", -1},
		{"\U00010000", "\U0010FFFF", -1},
		{"\U0001F600", "\U0001F601", -1},
		{"\U0001F600x", "\U0001F600", 1},
	} {
		if got := compareUTF16(tc.a, tc.b); got != tc.want {
			t.Errorf("compareUTF16(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}

	// sort() orders by UTF-16 code units and is stable for equal names.
	vm := setupTestVM()
	sp := NewParams(vm, []Pair{
		{Name: "\uFFFF", Value: "bmp"},
		{Name: "b", Value: "1"},
		{Name: "\U0001F600", Value: "astral"},
		{Name: "a", Value: "x"},
		{Name: "b", Value: "2"},
		{Name: "a", Value: "y"},
	})
	if _, err := vm.CallMethod(sp, "sort"); err != nil {
		t.Fatalf("sort failed: %v", err)
	}
	var got []string
	for _, p := range vm.Obj(sp.Obj).Params.List {
		got = append(got, p.Value)
	}
	if want := "x,y,1,2,astral,bmp"; strings.Join(got, ",") != want {
		t.Errorf("sorted values = %v, want %s", got, want)
	}
}

// ---------------------------------------------------------------------------
// 3. globals.go: randomBytes, crypto, and structuredClone edge cases.
// ---------------------------------------------------------------------------

func newBytes(vm *VM, elem ElemKind, store []byte, offset, length int) ObjID {
	proto := vm.Std.TypedArrayProto
	if elem == ElemDataView {
		proto = vm.Std.DataViewProto
	}
	return vm.Alloc(&Obj{Proto: proto, Kind: KindBytes, Bytes: &BytesData{Store: store, Offset: offset, Length: length, Elem: elem}})
}

func TestRandomBytesProviders(t *testing.T) {
	vm := setupTestVM()
	cryptoObj := vm.GetGlobal("crypto")

	// Without a custom provider the OS CSPRNG fills the buffer and leaves the fallback state untouched.
	vm.RandomProvider = nil
	rng := vm.RNG
	if b, err := randomBytes(vm, 32); err != nil || len(b) != 32 {
		t.Fatalf("randomBytes(32) = (%d bytes, %v)", len(b), err)
	}
	if b, err := randomBytes(vm, 0); err != nil || len(b) != 0 {
		t.Fatalf("randomBytes(0) = (%v, %v)", b, err)
	}
	if vm.RNG != rng {
		t.Errorf("RNG state changed to %#x while crypto/rand was available", vm.RNG)
	}

	// Provider errors surface as a generic Error for both crypto entry points.
	vm.RandomProvider = func([]byte) error { return errors.New("no entropy") }
	_, err := randomBytes(vm, 4)
	assertJSError(t, err, "Error", "no entropy")
	u8 := newBytes(vm, ElemU8, []byte{9, 9, 9, 9}, 0, 4)
	_, err = vm.CallMethod(cryptoObj, "getRandomValues", ObjVal(u8))
	assertJSError(t, err, "Error", "no entropy")
	if got := vm.Obj(u8).Bytes.Store; string(got) != "\x09\x09\x09\x09" {
		t.Errorf("target modified despite provider error: %v", got)
	}

	// A provider that fills only part of the buffer (a short read) leaves the rest zeroed;
	// the requested length is always honored.
	var requested []int
	vm.RandomProvider = func(buf []byte) error {
		requested = append(requested, len(buf))
		for i := 0; i < len(buf)/2; i++ {
			buf[i] = 0xAB
		}
		return nil
	}
	b, err := randomBytes(vm, 6)
	if err != nil || string(b) != "\xab\xab\xab\x00\x00\x00" {
		t.Errorf("short-read randomBytes = (%x, %v)", b, err)
	}
	uuid, err := vm.CallMethod(cryptoObj, "randomUUID")
	if want := "abababab-abab-4bab-8000-000000000000"; err != nil || uuid.Str != want {
		t.Errorf("short-read randomUUID = (%q, %v), want %q", uuid.Str, err, want)
	}

	// getRandomValues fills only the view's window and requests exactly view.Length bytes.
	requested = nil
	store := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	view := newBytes(vm, ElemU16, store, 2, 4)
	ret, err := vm.CallMethod(cryptoObj, "getRandomValues", ObjVal(view))
	if err != nil || ret.Obj != view {
		t.Fatalf("getRandomValues(view) = (%v, %v)", ret, err)
	}
	if string(store) != "\x01\x02\xab\xab\x00\x00\x07\x08" || len(requested) != 1 || requested[0] != 4 {
		t.Errorf("windowed fill = %v, requested %v", store, requested)
	}
}

func TestGetRandomValuesTargets(t *testing.T) {
	vm := setupTestVM()
	cryptoObj := vm.GetGlobal("crypto")
	vm.RandomProvider = func(buf []byte) error {
		for i := range buf {
			buf[i] = 0x5A
		}
		return nil
	}
	for _, tc := range []struct {
		name    string
		target  Value
		wantErr string
	}{
		{"Int8Array", ObjVal(newBytes(vm, ElemI8, make([]byte, 2), 0, 2)), ""},
		{"Uint8ClampedArray", ObjVal(newBytes(vm, ElemU8Clamped, make([]byte, 2), 0, 2)), ""},
		{"Int16Array", ObjVal(newBytes(vm, ElemI16, make([]byte, 2), 0, 2)), ""},
		{"Int32Array", ObjVal(newBytes(vm, ElemI32, make([]byte, 4), 0, 4)), ""},
		{"Uint32Array", ObjVal(newBytes(vm, ElemU32, make([]byte, 4), 0, 4)), ""},
		{"BigInt64Array", ObjVal(newBytes(vm, ElemBigI64, make([]byte, 8), 0, 8)), ""},
		{"BigUint64Array", ObjVal(newBytes(vm, ElemBigU64, make([]byte, 8), 0, 8)), ""},
		{"empty Uint8Array", ObjVal(newBytes(vm, ElemU8, nil, 0, 0)), ""},
		{"Float16Array", ObjVal(newBytes(vm, ElemF16, make([]byte, 2), 0, 2)), "an integer typed array, received Float16Array."},
		{"Float64Array", ObjVal(newBytes(vm, ElemF64, make([]byte, 8), 0, 8)), "an integer typed array, received Float64Array."},
		{"ArrayBuffer", ObjVal(newBytes(vm, ElemArrayBuffer, make([]byte, 2), 0, 2)), "a Uint8Array, received ArrayBuffer."},
		{"DataView", ObjVal(newBytes(vm, ElemDataView, make([]byte, 2), 0, 2)), "a Uint8Array, received DataView."},
		{"Array", vm.NewArray([]Value{NumVal(1)}), "a Uint8Array, received Array."},
		{"string", StrVal("x"), "a Uint8Array, received \"x\"."},
		{"missing", Undef(), "a Uint8Array, received undefined."},
		{"dangling object", ObjVal(9999), "a Uint8Array, received object."},
	} {
		var args []Value
		if tc.target.Kind != ValUndef {
			args = []Value{tc.target}
		}
		ret, err := vm.CallMethod(cryptoObj, "getRandomValues", args...)
		if tc.wantErr != "" {
			assertJSError(t, err, "TypeError", "crypto.getRandomValues expects "+tc.wantErr)
			continue
		}
		if err != nil || ret.Obj != tc.target.Obj {
			t.Errorf("getRandomValues(%s) = (%v, %v)", tc.name, ret, err)
			continue
		}
		for i, b := range vm.Obj(tc.target.Obj).Bytes.Slice() {
			if b != 0x5A {
				t.Errorf("getRandomValues(%s)[%d] = %#x, want 0x5a", tc.name, i, b)
			}
		}
	}
}

func TestResolveErrorProto(t *testing.T) {
	vm := setupTestVM()
	for _, tc := range []struct {
		name string
		want ObjID
	}{
		{"TypeError", vm.Std.TypeErrorProto},
		{"RangeError", vm.Std.RangeErrorProto},
		{"SyntaxError", vm.Std.SyntaxErrorProto},
		{"ReferenceError", vm.Std.ReferenceErrorProto},
		{"URIError", vm.Std.URIErrorProto},
		{"AggregateError", vm.Std.AggregateErrorProto},
		{"Error", vm.Std.ErrorProto},
		{"CustomError", vm.Std.ErrorProto},
		{"typeerror", vm.Std.ErrorProto},
		{"", vm.Std.ErrorProto},
		{"EvalError", vm.Std.ErrorProto}, // no EvalError global registered yet
	} {
		if got := resolveErrorProto(vm, tc.name); got != tc.want {
			t.Errorf("resolveErrorProto(%q) = %d, want %d", tc.name, got, tc.want)
		}
	}

	// An EvalError global whose prototype is not an object still falls back to Error.prototype.
	vm.Global("EvalError", vm.NativeFn("EvalError", nil, Undef()))
	if got := resolveErrorProto(vm, "EvalError"); got != vm.Std.ErrorProto {
		t.Errorf("EvalError without prototype = %d, want Error.prototype", got)
	}

	// A registered EvalError constructor supplies its prototype.
	evalProto := vm.Plain(vm.Std.ErrorProto)
	vm.DefineCtor("EvalError", nil, evalProto, Undef())
	if got := resolveErrorProto(vm, "EvalError"); got != evalProto {
		t.Errorf("EvalError with constructor = %d, want %d", got, evalProto)
	}
}

func TestStructuredCloneErrors(t *testing.T) {
	vm := setupTestVM()
	cloneFn := vm.GetGlobal("structuredClone")
	nameK, msgK, causeK := vm.Intern("name"), vm.Intern("message"), vm.Intern("cause")
	evalProto := vm.Plain(vm.Std.ErrorProto)
	vm.DefineCtor("EvalError", nil, evalProto, Undef())

	newErr := func(name Value, msg Value) ObjID {
		id := vm.Alloc(&Obj{Proto: vm.Std.ErrorProto, Kind: KindError})
		if name.Kind != ValUndef {
			vm.DefineHidden(id, nameK, name)
		}
		if msg.Kind != ValUndef {
			vm.DefineHidden(id, msgK, msg)
		}
		return id
	}
	for _, tc := range []struct {
		name      Value
		msg       Value
		wantProto ObjID
		wantMsg   Value
	}{
		{StrVal("TypeError"), StrVal("t"), vm.Std.TypeErrorProto, StrVal("t")},
		{StrVal("RangeError"), StrVal("r"), vm.Std.RangeErrorProto, StrVal("r")},
		{StrVal("SyntaxError"), StrVal("s"), vm.Std.SyntaxErrorProto, StrVal("s")},
		{StrVal("ReferenceError"), StrVal("f"), vm.Std.ReferenceErrorProto, StrVal("f")},
		{StrVal("URIError"), StrVal("u"), vm.Std.URIErrorProto, StrVal("u")},
		{StrVal("AggregateError"), StrVal("a"), vm.Std.AggregateErrorProto, StrVal("a")},
		{StrVal("EvalError"), StrVal("e"), evalProto, StrVal("e")},
		{StrVal("MyError"), StrVal("m"), vm.Std.ErrorProto, StrVal("m")},
		{NumVal(7), NumVal(42), vm.Std.ErrorProto, StrVal("42")}, // non-string name; message stringified
		{Undef(), Undef(), vm.Std.ErrorProto, Undef()},           // no message property
	} {
		src := newErr(tc.name, tc.msg)
		got, err := vm.Call(cloneFn, Undef(), ObjVal(src))
		if err != nil {
			t.Errorf("clone error %v failed: %v", tc.name, err)
			continue
		}
		o := vm.Obj(got.Obj)
		if got.Obj == src || o.Kind != KindError || o.Proto != tc.wantProto {
			t.Errorf("clone error %v: kind=%v proto=%d, want proto %d", tc.name, o.Kind, o.Proto, tc.wantProto)
		}
		if m := vm.GetObj(got.Obj, msgK); m != tc.wantMsg {
			t.Errorf("clone error %v: message = %v, want %v", tc.name, m, tc.wantMsg)
		}
		if vm.HasOwnProp(got.Obj, causeK) {
			t.Errorf("clone error %v: unexpected own cause", tc.name)
		}
		if len(vm.OwnEntries(got.Obj)) != 0 {
			t.Errorf("clone error %v: message/cause should be non-enumerable", tc.name)
		}
	}

	// A cause that refers back to the error preserves the cycle; an undefined own cause is kept.
	cyc := newErr(StrVal("Error"), StrVal("outer"))
	vm.DefineHidden(cyc, causeK, ObjVal(cyc))
	got, err := vm.Call(cloneFn, Undef(), ObjVal(cyc))
	if err != nil || vm.GetObj(got.Obj, causeK).Obj != got.Obj {
		t.Errorf("cyclic cause clone = (%v, %v)", got, err)
	}
	undefCause := newErr(StrVal("Error"), Undef())
	vm.DefineHidden(undefCause, causeK, Undef())
	got, err = vm.Call(cloneFn, Undef(), ObjVal(undefCause))
	if err != nil || !vm.HasOwnProp(got.Obj, causeK) || vm.GetObj(got.Obj, causeK).Kind != ValUndef {
		t.Errorf("undefined cause clone = (%v, %v)", got, err)
	}

	// Errors while cloning message or cause propagate.
	badMsg := newErr(StrVal("Error"), SymVal("m"))
	_, err = vm.Call(cloneFn, Undef(), ObjVal(badMsg))
	assertJSError(t, err, "TypeError", "Cannot convert a Symbol value to a string")
	badCause := newErr(StrVal("Error"), StrVal("x"))
	vm.DefineHidden(badCause, causeK, SymVal("c"))
	_, err = vm.Call(cloneFn, Undef(), ObjVal(badCause))
	assertJSError(t, err, "TypeError", "DataCloneError: Symbol(c) could not be cloned.")
}

func TestStructuredCloneBinaryData(t *testing.T) {
	vm := setupTestVM()
	cloneFn := vm.GetGlobal("structuredClone")
	clone := func(v Value) *Obj {
		t.Helper()
		got, err := vm.Call(cloneFn, Undef(), v)
		if err != nil {
			t.Fatalf("structuredClone failed: %v", err)
		}
		if got.Obj == v.Obj {
			t.Fatal("clone returned the source object")
		}
		return vm.Obj(got.Obj)
	}

	// Typed arrays copy only their active window into a fresh, zero-offset buffer.
	for _, elem := range []ElemKind{ElemU8, ElemI16, ElemF32, ElemBigU64, ElemArrayBuffer} {
		store := []byte{0, 1, 2, 3, 4, 5, 6, 7}
		src := newBytes(vm, elem, store, 2, 4)
		c := clone(ObjVal(src))
		wantProto := vm.Std.TypedArrayProto
		if elem == ElemArrayBuffer {
			wantProto = vm.Std.ArrayBufferProto
		}
		if c.Kind != KindBytes || c.Proto != wantProto || c.Bytes.Elem != elem ||
			c.Bytes.Offset != 0 || c.Bytes.Length != 4 || string(c.Bytes.Store) != "\x02\x03\x04\x05" || c.Bytes.Buffer != 0 {
			t.Errorf("clone(%s) = %+v", elemName(elem), c.Bytes)
		}
		store[2] = 0xFF
		if c.Bytes.Store[0] != 2 {
			t.Errorf("clone(%s) shares storage with source", elemName(elem))
		}
	}

	// A DataView without a backing buffer object copies the whole store and keeps its window.
	dvStore := []byte{1, 2, 3, 4}
	dv := newBytes(vm, ElemDataView, dvStore, 1, 2)
	c := clone(ObjVal(dv))
	if c.Proto != vm.Std.DataViewProto || c.Bytes.Elem != ElemDataView || c.Bytes.Buffer != 0 ||
		c.Bytes.Offset != 1 || c.Bytes.Length != 2 || string(c.Bytes.Slice()) != "\x02\x03" {
		t.Errorf("clone(bufferless DataView) = %+v", c.Bytes)
	}
	dvStore[1] = 0xFF
	if c.Bytes.Store[1] != 2 {
		t.Error("bufferless DataView clone shares storage with source")
	}

	// A DataView and its ArrayBuffer cloned together keep sharing one cloned buffer.
	ab := newBytes(vm, ElemArrayBuffer, []byte{10, 11, 12, 13}, 0, 4)
	view := newBytes(vm, ElemDataView, vm.Obj(ab).Bytes.Store, 2, 2)
	vm.Obj(view).Bytes.Buffer = ab
	for _, order := range [][2]string{{"buf", "view"}, {"view", "buf"}} {
		root := vm.NewObject()
		for _, k := range order {
			if k == "buf" {
				vm.Define(root, vm.Intern(k), ObjVal(ab))
			} else {
				vm.Define(root, vm.Intern(k), ObjVal(view))
			}
		}
		got, err := vm.Call(cloneFn, Undef(), ObjVal(root))
		if err != nil {
			t.Fatalf("clone(%v) failed: %v", order, err)
		}
		cBuf := vm.GetObj(got.Obj, vm.Intern("buf")).Obj
		cView := vm.Obj(vm.GetObj(got.Obj, vm.Intern("view")).Obj).Bytes
		if cBuf == ab || cView.Buffer != cBuf || &cView.Store[0] != &vm.Obj(cBuf).Bytes.Store[0] ||
			string(cView.Slice()) != "\x0c\x0d" {
			t.Errorf("clone(%v): view buffer %d, cloned buffer %d, slice %v", order, cView.Buffer, cBuf, cView.Slice())
		}
	}

	// Cloning the DataView's buffer can exceed the depth budget.
	vm.MaxCloneDepth = 1
	_, err := vm.Call(cloneFn, Undef(), ObjVal(view))
	assertJSError(t, err, "RangeError", "Maximum call stack size exceeded")
}

func TestStructuredCloneCollectionsAndObjects(t *testing.T) {
	vm := setupTestVM()
	cloneFn := vm.GetGlobal("structuredClone")
	clone := func(v Value) (Value, error) { return vm.Call(cloneFn, Undef(), v) }

	// Primitives are returned as-is.
	for _, v := range []Value{Undef(), Null(), BoolVal(true), NumVal(math.Inf(-1)), StrVal("s")} {
		if got, err := clone(v); err != nil || got != v {
			t.Errorf("clone(%v) = (%v, %v)", v, got, err)
		}
	}
	if got, err := clone(NumVal(math.NaN())); err != nil || !math.IsNaN(got.Num) {
		t.Errorf("clone(NaN) = (%v, %v)", got, err)
	}

	// Date and RegExp.
	date := vm.Alloc(&Obj{Proto: vm.Std.DateProto, Kind: KindDate, Date: -1})
	if got, err := clone(ObjVal(date)); err != nil || got.Obj == date || vm.Obj(got.Obj).Date != -1 || vm.Obj(got.Obj).Proto != vm.Std.DateProto {
		t.Errorf("clone(Date) = (%v, %v)", got, err)
	}
	for _, re := range []*RegExpData{nil, {Source: "a+", Flags: "dgimsuy", LastIndex: 9}} {
		id := vm.Alloc(&Obj{Proto: vm.Std.RegExpProto, Kind: KindRegExp, RegExp: re})
		got, err := clone(ObjVal(id))
		if err != nil {
			t.Fatalf("clone(RegExp %+v) failed: %v", re, err)
		}
		c := vm.Obj(got.Obj).RegExp
		want := RegExpData{}
		if re != nil {
			want = RegExpData{Source: re.Source, Flags: re.Flags}
		}
		if c == nil || *c != want || c == re {
			t.Errorf("clone(RegExp %+v) = %+v, want %+v", re, c, want)
		}
	}

	// Map: object keys and values are deep-cloned, shared references stay shared, cycles resolve.
	shared := vm.NewObject()
	vm.Define(shared, vm.Intern("x"), NumVal(1))
	m := newCollection(vm, KindMap, [2]Value{ObjVal(shared), ObjVal(shared)}, [2]Value{StrVal("n"), NumVal(2)})
	vm.Obj(m).Map.Set(StrVal("self"), ObjVal(m))
	got, err := clone(ObjVal(m))
	if err != nil {
		t.Fatalf("clone(Map) failed: %v", err)
	}
	cm := vm.Obj(got.Obj)
	if cm.Kind != KindMap || cm.Proto != vm.Std.MapProto || len(cm.Map.Entries) != 3 {
		t.Fatalf("clone(Map) = %+v", cm)
	}
	k0, v0 := cm.Map.Entries[0].Key, cm.Map.Entries[0].Value
	if k0.Obj == shared || k0.Obj != v0.Obj || vm.GetObj(k0.Obj, vm.Intern("x")).Num != 1 {
		t.Errorf("clone(Map) object key/value = %v/%v", k0, v0)
	}
	if cm.Map.Entries[1].Value.Num != 2 || cm.Map.Entries[2].Value.Obj != got.Obj {
		t.Errorf("clone(Map) entries = %+v", cm.Map.Entries)
	}

	// Set, and collections without backing data.
	s := newCollection(vm, KindSet, setEntry(ObjVal(shared)), setEntry(StrVal("v")))
	got, err = clone(ObjVal(s))
	if cs := vm.Obj(got.Obj); err != nil || cs.Kind != KindSet || cs.Proto != vm.Std.SetProto || len(cs.Map.Entries) != 2 ||
		cs.Map.Entries[0].Key.Obj == shared || cs.Map.Entries[0].Key.Obj != cs.Map.Entries[0].Value.Obj {
		t.Errorf("clone(Set) = (%+v, %v)", cs, err)
	}
	for _, kind := range []ObjKind{KindMap, KindSet} {
		id := vm.Alloc(&Obj{Proto: vm.Std.MapProto, Kind: kind})
		got, err := clone(ObjVal(id))
		if err != nil || vm.Obj(got.Obj).Map == nil || len(vm.Obj(got.Obj).Map.Entries) != 0 {
			t.Errorf("clone(nil-data kind %d) = (%v, %v)", kind, got, err)
		}
	}

	// Symbols inside Map keys or values are rejected.
	for _, e := range [][2]Value{{SymVal("k"), StrVal("v")}, {StrVal("k"), SymVal("v")}} {
		_, err := clone(ObjVal(newCollection(vm, KindMap, e)))
		assertJSError(t, err, "TypeError", "DataCloneError: Symbol(")
	}

	// Arrays: self-reference, holes, and enumerable non-index properties.
	arr := vm.NewArray([]Value{StrVal("a"), Uninit()})
	vm.Define(arr.Obj, vm.Intern("2"), arr)
	vm.Define(arr.Obj, vm.Intern("extra"), StrVal("e"))
	vm.DefineHidden(arr.Obj, vm.Intern("hidden"), StrVal("h"))
	got, err = clone(arr)
	if err != nil {
		t.Fatalf("clone(Array) failed: %v", err)
	}
	ca := vm.Obj(got.Obj)
	if ca.Kind != KindArray || len(ca.Items) != 3 || ca.Items[0].Str != "a" || ca.Items[1].Kind != ValUninit ||
		ca.Items[2].Obj != got.Obj || vm.GetObj(got.Obj, vm.Intern("extra")).Str != "e" || vm.HasOwnProp(got.Obj, vm.Intern("hidden")) {
		t.Errorf("clone(Array) = %+v", ca)
	}
	_, err = clone(vm.NewArray([]Value{SymVal("x")}))
	assertJSError(t, err, "TypeError", "DataCloneError: Symbol(x) could not be cloned.")

	// Arguments and TextDecoder objects clone as plain objects; hidden properties are dropped.
	for _, kind := range []ObjKind{KindArguments, KindTextDecoder} {
		id := vm.Alloc(&Obj{Proto: vm.Std.ArrayProto, Kind: kind})
		vm.Define(id, vm.Intern("k"), StrVal("v"))
		vm.DefineHidden(id, vm.Intern("h"), StrVal("x"))
		got, err := clone(ObjVal(id))
		c := vm.Obj(got.Obj)
		if err != nil || c.Kind != KindOrdinary || c.Proto != vm.Std.ObjectProto ||
			vm.GetObj(got.Obj, vm.Intern("k")).Str != "v" || vm.HasOwnProp(got.Obj, vm.Intern("h")) {
			t.Errorf("clone(kind %d) = (%+v, %v)", kind, c, err)
		}
	}

	// Non-cloneable values are rejected with a DataCloneError TypeError.
	plainWithSym := vm.NewObject()
	vm.Define(plainWithSym, vm.Intern("s"), SymVal("p"))
	for _, tc := range []struct {
		v    Value
		desc string
	}{
		{vm.NativeFn("f", nil, Undef()), "function"},
		{NewUrl(vm, mustParseURL(t, "http://h/")), "URL"},
		{NewParams(vm, nil), "URLSearchParams"},
		{NewHeaders(vm, nil), "Headers"},
		{ObjVal(vm.Alloc(&Obj{Proto: vm.Std.IteratorProto, Kind: KindIterator})), "Object"},
		{ObjVal(9999), "object"},
		{ObjVal(plainWithSym), "Symbol(p)"},
	} {
		_, err := clone(tc.v)
		assertJSError(t, err, "TypeError", "DataCloneError: "+tc.desc+" could not be cloned.")
	}
}

func TestStructuredCloneDepthLimit(t *testing.T) {
	vm := setupTestVM()
	cloneFn := vm.GetGlobal("structuredClone")
	chain := func(n int) Value {
		head := vm.NewObject()
		cur := head
		for i := 1; i < n; i++ {
			next := vm.NewObject()
			vm.Define(cur, vm.Intern("next"), ObjVal(next))
			cur = next
		}
		return ObjVal(head)
	}
	for _, tc := range []struct {
		maxDepth, length int
		ok               bool
	}{
		{3, 3, true},
		{3, 4, false},
		{1, 1, true},
		{1, 2, false},
		{0, DefaultMaxCloneDepth, true}, // zero falls back to the default
		{0, DefaultMaxCloneDepth + 1, false},
		{-5, DefaultMaxCloneDepth + 1, false}, // negative also falls back
	} {
		vm.MaxCloneDepth = tc.maxDepth
		_, err := vm.Call(cloneFn, Undef(), chain(tc.length))
		if tc.ok {
			if err != nil {
				t.Errorf("max=%d len=%d: unexpected error %v", tc.maxDepth, tc.length, err)
			}
			continue
		}
		assertJSError(t, err, "RangeError", "Maximum call stack size exceeded")
	}

	// Depth is consumed by Map, Set, Array, and Error nesting alike.
	vm.MaxCloneDepth = 1
	leaf := ObjVal(vm.NewObject())
	errID := vm.Alloc(&Obj{Proto: vm.Std.ErrorProto, Kind: KindError})
	vm.DefineHidden(errID, vm.Intern("cause"), leaf)
	for _, v := range []Value{
		ObjVal(newCollection(vm, KindMap, [2]Value{leaf, StrVal("v")})),
		ObjVal(newCollection(vm, KindMap, [2]Value{StrVal("k"), leaf})),
		ObjVal(newCollection(vm, KindSet, setEntry(leaf))),
		vm.NewArray([]Value{leaf}),
		ObjVal(errID),
	} {
		_, err := vm.Call(cloneFn, Undef(), v)
		assertJSError(t, err, "RangeError", "Maximum call stack size exceeded")
	}
}

func TestHeadersInspectJSONQuoting(t *testing.T) {
	vm := setupTestVM()
	h := NewHeaders(vm, []Pair{
		{Name: "x-ctrl", Value: "a\x01\x0b\"\\b"},
	})
	got := HeadersInspect(vm, h.Obj)
	want := "Headers {\"x-ctrl\":\"a\\u0001\\u000b\\\"\\\\b\"}"
	if got != want {
		t.Fatalf("HeadersInspect = %q, want %q", got, want)
	}
	if empty := HeadersObject(vm, 0); len(vm.OwnEntries(empty.Obj)) != 0 {
		t.Fatalf("HeadersObject(0) should be empty, got %d entries", len(vm.OwnEntries(empty.Obj)))
	}
	if UrlHref(vm, 0) != "" {
		t.Fatalf("UrlHref(0) = %q, want empty", UrlHref(vm, 0))
	}
}

func TestPrototypeAccessorsAndIncompatibleReceivers(t *testing.T) {
	vm := setupTestVM()

	// Verify URL.prototype defines accessors for all URL fields and searchParams.
	for _, field := range append(append([]string(nil), urlFields...), "searchParams") {
		if !vm.HasOwnProp(vm.Std.UrlProto, vm.Intern(field)) {
			t.Errorf("URL.prototype missing own accessor %q", field)
		}
	}
	if !vm.HasOwnProp(vm.Std.ParamsProto, vm.Intern("size")) {
		t.Error("URLSearchParams.prototype missing own accessor \"size\"")
	}

	// Calling prototype accessors on an incompatible receiver must fail with TypeError.
	plain := ObjVal(vm.NewObject())
	for _, prop := range vm.Obj(vm.Std.UrlProto).Props {
		if prop.Getter != nil {
			if _, err := prop.Getter(vm, plain, nil, 0); err == nil {
				t.Errorf("URL.prototype.%s getter accepted plain object", vm.AtomText(prop.Key))
			}
		}
		if prop.Setter != nil {
			if _, err := prop.Setter(vm, plain, []Value{StrVal("x")}, 0); err == nil {
				t.Errorf("URL.prototype.%s setter accepted plain object", vm.AtomText(prop.Key))
			}
		}
	}
	for _, prop := range vm.Obj(vm.Std.ParamsProto).Props {
		if vm.AtomText(prop.Key) == "size" && prop.Getter != nil {
			if _, err := prop.Getter(vm, plain, nil, 0); err == nil {
				t.Error("URLSearchParams.prototype.size getter accepted plain object")
			}
		}
	}
}

func TestSymbolIteratorGetterIterable(t *testing.T) {
	vm := setupTestVM()

	// Build an object whose Symbol.iterator is provided via an accessor getter.
	objID := vm.NewObject()
	vm.DefineAccessor(objID, SymIterator, func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
		return vm.NativeFn("iter", func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
			// Allocate a one-shot iterator object with a hidden next method.
			done := false
			itID := vm.NewObject()
			vm.DefineHidden(itID, vm.Intern("next"), vm.NativeFn("next", func(vm *VM, _ Value, _ []Value, _ ObjID) (Value, error) {
				// Yield a single [name, value] pair then finish.
				res := vm.NewObject()
				if done {
					vm.Define(res, vm.Intern("done"), BoolVal(true))
					return ObjVal(res), nil
				}
				done = true
				vm.Define(res, vm.Intern("done"), BoolVal(false))
				vm.Define(res, vm.Intern("value"), vm.NewArray([]Value{StrVal("X-Test"), StrVal("ok")}))
				return ObjVal(res), nil
			}, Undef()))
			return ObjVal(itID), nil
		}, Undef()), nil
	}, nil)

	paramsVal, err := vm.Construct(vm.GetGlobal("URLSearchParams"), ObjVal(objID))
	if err != nil {
		t.Fatalf("new URLSearchParams(getter-iterable) failed: %v", err)
	}
	if got := ParamsText(vm, paramsVal.Obj); got != "X-Test=ok" {
		t.Fatalf("ParamsText = %q, want %q", got, "X-Test=ok")
	}

	headersVal, err := vm.Construct(vm.GetGlobal("Headers"), ObjVal(objID))
	if err != nil {
		t.Fatalf("new Headers(getter-iterable) failed: %v", err)
	}
	if got := HeadersInspect(vm, headersVal.Obj); got != "Headers {\"x-test\":\"ok\"}" {
		t.Fatalf("HeadersInspect = %q, want %q", got, "Headers {\"x-test\":\"ok\"}")
	}
}

func TestCompareUTF16ZeroAllocAndSurrogates(t *testing.T) {
	// U+1F600 encodes as [0xD83D, 0xDE00], which sorts before U+FF00 in UTF-16 order.
	if compareUTF16("\U0001F600", "\uFF00") >= 0 {
		t.Fatal("expected U+1F600 < U+FF00 in UTF-16 code unit order")
	}
	if compareUTF16("\uFF00", "\U0001F600") <= 0 {
		t.Fatal("expected U+FF00 > U+1F600 in UTF-16 code unit order")
	}
	if compareUTF16("abc\U0001F600", "abc\U0001F601") >= 0 {
		t.Fatal("expected U+1F600 < U+1F601 in UTF-16 code unit order")
	}
	if allocs := testing.AllocsPerRun(100, func() {
		_ = compareUTF16("prefix-\U0001F600-a", "prefix-\U0001F600-b")
	}); allocs != 0 {
		t.Fatalf("compareUTF16 allocated %.1f times, want 0", allocs)
	}
}
