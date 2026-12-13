package exotic

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/aperturerobotics/isojs/builtins/core"
	"github.com/aperturerobotics/isojs/builtins/date"
)

// hookCall records a single invocation of a stub hook, including every argument
// that exotic dispatch is expected to forward.
type hookCall struct {
	method   string
	vm       *VM
	id       ObjID
	key      Atom
	val      Value
	boundary bool
}

// hookLog accumulates hook invocations shared by all stubs of a test VM.
type hookLog struct {
	calls []hookCall
}

func (l *hookLog) record(c hookCall) {
	l.calls = append(l.calls, c)
}

// expect asserts that exactly the wanted calls were made since the last check,
// then resets the log.
func (l *hookLog) expect(t *testing.T, label string, want ...hookCall) {
	t.Helper()
	if !slices.Equal(l.calls, want) {
		t.Errorf("%s: hook calls = %+v, want %+v", label, l.calls, want)
	}
	l.calls = nil
}

// Stubs record every call and then delegate to an optional result function;
// a nil function yields zero results, so unexpected calls surface via hookLog.

type stubRegExpHooks struct {
	log       *hookLog
	getPropFn func(id ObjID, key Atom) (Value, bool)
	setPropFn func(id ObjID, key Atom, val Value) (bool, error)
	inspectFn func(id ObjID) string
}

func (s *stubRegExpHooks) GetProp(vm *VM, id ObjID, key Atom) (Value, bool) {
	s.log.record(hookCall{method: "RegExp.GetProp", vm: vm, id: id, key: key})
	if s.getPropFn == nil {
		return Value{}, false
	}
	return s.getPropFn(id, key)
}

func (s *stubRegExpHooks) SetProp(vm *VM, id ObjID, key Atom, val Value) (bool, error) {
	s.log.record(hookCall{method: "RegExp.SetProp", vm: vm, id: id, key: key, val: val})
	if s.setPropFn == nil {
		return false, nil
	}
	return s.setPropFn(id, key, val)
}

func (s *stubRegExpHooks) Inspect(vm *VM, id ObjID) string {
	s.log.record(hookCall{method: "RegExp.Inspect", vm: vm, id: id})
	if s.inspectFn == nil {
		return ""
	}
	return s.inspectFn(id)
}

type stubBytesHooks struct {
	log           *hookLog
	getPropFn     func(id ObjID, key Atom) (Value, bool)
	decoderPropFn func(id ObjID, key Atom) (Value, bool)
	setPropFn     func(id ObjID, key Atom, val Value) (bool, error)
	hasOwnFn      func(id ObjID, key Atom) bool
	indexLenFn    func(id ObjID) int
	inspectFn     func(id ObjID) string
	jsonValueFn   func(id ObjID, boundary bool) (Value, error)
}

func (s *stubBytesHooks) GetProp(vm *VM, id ObjID, key Atom) (Value, bool) {
	s.log.record(hookCall{method: "Bytes.GetProp", vm: vm, id: id, key: key})
	if s.getPropFn == nil {
		return Value{}, false
	}
	return s.getPropFn(id, key)
}

func (s *stubBytesHooks) DecoderProp(vm *VM, id ObjID, key Atom) (Value, bool) {
	s.log.record(hookCall{method: "Bytes.DecoderProp", vm: vm, id: id, key: key})
	if s.decoderPropFn == nil {
		return Value{}, false
	}
	return s.decoderPropFn(id, key)
}

func (s *stubBytesHooks) SetProp(vm *VM, id ObjID, key Atom, val Value) (bool, error) {
	s.log.record(hookCall{method: "Bytes.SetProp", vm: vm, id: id, key: key, val: val})
	if s.setPropFn == nil {
		return false, nil
	}
	return s.setPropFn(id, key, val)
}

func (s *stubBytesHooks) HasOwn(vm *VM, id ObjID, key Atom) bool {
	s.log.record(hookCall{method: "Bytes.HasOwn", vm: vm, id: id, key: key})
	if s.hasOwnFn == nil {
		return false
	}
	return s.hasOwnFn(id, key)
}

func (s *stubBytesHooks) IndexLen(vm *VM, id ObjID) int {
	s.log.record(hookCall{method: "Bytes.IndexLen", vm: vm, id: id})
	if s.indexLenFn == nil {
		return 0
	}
	return s.indexLenFn(id)
}

