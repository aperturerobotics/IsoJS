package vmcore

import (
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/object"
	"github.com/aperturerobotics/isojs/value"
)

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// jsonText renders d as compact JSON, the marker as "<fn>".
func jsonText(d *Data) string {
	if d == nil {
		return "undefined"
	}
	var b strings.Builder
	writeData(&b, *d)
	return b.String()
}

func writeData(b *strings.Builder, d Data) {
	switch d.Kind {
	case DataNull:
		b.WriteString("null")
	case DataBool:
		b.WriteString(strconv.FormatBool(d.Bool))
	case DataNumber:
		b.WriteString(strconv.FormatFloat(d.Number, 'g', -1, 64))
	case DataString:
		b.WriteString(strconv.Quote(d.String))
	case DataFunctionMarker:
		b.WriteString("<fn>")
	case DataArray:
		b.WriteByte('[')
		for i, it := range d.Items {
			if i > 0 {
				b.WriteByte(',')
			}
			writeData(b, it)
		}
		b.WriteByte(']')
	case DataObject:
		b.WriteByte('{')
		for i, f := range d.Fields {
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Quote(f.Key))
			b.WriteByte(':')
			writeData(b, f.Value)
		}
		b.WriteByte('}')
	}
}

// str returns a string value.
func str(vm *VM, s string) value.Value { return vm.AllocStr(s) }

// num returns a number value.
func num(n float64) value.Value { return value.NumVal(n) }

// kv is one property of an object a test builds.
type kv struct {
	k string
	v value.Value
}

// newObj makes a plain object with props, in order.
func newObj(vm *VM, props ...kv) value.Value {
	id := vm.NewObject()
	for _, p := range props {
		vm.Define(id, vm.Strings.Intern(p.k), p.v)
	}
	return value.ObjVal(id)
}

// newArr makes an array of items.
func newArr(vm *VM, items ...value.Value) value.Value {
	return value.ObjVal(vm.NewArray(items))
}

// newSet makes a Set of members.
func newSet(vm *VM, members ...value.Value) value.Value {
	m := object.NewOrderedMap()
	for i, v := range members {
		m.Set(object.MapKeyNumVal(float64(i)), v, v)
	}
	return value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindSet{Map: m})))
}

// fn makes a program function with body.
func fn(vm *VM, name string, body NativeFn) value.Value { return vm.NewFunction(name, body) }

// constFn makes a program function returning v.
func constFn(vm *VM, v value.Value) value.Value {
	return fn(vm, "c", func(*VM, value.Value, []value.Value, value.Id) Result { return OkResult(v) })
}

// getter defines a program getter key on obj returning v.
func getter(vm *VM, obj value.Value, key string, v value.Value) {
	vm.DefineAccessorHalf(obj.Obj, vm.Strings.Intern(key), false, constFn(vm, v), true)
}

// fulfilled makes a promise fulfilled with v.
func fulfilled(vm *VM, v value.Value) value.Value {
	p := vm.NewPromise()
	vm.Fulfill(p, v)
	return value.ObjVal(p)
}

// rejected makes a handled promise rejected with e.
func rejected(vm *VM, e value.Value) value.Value {
	p := vm.NewPromise()
	vm.Reject(p, e)
	return value.ObjVal(p)
}

// errText returns the message of the error err carries, prefixed by its
// name.
func errText(vm *VM, err error) string {
	return valueErrText(vm, vm.ThrownValue(err))
}

// valueErrText returns "name: message" of an error value.
func valueErrText(vm *VM, e value.Value) string {
	id, ok := e.AsObj()
	if !ok {
		return e.String()
	}
	text := func(k object.Atom) string {
		if v := vm.Peek(id, k); v.Kind == value.KindStr {
			return vm.Text(v.Str)
		}
		return ""
	}
	return text(vm.Names.Name) + ": " + text(vm.Names.Message)
}

// mustFast runs Fast and fails on an error.
func mustFast(t *testing.T, vm *VM, v value.Value) FastResult {
	t.Helper()
	r, err := Fast(vm, v)
	if err != nil {
		t.Fatalf("Fast: unexpected error %s", errText(vm, err))
	}
	return r
}

// fastJSON runs Fast and returns the JSON it made.
func fastJSON(t *testing.T, vm *VM, v value.Value) string {
	t.Helper()
	r := mustFast(t, vm, v)
	if r.Kind != FastJSON {
		t.Fatalf("Fast: walk needed for %v", v)
	}
	return jsonText(r.Data)
}

// result crosses v as the program's result, running jobs, and returns its
// JSON, or the error it failed with as "!name: message".
func result(t *testing.T, vm *VM, v value.Value) string {
	t.Helper()
	if err := ProgramResult(vm, v); err != nil {
		t.Fatalf("ProgramResult: %s", errText(vm, err))
	}
	if r := vm.DrainJobs(); r.Threw {
		t.Fatalf("DrainJobs threw %s", valueErrText(vm, r.Value))
	}
	return outcomeText(t, vm)
}

// outcomeText is the run's crossed result, or its failure.
func outcomeText(t *testing.T, vm *VM) string {
	t.Helper()
	if !vm.ProgramOutcome.Ok {
		return "<pending>"
	}
	if o := vm.ProgramOutcome.Val; o.Threw {
		return "!" + valueErrText(vm, o.Value)
	}
	if !vm.ResultData.Ok {
		t.Fatal("outcome without result data")
	}
	return jsonText(&vm.ResultData.Val)
}

// defineToJSON installs toJSON on id as a native.
func defineToJSON(vm *VM, id value.Id, body NativeFn) value.Value {
	f := value.ObjVal(vm.NewNative(body, value.Undef(), vm.Names.ToJSON, 1))
	vm.Heap[id].Props.PushNew(vm.Names.ToJSON, f, object.FlagHidden)
	return f
}

// ---------------------------------------------------------------------------
// Fast
// ---------------------------------------------------------------------------

func TestFastScalars(t *testing.T) {
	vm := NewVM()
	cases := []struct {
		v    value.Value
		want string
	}{
		{value.Undef(), "undefined"},
		{value.Uninit(), "undefined"},
		{value.Null(), "null"},
		{value.BoolVal(true), "true"},
		{value.BoolVal(false), "false"},
		{num(1.5), "1.5"},
		{num(math.Copysign(0, -1)), "0"},
		{num(math.NaN()), "null"},
		{num(math.Inf(1)), "null"},
		{num(math.Inf(-1)), "null"},
		{str(vm, "héllo"), strconv.Quote("héllo")},
	}
	for _, c := range cases {
		if got := fastJSON(t, vm, c.v); got != c.want {
			t.Errorf("Fast(%v) = %s, want %s", c.v, got, c.want)
		}
	}
	if d := mustFast(t, vm, num(-0.0)).Data; math.Signbit(d.Number) {
		t.Error("-0 kept its sign")
	}
}

func TestFastFlatObject(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"a", num(1)}, kv{"b", str(vm, "x")}, kv{"c", value.Null()}, kv{"d", value.Undef()})
	if got, want := fastJSON(t, vm, o), `{"a":1,"b":"x","c":null}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	// Non-finite numbers and hidden properties.
	o2 := newObj(vm, kv{"n", num(math.NaN())}, kv{"t", value.BoolVal(true)})
	vm.Heap[o2.Obj].Props.PushNew(vm.Strings.Intern("hidden"), num(1), object.FlagHidden)
	if got, want := fastJSON(t, vm, o2), `{"n":null,"t":true}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	// Five properties and nested objects leave the flat path but give the
	// same JSON.
	o3 := newObj(vm, kv{"a", num(1)}, kv{"b", num(2)}, kv{"c", num(3)}, kv{"d", num(4)}, kv{"e", newObj(vm)})
	if got, want := fastJSON(t, vm, o3), `{"a":1,"b":2,"c":3,"d":4,"e":{}}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if _, ok := flat(vm, o3); ok {
		t.Error("flat took five properties")
	}
	if _, ok := flat(vm, newArr(vm)); ok {
		t.Error("flat took an array")
	}
	if _, ok := flat(vm, num(1)); ok {
		t.Error("flat took a number")
	}
}

func TestFastNested(t *testing.T) {
	vm := NewVM()
	shared := newObj(vm, kv{"k", num(1)})
	v := newObj(vm,
		kv{"arr", newArr(vm, num(1), value.Undef(), newObj(vm, kv{"b", num(2)}))},
		kv{"set", newSet(vm, num(1), str(vm, "x"), shared)},
		kv{"again", shared},
		kv{"map", value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindMap{Map: object.NewOrderedMap()})))},
		kv{"sym", value.SymVal(object.SymIterator)},
	)
	want := `{"arr":[1,null,{"b":2}],"set":[1,"x",{"k":1}],"again":{"k":1},"map":{},"sym":{}}`
	if got := fastJSON(t, vm, v); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	// A hole reads as null.
	arr := vm.NewArray([]value.Value{num(1), value.Uninit(), num(3)})
	if got := fastJSON(t, vm, value.ObjVal(arr)); got != "[1,null,3]" {
		t.Errorf("holes: got %s", got)
	}
	// A Set at the top.
	if got := fastJSON(t, vm, newSet(vm)); got != "[]" {
		t.Errorf("empty set: got %s", got)
	}
}

func TestFastSparseArray(t *testing.T) {
	vm := NewVM()
	id := vm.NewArray([]value.Value{num(1)})
	o := &vm.Heap[id]
	o.Flags |= object.FlagSparse
	o.Props.PushNew(vm.Names.Length, num(4), object.FlagWritable)
	o.Props.PushNew(vm.Strings.Intern("2"), num(7), object.FlagDefault)
	if got := fastJSON(t, vm, value.ObjVal(id)); got != "[1,null,7,null]" {
		t.Errorf("got %s", got)
	}
	if vm.Heap[id].Flags&object.FlagSparse != 0 || vm.Heap[id].Props.Len() != 0 {
		t.Error("array still sparse after Densify")
	}
	if err := vm.Densify(id); err != nil {
		t.Errorf("Densify of a dense array: %v", err)
	}
	huge := vm.NewArray(nil)
	vm.Heap[huge].Flags |= object.FlagSparse
	vm.Heap[huge].Props.PushNew(vm.Names.Length, num(1<<30), object.FlagWritable)
	if _, err := Fast(vm, value.ObjVal(huge)); err == nil || !strings.Contains(errText(vm, err), invalidLengthMessage) {
		t.Errorf("huge sparse array: got %v", err)
	}
}

func TestFastBuiltinToJSON(t *testing.T) {
	vm := NewVM()
	called := 0
	dateToJSON := defineToJSON(vm, vm.Realm.DateProto, func(*VM, value.Value, []value.Value, value.Id) Result {
		called++
		return OkResult(value.Null())
	})
	date := func(ms float64) value.Value {
		return value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.DateProto, &object.KindDate{Time: ms})))
	}
	if got := fastJSON(t, vm, date(0)); got != `"1970-01-01T00:00:00.000Z"` {
		t.Errorf("date: got %s", got)
	}
	if got := fastJSON(t, vm, newArr(vm, date(1.5e12), date(math.NaN()))); got != `["2017-07-14T02:40:00.000Z",null]` {
		t.Errorf("dates: got %s", got)
	}
	if called != 0 {
		t.Errorf("the built-in toJSON was called %d times", called)
	}
	vm.DateISOString = func(float64) string { return "custom" }
	if got := fastJSON(t, vm, date(0)); got != `"custom"` {
		t.Errorf("hooked date: got %s", got)
	}
	// A date whose own toJSON differs needs the walk.
	d := date(0)
	defineToJSON(vm, d.Obj, func(*VM, value.Value, []value.Value, value.Id) Result { return OkResult(num(1)) })
	if r := mustFast(t, vm, d); r.Kind != FastWalkNeeded {
		t.Error("own date toJSON took the fast path")
	}
	_ = dateToJSON

	// No URL prototype: the URL's toJSON is called by the walk.
	url := func() value.Value {
		return value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindUrl{Data: &object.UrlData{URL: "https://example.com/"}})))
	}
	u := url()
	defineToJSON(vm, u.Obj, func(*VM, value.Value, []value.Value, value.Id) Result { return OkResult(num(2)) })
	if r := mustFast(t, vm, u); r.Kind != FastWalkNeeded {
		t.Error("URL without prototype took the fast path")
	}
	vm.Realm.URLProto = vm.NewObject()
	defineToJSON(vm, vm.Realm.URLProto, func(*VM, value.Value, []value.Value, value.Id) Result { return OkResult(value.Null()) })
	u2 := value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.URLProto, &object.KindUrl{Data: &object.UrlData{URL: "https://example.com/a"}})))
	if got := fastJSON(t, vm, u2); got != `"https://example.com/a"` {
		t.Errorf("url: got %s", got)
	}
	u3 := value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.URLProto, &object.KindUrl{})))
	if got := fastJSON(t, vm, u3); got != "null" {
		t.Errorf("url without data: got %s", got)
	}
}

func TestDefaultDateISOString(t *testing.T) {
	cases := map[float64]string{
		0:                 "1970-01-01T00:00:00.000Z",
		-1:                "1969-12-31T23:59:59.999Z",
		8.64e15:           "+275760-09-13T00:00:00.000Z",
		-62198755200000:   "-000001-01-01T00:00:00.000Z",
		253402300800000.0: "+010000-01-01T00:00:00.000Z",
	}
	for ms, want := range cases {
		if got := DefaultDateISOString(ms); got != want {
			t.Errorf("DefaultDateISOString(%v) = %s, want %s", ms, got, want)
		}
	}
	vm := NewVM()
	vm.DateISOString = nil
	if got := vm.dateISOString(0); got != cases[0] {
		t.Errorf("nil hook: got %s", got)
	}
}

func TestFastFunctions(t *testing.T) {
	vm := NewVM()
	f := constFn(vm, num(1))
	v := newObj(vm, kv{"f", f}, kv{"a", num(1)}, kv{"arr", newArr(vm, f)}, kv{"x", newObj(vm)}, kv{"y", newObj(vm)})
	if got, want := fastJSON(t, vm, v), `{"a":1,"arr":[null],"x":{},"y":{}}`; got != want {
		t.Errorf("omit: got %s, want %s", got, want)
	}
	if got := fastJSON(t, vm, f); got != "undefined" {
		t.Errorf("omit root: got %s", got)
	}
	vm.TranslateFunctions = TranslateFunctionsMarker
	if got, want := fastJSON(t, vm, v), `{"f":<fn>,"a":1,"arr":[<fn>],"x":{},"y":{}}`; got != want {
		t.Errorf("marker: got %s, want %s", got, want)
	}
	if got := fastJSON(t, vm, f); got != "<fn>" {
		t.Errorf("marker root: got %s", got)
	}
}

func TestFastBigInt(t *testing.T) {
	vm := NewVM()
	b := vm.AllocBigInt(bigOf(5))
	_, err := Fast(vm, newArr(vm, b))
	if err == nil || errText(vm, err) != "TypeError: "+bigIntJSONMessage {
		t.Fatalf("BigInt without toJSON: got %v", err)
	}
	vm.BigIntHasToJSON = true
	if r := mustFast(t, vm, newArr(vm, b)); r.Kind != FastWalkNeeded {
		t.Error("BigInt with toJSON took the fast path")
	}
	// The walk calls the toJSON a program gave BigInts.
	defineToJSON(vm, vm.Realm.ObjectProto, func(vm *VM, this value.Value, _ []value.Value, _ value.Id) Result {
		if this.Kind == value.KindBig {
			return OkResult(str(vm, vm.BigIntVal(this.Big).String()+"n"))
		}
		return OkResult(this)
	})
	if got := result(t, vm, newArr(vm, b)); got != `["5n"]` {
		t.Errorf("walk: got %s", got)
	}
}

func TestFastErrors(t *testing.T) {
	vm := NewVM()
	e := vm.TypeError("boom")
	vm.Define(e.Obj, vm.Strings.Intern("code"), num(42))
	if got, want := fastJSON(t, vm, e), `{"name":"TypeError","message":"boom","code":42}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	// An own enumerable name keeps its place first.
	e2 := vm.ErrorVal("Error", "m")
	vm.Define(e2.Obj, vm.Strings.Intern("extra"), num(1))
	vm.Define(e2.Obj, vm.Names.Name, str(vm, "Custom"))
	if got, want := fastJSON(t, vm, e2), `{"name":"Custom","message":"m","extra":1}`; got != want {
		t.Errorf("override: got %s, want %s", got, want)
	}
	// An error whose name getter is the program's needs the walk.
	e3 := vm.ErrorVal("Error", "m")
	getter(vm, e3, "name", str(vm, "G"))
	if r := mustFast(t, vm, e3); r.Kind != FastWalkNeeded {
		t.Error("program name getter took the fast path")
	}
	if got, want := result(t, vm, e3), `{"name":"G","message":"m"}`; got != want {
		t.Errorf("walk: got %s, want %s", got, want)
	}
}