func (s *stubBytesHooks) Inspect(vm *VM, id ObjID) string {
	s.log.record(hookCall{method: "Bytes.Inspect", vm: vm, id: id})
	if s.inspectFn == nil {
		return ""
	}
	return s.inspectFn(id)
}

func (s *stubBytesHooks) JSONValue(vm *VM, id ObjID, boundary bool) (Value, error) {
	s.log.record(hookCall{method: "Bytes.JSONValue", vm: vm, id: id, boundary: boundary})
	if s.jsonValueFn == nil {
		return Value{}, nil
	}
	return s.jsonValueFn(id, boundary)
}

type stubWebHooks struct {
	log              *hookLog
	urlGetFn         func(id ObjID, key Atom) (Value, bool)
	urlSetFn         func(id ObjID, key Atom, val Value) (bool, error)
	urlHrefFn        func(id ObjID) string
	paramsSizeFn     func(id ObjID) int
	paramsTextFn     func(id ObjID) string
	headersInspectFn func(id ObjID) string
	headersObjectFn  func(id ObjID) Value
}

func (s *stubWebHooks) URLGet(vm *VM, id ObjID, key Atom) (Value, bool) {
	s.log.record(hookCall{method: "Web.URLGet", vm: vm, id: id, key: key})
	if s.urlGetFn == nil {
		return Value{}, false
	}
	return s.urlGetFn(id, key)
}

func (s *stubWebHooks) URLSet(vm *VM, id ObjID, key Atom, val Value) (bool, error) {
	s.log.record(hookCall{method: "Web.URLSet", vm: vm, id: id, key: key, val: val})
	if s.urlSetFn == nil {
		return false, nil
	}
	return s.urlSetFn(id, key, val)
}

func (s *stubWebHooks) URLHref(vm *VM, id ObjID) string {
	s.log.record(hookCall{method: "Web.URLHref", vm: vm, id: id})
	if s.urlHrefFn == nil {
		return ""
	}
	return s.urlHrefFn(id)
}

func (s *stubWebHooks) ParamsSize(vm *VM, id ObjID) int {
	s.log.record(hookCall{method: "Web.ParamsSize", vm: vm, id: id})
	if s.paramsSizeFn == nil {
		return 0
	}
	return s.paramsSizeFn(id)
}

func (s *stubWebHooks) ParamsText(vm *VM, id ObjID) string {
	s.log.record(hookCall{method: "Web.ParamsText", vm: vm, id: id})
	if s.paramsTextFn == nil {
		return ""
	}
	return s.paramsTextFn(id)
}

func (s *stubWebHooks) HeadersInspect(vm *VM, id ObjID) string {
	s.log.record(hookCall{method: "Web.HeadersInspect", vm: vm, id: id})
	if s.headersInspectFn == nil {
		return ""
	}
	return s.headersInspectFn(id)
}

func (s *stubWebHooks) HeadersObject(vm *VM, id ObjID) Value {
	s.log.record(hookCall{method: "Web.HeadersObject", vm: vm, id: id})
	if s.headersObjectFn == nil {
		return Value{}
	}
	return s.headersObjectFn(id)
}

type stubDateHooks struct {
	log       *hookLog
	displayFn func(millis float64) string
}

func (s *stubDateHooks) Display(millis float64) string {
	s.log.record(hookCall{method: "Date.Display", val: NumberValue(millis)})
	if s.displayFn == nil {
		return ""
	}
	return s.displayFn(millis)
}

// stubs bundles a fresh set of recording stubs sharing one hookLog.
type stubs struct {
	log    *hookLog
	regexp *stubRegExpHooks
	bytes  *stubBytesHooks
	web    *stubWebHooks
	date   *stubDateHooks
}

func newStubs() *stubs {
	log := &hookLog{}
	return &stubs{
		log:    log,
		regexp: &stubRegExpHooks{log: log},
		bytes:  &stubBytesHooks{log: log},
		web:    &stubWebHooks{log: log},
		date:   &stubDateHooks{log: log},
	}
}

// newStubVM builds a VM wired to s. A padding object is allocated first so
// that every test object has a non-zero ObjID, making wrong-ID forwarding visible.
func newStubVM(s *stubs) *VM {
	vm := NewVM(Hooks{RegExp: s.regexp, Bytes: s.bytes, Web: s.web, Date: s.date})
	vm.AllocObject(Object{Kind: KindOrdinary})
	return vm
}