func TestFastSkipsProto(t *testing.T) {
	vm := NewVM()
	proto := vm.Strings.Intern("__proto__")
	o := vm.NewObject()
	vm.Heap[o].Props.PushNew(proto, num(1), object.FlagDefault)
	vm.Define(o, vm.Strings.Intern("a"), num(2))
	if got := fastJSON(t, vm, value.ObjVal(o)); got != `{"a":2}` {
		t.Errorf("flat: got %s", got)
	}
	nested := newObj(vm, kv{"o", value.ObjVal(o)}, kv{"b", newArr(vm)}, kv{"c", newArr(vm)}, kv{"d", newArr(vm)}, kv{"e", newArr(vm)})
	vm.Heap[nested.Obj].Props.PushNew(proto, num(3), object.FlagDefault)
	if got := fastJSON(t, vm, nested); got != `{"o":{"a":2},"b":[],"c":[],"d":[],"e":[]}` {
		t.Errorf("nested: got %s", got)
	}
}

func TestFastCircular(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"a", num(1)})
	inner := newArr(vm, o)
	vm.Define(o.Obj, vm.Strings.Intern("self"), inner)
	_, err := Fast(vm, o)
	if err == nil || errText(vm, err) != "TypeError: "+circularMessage {
		t.Fatalf("got %v", err)
	}
	// The same object twice, side by side, is not circular.
	leaf := newObj(vm, kv{"x", num(1)})
	if got := fastJSON(t, vm, newArr(vm, leaf, leaf)); got != `[{"x":1},{"x":1}]` {
		t.Errorf("shared: got %s", got)
	}
	// As the program's result, the error is its outcome.
	if got := result(t, vm, o); got != "!TypeError: "+circularMessage {
		t.Errorf("result: got %s", got)
	}
}

func TestFastMaxDepth(t *testing.T) {
	vm := NewVM()
	vm.MaxValueDepth = 3
	v := num(1)
	for range 5 {
		v = newArr(vm, v)
	}
	_, err := Fast(vm, v)
	if err == nil || errText(vm, err) != "RangeError: Value exceeds the maximum depth of 3." {
		t.Fatalf("got %v", err)
	}
	ok := newArr(vm, newArr(vm, newArr(vm, num(1))))
	if got := fastJSON(t, vm, ok); got != "[[[1]]]" {
		t.Errorf("within depth: got %s", got)
	}
}

func TestFastRevisitBudget(t *testing.T) {
	vm := NewVM()
	shared := newObj(vm, kv{"x", num(1)})
	items := make([]value.Value, revisits+1)
	for i := range items {
		items[i] = shared
	}
	big := newArr(vm, items...)
	if r := mustFast(t, vm, big); r.Kind != FastWalkNeeded {
		t.Fatal("revisits past the budget took the fast path")
	}
	small := newArr(vm, items[:revisits]...)
	if r := mustFast(t, vm, small); r.Kind != FastJSON {
		t.Fatal("revisits within the budget needed the walk")
	}
	got := result(t, vm, big)
	if !strings.HasPrefix(got, `[{"x":1},{"x":1},`) || strings.Count(got, `{"x":1}`) != len(items) {
		t.Errorf("walk result: %.60s...", got)
	}
}

func TestFastWalkFallbacks(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"a", num(1)})
	getter(vm, o, "b", num(2))
	if r := mustFast(t, vm, newArr(vm, o)); r.Kind != FastWalkNeeded {
		t.Error("program getter took the fast path")
	}
	p := fulfilled(vm, num(1))
	if r := mustFast(t, vm, newObj(vm, kv{"p", p})); r.Kind != FastWalkNeeded {
		t.Error("promise took the fast path")
	}
	// A toJSON getter on the prototype chain.
	proto := vm.NewObject()
	vm.DefineAccessorHalf(proto, vm.Names.ToJSON, false, constFn(vm, value.Undef()), false)
	child := value.ObjVal(vm.Alloc(object.NewObj(&proto, &object.KindOrdinary{})))
	if r := mustFast(t, vm, child); r.Kind != FastWalkNeeded {
		t.Error("toJSON getter took the fast path")
	}
	// A program toJSON.
	withToJSON := newObj(vm, kv{"toJSON", constFn(vm, num(9))})
	if r := mustFast(t, vm, withToJSON); r.Kind != FastWalkNeeded {
		t.Error("program toJSON took the fast path")
	}
	if got := result(t, vm, withToJSON); got != "9" {
		t.Errorf("walk: got %s", got)
	}
}

func TestFastToJSONReadThrows(t *testing.T) {
	vm := NewVM()
	// A built-in accessor that refuses the receiver fails the read.
	proto := vm.NewObject()
	vm.DefineBuiltinAccessor(proto, vm.Names.ToJSON)
	o := value.ObjVal(vm.Alloc(object.NewObj(&proto, &object.KindOrdinary{})))
	if _, err := Fast(vm, o); err == nil {
		t.Error("a refused toJSON read did not fail")
	}
}

func TestFastExotic(t *testing.T) {
	vm := NewVM()
	bytes := value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindBytes{})))
	params := value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindSearchParams{Data: &object.SearchParamsData{List: [][2]string{{"a", "1"}}}})))
	headers := value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindHeaders{Data: &object.HeaderList{}})))

	// Without the hook, each is an empty object.
	if r := mustFast(t, vm, bytes); r.Kind != FastWalkNeeded {
		t.Error("bytes took the fast path")
	}
	if got := fastJSON(t, vm, params); got != "{}" {
		t.Errorf("params without hook: got %s", got)
	}
	if got := result(t, vm, bytes); got != "{}" {
		t.Errorf("bytes walk without hook: got %s", got)
	}

	var seen []bool
	vm = NewVM()
	bytes = value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindBytes{})))
	params = value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindSearchParams{Data: &object.SearchParamsData{}})))
	headers = value.ObjVal(vm.Alloc(object.NewObj(&vm.Realm.ObjectProto, &object.KindHeaders{Data: &object.HeaderList{}})))
	vm.ExoticJSONValue = func(vm *VM, v value.Value, boundary bool) Result {
		seen = append(seen, boundary)
		switch vm.Heap[v.Obj].Kind.(type) {
		case *object.KindSearchParams:
			return OkResult(newObj(vm, kv{"a", str(vm, "1")}, kv{"u", value.Undef()}, kv{"f", constFn(vm, num(1))}))
		case *object.KindHeaders:
			return ErrResult(vm.TypeError("no headers"))
		}
		return OkResult(value.Undef())
	}
	if got := fastJSON(t, vm, newArr(vm, params)); got != `[{"a":"1","f":<fn>}]` {
		t.Errorf("params: got %s", got)
	}
	if _, err := Fast(vm, newArr(vm, headers)); err == nil || errText(vm, err) != "TypeError: no headers" {
		t.Errorf("headers: got %v", err)
	}
	if r := mustFast(t, vm, newArr(vm, bytes)); r.Kind != FastWalkNeeded {
		t.Error("bytes took the fast path")
	}
	if len(seen) != 3 || !seen[0] || !seen[1] || !seen[2] {
		t.Errorf("hook calls: %v", seen)
	}
	// Through the walk: bytes cross as {}, params by the hook, headers fail.
	if got := result(t, vm, newArr(vm, bytes, params, value.SymVal(object.SymIterator))); got != `[{},{"a":"1","f":<fn>},{}]` {
		t.Errorf("walk: got %s", got)
	}
	vm.ProgramOutcome = Optional[Result]{}
	vm.ExoticJSONValue = func(vm *VM, _ value.Value, _ bool) Result { return ErrResult(vm.TypeError("bad")) }
	if got := result(t, vm, newArr(vm, fulfilled(vm, num(1)), bytes)); got != "!TypeError: bad" {
		t.Errorf("walk bytes hook error: got %s", got)
	}
	vm.ProgramOutcome = Optional[Result]{}
	if got := result(t, vm, newArr(vm, fulfilled(vm, num(1)), headers)); got != "!TypeError: bad" {
		t.Errorf("walk headers hook error: got %s", got)
	}
}

// ---------------------------------------------------------------------------
// ProgramResult, Start, Advance, and the walk
// ---------------------------------------------------------------------------