var allKinds = []Kind{
	KindOrdinary,
	KindRegExp,
	KindBytes,
	KindTextDecoder,
	KindURL,
	KindSearchParams,
	KindMap,
	KindSet,
	KindDate,
	KindWeakMap,
	KindWeakSet,
	KindHeaders,
}

func TestIsExotic(t *testing.T) {
	want := map[Kind]bool{
		KindOrdinary:     false,
		KindRegExp:       true,
		KindBytes:        true,
		KindTextDecoder:  true,
		KindURL:          true,
		KindSearchParams: true,
		KindMap:          true,
		KindSet:          true,
		KindDate:         false,
		KindWeakMap:      false,
		KindWeakSet:      false,
		KindHeaders:      false,
	}
	for _, kind := range allKinds {
		if got := IsExotic(kind); got != want[kind] {
			t.Errorf("IsExotic(%v) = %v, want %v", kind, got, want[kind])
		}
	}
}

func TestGet(t *testing.T) {
	// Set up recording stubs for all exotic kinds that delegate Get.
	s := newStubs()
	vm := newStubVM(s)
	hitKey := vm.Atoms.Intern("hit")
	missKey := vm.Atoms.Intern("miss")

	// Each delegating hook answers only for hitKey, so misses must propagate false.
	hitOnly := func(v Value) func(ObjID, Atom) (Value, bool) {
		return func(_ ObjID, key Atom) (Value, bool) {
			if key == hitKey {
				return v, true
			}
			return Value{}, false
		}
	}
	s.regexp.getPropFn = hitOnly(StringValue("re"))
	s.bytes.getPropFn = hitOnly(NumberValue(11))
	s.bytes.decoderPropFn = hitOnly(StringValue("utf-8"))
	s.web.urlGetFn = hitOnly(StringValue("https://example.test/"))
	s.web.paramsSizeFn = func(ObjID) int { return 3 }

	reID := vm.AllocObject(Object{Kind: KindRegExp})
	bytesID := vm.AllocObject(Object{Kind: KindBytes})
	decID := vm.AllocObject(Object{Kind: KindTextDecoder})
	urlID := vm.AllocObject(Object{Kind: KindURL})
	paramsID := vm.AllocObject(Object{Kind: KindSearchParams})

	delegated := []struct {
		name   string
		id     ObjID
		method string
		hit    Value
	}{
		{"RegExp", reID, "RegExp.GetProp", StringValue("re")},
		{"Bytes", bytesID, "Bytes.GetProp", NumberValue(11)},
		{"TextDecoder", decID, "Bytes.DecoderProp", StringValue("utf-8")},
		{"URL", urlID, "Web.URLGet", StringValue("https://example.test/")},
	}
	for _, tc := range delegated {
		if v, ok := Get(vm, tc.id, hitKey); !ok || v != tc.hit {
			t.Errorf("Get(%s, hit) = (%v, %v), want (%v, true)", tc.name, v, ok, tc.hit)
		}
		s.log.expect(t, "Get("+tc.name+", hit)", hookCall{method: tc.method, vm: vm, id: tc.id, key: hitKey})

		if v, ok := Get(vm, tc.id, missKey); ok || v != (Value{}) {
			t.Errorf("Get(%s, miss) = (%v, %v), want (zero, false)", tc.name, v, ok)
		}
		s.log.expect(t, "Get("+tc.name+", miss)", hookCall{method: tc.method, vm: vm, id: tc.id, key: missKey})
	}

	// URLSearchParams exposes only "size", computed from ParamsSize.
	if v, ok := Get(vm, paramsID, vm.Names.Size); !ok || v != NumberValue(3) {
		t.Errorf("Get(SearchParams, size) = (%v, %v), want (3, true)", v, ok)
	}
	s.log.expect(t, "Get(SearchParams, size)", hookCall{method: "Web.ParamsSize", vm: vm, id: paramsID})
	if v, ok := Get(vm, paramsID, hitKey); ok || v != (Value{}) {
		t.Errorf("Get(SearchParams, hit) = (%v, %v), want (zero, false)", v, ok)
	}
	s.log.expect(t, "Get(SearchParams, hit)")

	// Kinds without Get hooks fall through for every key and call no hooks.
	for _, kind := range []Kind{KindOrdinary, KindMap, KindSet, KindDate, KindWeakMap, KindWeakSet, KindHeaders} {
		id := vm.AllocObject(Object{Kind: kind})
		for _, key := range []Atom{vm.Names.Size, hitKey} {
			if v, ok := Get(vm, id, key); ok || v != (Value{}) {
				t.Errorf("Get(kind=%d, %q) = (%v, %v), want (zero, false)", kind, vm.Atoms.Text(key), v, ok)
			}
			s.log.expect(t, fmt.Sprintf("Get(kind=%d, %q)", kind, vm.Atoms.Text(key)))
		}
	}
}

func TestSet(t *testing.T) {
	// Set up recording stubs for all exotic kinds that delegate Set or reject writes.
	s := newStubs()
	vm := newStubVM(s)
	sentinelErr := errors.New("hook error")
	s.regexp.setPropFn = func(ObjID, Atom, Value) (bool, error) { return true, nil }
	s.bytes.setPropFn = func(ObjID, Atom, Value) (bool, error) { return true, sentinelErr }
	s.web.urlSetFn = func(ObjID, Atom, Value) (bool, error) { return false, nil }

	otherKey := vm.Atoms.Intern("other")
	encKey := vm.Atoms.Intern("encoding")
	fatalKey := vm.Atoms.Intern("fatal")
	bomKey := vm.Atoms.Intern("ignoreBOM")

	reID := vm.AllocObject(Object{Kind: KindRegExp})
	bytesID := vm.AllocObject(Object{Kind: KindBytes})
	urlID := vm.AllocObject(Object{Kind: KindURL})
	paramsID := vm.AllocObject(Object{Kind: KindSearchParams})
	mapID := vm.AllocObject(Object{Kind: KindMap})
	setID := vm.AllocObject(Object{Kind: KindSet})
	decID := vm.AllocObject(Object{Kind: KindTextDecoder})

	// Delegated kinds forward id, key, and value, and return the hook's result verbatim.
	if handled, err := Set(vm, reID, otherKey, NumberValue(1)); !handled || err != nil {
		t.Errorf("Set(RegExp) = (%v, %v), want (true, nil)", handled, err)
	}
	s.log.expect(t, "Set(RegExp)", hookCall{method: "RegExp.SetProp", vm: vm, id: reID, key: otherKey, val: NumberValue(1)})

	if handled, err := Set(vm, bytesID, otherKey, NumberValue(2)); !handled || !errors.Is(err, sentinelErr) {
		t.Errorf("Set(Bytes) = (%v, %v), want (true, %v)", handled, err, sentinelErr)
	}
	s.log.expect(t, "Set(Bytes)", hookCall{method: "Bytes.SetProp", vm: vm, id: bytesID, key: otherKey, val: NumberValue(2)})

	if handled, err := Set(vm, urlID, encKey, StringValue("x")); handled || err != nil {
		t.Errorf("Set(URL) = (%v, %v), want (false, nil)", handled, err)
	}
	s.log.expect(t, "Set(URL)", hookCall{method: "Web.URLSet", vm: vm, id: urlID, key: encKey, val: StringValue("x")})

	// Getter-only "size" on SearchParams, Map, and Set throws; other keys fall through.
	for _, id := range []ObjID{paramsID, mapID, setID} {
		handled, err := Set(vm, id, vm.Names.Size, NumberValue(9))
		if !handled {
			t.Errorf("Set(id=%d, size) handled = false, want true", id)
		}
		var ex *Exception
		if !errors.As(err, &ex) {
			t.Fatalf("Set(id=%d, size) error = %v (%T), want *Exception", id, err, err)
		}
		if ex.Name != "TypeError" || ex.Target != ObjValue(id) || ex.Key != vm.Names.Size {
			t.Errorf("Set(id=%d, size) exception = %+v", id, ex)
		}
		if got, want := ex.Error(), "TypeError: Cannot set property size which has only a getter."; got != want {
			t.Errorf("Set(id=%d, size) err.Error() = %q, want %q", id, got, want)
		}
		if handled, err := Set(vm, id, otherKey, NumberValue(9)); handled || err != nil {
			t.Errorf("Set(id=%d, other) = (%v, %v), want (false, nil)", id, handled, err)
		}
		s.log.expect(t, fmt.Sprintf("Set(id=%d)", id))
	}

	// TextDecoder's getter-only properties throw; everything else, including size, falls through.
	for _, key := range []Atom{encKey, fatalKey, bomKey} {
		name := vm.Atoms.Text(key)
		handled, err := Set(vm, decID, key, StringValue("x"))
		if !handled {
			t.Errorf("Set(TextDecoder, %q) handled = false, want true", name)
		}
		var ex *Exception
		if !errors.As(err, &ex) || ex.Name != "TypeError" || ex.Target != ObjValue(decID) || ex.Key != key {
			t.Errorf("Set(TextDecoder, %q) unexpected error: %v", name, err)
		} else if want := "TypeError: Cannot set property " + name + " which has only a getter."; ex.Error() != want {
			t.Errorf("Set(TextDecoder, %q) err.Error() = %q, want %q", name, ex.Error(), want)
		}
	}
	for _, key := range []Atom{otherKey, vm.Names.Size} {
		if handled, err := Set(vm, decID, key, StringValue("x")); handled || err != nil {
			t.Errorf("Set(TextDecoder, %q) = (%v, %v), want (false, nil)", vm.Atoms.Text(key), handled, err)
		}
	}
	s.log.expect(t, "Set(TextDecoder)")

	// Kinds without Set hooks fall through for every key and call no hooks.
	for _, kind := range []Kind{KindOrdinary, KindDate, KindWeakMap, KindWeakSet, KindHeaders} {
		id := vm.AllocObject(Object{Kind: kind})
		for _, key := range []Atom{vm.Names.Size, encKey, otherKey} {
			if handled, err := Set(vm, id, key, NumberValue(1)); handled || err != nil {
				t.Errorf("Set(kind=%d, %q) = (%v, %v), want (false, nil)", kind, vm.Atoms.Text(key), handled, err)
			}
		}
		s.log.expect(t, fmt.Sprintf("Set(kind=%d)", kind))
	}
}