func TestProgramResultFast(t *testing.T) {
	vm := NewVM()
	v := newObj(vm, kv{"a", num(1)})
	if got := result(t, vm, v); got != `{"a":1}` {
		t.Errorf("got %s", got)
	}
	if o := vm.ProgramOutcome.Val; o.Threw || o.Value != v {
		t.Errorf("outcome %v", o)
	}
	vm = NewVM()
	if got := result(t, vm, value.Undef()); got != "null" {
		t.Errorf("undefined: got %s", got)
	}
}

func TestProgramResultToJSON(t *testing.T) {
	vm := NewVM()
	var keys []string
	toJSON := fn(vm, "toJSON", func(vm *VM, this value.Value, args []value.Value, _ value.Id) Result {
		k := Arg(args, 0)
		keys = append(keys, vm.Text(k.Str))
		return OkResult(str(vm, "T"+vm.Text(k.Str)))
	})
	inner := newObj(vm, kv{"toJSON", toJSON})
	root := newObj(vm, kv{"x", inner}, kv{"list", newArr(vm, inner)})
	if got, want := result(t, vm, root), `{"x":"Tx","list":["T0"]}`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if strings.Join(keys, ",") != "x,0" {
		t.Errorf("keys %v", keys)
	}
	if vm.FuelCount == 0 {
		t.Error("the walk spent no fuel")
	}
	if len(vm.Stack) != 0 || vm.FrameDepth() != 0 {
		t.Errorf("stack %d, frames %d left", len(vm.Stack), vm.FrameDepth())
	}
	// The root's key is the empty string.
	vm = NewVM()
	keys = nil
	toJSON = fn(vm, "toJSON", func(vm *VM, _ value.Value, args []value.Value, _ value.Id) Result {
		keys = append(keys, vm.Text(Arg(args, 0).Str))
		return OkResult(newObj(vm, kv{"done", value.BoolVal(true)}))
	})
	if got := result(t, vm, newObj(vm, kv{"toJSON", toJSON})); got != `{"done":true}` {
		t.Errorf("root: got %s", got)
	}
	if len(keys) != 1 || keys[0] != "" {
		t.Errorf("root keys %q", keys)
	}
}

func TestProgramResultToJSONPromise(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	root := newObj(vm, kv{"toJSON", constFn(vm, value.ObjVal(p))})
	// What a toJSON returns is not awaited: a promise crosses as its own
	// keys.
	if got := result(t, vm, newArr(vm, root)); got != "[{}]" {
		t.Errorf("got %s", got)
	}
}

func TestProgramResultToJSONThrows(t *testing.T) {
	vm := NewVM()
	boom := fn(vm, "toJSON", func(vm *VM, _ value.Value, _ []value.Value, _ value.Id) Result {
		return ErrResult(vm.RangeError("nope"))
	})
	root := newArr(vm, num(1), newObj(vm, kv{"toJSON", boom}))
	if got := result(t, vm, root); got != "!RangeError: nope" {
		t.Errorf("got %s", got)
	}
	if vm.ResultData.Ok {
		t.Error("a failed walk left result data")
	}
}