// nonBytesKinds lists every kind other than KindBytes; none may reach Bytes hooks
// through HasOwn, Delete, or IndexLen.
var nonBytesKinds = []Kind{
	KindOrdinary, KindRegExp, KindTextDecoder, KindURL, KindSearchParams,
	KindMap, KindSet, KindDate, KindWeakMap, KindWeakSet, KindHeaders,
}

func TestHasOwn(t *testing.T) {
	// Verify only KindBytes delegates HasOwn to the Bytes hook.
	s := newStubs()
	vm := newStubVM(s)
	idx0 := vm.Atoms.Intern("0")
	idx1 := vm.Atoms.Intern("1")
	s.bytes.hasOwnFn = func(_ ObjID, key Atom) bool { return key == idx0 }
	bytesID := vm.AllocObject(Object{Kind: KindBytes})

	if !HasOwn(vm, bytesID, idx0) {
		t.Error("HasOwn(Bytes, 0) = false, want true")
	}
	s.log.expect(t, "HasOwn(Bytes, 0)", hookCall{method: "Bytes.HasOwn", vm: vm, id: bytesID, key: idx0})
	if HasOwn(vm, bytesID, idx1) {
		t.Error("HasOwn(Bytes, 1) = true, want false")
	}
	s.log.expect(t, "HasOwn(Bytes, 1)", hookCall{method: "Bytes.HasOwn", vm: vm, id: bytesID, key: idx1})

	for _, kind := range nonBytesKinds {
		id := vm.AllocObject(Object{Kind: kind})
		if HasOwn(vm, id, idx0) {
			t.Errorf("HasOwn(kind=%d, 0) = true, want false", kind)
		}
		s.log.expect(t, fmt.Sprintf("HasOwn(kind=%d, 0)", kind))
	}
}

func TestDelete(t *testing.T) {
	s := newStubs()
	vm := newStubVM(s)
	idx0 := vm.Atoms.Intern("0")
	other := vm.Atoms.Intern("foo")
	s.bytes.hasOwnFn = func(_ ObjID, key Atom) bool { return key == idx0 }
	bytesID := vm.AllocObject(Object{Kind: KindBytes})

	// Deleting an own byte element throws a TypeError naming the property.
	deleted, handled, err := Delete(vm, bytesID, idx0)
	if deleted || !handled {
		t.Errorf("Delete(Bytes, 0) = (%v, %v, %v), want (false, true, TypeError)", deleted, handled, err)
	}
	var ex *Exception
	if !errors.As(err, &ex) {
		t.Fatalf("Delete(Bytes, 0) error = %v (%T), want *Exception", err, err)
	}
	if want := "TypeError: Cannot delete property '0'."; ex.Name != "TypeError" || ex.Error() != want {
		t.Errorf("Delete(Bytes, 0) err = %q, want %q", ex.Error(), want)
	}
	s.log.expect(t, "Delete(Bytes, 0)", hookCall{method: "Bytes.HasOwn", vm: vm, id: bytesID, key: idx0})

	// Deleting a non-element property on Bytes falls through after consulting HasOwn.
	if deleted, handled, err := Delete(vm, bytesID, other); deleted || handled || err != nil {
		t.Errorf("Delete(Bytes, foo) = (%v, %v, %v), want (false, false, nil)", deleted, handled, err)
	}
	s.log.expect(t, "Delete(Bytes, foo)", hookCall{method: "Bytes.HasOwn", vm: vm, id: bytesID, key: other})

	// Non-Bytes kinds fall through without consulting Bytes hooks.
	for _, kind := range nonBytesKinds {
		id := vm.AllocObject(Object{Kind: kind})
		if deleted, handled, err := Delete(vm, id, idx0); deleted || handled || err != nil {
			t.Errorf("Delete(kind=%d, 0) = (%v, %v, %v), want (false, false, nil)", kind, deleted, handled, err)
		}
		s.log.expect(t, fmt.Sprintf("Delete(kind=%d, 0)", kind))
	}
}

func TestIndexLen(t *testing.T) {
	s := newStubs()
	vm := newStubVM(s)
	s.bytes.indexLenFn = func(ObjID) int { return 16 }
	bytesID := vm.AllocObject(Object{Kind: KindBytes})

	if got := IndexLen(vm, bytesID); got != 16 {
		t.Errorf("IndexLen(Bytes) = %d, want 16", got)
	}
	s.log.expect(t, "IndexLen(Bytes)", hookCall{method: "Bytes.IndexLen", vm: vm, id: bytesID})

	for _, kind := range nonBytesKinds {
		id := vm.AllocObject(Object{Kind: kind})
		if got := IndexLen(vm, id); got != 0 {
			t.Errorf("IndexLen(kind=%d) = %d, want 0", kind, got)
		}
		s.log.expect(t, fmt.Sprintf("IndexLen(kind=%d)", kind))
	}
}

func TestPrefersString(t *testing.T) {
	vm := NewVM(Hooks{})
	for _, kind := range allKinds {
		id := vm.AllocObject(Object{Kind: kind})
		want := kind == KindDate
		if got := PrefersString(vm, id); got != want {
			t.Errorf("PrefersString(%v) = %v, want %v", kind, got, want)
		}
	}
}

func TestInspect(t *testing.T) {
	s := newStubs()
	vm := newStubVM(s)
	s.regexp.inspectFn = func(ObjID) string { return "/abc/g" }
	s.bytes.inspectFn = func(ObjID) string { return "Uint8Array(2) [ 1, 2 ]" }
	s.web.urlHrefFn = func(ObjID) string { return "https://example.test/" }
	s.web.paramsTextFn = func(ObjID) string { return "a=1&b=2" }
	s.web.headersInspectFn = func(ObjID) string { return "Headers { a: '1' }" }
	s.date.displayFn = func(millis float64) string { return fmt.Sprintf("Date(%.0f)", millis) }

	const millis = 1700000000000
	cases := []struct {
		obj    Object
		want   string
		wantOK bool
		method string // hook expected to receive the object's id; "" for none
	}{
		{Object{Kind: KindRegExp}, "/abc/g", true, "RegExp.Inspect"},
		{Object{Kind: KindDate, DateMillis: millis}, "Date(1700000000000)", true, "Date.Display"},
		{Object{Kind: KindBytes}, "Uint8Array(2) [ 1, 2 ]", true, "Bytes.Inspect"},
		{Object{Kind: KindWeakMap}, WeakMapInspectText, true, ""},
		{Object{Kind: KindURL}, "https://example.test/", true, "Web.URLHref"},
		{Object{Kind: KindSearchParams}, "a=1&b=2", true, "Web.ParamsText"},
		{Object{Kind: KindHeaders}, "Headers { a: '1' }", true, "Web.HeadersInspect"},
		{Object{Kind: KindWeakSet}, WeakSetInspectText, true, ""},
		{Object{Kind: KindOrdinary}, "", false, ""},
		{Object{Kind: KindTextDecoder}, "", false, ""},
		{Object{Kind: KindMap}, "", false, ""},
		{Object{Kind: KindSet}, "", false, ""},
	}

	if WeakMapInspectText != "WeakMap { <items unknown> }" || WeakSetInspectText != "WeakSet { <items unknown> }" {
		t.Errorf("weak inspect texts = %q, %q", WeakMapInspectText, WeakSetInspectText)
	}
	for _, tc := range cases {
		id := vm.AllocObject(tc.obj)
		label := fmt.Sprintf("Inspect(kind=%d)", tc.obj.Kind)
		got, ok := Inspect(vm, id)
		if ok != tc.wantOK || got != tc.want {
			t.Errorf("%s = (%q, %v), want (%q, %v)", label, got, ok, tc.want, tc.wantOK)
		}
		switch tc.method {
		case "":
			s.log.expect(t, label)
		case "Date.Display":
			s.log.expect(t, label, hookCall{method: tc.method, val: NumberValue(millis)})
		default:
			s.log.expect(t, label, hookCall{method: tc.method, vm: vm, id: id})
		}
	}
}