func TestProgramResultGetters(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"a", num(1)})
	getter(vm, o, "b", num(2))
	pending := vm.NewPromise()
	getter(vm, o, "c", value.ObjVal(pending))
	if err := ProgramResult(vm, newArr(vm, o)); err != nil {
		t.Fatal(err)
	}
	vm.DrainJobs()
	if got := outcomeText(t, vm); got != "<pending>" {
		t.Fatalf("before settling: %s", got)
	}
	vm.Fulfill(pending, str(vm, "late"))
	vm.DrainJobs()
	if got, want := outcomeText(t, vm), `[{"a":1,"b":2,"c":"late"}]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	// A getter that throws fails the walk.
	vm = NewVM()
	o = newObj(vm)
	vm.DefineAccessorHalf(o.Obj, vm.Strings.Intern("bad"), false, fn(vm, "g", func(vm *VM, _ value.Value, _ []value.Value, _ value.Id) Result {
		return ErrResult(vm.TypeError("getter"))
	}), true)
	if got := result(t, vm, o); got != "!TypeError: getter" {
		t.Errorf("throwing getter: got %s", got)
	}
}

func TestProgramResultPromises(t *testing.T) {
	vm := NewVM()
	p1 := vm.NewPromise()
	root := newObj(vm,
		kv{"arr", newArr(vm, fulfilled(vm, num(1)), value.ObjVal(p1))},
		kv{"obj", newObj(vm, kv{"p", fulfilled(vm, newArr(vm, str(vm, "deep")))})},
		kv{"set", newSet(vm, fulfilled(vm, value.BoolVal(true)))},
		kv{"u", fulfilled(vm, value.Undef())},
		kv{"f", fulfilled(vm, constFn(vm, num(1)))},
	)
	if err := ProgramResult(vm, root); err != nil {
		t.Fatal(err)
	}
	vm.DrainJobs()
	if got := outcomeText(t, vm); got != "<pending>" {
		t.Fatalf("before settling: %s", got)
	}
	vm.Fulfill(p1, num(2))
	vm.DrainJobs()
	want := `{"arr":[1,2],"obj":{"p":["deep"]},"set":[true]}`
	if got := outcomeText(t, vm); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	// A rejection fails the result.
	vm = NewVM()
	if got := result(t, vm, newArr(vm, rejected(vm, vm.TypeError("rej")))); got != "!TypeError: rej" {
		t.Errorf("rejected: got %s", got)
	}
	// A promise root is awaited first.
	vm = NewVM()
	if got := result(t, vm, fulfilled(vm, newObj(vm, kv{"p", fulfilled(vm, num(3))}))); got != `{"p":3}` {
		t.Errorf("root promise: got %s", got)
	}
	vm = NewVM()
	if got := result(t, vm, rejected(vm, vm.TypeError("root"))); got != "!TypeError: root" {
		t.Errorf("rejected root: got %s", got)
	}
	// A thenable root is adopted.
	vm = NewVM()
	then := fn(vm, "then", func(vm *VM, _ value.Value, args []value.Value, _ value.Id) Result {
		return vm.Call(Arg(args, 0), []value.Value{num(7)})
	})
	if got := result(t, vm, newObj(vm, kv{"then", then})); got != "7" {
		t.Errorf("thenable root: got %s", got)
	}
	// A then getter makes a thenable too.
	vm = NewVM()
	o := newObj(vm)
	getter(vm, o, "then", value.Undef())
	if !thenable(vm, o) {
		t.Error("then getter is not thenable")
	}
	ns := value.ObjVal(vm.Alloc(object.NewObj(nil, &object.KindNamespace{Path: object.NsPath{Parent: object.NsPathRoot}})))
	if thenable(vm, ns) || thenable(vm, num(1)) {
		t.Error("namespace or number is thenable")
	}
}

func TestProgramResultSession(t *testing.T) {
	vm := NewVM()
	vm.SessionActive = true
	exports := newObj(vm, kv{"f", constFn(vm, num(1))})
	if err := ProgramResult(vm, exports); err != nil {
		t.Fatalf("ProgramResult: %s", errText(vm, err))
	}
	if r := vm.DrainJobs(); r.Threw {
		t.Fatalf("DrainJobs threw %s", valueErrText(vm, r.Value))
	}
	if !vm.SessionExports.Ok || vm.SessionExports.Val != exports {
		t.Fatal("exports not kept")
	}
	if o := vm.ProgramOutcome.Val; o.Threw || o.Value.Kind != value.KindUndef {
		t.Errorf("outcome %v", o)
	}
	if vm.ResultData.Ok {
		t.Error("exports crossed")
	}
	// Once the exports are kept, later results cross.
	vm.ProgramOutcome = Optional[Result]{}
	if got := result(t, vm, num(4)); got != "4" {
		t.Errorf("after exports: got %s", got)
	}
	// A promised session result is awaited, then kept.
	vm = NewVM()
	vm.SessionActive = true
	exports = newObj(vm, kv{"x", num(1)})
	if got := result(t, vm, fulfilled(vm, exports)); got != "null" {
		t.Errorf("awaited exports: got %s", got)
	}
	if !vm.SessionExports.Ok || vm.SessionExports.Val != exports {
		t.Error("awaited exports not kept")
	}
}

func TestProgramResultFatal(t *testing.T) {
	vm := NewVM()
	o := newObj(vm)
	vm.Define(o.Obj, vm.Strings.Intern("self"), o)
	vm.Fatal = Some(value.Null())
	if err := ProgramResult(vm, o); err == nil || errText(vm, err) != "TypeError: "+circularMessage {
		t.Fatalf("fast path: got %v", err)
	}
	if vm.ProgramOutcome.Ok {
		t.Error("a fatal error became the outcome")
	}
	// In the walk, called from a frame.
	vm = NewVM()
	vm.Fatal = Some(value.Null())
	boom := fn(vm, "toJSON", func(vm *VM, _ value.Value, _ []value.Value, _ value.Id) Result {
		return ErrResult(vm.TypeError("fatal"))
	})
	if err := ProgramResult(vm, newObj(vm, kv{"toJSON", boom})); err == nil || errText(vm, err) != "TypeError: fatal" {
		t.Fatalf("frame: got %v", err)
	}
	// In a job, the reaction's throw stops the queue.
	vm = NewVM()
	vm.Fatal = Some(value.Null())
	if err := ProgramResult(vm, newArr(vm, rejected(vm, vm.TypeError("late")))); err != nil {
		t.Fatal(err)
	}
	if r := vm.DrainJobs(); !r.Threw || valueErrText(vm, r.Value) != "TypeError: late" {
		t.Errorf("job: got %v", r)
	}
}

func TestAdvanceNotRunning(t *testing.T) {
	vm := NewVM()
	id := vm.NewObject()
	if err := Advance(vm, id, nil); err == nil || errText(vm, err) != "TypeError: "+notRunningMessage {
		t.Errorf("got %v", err)
	}
	// An ended walk is no longer running.
	id = Start(vm, []value.Value{num(1)})
	if err := Advance(vm, id, nil); err != nil {
		t.Fatal(err)
	}
	if got := outcomeText(t, vm); got != "1" {
		t.Errorf("got %s", got)
	}
	if _, ok := crossOf(vm, id); ok {
		t.Error("an ended walk still runs")
	}
	if err := Advance(vm, id, nil); err == nil {
		t.Error("an ended walk advanced")
	}
}

func TestStartMultipleRoots(t *testing.T) {
	vm := NewVM()
	id := Start(vm, []value.Value{num(1), newArr(vm, num(2))})
	c, ok := crossOf(vm, id)
	if !ok || len(c.Roots) != 2 || len(c.Crossed) != 0 || cap(c.Crossed) != 2 {
		t.Fatalf("cross %+v", c)
	}
	if !Opaque(vm.Heap[id].Kind) || vm.Heap[id].Proto != nil {
		t.Error("the walk is not an opaque object")
	}
	if err := Advance(vm, id, nil); err != nil {
		t.Fatal(err)
	}
	// The last root's JSON is the result.
	if got := outcomeText(t, vm); got != "[2]" {
		t.Errorf("got %s", got)
	}
}

func TestCrossFrameStep(t *testing.T) {
	vm := NewVM()
	vm.push(value.Undef())
	vm.push(value.Undef())
	base := len(vm.Stack)
	for range 5 {
		vm.push(value.Undef())
	}
	fr := Frame{Op: NativeOpCallbacks, Sub: SubCross, base: base, size: 5}
	step, err := CrossFrameStep(vm, fr, StartInput())
	if err != nil || step.Kind != StepDone {
		t.Errorf("no walk: %v %v", step, err)
	}
	// A frame entered to run its walk from where it is.
	id := Start(vm, []value.Value{newArr(vm, num(1))})
	fr.Set(vm, crossSlotCross, value.ObjVal(id))
	fr.SetIndex(vm, crossSlotPhase, 1)
	if step, err = CrossFrameStep(vm, fr, StartInput()); err != nil || step.Kind != StepDone {
		t.Fatalf("run: %v %v", step, err)
	}
	if got := outcomeText(t, vm); got != "[1]" {
		t.Errorf("got %s", got)
	}
	// Finished early with a value it awaited.
	vm.ProgramOutcome = Optional[Result]{}
	p := vm.NewPromise()
	id = Start(vm, []value.Value{newArr(vm, value.ObjVal(p))})
	if err := Advance(vm, id, nil); err != nil {
		t.Fatal(err)
	}
	vm.Jobs = nil
	fr.Set(vm, crossSlotCross, value.ObjVal(id))
	if step, err = CrossFrameStep(vm, fr, FinishedInput(num(5))); err != nil || step.Kind != StepDone {
		t.Fatalf("finished: %v %v", step, err)
	}
	if got := outcomeText(t, vm); got != "[5]" {
		t.Errorf("finished: got %s", got)
	}
	vm.Stack = vm.Stack[:0]
}

func TestValuesActiveWalk(t *testing.T) {
	vm := NewVM()
	p := vm.NewPromise()
	arr := newArr(vm, num(1), value.ObjVal(p))
	root := newObj(vm, kv{"a", arr})
	id := Start(vm, []value.Value{root})
	if err := Advance(vm, id, nil); err != nil {
		t.Fatal(err)
	}
	c, ok := crossOf(vm, id)
	if !ok {
		t.Fatal("the walk ended")
	}
	if c.Waiting != WaitingValue || len(c.Stack) != 3 {
		t.Fatalf("waiting %d, stack %d", c.Waiting, len(c.Stack))
	}
	kinds := []StepKind{StepObject, StepArray, StepStart}
	for i, v := range c.Stack {
		if v.Step.Kind != kinds[i] || v.Depth != uint32(i) {
			t.Errorf("visit %d: kind %d depth %d", i, v.Step.Kind, v.Depth)
		}
	}
	// The root visit's holder holds the root under "".
	if c.Stack[0].Holder.Kind != value.KindObj || vm.Text(c.Stack[0].Key.Str) != "" {
		t.Error("root visit")
	}
	if c.Stack[1].Step.Len != 2 || c.Stack[1].Step.Index != 1 || vm.Text(c.Stack[2].Key.Str) != "1" {
		t.Errorf("array step %+v", c.Stack[1].Step)
	}
	if len(c.Ancestors) != 2 || c.Ancestors[0] != root || c.Ancestors[1] != arr {
		t.Errorf("ancestors %v", c.Ancestors)
	}

	vals := Values(c)
	has := func(v value.Value) bool {
		for _, x := range vals {
			if x == v {
				return true
			}
		}
		return false
	}
	wantVals := []value.Value{
		root, arr, c.Stack[0].Holder, c.Stack[1].Key,
		value.ObjVal(c.Stack[0].Step.Out), value.ObjVal(c.Stack[1].Step.Out),
		c.Stack[0].Step.Names[0], c.Stack[2].Key,
	}
	for _, v := range wantVals {
		if !has(v) {
			t.Errorf("Values misses %v", v)
		}
	}
	if want := 1 + 0 + 2 + (2 + 2 + 1) + (2 + 2) + 2; len(vals) != want {
		t.Errorf("Values has %d values, want %d", len(vals), want)
	}
	// The array's output holds what it crossed so far.
	if got := len(vm.Heap[c.Stack[1].Step.Out].Kind.(*object.KindArray).Items); got != 1 {
		t.Errorf("output items %d", got)
	}
	vm.Fulfill(p, num(2))
	vm.DrainJobs()
	if got := outcomeText(t, vm); got != `{"a":[1,2]}` {
		t.Errorf("got %s", got)
	}
}

func TestValuesOrder(t *testing.T) {
	v := func(n float64) value.Value { return value.NumVal(n) }
	c := &Cross{
		Roots:     []value.Value{v(1)},
		Crossed:   []value.Value{v(2)},
		Ancestors: []value.Value{v(3)},
		Stack: []Visit{
			{Holder: v(4), Key: v(5)},
			{Holder: v(6), Key: v(7), Step: Step{Kind: StepArray, Target: v(8), Out: 9}},
			{Holder: v(10), Key: v(11), Step: Step{Kind: StepObject, Target: v(12), Out: 13, Names: []value.Value{v(14), v(15)}}},
		},
	}
	got := Values(c)
	want := []value.Value{v(1), v(2), v(3), v(4), v(5), v(6), v(7), v(8), value.ObjVal(9), v(10), v(11), v(12), value.ObjVal(13), v(14), v(15)}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("value %d: got %v, want %v", i, got[i], want[i])
		}
	}
	if len(Values(&Cross{})) != 0 {
		t.Error("an empty walk holds values")
	}
}

func TestWalkFuel(t *testing.T) {
	vm := NewVM()
	p := fulfilled(vm, num(1))
	if got := result(t, vm, newArr(vm, newArr(vm, p))); got != "[[1]]" {
		t.Fatalf("got %s", got)
	}
	// Root: 1+1+50; array: 50+1+50+50; inner array: 50+1+50+50; the
	// resumption: 50 + 2*(1+50); the returns: 1 owed + 1 + 1 per level, and
	// the roots' loop 1.
	if vm.FuelCount == 0 {
		t.Error("no fuel spent")
	}
	before := vm.FuelCount
	vm.ProgramOutcome = Optional[Result]{}
	result(t, vm, newObj(vm, kv{"toJSON", constFn(vm, num(1))}))
	if vm.FuelCount <= before {
		t.Error("toJSON walk spent no fuel")
	}
}

func TestWalkMaxDepth(t *testing.T) {
	vm := NewVM()
	vm.MaxValueDepth = 2
	deep := newArr(vm, newArr(vm, newArr(vm, newArr(vm, fulfilled(vm, num(1))))))
	if got := result(t, vm, deep); got != "!RangeError: Value exceeds the maximum depth of 2." {
		t.Errorf("got %s", got)
	}
}

func TestWalkCircularAndBigInt(t *testing.T) {
	vm := NewVM()
	o := newObj(vm, kv{"p", fulfilled(vm, num(1))})
	vm.Define(o.Obj, vm.Strings.Intern("self"), o)
	if got := result(t, vm, o); got != "!TypeError: "+circularMessage {
		t.Errorf("circular: got %s", got)
	}
	vm = NewVM()
	b := vm.AllocBigInt(bigOf(1))
	if got := result(t, vm, newArr(vm, fulfilled(vm, num(1)), b)); got != "!TypeError: "+bigIntJSONMessage {
		t.Errorf("bigint: got %s", got)
	}
}

func TestWalkValues(t *testing.T) {
	vm := NewVM()
	vm.TranslateFunctions = TranslateFunctionsMarker
	e := vm.TypeError("bad")
	proto := vm.Strings.Intern("__proto__")
	o := newObj(vm, kv{"p", fulfilled(vm, num(1))})
	vm.Heap[o.Obj].Props.PushNew(proto, num(1), object.FlagDefault)
	v := newArr(vm,
		o,
		num(math.NaN()),
		value.Undef(),
		value.Null(),
		str(vm, "s"),
		constFn(vm, num(1)),
		value.SymVal(object.SymIterator),
		e,
		newSet(vm, num(1)),
	)
	want := `[{"p":1},null,null,null,"s",<fn>,{},{"name":"TypeError","message":"bad"},[1]]`
	if got := result(t, vm, v); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	vm = NewVM()
	v = newObj(vm, kv{"p", fulfilled(vm, num(1))}, kv{"f", constFn(vm, num(1))}, kv{"u", value.Undef()})
	if got := result(t, vm, v); got != `{"p":1}` {
		t.Errorf("omitted: got %s", got)
	}
}

func TestReactionCross(t *testing.T) {
	r := CrossReaction(7)
	if r.Kind != ReactionCross || r.Target != 7 {
		t.Errorf("got %+v", r)
	}
	vm := NewVM()
	// A reaction on what is no walk fails the job.
	got := vm.runReaction(CrossReaction(vm.NewObject()), OkResult(value.Undef()))
	if !got.Threw {
		t.Error("a cross reaction on an object did not fail")
	}
}

// ---------------------------------------------------------------------------
// WaitAsync
// ---------------------------------------------------------------------------

// recorder is a callee that records its calls.
type recorder struct {
	calls [][]value.Value
	ret   Result
}

func (r *recorder) fn(vm *VM) value.Value {
	return fn(vm, "hostFn", func(_ *VM, _ value.Value, args []value.Value, _ value.Id) Result {
		r.calls = append(r.calls, append([]value.Value(nil), args...))
		return r.ret
	})
}

// state returns a promise's state and value.
func state(vm *VM, p value.Id) (object.PromiseStateKind, value.Value) {
	d := vm.promiseData(p)
	return d.State.Kind, d.State.Value
}

func TestWaitAsyncSingle(t *testing.T) {
	vm := NewVM()
	rec := &recorder{ret: OkResult(num(10))}
	p1 := vm.NewPromise()
	out := vm.NewPromise()
	WaitAsync(vm, []value.Value{value.ObjVal(p1)}, rec.fn(vm), []value.Value{num(1), str(vm, "a")}, out)
	vm.DrainJobs()
	if len(rec.calls) != 0 || !vm.IsPending(out) {
		t.Fatal("called before the promise settled")
	}
	vm.Fulfill(p1, num(0))
	fuel := vm.FuelCount
	vm.DrainJobs()
	if len(rec.calls) != 1 || len(rec.calls[0]) != 2 || rec.calls[0][0] != num(1) {
		t.Fatalf("calls %v", rec.calls)
	}
	if k, v := state(vm, out); k != object.PromiseFulfilled || v != num(10) {
		t.Errorf("out %d %v", k, v)
	}
	if vm.FuelCount-fuel != 1+NativeFuel {
		t.Errorf("fuel %d", vm.FuelCount-fuel)
	}
	// Nothing to wait for does nothing.
	WaitAsync(vm, nil, rec.fn(vm), nil, out)
	if len(vm.Jobs) != 0 {
		t.Error("an empty wait queued jobs")
	}
}

func TestWaitAsyncMultiple(t *testing.T) {
	vm := NewVM()
	rec := &recorder{ret: OkResult(fulfilled(vm, str(vm, "done")))}
	p1, p2 := vm.NewPromise(), vm.NewPromise()
	out := vm.NewPromise()
	WaitAsync(vm, []value.Value{value.ObjVal(p1), value.ObjVal(p2), num(3)}, rec.fn(vm), nil, out)
	// The second is not awaited before the first settles.
	vm.Fulfill(p2, num(2))
	vm.DrainJobs()
	if len(rec.calls) != 0 {
		t.Fatal("called early")
	}
	vm.Fulfill(p1, num(1))
	vm.DrainJobs()
	if len(rec.calls) != 1 {
		t.Fatalf("calls %d", len(rec.calls))
	}
	// The result promise is adopted.
	if k, v := state(vm, out); k != object.PromiseFulfilled || v.Kind != value.KindStr || vm.Text(v.Str) != "done" {
		t.Errorf("out %d %v", k, v)
	}
}

func TestWaitAsyncRejection(t *testing.T) {
	vm := NewVM()
	rec := &recorder{ret: OkResult(num(1))}
	p1, p2 := vm.NewPromise(), vm.NewPromise()
	out := vm.NewPromise()
	WaitAsync(vm, []value.Value{value.ObjVal(p1), value.ObjVal(p2)}, rec.fn(vm), nil, out)
	reason := str(vm, "why")
	vm.Reject(p1, reason)
	vm.DrainJobs()
	if len(rec.calls) != 0 {
		t.Error("called after a rejection")
	}
	if k, v := state(vm, out); k != object.PromiseRejected || v != reason {
		t.Errorf("out %d %v", k, v)
	}
	if len(vm.promiseData(p2).Reactions) != 0 {
		t.Error("the second promise was awaited")
	}
}

func TestWaitAsyncNamespace(t *testing.T) {
	vm := NewVM()
	ns := value.ObjVal(vm.Alloc(object.NewObj(nil, &object.KindNamespace{Path: object.NsPath{Parent: 0, Name: vm.Strings.Intern("f")}})))
	var gotNS value.Id
	var gotArgs []value.Value
	vm.CallNamespace = func(vm *VM, id value.Id, args []value.Value, callee value.Value) Result {
		gotNS, gotArgs = id, args
		if callee != ns {
			t.Error("callee is not the namespace")
		}
		return OkResult(num(5))
	}
	out := vm.NewPromise()
	WaitAsync(vm, []value.Value{fulfilled(vm, num(0))}, ns, []value.Value{num(9)}, out)
	fuel := vm.FuelCount
	vm.DrainJobs()
	if gotNS != ns.Obj || len(gotArgs) != 1 || gotArgs[0] != num(9) {
		t.Errorf("namespace call %d %v", gotNS, gotArgs)
	}
	if k, v := state(vm, out); k != object.PromiseFulfilled || v != num(5) {
		t.Errorf("out %d %v", k, v)
	}
	if vm.FuelCount-fuel != 1 {
		t.Errorf("a namespace call cost fuel: %d", vm.FuelCount-fuel)
	}
	// Without the hook, the namespace's call fails.
	vm.CallNamespace = nil
	out = vm.NewPromise()
	WaitAsync(vm, []value.Value{fulfilled(vm, num(0))}, ns, nil, out)
	vm.DrainJobs()
	if k, _ := state(vm, out); k != object.PromiseRejected {
		t.Error("namespace call without its host succeeded")
	}
}

func TestWaitAsyncCalleeThrows(t *testing.T) {
	vm := NewVM()
	thrown := str(vm, "boom")
	rec := &recorder{ret: ErrResult(thrown)}
	out := vm.NewPromise()
	WaitAsync(vm, []value.Value{fulfilled(vm, num(0))}, rec.fn(vm), nil, out)
	vm.DrainJobs()
	if k, v := state(vm, out); k != object.PromiseRejected || v != thrown {
		t.Errorf("out %d %v", k, v)
	}
	// A fatal throw stops the run.
	vm.Fatal = Some(value.Null())
	out = vm.NewPromise()
	WaitAsync(vm, []value.Value{fulfilled(vm, num(0))}, rec.fn(vm), nil, out)
	if r := vm.DrainJobs(); !r.Threw || r.Value != thrown {
		t.Errorf("fatal: got %v", r)
	}
	if !vm.IsPending(out) {
		t.Error("a fatal throw settled the call")
	}
	// A state without its promise is left alone.
	state := vm.NewArray([]value.Value{newArr(vm)})
	if err := Advance(vm, state, &Result{}); err != nil {
		t.Error(err)
	}
}

// ---------------------------------------------------------------------------
// WaitSync, WaitStep, Park
// ---------------------------------------------------------------------------

func TestWaitSyncParks(t *testing.T) {
	vm := NewVM()
	vm.Parkable = func(*VM) (uint32, bool) { return 7, true }
	type resumed struct {
		c       uint32
		outcome Result
	}
	var resumes []resumed
	vm.ResumeCoroutine = func(_ *VM, c uint32, outcome Result) Result {
		resumes = append(resumes, resumed{c, outcome})
		return OkResult(value.Undef())
	}
	rec := &recorder{ret: OkResult(num(42))}
	p1, p2 := fulfilled(vm, num(1)), fulfilled(vm, num(2))
	r := WaitSync(vm, []value.Value{p1, p2}, rec.fn(vm), []value.Value{str(vm, "x")})
	if r.Threw || r.Value != num(42) {
		t.Fatalf("got %v", r)
	}
	if len(rec.calls) != 1 || len(rec.calls[0]) != 1 {
		t.Fatalf("calls %v", rec.calls)
	}
	if !vm.Park || vm.ParkCoroutine != 7 {
		t.Errorf("park %v %d", vm.Park, vm.ParkCoroutine)
	}
	// The result is left on the stack, as an instruction expects.
	if len(vm.Stack) != 1 || vm.Stack[0].Get() != num(42) {
		t.Errorf("stack %v", vm.Stack)
	}
	vm.DrainJobs()
	if len(resumes) != 2 || resumes[0].c != 7 || resumes[0].outcome.Value != num(1) || resumes[1].outcome.Value != num(2) {
		t.Errorf("resumes %v", resumes)
	}
}

// waitFrame pushes a synchronous wait's frame for stepping by hand.
func waitFrame(vm *VM, promises []value.Value, callee value.Value, args []value.Value) Frame {
	vm.push(value.Undef())
	vm.push(value.Undef())
	base := len(vm.Stack)
	slots := []value.Value{
		value.ObjVal(vm.NewArray(promises)), callee, value.ObjVal(vm.NewArray(args)),
		num(0), num(0), num(0),
	}
	for _, s := range slots {
		vm.push(s)
	}
	return Frame{Op: NativeOpCallbacks, Sub: SubHostWait, base: base, size: len(slots)}
}

func TestWaitStepByHand(t *testing.T) {
	vm := NewVM()
	vm.Parkable = func(*VM) (uint32, bool) { return 3, true }
	rec := &recorder{ret: OkResult(num(8))}
	p1, p2 := vm.NewPromise(), vm.NewPromise()
	fr := waitFrame(vm, []value.Value{value.ObjVal(p1), value.ObjVal(p2)}, rec.fn(vm), []value.Value{num(1)})

	// Start: awaits the first promise and calls Park.
	step, err := WaitStep(vm, fr, StartInput())
	if err != nil || step.Kind != StepCall || step.Argc != 0 {
		t.Fatalf("start: %v %v", step, err)
	}
	if fr.Index(vm, waitSlotCoroutine) != 3 || fr.Index(vm, waitSlotPhase) != waitPhaseParked || fr.Index(vm, waitSlotIndex) != 0 {
		t.Error("start slots")
	}
	if len(vm.promiseData(p1).Reactions) != 1 {
		t.Error("the first promise is not awaited")
	}
	if r := vm.callFromStack(step.Argc); r.Threw || !vm.Park || vm.ParkCoroutine != 3 {
		t.Fatalf("park: %v %v %d", r, vm.Park, vm.ParkCoroutine)
	}

	// The first settled: on to the second.
	vm.Park = false
	fuel := vm.FuelCount
	step, err = WaitStep(vm, fr, ReturnedInput(num(1)))
	if err != nil || step.Kind != StepCall || fr.Index(vm, waitSlotIndex) != 1 || vm.FuelCount-fuel != 1 {
		t.Fatalf("second: %v %v", step, err)
	}
	vm.callFromStack(step.Argc)
	if len(vm.promiseData(p2).Reactions) != 1 {
		t.Error("the second promise is not awaited")
	}

	// The second settled: the call is made again.
	step, err = WaitStep(vm, fr, FinishedInput(num(2)))
	if err != nil || step.Kind != StepCall || step.Argc != 1 || fr.Index(vm, waitSlotPhase) != waitPhaseRecalled {
		t.Fatalf("recall: %v %v", step, err)
	}
	r := vm.callFromStack(step.Argc)
	if r.Value != num(8) || len(rec.calls) != 1 || rec.calls[0][0] != num(1) {
		t.Fatalf("recall result %v, calls %v", r, rec.calls)
	}
	step, err = WaitStep(vm, fr, ReturnedInput(r.Value))
	if err != nil || step.Kind != StepDone || step.Value != num(8) {
		t.Errorf("done: %v %v", step, err)
	}
}

func TestWaitStepRejection(t *testing.T) {
	vm := NewVM()
	vm.Parkable = func(*VM) (uint32, bool) { return 1, true }
	rec := &recorder{ret: OkResult(num(1))}
	fr := waitFrame(vm, []value.Value{value.ObjVal(vm.NewPromise())}, rec.fn(vm), nil)
	step, err := WaitStep(vm, fr, StartInput())
	if err != nil {
		t.Fatal(err)
	}
	vm.callFromStack(step.Argc)
	reason := str(vm, "rejected")
	_, err = WaitStep(vm, fr, ThrewInput(reason))
	var thrown *Thrown
	if !errors.As(err, &thrown) || thrown.Value != reason {
		t.Errorf("got %v", err)
	}
	if len(rec.calls) != 0 {
		t.Error("called after a rejection")
	}
	// What the recalled function throws is thrown too.
	fr.SetIndex(vm, waitSlotPhase, waitPhaseRecalled)
	if _, err = WaitStep(vm, fr, ThrewInput(reason)); err == nil {
		t.Error("recalled throw lost")
	}
	// Through the loop, a recalled function's throw is the wait's.
	vm = NewVM()
	vm.Parkable = func(*VM) (uint32, bool) { return 1, true }
	rec = &recorder{ret: ErrResult(str(vm, "again"))}
	r := WaitSync(vm, []value.Value{fulfilled(vm, num(1))}, rec.fn(vm), nil)
	if !r.Threw || vm.Text(r.Value.Str) != "again" {
		t.Errorf("got %v", r)
	}
}

func TestWaitSyncNotParkable(t *testing.T) {
	vm := NewVM()
	rec := &recorder{}
	r := WaitSync(vm, []value.Value{fulfilled(vm, num(1))}, rec.fn(vm), nil)
	want := "InvalidDataError: hostFn(...) can't wait for a promise in its arguments here, in a callback or a generator; await it first."
	if !r.Threw || valueErrText(vm, r.Value) != want {
		t.Errorf("got %s", valueErrText(vm, r.Value))
	}
	vm.Parkable = func(*VM) (uint32, bool) { return 0, false }
	r = WaitSync(vm, []value.Value{fulfilled(vm, num(1))}, num(3), nil)
	if !r.Threw || !strings.HasPrefix(valueErrText(vm, r.Value), "InvalidDataError: function(...)") {
		t.Errorf("unnamed: got %s", valueErrText(vm, r.Value))
	}
	if len(rec.calls) != 0 || vm.Park {
		t.Error("a wait that cannot park ran")
	}
	if len(vm.Stack) != 0 {
		t.Errorf("stack %d", len(vm.Stack))
	}
}

func TestPark(t *testing.T) {
	vm := NewVM()
	id := vm.NewNative(Park, num(9), vm.Strings.InternStatic(""), 0)
	if r := vm.Call(value.ObjVal(id), nil); r.Threw || r.Value.Kind != value.KindUndef {
		t.Errorf("got %v", r)
	}
	if !vm.Park || vm.ParkCoroutine != 9 {
		t.Errorf("park %v %d", vm.Park, vm.ParkCoroutine)
	}
	vm = NewVM()
	id = vm.NewNative(Park, value.Undef(), vm.Strings.InternStatic(""), 0)
	Park(vm, value.Undef(), nil, id)
	if vm.Park {
		t.Error("parked without a coroutine")
	}
}

// ---------------------------------------------------------------------------
// Host-call arguments
// ---------------------------------------------------------------------------

func TestUncrossed(t *testing.T) {
	for _, k := range []string{"stack", "message", "constructor", "toString", "__proto__"} {
		if !Uncrossed(k) {
			t.Errorf("%s crosses", k)
		}
	}
	for _, k := range []string{"name", "cause", "code", "", "Stack"} {
		if Uncrossed(k) {
			t.Errorf("%s does not cross", k)
		}
	}
}

func TestHostErrorName(t *testing.T) {
	vm := NewVM()
	plain := vm.ErrorVal("Error", "m").Obj
	for _, name := range []string{"TypeError", "RangeError", "SyntaxError", "ReferenceError", "EvalError", "URIError", "AggregateError"} {
		if got := HostErrorName(vm, plain, name); got != name {
			t.Errorf("%s: got %s", name, got)
		}
	}
	if got := HostErrorName(vm, plain, "MyError"); got != "Error" {
		t.Errorf("inherited custom name: got %s", got)
	}
	own := vm.ErrorVal("Error", "m").Obj
	vm.Define(own, vm.Names.Name, str(vm, "MyError"))
	if got := HostErrorName(vm, own, "MyError"); got != "MyError" {
		t.Errorf("own name: got %s", got)
	}
	// ErrorVal gives an unknown kind its own name.
	custom := vm.ErrorVal("Custom", "m").Obj
	if got := HostErrorName(vm, custom, "Custom"); got != "Custom" {
		t.Errorf("own kind name: got %s", got)
	}
}

func TestOpaque(t *testing.T) {
	opaque := []object.Kind{
		&object.KindNamespace{}, &object.KindPromise{}, &object.KindGenerator{}, &object.KindAsyncGenerator{},
		&object.KindArrayIter{}, &object.KindMapIter{}, &object.KindStrIter{}, &object.KindListIter{},
		&object.KindExoticIter{}, &object.KindIterHelper{}, &object.KindAsyncFromSync{},
		&object.KindResolvers{}, &object.KindCombinator{}, &object.KindCross{},
	}
	for _, k := range opaque {
		if !Opaque(k) {
			t.Errorf("%T is not opaque", k)
		}
	}
	data := []object.Kind{
		&object.KindOrdinary{}, &object.KindArray{}, &object.KindError{}, &object.KindMap{}, &object.KindSet{},
		&object.KindDate{}, &object.KindBytes{}, &object.KindClosure{}, &object.KindNative{}, &object.KindUrl{},
	}
	for _, k := range data {
		if Opaque(k) {
			t.Errorf("%T is opaque", k)
		}
	}
}

func TestMarked(t *testing.T) {
	vm := NewVM()
	if Marked(vm) != nil {
		t.Error("marked under omit")
	}
	vm.TranslateFunctions = TranslateFunctionsMarker
	if d := Marked(vm); d == nil || d.Kind != DataFunctionMarker {
		t.Errorf("got %v", d)
	}
}

func TestStepFuncRegistered(t *testing.T) {
	for _, sub := range []uint16{SubCross, SubHostWait} {
		if _, ok := stepFunc(NativeOpCallbacks, sub); !ok {
			t.Errorf("sub %d not registered", sub)
		}
	}
	if _, ok := stepFunc(NativeOpSettle, SubCross); ok {
		t.Error("SubCross registered as a settle frame")
	}
}

// bigOf returns n as a big integer.
func bigOf(n int64) *big.Int { return big.NewInt(n) }

// TestCrossEdgeBranches covers fast-path rejections, container edge cases, and cross-walk errors.
func TestCrossEdgeBranches(t *testing.T) {
	vm := NewVM()

	// flat rejects a property with FlagAccessor even if object FlagAccessors is unset.
	o := vm.NewObject()
	vm.Heap[o].Props.PushNew(atom(vm, "a"), value.Undef(), object.FlagEnumerable|object.FlagAccessor)
	if _, ok := flat(vm, value.ObjVal(o)); ok {
		t.Error("flat accepted property with FlagAccessor")
	}

	// containerItems handles nil Set map and non-container kinds.
	nilSet := vm.Alloc(object.NewObj(idPtr(vm.Realm.ObjectProto), &object.KindSet{}))
	if items := containerItems(vm, nilSet); items != nil {
		t.Errorf("expected nil items for empty KindSet, got %v", items)
	}
	if items := containerItems(vm, o); items != nil {
		t.Errorf("expected nil items for ordinary object, got %v", items)
	}

	// plainJSON skips non-enumerable and symbol properties, and maps unrepresentable array elements to null.
	po := vm.NewObject()
	vm.Heap[po].Props.PushNew(atom(vm, "hidden"), num(1), 0)
	vm.Heap[po].Props.PushNew(object.SymIterator, num(2), object.FlagEnumerable)
	vm.Define(po, atom(vm, "ok"), num(3))
	if d, ok := plainJSON(vm, value.ObjVal(po)); !ok || len(d.Fields) != 1 || d.Fields[0].Key != "ok" {
		t.Errorf("plainJSON object: ok=%v d=%+v", ok, d)
	}
	pa := newArr(vm, num(1), value.Undef())
	if d, ok := plainJSON(vm, pa); !ok || len(d.Items) != 2 || d.Items[1].Kind != DataNull {
		t.Errorf("plainJSON array: ok=%v d=%+v", ok, d)
	}

	// crossOf returns false for out-of-range id.
	if _, ok := crossOf(vm, value.Id(len(vm.Heap)+10)); ok {
		t.Error("crossOf accepted out-of-range id")
	}

	// list returns nil for non-object and non-array.
	if list(vm, value.Null()) != nil {
		t.Error("list(null) != nil")
	}
	if list(vm, value.ObjVal(po)) != nil {
		t.Error("list(object) != nil")
	}

	// runCross depth limit exceeded.
	vm.MaxValueDepth = 1
	inner := vm.NewObject()
	vm.Define(inner, atom(vm, "k"), num(1))
	mid := vm.NewObject()
	vm.Define(mid, atom(vm, "m"), value.ObjVal(inner))
	outer := vm.NewObject()
	vm.Define(outer, atom(vm, "o"), value.ObjVal(mid))
	cid := Start(vm, []value.Value{value.ObjVal(outer)})
	if err := Advance(vm, cid, nil); err != nil {
		t.Fatalf("Advance depth fatal: %v", err)
	}
	if !vm.ProgramOutcome.Ok || !vm.ProgramOutcome.Val.Threw {
		t.Errorf("expected depth limit rejection, got %+v", vm.ProgramOutcome)
	}

	// runCross with throwing toJSON getter.
	vm2 := NewVM()
	boom := fn(vm2, "boom", func(vm *VM, _ value.Value, _ []value.Value, _ value.Id) Result {
		return ErrResult(vm.TypeError("boom"))
	})
	bad := vm2.NewObject()
	vm2.DefineAccessorHalf(bad, vm2.Names.ToJSON, false, boom, true)
	cid2 := Start(vm2, []value.Value{value.ObjVal(bad)})
	if err := Advance(vm2, cid2, nil); err != nil {
		t.Fatalf("Advance toJSON throw fatal: %v", err)
	}
	if !vm2.ProgramOutcome.Ok || !vm2.ProgramOutcome.Val.Threw {
		t.Errorf("expected toJSON getter throw, got %+v", vm2.ProgramOutcome)
	}
}