func TestMayHaveJSONForms(t *testing.T) {
	cases := []struct {
		loaded LazyGroup
		want   bool
	}{
		{0, false},
		{LazyRegExp, false},
		{LazyBytes, true},
		{LazyTyped, true},
		{LazyWeb, true},
		{LazyBytes | LazyRegExp, true},
		{LazyTyped | LazyWeb, true},
	}

	for _, tc := range cases {
		vm := NewVM(Hooks{})
		vm.Realm.Std.Loaded = tc.loaded
		if got := MayHaveJSONForms(vm); got != tc.want {
			t.Errorf("MayHaveJSONForms(loaded=%b) = %v, want %v", tc.loaded, got, tc.want)
		}
	}

	// Verify LazyGroup bitmasks stay aligned with builtins/core and non-JSON core groups stay false.
	if LazyBytes != LazyGroup(core.LazyBytes) ||
		LazyTyped != LazyGroup(core.LazyTyped) ||
		LazyWeb != LazyGroup(core.LazyWeb) ||
		LazyRegExp != LazyGroup(core.LazyRegExp) {
		t.Fatalf("LazyGroup constants diverged from builtins/core bitmasks")
	}
	for _, nonJSON := range []LazyGroup{
		LazyGroup(core.LazyDate),
		LazyGroup(core.LazyCollections),
		LazyGroup(core.LazyURI),
		LazyGroup(core.LazyBigInt),
	} {
		vm := NewVM(Hooks{})
		vm.Realm.Std.Loaded = nonJSON
		if MayHaveJSONForms(vm) {
			t.Errorf("MayHaveJSONForms(loaded=%b) = true, want false", nonJSON)
		}
	}
}

func TestInspectDateDefaultHook(t *testing.T) {
	// Verify Inspect falls back to builtins/date.Display when Date hooks are omitted.
	vm := NewVM(Hooks{})
	epochID := vm.AllocObject(Object{Kind: KindDate, DateMillis: 0})
	invalidID := vm.AllocObject(Object{Kind: KindDate, DateMillis: math.NaN()})

	if got, ok := Inspect(vm, epochID); !ok || got != date.Display(0) {
		t.Errorf("Inspect(Date(0)) = (%q, %v), want (%q, true)", got, ok, date.Display(0))
	}
	if got, ok := Inspect(vm, invalidID); !ok || got != date.Display(math.NaN()) {
		t.Errorf("Inspect(Date(NaN)) = (%q, %v), want (%q, true)", got, ok, date.Display(math.NaN()))
	}
}

func TestHasJSONForm(t *testing.T) {
	want := map[Kind]bool{
		KindOrdinary:     false,
		KindRegExp:       false,
		KindBytes:        true,
		KindTextDecoder:  false,
		KindURL:          false,
		KindSearchParams: true,
		KindMap:          false,
		KindSet:          false,
		KindDate:         false,
		KindWeakMap:      false,
		KindWeakSet:      false,
		KindHeaders:      true,
	}
	for _, kind := range allKinds {
		if got := HasJSONForm(kind); got != want[kind] {
			t.Errorf("HasJSONForm(%v) = %v, want %v", kind, got, want[kind])
		}
	}
}

func TestJSONValue(t *testing.T) {
	s := newStubs()
	vm := newStubVM(s)
	bytesErr := errors.New("bytes json error")
	s.bytes.jsonValueFn = func(_ ObjID, boundary bool) (Value, error) {
		if boundary {
			return Value{}, bytesErr
		}
		return StringValue("bytes-json"), nil
	}
	s.web.headersObjectFn = func(ObjID) Value { return StringValue("headers-json") }
	s.web.paramsTextFn = func(ObjID) string { return "k=v" }

	bytesID := vm.AllocObject(Object{Kind: KindBytes})
	headersID := vm.AllocObject(Object{Kind: KindHeaders})
	paramsID := vm.AllocObject(Object{Kind: KindSearchParams})

	// Non-object values pass through untouched.
	for _, v := range []Value{{}, NumberValue(42), StringValue("hi")} {
		if got, err := JSONValue(vm, v, true); err != nil || got != v {
			t.Errorf("JSONValue(%v) = (%v, %v), want (%v, nil)", v, got, err, v)
		}
	}
	s.log.expect(t, "JSONValue(primitives)")

	// Objects without a JSON form pass through untouched without calling hooks.
	for _, kind := range []Kind{KindOrdinary, KindURL, KindRegExp, KindTextDecoder, KindMap, KindSet, KindDate, KindWeakMap, KindWeakSet} {
		v := ObjValue(vm.AllocObject(Object{Kind: kind}))
		for _, boundary := range []bool{false, true} {
			if got, err := JSONValue(vm, v, boundary); err != nil || got != v {
				t.Errorf("JSONValue(kind=%d, %v) = (%v, %v), want (%v, nil)", kind, boundary, got, err, v)
			}
		}
		s.log.expect(t, fmt.Sprintf("JSONValue(kind=%d)", kind))
	}

	// Bytes delegates with the boundary flag and propagates errors.
	if got, err := JSONValue(vm, ObjValue(bytesID), false); err != nil || got != StringValue("bytes-json") {
		t.Errorf("JSONValue(Bytes, false) = (%v, %v), want (bytes-json, nil)", got, err)
	}
	s.log.expect(t, "JSONValue(Bytes, false)", hookCall{method: "Bytes.JSONValue", vm: vm, id: bytesID, boundary: false})
	if _, err := JSONValue(vm, ObjValue(bytesID), true); !errors.Is(err, bytesErr) {
		t.Errorf("JSONValue(Bytes, true) err = %v, want %v", err, bytesErr)
	}
	s.log.expect(t, "JSONValue(Bytes, true)", hookCall{method: "Bytes.JSONValue", vm: vm, id: bytesID, boundary: true})

	// Headers converts via HeadersObject regardless of boundary.
	for _, boundary := range []bool{false, true} {
		if got, err := JSONValue(vm, ObjValue(headersID), boundary); err != nil || got != StringValue("headers-json") {
			t.Errorf("JSONValue(Headers, %v) = (%v, %v), want (headers-json, nil)", boundary, got, err)
		}
		s.log.expect(t, fmt.Sprintf("JSONValue(Headers, %v)", boundary), hookCall{method: "Web.HeadersObject", vm: vm, id: headersID})
	}

	// SearchParams only converts to its query string across the host boundary.
	paramsVal := ObjValue(paramsID)
	if got, err := JSONValue(vm, paramsVal, false); err != nil || got != paramsVal {
		t.Errorf("JSONValue(SearchParams, false) = (%v, %v), want (%v, nil)", got, err, paramsVal)
	}
	s.log.expect(t, "JSONValue(SearchParams, false)")
	if got, err := JSONValue(vm, paramsVal, true); err != nil || got != StringValue("k=v") {
		t.Errorf("JSONValue(SearchParams, true) = (%v, %v), want (k=v, nil)", got, err)
	}
	s.log.expect(t, "JSONValue(SearchParams, true)", hookCall{method: "Web.ParamsText", vm: vm, id: paramsID})
}

func TestAtomTableIntern(t *testing.T) {
	table := NewAtomTable()
	a1 := table.Intern("alpha")
	b1 := table.Intern("beta")
	a2 := table.Intern("alpha")

	if a1 != a2 {
		t.Fatalf("Intern(alpha) returned %d then %d", a1, a2)
	}
	if a1 == b1 {
		t.Fatalf("Intern(alpha) == Intern(beta) == %d", a1)
	}
	if table.Text(a1) != "alpha" || table.Text(b1) != "beta" {
		t.Fatalf("unexpected atom texts: %q, %q", table.Text(a1), table.Text(b1))
	}
}
