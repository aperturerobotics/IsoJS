package hostfunc

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"sync/atomic"
	"testing"
)

func TestHostStringWellFormedAndSurrogates(t *testing.T) {
	// Verify well-formed UTF-8 and valid surrogate pair round-trips.
	s := NewHostString("hello 🌍")
	if !s.IsWellFormed() {
		t.Fatal("expected well-formed string")
	}
	if got, ok := s.AsStr(); !ok || got != "hello 🌍" {
		t.Fatalf("AsStr() = (%q, %v)", got, ok)
	}
	if got, ok := s.IntoString(); !ok || got != "hello 🌍" {
		t.Fatalf("IntoString() = (%q, %v)", got, ok)
	}
	if !s.EqualStr("hello 🌍") || s.EqualStr("other") {
		t.Fatal("EqualStr mismatch")
	}
	roundTrip := HostStringFromUTF16(s.ToUTF16())
	if !roundTrip.IsWellFormed() || !roundTrip.Equal(s) {
		t.Fatalf("UTF-16 round-trip failed: %v", roundTrip)
	}

	// Verify unpaired high and low surrogates retain UTF-16 units and convert lossily.
	ill := HostStringFromUTF16([]uint16{'a', 0xD800, 'b', 0xDC00})
	if ill.IsWellFormed() {
		t.Fatal("expected ill-formed HostString")
	}
	if _, ok := ill.AsStr(); ok {
		t.Fatal("AsStr should fail for ill-formed HostString")
	}
	if got := ill.ToStringLossy(); got != "a\uFFFDb\uFFFD" {
		t.Fatalf("ToStringLossy() = %q", got)
	}
	if ill.String() != ill.ToStringLossy() {
		t.Fatal("String() should match ToStringLossy()")
	}
	if !slices.Equal(ill.ToUTF16(), []uint16{'a', 0xD800, 'b', 0xDC00}) {
		t.Fatalf("ToUTF16() = %v", ill.ToUTF16())
	}
	if ill.Equal(s) || ill.EqualStr("a") {
		t.Fatal("ill-formed string should not equal well-formed string")
	}
	if !ill.Equal(HostStringFromUTF16([]uint16{'a', 0xD800, 'b', 0xDC00})) {
		t.Fatal("identical ill-formed strings should be equal")
	}
}

func TestTypedArrayOperations(t *testing.T) {
	// Reject byte slices whose length is not a multiple of element width.
	if ta, ok := NewTypedArray(TypedKindInt32, []byte{1, 2, 3}); ok || ta != nil {
		t.Fatal("expected NewTypedArray to fail on unaligned length")
	}

	// Verify Float32 construction, inspection, mutation, and copying.
	f32 := TypedArrayFromFloat32([]float32{1.5, -2.25})
	if f32.Kind() != TypedKindFloat32 || f32.Len() != 2 || f32.IsEmpty() || f32.ByteLen() != 8 {
		t.Fatalf("unexpected Float32Array metadata: kind=%v len=%d byteLen=%d", f32.Kind(), f32.Len(), f32.ByteLen())
	}
	if vals := f32.Values(); !slices.Equal(vals, []float64{1.5, -2.25}) {
		t.Fatalf("Values() = %v", vals)
	}
	f32.WithBytesMut(func(b []byte) {
		binary.LittleEndian.PutUint32(b[0:4], math.Float32bits(3.0))
	})
	if vals := f32.Values(); vals[0] != 3.0 {
		t.Fatalf("expected mutated value 3.0, got %v", vals[0])
	}
	if len(f32.ToVec()) != 8 {
		t.Fatalf("ToVec len = %d", len(f32.ToVec()))
	}

	// Exercise empty view and all TypedKind sizes/names/decoders.
	empty, ok := NewTypedArray(TypedKindUint8, nil)
	if !ok || !empty.IsEmpty() || empty.Len() != 0 {
		t.Fatal("expected empty Uint8Array")
	}
	kinds := []TypedKind{
		TypedKindArrayBuffer, TypedKindDataView, TypedKindInt8, TypedKindUint8,
		TypedKindUint8Clamped, TypedKindInt16, TypedKindUint16, TypedKindInt32,
		TypedKindUint32, TypedKindFloat32, TypedKindFloat64, TypedKindBigInt64,
		TypedKindBigUint64,
	}
	for _, k := range kinds {
		buf := make([]byte, k.Size())
		buf[0] = 1
		ta, ok := NewTypedArray(k, buf)
		if !ok || ta.Len() != 1 || ta.String() == "" {
			t.Fatalf("kind %v failed: ok=%v", k, ok)
		}
		_ = ta.Values()
	}
}

func TestHostValueAccessorsAndJSON(t *testing.T) {
	// Verify object lookup and typed scalar accessors.
	obj := ObjectValue(
		HostProperty{Key: NewHostString("name"), Value: StringValue("alice")},
		HostProperty{Key: NewHostString("age"), Value: NumberValue(30)},
		HostProperty{Key: NewHostString("skip"), Value: UndefinedValue()},
	)
	nameVal, ok := obj.Get("name")
	if !ok {
		t.Fatal("missing name property")
	}
	if s, ok := nameVal.AsStr(); !ok || s != "alice" {
		t.Fatalf("AsStr = (%q, %v)", s, ok)
	}
	if hs, ok := nameVal.AsHostString(); !ok || !hs.EqualStr("alice") {
		t.Fatalf("AsHostString = (%v, %v)", hs, ok)
	}
	ageVal, _ := obj.Get("age")
	if n, ok := ageVal.AsFloat64(); !ok || n != 30 {
		t.Fatalf("AsFloat64 = (%v, %v)", n, ok)
	}
	if _, ok := obj.Get("missing"); ok {
		t.Fatal("unexpected hit for missing key")
	}

	// Verify ToJSON drops undefined/functions and converts arrays, sets, dates, errors, and buffers.
	j, ok := obj.ToJSON()
	if !ok {
		t.Fatal("expected ToJSON true for object")
	}
	wantObj := map[string]any{"name": "alice", "age": int64(30)}
	if !reflect.DeepEqual(j, wantObj) {
		t.Fatalf("ToJSON object = %#v, want %#v", j, wantObj)
	}
	if _, ok := UndefinedValue().ToJSON(); ok {
		t.Fatal("undefined should return ok=false from ToJSON")
	}
	if _, ok := FunctionMarkerValue().ToJSON(); ok {
		t.Fatal("FunctionMarker should return ok=false from ToJSON")
	}
	if _, ok := InterruptValue().ToJSON(); ok {
		t.Fatal("Interrupt should return ok=false from ToJSON")
	}

	// Verify sparse arrays, dates, URLs, bytes, buffers, responses, errors, and failures.
	v1 := NumberValue(1)
	vUndef := UndefinedValue()
	sparse := SparseArrayValue([]*HostValue{&v1, nil, &vUndef})
	sj, ok := sparse.ToJSON()
	if !ok || !reflect.DeepEqual(sj, []any{int64(1), nil, nil}) {
		t.Fatalf("sparse array ToJSON = %#v", sj)
	}
	dj, ok := DateValue(0).ToJSON()
	if !ok || dj != "1970-01-01T00:00:00.000Z" {
		t.Fatalf("Date(0) ToJSON = %#v", dj)
	}
	if nanDate, ok := DateValue(math.NaN()).ToJSON(); !ok || nanDate != nil {
		t.Fatalf("Date(NaN) ToJSON = (%#v, %v)", nanDate, ok)
	}

	if bj, ok := BytesValue([]byte{10, 20}).ToJSON(); !ok || !reflect.DeepEqual(bj, map[string]any{"0": int64(10), "1": int64(20)}) {
		t.Fatalf("Bytes ToJSON = %#v", bj)
	}
	if bufj, ok := BufferValue([]byte{5}).ToJSON(); !ok || !reflect.DeepEqual(bufj, map[string]any{"type": "Buffer", "data": []any{int64(5)}}) {
		t.Fatalf("Buffer ToJSON = %#v", bufj)
	}
	if rj, ok := ResponseValue(&StreamingResponse{Redirected: true}).ToJSON(); !ok || !reflect.DeepEqual(rj, map[string]any{"response": map[string]any{}, "redirected": true}) {
		t.Fatalf("Response ToJSON = %#v", rj)
	}

	// Verify HostValueFromJSONBytes round-trip.
	parsed, err := HostValueFromJSONBytes([]byte(`{"a":1,"b":[true,null,"x"]}`))
	if err != nil {
		t.Fatalf("HostValueFromJSONBytes error: %v", err)
	}
	aVal, ok := parsed.Get("a")
	if !ok || aVal.NumVal != 1 {
		t.Fatalf("parsed.a = %#v", aVal)
	}
}

func TestHostErrorAndFailure(t *testing.T) {
	// Verify HostError builders and formatting.
	err := NewHostError("boom").WithCause(StringValue("root")).WithField("code", StringValue("EFAIL"))
	if err.Error() != "Error: boom" || err.Cause == nil || len(err.Fields) != 1 {
		t.Fatalf("unexpected HostError: %#v", err)
	}
	emptyMsg := NamedHostError("TypeError", "")
	if emptyMsg.Error() != "TypeError" {
		t.Fatalf("empty message Error() = %q", emptyMsg.Error())
	}
	loc := LocatedHostError("RangeError", "out of bounds")
	if loc.Kind != HostKindLocated || loc.ErrVal.Error() != "RangeError: out of bounds" {
		t.Fatalf("unexpected LocatedHostError: %#v", loc)
	}

	// Verify Failure builders and JSON serialization.
	fail := MissingFailure("not found").WithKind("CustomKind").WithSuggestions("a", "b")
	if fail.Kind != "CustomKind" || fail.Error() != "not found" || len(fail.Suggestions) != 2 {
		t.Fatalf("unexpected Failure: %#v", fail)
	}
	fj, ok := FailureValue(fail).ToJSON()
	if !ok || !reflect.DeepEqual(fj, map[string]any{"kind": "CustomKind", "message": "not found", "suggestions": []any{"a", "b"}}) {
		t.Fatalf("Failure ToJSON = %#v", fj)
	}
}

func TestCallSuspendGuardAndFunctions(t *testing.T) {
	// Verify Call key, suspending flag, raw strings, and 1-based location.
	var susp atomic.Bool
	call := NewCall("run-1", 42, &susp).
		WithSite(7, 10, "line1\nline2").
		WithRawStrings([]HostString{NewHostString("raw\\n")})
	if call.Key() != "run-1:42" || call.String() != "Call(run-1:42)" {
		t.Fatalf("unexpected call key: %q", call.Key())
	}
	if call.Suspending() {
		t.Fatal("expected suspending=false")
	}
	susp.Store(true)
	if !call.Suspending() {
		t.Fatal("expected suspending=true")
	}
	line, col, ok := call.Location()
	if !ok || line != 12 || col != 2 {
		t.Fatalf("Location() = (%d, %d, %v), want (12, 2, true)", line, col, ok)
	}

	raw, ok := call.RawStrings()
	if !ok || len(raw) != 1 || !raw[0].EqualStr("raw\\n") {
		t.Fatalf("RawStrings() = (%v, %v)", raw, ok)
	}

	// Verify SuspendGuard lifecycle.
	guard := NewSuspendGuard("open stream")
	if !guard.IsActive() || guard.Reason() != "open stream" {
		t.Fatal("expected active SuspendGuard")
	}
	guard.Release()
	if guard.IsActive() {
		t.Fatal("expected released SuspendGuard")
	}

	// Verify sync, async, thenable, idempotent, constructible, properties, and snapshot hooks.
	syncFn := NewHostFunction(func(args []HostValue, _ *Call) Returned {
		return ReturnValue(NumberValue(float64(len(args))))
	}).Named("count").Length(2).Thenable().Constructible().TakesFunctions().BlocksSuspend(guard).
		Properties(HostProperty{Key: NewHostString("v"), Value: NumberValue(1)}).
		Snapshot(func(v *HostValue) (HostValue, *HostError) { return *v, nil }, func(v HostValue) HostValue { return v })
	if syncFn.Name() != "count" || syncFn.CallType() != CallTypeSyncThenable || syncFn.IsAsync() ||
		!syncFn.IsConstructible() || !syncFn.AcceptsFunctions() || syncFn.String() != "[Function count]" {
		t.Fatalf("unexpected syncFn state: %#v", syncFn)
	}
	ret := syncFn.CallSync([]HostValue{NumberValue(1), NumberValue(2)}, call)
	if ret.Kind != ReturnedNow || ret.Now.IsErr() || ret.Now.Value.NumVal != 2 {
		t.Fatalf("unexpected syncFn result: %#v", ret)
	}

	asyncFn := NewAsyncHostFunction(func(_ context.Context, _ []HostValue, _ *Call) HostResult {
		return OkResult(StringValue("done"))
	}).Named("fetch").Idempotent()
	if !asyncFn.IsAsync() || !asyncFn.IsIdempotent() || asyncFn.CallType() != CallTypeAsync {
		t.Fatal("unexpected asyncFn flags")
	}
	res := asyncFn.CallAsync(context.Background(), nil, call)
	if res.IsErr() || res.Value.StrVal.String() != "done" {
		t.Fatalf("unexpected asyncFn result: %#v", res)
	}
}

func TestHostFunctionPanicsAndNamespace(t *testing.T) {
	// Verify Thenable panics on async functions and Idempotent panics on sync functions.
	assertPanics := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Fatalf("%s: expected panic", name)
			}
		}()
		fn()
	}
	assertPanics("async.Thenable", func() {
		NewAsyncHostFunction(func(_ context.Context, _ []HostValue, _ *Call) HostResult {
			return OkResult(UndefinedValue())
		}).Thenable()
	})
	assertPanics("sync.Idempotent", func() {
		NewHostFunction(func(_ []HostValue, _ *Call) Returned {
			return ReturnValue(UndefinedValue())
		}).Idempotent()
	})

	// Verify DurableFunction and Namespace resolution.
	durable := NewDurableFunction(
		func(_ context.Context, _ []HostValue, _ *Call) (any, *HostValue) { return "tok", nil },
		func(_ context.Context, data any, _ DurableCall) HostResult {
			return OkResult(StringValue(data.(string)))
		},
		func(_ context.Context, _ any, _ DurableCall) {},
	).Properties(HostProperty{Key: NewHostString("tag"), Value: StringValue("d")})
	if durable.String() != "[DurableFunction]" || len(durable.GetProperties()) != 1 {
		t.Fatal("unexpected DurableFunction")
	}
	ns := NewNamespace(
		func(_ []HostString) ([]HostString, *HostValue) {
			return []HostString{NewHostString("run")}, nil
		},
		func(path []HostString) Resolved {
			if len(path) == 1 && path[0].EqualStr("run") {
				return ResolveDurable(durable)
			}
			return ResolveMissing(MissingFailure("no such path"))
		},
	)
	if ns.String() != "[Namespace]" {
		t.Fatal("unexpected Namespace String()")
	}
	keys, thrown := ns.Keys(nil)
	if thrown != nil || len(keys) != 1 || !keys[0].EqualStr("run") {
		t.Fatalf("unexpected Keys: %v, %v", keys, thrown)
	}
	if r := ns.Resolve([]HostString{NewHostString("run")}); r.Kind != ResolvedDurable || r.Durable != durable {
		t.Fatalf("unexpected Resolve(run): %#v", r)
	}
	if r := ns.Resolve([]HostString{NewHostString("nope")}); r.Kind != ResolvedMissing || r.Missing.Error() != "no such path" {
		t.Fatalf("unexpected Resolve(nope): %#v", r)
	}
}

func TestIsWellFormedUTF16(t *testing.T) {
	// Cover empty input, BMP text, valid pairs, and every unpaired-surrogate shape.
	cases := []struct {
		name  string
		units []uint16
		want  bool
	}{
		{"empty", nil, true},
		{"ascii", []uint16{'a', 'b'}, true},
		{"bmp boundary below surrogates", []uint16{0xD7FF}, true},
		{"bmp boundary above surrogates", []uint16{0xE000}, true},
		{"valid pair", []uint16{0xD83C, 0xDF0D}, true},
		{"valid pair min", []uint16{0xD800, 0xDC00}, true},
		{"valid pair max", []uint16{0xDBFF, 0xDFFF}, true},
		{"two valid pairs", []uint16{0xD800, 0xDC00, 0xDBFF, 0xDFFF}, true},
		{"trailing high", []uint16{'a', 0xD800}, false},
		{"lone high max", []uint16{0xDBFF}, false},
		{"high then non-surrogate", []uint16{0xD800, 'a'}, false},
		{"high then high", []uint16{0xD800, 0xDBFF}, false},
		{"high then above low range", []uint16{0xD800, 0xE000}, false},
		{"high then below low range", []uint16{0xD800, 0xDBFF, 0xDC00}, false},
		{"lone low min", []uint16{0xDC00}, false},
		{"lone low max", []uint16{0xDFFF}, false},
		{"low then high", []uint16{0xDC00, 0xD800}, false},
		{"pair then lone low", []uint16{0xD800, 0xDC00, 0xDC00}, false},
	}
	for _, tc := range cases {
		if got := isWellFormedUTF16(tc.units); got != tc.want {
			t.Errorf("%s: isWellFormedUTF16(%04X) = %v, want %v", tc.name, tc.units, got, tc.want)
		}
		hs := HostStringFromUTF16(tc.units)
		if hs.IsWellFormed() != tc.want {
			t.Errorf("%s: HostStringFromUTF16 IsWellFormed = %v, want %v", tc.name, hs.IsWellFormed(), tc.want)
		}
		if got := hs.ToUTF16(); !slices.Equal(got, tc.units) && len(got)+len(tc.units) != 0 {
			t.Errorf("%s: ToUTF16 = %04X, want %04X", tc.name, got, tc.units)
		}
	}

	// A valid pair decodes to a single astral rune stored as UTF-8.
	globe := HostStringFromUTF16([]uint16{0xD83C, 0xDF0D})
	if s, ok := globe.AsStr(); !ok || s != "🌍" {
		t.Fatalf("pair AsStr = (%q, %v)", s, ok)
	}
}

func TestHostStringCopiesAndZeroValue(t *testing.T) {
	// The input slice and returned slices must not alias internal storage.
	units := []uint16{0xD800, 'x'}
	hs := HostStringFromUTF16(units)
	units[1] = 'y'
	out := hs.ToUTF16()
	out[0] = 'z'
	if got := hs.ToUTF16(); !slices.Equal(got, []uint16{0xD800, 'x'}) {
		t.Fatalf("HostString aliased caller data: %04X", got)
	}

	// The zero value is an empty well-formed string equal to NewHostString("").
	var zero HostString
	if !zero.IsWellFormed() || !zero.EqualStr("") || !zero.Equal(NewHostString("")) || zero.String() != "" {
		t.Fatal("zero HostString should be empty and well-formed")
	}
	if len(zero.ToUTF16()) != 0 {
		t.Fatalf("zero ToUTF16 = %v", zero.ToUTF16())
	}
	if NewHostString("a").Equal(NewHostString("b")) {
		t.Fatal("different well-formed strings compared equal")
	}
	if hs.Equal(HostStringFromUTF16([]uint16{0xD800, 'y'})) {
		t.Fatal("different ill-formed strings compared equal")
	}
	if NewHostString("x").Equal(hs) {
		t.Fatal("well-formed string equal to ill-formed string")
	}
}

func TestTypedKindSizeNameRead(t *testing.T) {
	// Verify every kind's element size, constructor name, and little-endian decoding.
	cases := []struct {
		kind  TypedKind
		size  int
		name  string
		bytes []byte
		want  float64
	}{
		{TypedKindArrayBuffer, 1, "ArrayBuffer", []byte{0xFF}, 255},
		{TypedKindDataView, 1, "DataView", []byte{0x80}, 128},
		{TypedKindInt8, 1, "Int8Array", []byte{0xFF}, -1},
		{TypedKindUint8, 1, "Uint8Array", []byte{0xFF}, 255},
		{TypedKindUint8Clamped, 1, "Uint8ClampedArray", []byte{0xFE}, 254},
		{TypedKindInt16, 2, "Int16Array", []byte{0x00, 0x80}, -32768},
		{TypedKindUint16, 2, "Uint16Array", []byte{0x01, 0x80}, 32769},
		{TypedKindInt32, 4, "Int32Array", []byte{0xFF, 0xFF, 0xFF, 0xFF}, -1},
		{TypedKindUint32, 4, "Uint32Array", []byte{0x01, 0x00, 0x00, 0x80}, 2147483649},
		{TypedKindFloat32, 4, "Float32Array", binary.LittleEndian.AppendUint32(nil, math.Float32bits(-0.5)), -0.5},
		{TypedKindFloat64, 8, "Float64Array", binary.LittleEndian.AppendUint64(nil, math.Float64bits(1e300)), 1e300},
		{TypedKindBigInt64, 8, "BigInt64Array", []byte{0xFE, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}, -2},
		{TypedKindBigUint64, 8, "BigUint64Array", []byte{0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x80}, 9223372036854775808},
	}
	for _, tc := range cases {
		if got := tc.kind.Size(); got != tc.size {
			t.Errorf("%s.Size() = %d, want %d", tc.name, got, tc.size)
		}
		if got := tc.kind.Name(); got != tc.name {
			t.Errorf("kind %d Name() = %q, want %q", tc.kind, got, tc.name)
		}
		if got := tc.kind.Read(tc.bytes); got != tc.want {
			t.Errorf("%s.Read(%v) = %v, want %v", tc.name, tc.bytes, got, tc.want)
		}
		// Endianness: only the low byte set must decode as 1 for integer kinds wider than a byte.
		if tc.size > 1 && tc.kind != TypedKindFloat32 && tc.kind != TypedKindFloat64 {
			le := make([]byte, tc.size)
			le[0] = 1
			if got := tc.kind.Read(le); got != 1 {
				t.Errorf("%s.Read(little-endian 1) = %v", tc.name, got)
			}
		}
	}

	// Unknown kinds fall back to defaults.
	unknown := TypedKind(200)
	if unknown.Size() != 1 || unknown.Name() != "TypedArray" || unknown.Read([]byte{9}) != 0 {
		t.Fatalf("unknown kind: size=%d name=%q read=%v", unknown.Size(), unknown.Name(), unknown.Read([]byte{9}))
	}
}

func TestTypedArrayViewsAndBounds(t *testing.T) {
	// Values decode multiple elements; String includes the constructor name.
	i16, ok := NewTypedArray(TypedKindInt16, []byte{0x01, 0x00, 0xFF, 0xFF, 0x00, 0x80})
	if !ok || i16.Len() != 3 || i16.ByteLen() != 6 {
		t.Fatalf("Int16Array metadata: ok=%v len=%d", ok, i16.Len())
	}
	if got := i16.Values(); !slices.Equal(got, []float64{1, -1, -32768}) {
		t.Fatalf("Int16Array Values = %v", got)
	}
	if got := i16.String(); got != "Int16Array[1 -1 -32768]" {
		t.Fatalf("Int16Array String = %q", got)
	}

	// Every misaligned length is rejected for each multi-byte width.
	for _, k := range []TypedKind{TypedKindInt16, TypedKindUint32, TypedKindFloat64} {
		for n := 1; n < k.Size(); n++ {
			if ta, ok := NewTypedArray(k, make([]byte, n)); ok || ta != nil {
				t.Errorf("%s accepted %d bytes", k.Name(), n)
			}
		}
		if _, ok := NewTypedArray(k, make([]byte, 2*k.Size())); !ok {
			t.Errorf("%s rejected aligned length", k.Name())
		}
	}

	// ToVec returns an independent copy.
	u8, _ := NewTypedArray(TypedKindUint8, []byte{1, 2, 3})
	vec := u8.ToVec()
	vec[0] = 99
	if u8.Values()[0] != 1 {
		t.Fatal("ToVec aliased the backing buffer")
	}

	// WithBytes on a nil receiver, nil buffer, or out-of-range view yields nil.
	var nilTA *TypedArray
	called := false
	nilTA.WithBytes(func(b []byte) {
		called = true
		if b != nil {
			t.Errorf("nil TypedArray WithBytes got %v", b)
		}
	})
	if !called {
		t.Fatal("WithBytes did not invoke fn for nil receiver")
	}
	(&TypedArray{kind: TypedKindUint8, len: 2}).WithBytes(func(b []byte) {
		if b != nil {
			t.Errorf("nil buffer WithBytes got %v", b)
		}
	})
	overrun := &TypedArray{kind: TypedKindUint16, buf: &sharedBytes{data: []byte{1, 2, 3}}, start: 0, len: 2}
	overrun.WithBytes(func(b []byte) {
		if b != nil {
			t.Errorf("overrun WithBytes got %v", b)
		}
	})
	if overrun.ToVec() != nil && len(overrun.ToVec()) != 0 {
		t.Fatalf("overrun ToVec = %v", overrun.ToVec())
	}
	negStart := &TypedArray{kind: TypedKindUint8, buf: &sharedBytes{data: []byte{1, 2}}, start: -1, len: 1}
	negStart.WithBytes(func(b []byte) {
		if b != nil {
			t.Errorf("negative start WithBytes got %v", b)
		}
	})

	// An offset view exposes exactly its window, including at the buffer end.
	view := &TypedArray{kind: TypedKindUint8, buf: &sharedBytes{data: []byte{1, 2, 3, 4}}, start: 2, len: 2}
	if got := view.ToVec(); !slices.Equal(got, []byte{3, 4}) {
		t.Fatalf("offset view ToVec = %v", got)
	}
	if got := view.Values(); !slices.Equal(got, []float64{3, 4}) {
		t.Fatalf("offset view Values = %v", got)
	}
}

func TestHostValueConstructors(t *testing.T) {
	// Each constructor must set its Kind and payload field.
	hs := HostStringFromUTF16([]uint16{0xD800})
	fn := NewHostFunction(func([]HostValue, *Call) Returned { return ReturnValue(UndefinedValue()) })
	df := NewDurableFunction(nil, nil, nil)
	ns := NewNamespace(nil, nil)
	herr := NewHostError("x")
	ta := TypedArrayFromFloat32([]float32{1})
	pairs := []NameValue{{Name: "a", Value: "1"}}

	if v := HostStringValue(hs); v.Kind != HostKindString || !v.StrVal.Equal(hs) {
		t.Errorf("HostStringValue = %#v", v)
	}
	if v := StringValue("s"); v.Kind != HostKindString || !v.StrVal.EqualStr("s") {
		t.Errorf("StringValue = %#v", v)
	}
	if v := BoolValue(true); v.Kind != HostBool || !v.BoolVal {
		t.Errorf("BoolValue = %#v", v)
	}
	if v := NullValue(); v.Kind != HostNull {
		t.Errorf("NullValue = %#v", v)
	}
	if v := (HostValue{}); v.Kind != HostUndefined {
		t.Errorf("zero HostValue kind = %v", v.Kind)
	}

	items := []HostValue{NumberValue(1), StringValue("b")}
	arr := ArrayValue(items...)
	items[0] = NumberValue(42)
	if arr.Kind != HostArray || len(arr.ArrayVal) != 2 || arr.ArrayVal[0].NumVal != 1 || !arr.ArrayVal[1].StrVal.EqualStr("b") {
		t.Errorf("ArrayValue = %#v", arr)
	}
	if arr.ArrayVal[0] == arr.ArrayVal[1] {
		t.Error("ArrayValue elements share a pointer")
	}
	if v := ArrayValue(); v.Kind != HostArray || len(v.ArrayVal) != 0 || v.ArrayVal == nil {
		t.Errorf("empty ArrayValue = %#v", v)
	}

	entry := HostEntry{Key: StringValue("k"), Value: NumberValue(2)}
	if v := MapValue(entry); v.Kind != HostMap || len(v.MapVal) != 1 || v.MapVal[0].Value.NumVal != 2 {
		t.Errorf("MapValue = %#v", v)
	}
	if v := SetValue(NumberValue(1), NumberValue(2)); v.Kind != HostSet || len(v.SetVal) != 2 {
		t.Errorf("SetValue = %#v", v)
	}
	if v := FunctionValue(fn); v.Kind != HostKindFunction || v.FuncVal != fn {
		t.Errorf("FunctionValue = %#v", v)
	}
	if v := DurableValue(df); v.Kind != HostKindDurable || v.DurableVal != df {
		t.Errorf("DurableValue = %#v", v)
	}
	if v := NamespaceValue(ns); v.Kind != HostKindNamespace || v.NamespaceVal != ns {
		t.Errorf("NamespaceValue = %#v", v)
	}
	if v := ErrorValue(herr); v.Kind != HostKindError || v.ErrVal != herr {
		t.Errorf("ErrorValue = %#v", v)
	}
	if v := RegExpValue(NewHostString("a+"), "gi"); v.Kind != HostRegExp || !v.StrVal.EqualStr("a+") || v.RegExpFlags != "gi" {
		t.Errorf("RegExpValue = %#v", v)
	}
	if v := URLValue("https://x/"); v.Kind != HostURL || v.URLVal != "https://x/" {
		t.Errorf("URLValue = %#v", v)
	}
	if v := SearchParamsValue(pairs); v.Kind != HostSearchParams || !slices.Equal(v.PairsVal, pairs) {
		t.Errorf("SearchParamsValue = %#v", v)
	}
	if v := HeadersValue(pairs); v.Kind != HostHeaders || !slices.Equal(v.PairsVal, pairs) {
		t.Errorf("HeadersValue = %#v", v)
	}
	if v := TypedArrayValue(ta); v.Kind != HostKindTypedArray || v.TypedVal != ta {
		t.Errorf("TypedArrayValue = %#v", v)
	}
	if v := DateValue(5); v.Kind != HostDate || v.NumVal != 5 {
		t.Errorf("DateValue = %#v", v)
	}
	if v := BytesValue([]byte{1}); v.Kind != HostBytes || !slices.Equal(v.BytesVal, []byte{1}) {
		t.Errorf("BytesValue = %#v", v)
	}
	if v := BufferValue([]byte{1}); v.Kind != HostBuffer || !slices.Equal(v.BytesVal, []byte{1}) {
		t.Errorf("BufferValue = %#v", v)
	}
}

func TestHostValueAccessorKindMismatch(t *testing.T) {
	// Accessors must reject every non-matching kind with zero values.
	others := []HostValue{UndefinedValue(), NullValue(), BoolValue(true), NumberValue(1), StringValue("1"), ArrayValue(), ObjectValue()}
	for _, v := range others {
		if v.Kind != HostObject {
			if got, ok := v.Get("k"); ok || got.Kind != HostUndefined {
				t.Errorf("kind %d Get = (%#v, %v)", v.Kind, got, ok)
			}
		}
		if v.Kind != HostKindString {
			if s, ok := v.AsStr(); ok || s != "" {
				t.Errorf("kind %d AsStr = (%q, %v)", v.Kind, s, ok)
			}
			if hs, ok := v.AsHostString(); ok || !hs.EqualStr("") {
				t.Errorf("kind %d AsHostString = (%v, %v)", v.Kind, hs, ok)
			}
		}
		if v.Kind != HostNumber {
			if n, ok := v.AsFloat64(); ok || n != 0 {
				t.Errorf("kind %d AsFloat64 = (%v, %v)", v.Kind, n, ok)
			}
		}
	}

	// A string with unpaired surrogates is a string, but not valid UTF-8.
	ill := HostStringValue(HostStringFromUTF16([]uint16{0xDC00}))
	if _, ok := ill.AsStr(); ok {
		t.Error("ill-formed AsStr should fail")
	}
	if hs, ok := ill.AsHostString(); !ok || hs.IsWellFormed() {
		t.Errorf("ill-formed AsHostString = (%v, %v)", hs, ok)
	}

	// Get returns the first matching key and ignores ill-formed keys.
	obj := ObjectValue(
		HostProperty{Key: HostStringFromUTF16([]uint16{'k', 0xD800}), Value: NumberValue(0)},
		HostProperty{Key: NewHostString("k"), Value: NumberValue(1)},
		HostProperty{Key: NewHostString("k"), Value: NumberValue(2)},
	)
	if v, ok := obj.Get("k"); !ok || v.NumVal != 1 {
		t.Errorf("Get(k) = (%#v, %v), want first match 1", v, ok)
	}
	if n, ok := NumberValue(math.Inf(-1)).AsFloat64(); !ok || !math.IsInf(n, -1) {
		t.Errorf("AsFloat64(-Inf) = (%v, %v)", n, ok)
	}
}

func TestHostValueFromJSON(t *testing.T) {
	// Scalars and Go numeric types convert directly.
	scalarCases := []struct {
		in   any
		kind HostValueKind
		num  float64
	}{
		{nil, HostNull, 0},
		{true, HostBool, 0},
		{2.5, HostNumber, 2.5},
		{7, HostNumber, 7},
		{int64(-9), HostNumber, -9},
		{json.Number("12.5"), HostNumber, 12.5},
		{struct{}{}, HostUndefined, 0},
		{float32(1), HostUndefined, 0},
	}
	for _, tc := range scalarCases {
		v := HostValueFromJSON(tc.in)
		if v.Kind != tc.kind || v.NumVal != tc.num {
			t.Errorf("HostValueFromJSON(%#v) = kind %d num %v, want kind %d num %v", tc.in, v.Kind, v.NumVal, tc.kind, tc.num)
		}
	}
	if v := HostValueFromJSON(false); v.BoolVal {
		t.Error("false converted to true")
	}
	if v := HostValueFromJSON(json.Number("nope")); v.Kind != HostNumber || !math.IsNaN(v.NumVal) {
		t.Errorf("invalid json.Number = %#v", v)
	}
	if v := HostValueFromJSON("hi"); !v.StrVal.EqualStr("hi") {
		t.Errorf("string = %#v", v)
	}

	// Nested objects get sorted keys; arrays have no holes.
	v := HostValueFromJSON(map[string]any{
		"z": []any{1.0, []any{"x"}, map[string]any{}},
		"a": map[string]any{"b": nil},
	})
	if v.Kind != HostObject || len(v.ObjectVal) != 2 || !v.ObjectVal[0].Key.EqualStr("a") || !v.ObjectVal[1].Key.EqualStr("z") {
		t.Fatalf("object = %#v", v)
	}
	z, _ := v.Get("z")
	if z.Kind != HostArray || len(z.ArrayVal) != 3 || slices.Contains(z.ArrayVal, nil) {
		t.Fatalf("z = %#v", z)
	}
	if inner := z.ArrayVal[1]; inner.Kind != HostArray || !inner.ArrayVal[0].StrVal.EqualStr("x") {
		t.Fatalf("z[1] = %#v", inner)
	}
	if z.ArrayVal[2].Kind != HostObject || len(z.ArrayVal[2].ObjectVal) != 0 {
		t.Fatalf("z[2] = %#v", z.ArrayVal[2])
	}
	a, _ := v.Get("a")
	if b, ok := a.Get("b"); !ok || b.Kind != HostNull {
		t.Fatalf("a.b = (%#v, %v)", b, ok)
	}

	// JSON bytes parse; invalid JSON reports an error and undefined.
	for _, bad := range []string{"", "{", "[1,]", "nul", "{\"a\":}"} {
		if got, err := HostValueFromJSONBytes([]byte(bad)); err == nil || got.Kind != HostUndefined {
			t.Errorf("HostValueFromJSONBytes(%q) = (%#v, %v), want error", bad, got, err)
		}
	}
	got, err := HostValueFromJSONBytes([]byte(" [1, \"two\", null, {\"k\": [true]}] "))
	if err != nil {
		t.Fatalf("HostValueFromJSONBytes: %v", err)
	}
	j, ok := got.ToJSON()
	want := []any{int64(1), "two", nil, map[string]any{"k": []any{true}}}
	if !ok || !reflect.DeepEqual(j, want) {
		t.Fatalf("round-trip = %#v, want %#v", j, want)
	}
}

func TestToJSONLeaves(t *testing.T) {
	// Every kind maps to the JSON.stringify-compatible Go value.
	cases := []struct {
		name string
		in   HostValue
		want any
		ok   bool
	}{
		{"undefined", UndefinedValue(), nil, false},
		{"function", FunctionValue(nil), nil, false},
		{"durable", DurableValue(nil), nil, false},
		{"namespace", NamespaceValue(nil), nil, false},
		{"marker", FunctionMarkerValue(), nil, false},
		{"interrupt", InterruptValue(), nil, false},
		{"unknown kind", HostValue{Kind: HostValueKind(250)}, nil, false},
		{"null", NullValue(), nil, true},
		{"true", BoolValue(true), true, true},
		{"false", BoolValue(false), false, true},
		{"NaN", NumberValue(math.NaN()), nil, true},
		{"+Inf", NumberValue(math.Inf(1)), nil, true},
		{"-Inf", NumberValue(math.Inf(-1)), nil, true},
		{"int", NumberValue(-42), int64(-42), true},
		{"neg zero", NumberValue(math.Copysign(0, -1)), int64(0), true},
		{"fraction", NumberValue(0.5), 0.5, true},
		{"just below safe bound", NumberValue(8.999999999999998e15), int64(8999999999999998), true},
		{"at safe bound", NumberValue(9e15), 9e15, true},
		{"large", NumberValue(1e300), 1e300, true},
		{"lossy string", HostStringValue(HostStringFromUTF16([]uint16{'a', 0xD800})), "a�", true},
		{"map", MapValue(HostEntry{Key: StringValue("k"), Value: NumberValue(1)}), map[string]any{}, true},
		{"regexp", RegExpValue(NewHostString("x"), "g"), map[string]any{}, true},
		{"search params", SearchParamsValue([]NameValue{{"a", "b"}}), map[string]any{}, true},
		{"headers", HeadersValue(nil), map[string]any{}, true},
		{"response nil", ResponseValue(nil), map[string]any{"response": map[string]any{}, "redirected": false}, true},
		{"date", DateValue(1.5), "1970-01-01T00:00:00.001Z", true},
		{"date +Inf", DateValue(math.Inf(1)), nil, true},
		{"date out of range", DateValue(8.64e15 + 1), nil, true},
		{"date at max", DateValue(8.64e15), "+275760-09-13T00:00:00.000Z", true},
		{"url", URLValue("https://e.com/"), "https://e.com/", true},
		{"empty bytes", BytesValue(nil), map[string]any{}, true},
		{"empty buffer", BufferValue(nil), map[string]any{"type": "Buffer", "data": []any{}}, true},
		{"typed nil", TypedArrayValue(nil), map[string]any{}, true},
		{"array buffer", TypedArrayValue(mustTyped(t, TypedKindArrayBuffer, []byte{1})), map[string]any{}, true},
		{"data view", TypedArrayValue(mustTyped(t, TypedKindDataView, []byte{1})), map[string]any{}, true},
		{"int8 array", TypedArrayValue(mustTyped(t, TypedKindInt8, []byte{0xFF, 2})), map[string]any{"0": -1.0, "1": 2.0}, true},
		{"float32 non-finite", TypedArrayValue(TypedArrayFromFloat32([]float32{float32(math.NaN()), float32(math.Inf(1)), float32(math.Inf(-1)), 1.5})), map[string]any{"0": nil, "1": nil, "2": nil, "3": 1.5}, true},
		{"error nil", ErrorValue(nil), map[string]any{"name": "", "message": ""}, true},
		{"error", ErrorValue(NamedHostError("TypeError", "bad")), map[string]any{"name": "TypeError", "message": "bad"}, true},
		{"located", LocatedHostError("RangeError", "r"), map[string]any{"name": "RangeError", "message": "r"}, true},
		{"located nil", HostValue{Kind: HostKindLocated}, map[string]any{"name": "", "message": ""}, true},
		{"failure nil", FailureValue(nil), map[string]any{"kind": "", "message": "", "suggestions": []any{}}, true},
		{"failure no suggestions", FailureValue(NewFailure("K", "m")), map[string]any{"kind": "K", "message": "m", "suggestions": []any{}}, true},
	}
	for _, tc := range cases {
		got, ok := tc.in.ToJSON()
		if ok != tc.ok || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: ToJSON = (%#v, %v), want (%#v, %v)", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

func mustTyped(t *testing.T, kind TypedKind, b []byte) *TypedArray {
	t.Helper()
	ta, ok := NewTypedArray(kind, b)
	if !ok {
		t.Fatalf("NewTypedArray(%s, %v) failed", kind.Name(), b)
	}
	return ta
}

func TestToJSONContainers(t *testing.T) {
	// Arrays replace unserializable items and holes with null; objects drop them.
	fn := FunctionValue(NewHostFunction(nil))
	arr := ArrayValue(NumberValue(1), fn, ArrayValue(UndefinedValue()), ObjectValue())
	got, ok := arr.ToJSON()
	want := []any{int64(1), nil, []any{nil}, map[string]any{}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("array ToJSON = %#v, want %#v", got, want)
	}
	set := SetValue(StringValue("a"), UndefinedValue(), SetValue(NumberValue(2)))
	got, ok = set.ToJSON()
	want = []any{"a", nil, []any{int64(2)}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("set ToJSON = %#v, want %#v", got, want)
	}
	obj := ObjectValue(
		HostProperty{Key: NewHostString("f"), Value: fn},
		HostProperty{Key: HostStringFromUTF16([]uint16{0xD800}), Value: BoolValue(true)},
		HostProperty{Key: NewHostString("nested"), Value: ObjectValue(HostProperty{Key: NewHostString("n"), Value: NullValue()})},
		HostProperty{Key: NewHostString("dup"), Value: NumberValue(1)},
		HostProperty{Key: NewHostString("dup"), Value: NumberValue(2)},
	)
	got, ok = obj.ToJSON()
	wantObj := map[string]any{"�": true, "nested": map[string]any{"n": nil}, "dup": int64(2)}
	if !ok || !reflect.DeepEqual(got, wantObj) {
		t.Fatalf("object ToJSON = %#v, want %#v", got, wantObj)
	}
	if got, ok := SparseArrayValue(nil).ToJSON(); !ok || !reflect.DeepEqual(got, []any{}) {
		t.Fatalf("nil sparse array ToJSON = %#v", got)
	}

	// The result marshals cleanly with encoding/json.
	b, err := json.Marshal(func() any {
		v, _ := ObjectValue(HostProperty{Key: NewHostString("d"), Value: DateValue(0)}).ToJSON()
		return v
	}())
	if err != nil || string(b) != "{\"d\":\"1970-01-01T00:00:00.000Z\"}" {
		t.Fatalf("json.Marshal = (%s, %v)", b, err)
	}
}

func TestFormatISOString(t *testing.T) {
	cases := []struct {
		ms   float64
		want string
	}{
		{0, "1970-01-01T00:00:00.000Z"},
		{1, "1970-01-01T00:00:00.001Z"},
		{0.9, "1970-01-01T00:00:00.000Z"},
		{-0.9, "1970-01-01T00:00:00.000Z"},
		{-1, "1969-12-31T23:59:59.999Z"},
		{-1000, "1969-12-31T23:59:59.000Z"},
		{-1001, "1969-12-31T23:59:58.999Z"},
		{-1.5, "1969-12-31T23:59:59.999Z"},
		{1e12, "2001-09-09T01:46:40.000Z"},
		{951782400000, "2000-02-29T00:00:00.000Z"},
		{-62167219200000, "0000-01-01T00:00:00.000Z"},
		{-62167219200001, "-000001-12-31T23:59:59.999Z"},
		{253402300799999, "9999-12-31T23:59:59.999Z"},
		{253402300800000, "+010000-01-01T00:00:00.000Z"},
		{8.64e15, "+275760-09-13T00:00:00.000Z"},
		{-8.64e15, "-271821-04-20T00:00:00.000Z"},
		{8.64e15 + 1, InvalidDateString},
		{-8.64e15 - 1, InvalidDateString},
		{math.NaN(), InvalidDateString},
		{math.Inf(1), InvalidDateString},
		{math.Inf(-1), InvalidDateString},
	}
	for _, tc := range cases {
		if got := FormatISOString(tc.ms); got != tc.want {
			t.Errorf("FormatISOString(%v) = %q, want %q", tc.ms, got, tc.want)
		}
	}
	for _, ms := range []float64{0, -8.64e15, 8.64e15, 1.5} {
		if !IsValidTime(ms) {
			t.Errorf("IsValidTime(%v) = false", ms)
		}
	}
	for _, ms := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 8.64e15 + 1, -8.64e15 - 1} {
		if IsValidTime(ms) {
			t.Errorf("IsValidTime(%v) = true", ms)
		}
	}
}

func TestCallMetadata(t *testing.T) {
	// WithRawStrings copies input, RawStrings returns a defensive copy, and nil clears.
	base := NewCall("r", 1, nil)
	if raw, ok := base.RawStrings(); ok || raw != nil {
		t.Fatalf("base RawStrings = (%v, %v)", raw, ok)
	}
	in := []HostString{NewHostString("a"), HostStringFromUTF16([]uint16{0xD800})}
	withRaw := base.WithRawStrings(in)
	in[0] = NewHostString("mutated")
	raw, ok := withRaw.RawStrings()
	if !ok || len(raw) != 2 || !raw[0].EqualStr("a") || raw[1].IsWellFormed() {
		t.Fatalf("RawStrings = (%v, %v)", raw, ok)
	}
	raw[0] = NewHostString("changed")
	if again, _ := withRaw.RawStrings(); !again[0].EqualStr("a") {
		t.Fatal("RawStrings returned aliased slice")
	}
	if _, ok := base.RawStrings(); ok {
		t.Fatal("WithRawStrings mutated the receiver")
	}
	if raw, ok := withRaw.WithRawStrings(nil).RawStrings(); ok || raw != nil {
		t.Fatalf("WithRawStrings(nil) RawStrings = (%v, %v)", raw, ok)
	}
	if raw, ok := base.WithRawStrings([]HostString{}).RawStrings(); !ok || len(raw) != 0 {
		t.Fatalf("empty raw strings = (%v, %v), want ok with none", raw, ok)
	}

	// Location without a site, nil call, and clamped offsets.
	var nilCall *Call
	if _, _, ok := nilCall.Location(); ok {
		t.Fatal("nil Call Location ok")
	}
	if _, ok := nilCall.RawStrings(); ok {
		t.Fatal("nil Call RawStrings ok")
	}
	if nilCall.Suspending() {
		t.Fatal("nil Call Suspending")
	}
	if _, _, ok := base.Location(); ok {
		t.Fatal("Location without site ok")
	}
	locCases := []struct {
		off, lineOff uint32
		code         string
		line, col    uint32
	}{
		{0, 0, "abc", 1, 1},
		{2, 0, "abc", 1, 3},
		{3, 0, "abc", 1, 4},
		{100, 0, "abc", 1, 4},
		{4, 0, "ab\ncd", 2, 2},
		{3, 0, "ab\ncd", 2, 1},
		{2, 5, "\n\n", 8, 1},
		{0, 0, "", 1, 1},
		{9, 0, "", 1, 1},
	}
	for _, tc := range locCases {
		c := base.WithSite(tc.off, tc.lineOff, tc.code)
		line, col, ok := c.Location()
		if !ok || line != tc.line || col != tc.col {
			t.Errorf("Location(off=%d lineOff=%d %q) = (%d, %d, %v), want (%d, %d)", tc.off, tc.lineOff, tc.code, line, col, ok, tc.line, tc.col)
		}
	}
	if _, _, ok := base.Location(); ok {
		t.Fatal("WithSite mutated the receiver")
	}

	// Suspending tracks the shared flag; a nil flag is never suspending.
	if base.Suspending() {
		t.Fatal("nil flag Suspending")
	}
	var flag atomic.Bool
	c := NewCall("run", 0, &flag)
	if c.Suspending() || c.Key() != "run:0" {
		t.Fatalf("Suspending=%v Key=%q", c.Suspending(), c.Key())
	}
	flag.Store(true)
	if !c.WithSite(0, 0, "").Suspending() {
		t.Fatal("derived Call lost the suspending flag")
	}
	dc := DurableCall{Call: c, Args: []HostValue{NumberValue(1)}}
	if dc.Key() != "run:0" || len(dc.Args) != 1 {
		t.Fatalf("DurableCall = %#v", dc)
	}
}

func TestResultsAndReturned(t *testing.T) {
	ok := OkResult(NumberValue(1))
	if ok.IsErr() || ok.Value.NumVal != 1 {
		t.Fatalf("OkResult = %#v", ok)
	}
	thrown := StringValue("boom")
	er := ErrResult(thrown)
	thrown.StrVal = NewHostString("changed")
	if !er.IsErr() || !er.Thrown.StrVal.EqualStr("boom") || er.Value.Kind != HostUndefined {
		t.Fatalf("ErrResult = %#v", er)
	}

	if r := ReturnNow(er); r.Kind != ReturnedNow || !r.Now.IsErr() || r.Future != nil {
		t.Fatalf("ReturnNow = %#v", r)
	}
	if r := ReturnValue(NullValue()); r.Kind != ReturnedNow || r.Now.Value.Kind != HostNull {
		t.Fatalf("ReturnValue = %#v", r)
	}
	work := func(context.Context) HostResult { return OkResult(BoolValue(true)) }
	if r := ReturnPending(work); r.Kind != ReturnedPending || r.Future == nil || !r.Future(context.Background()).Value.BoolVal {
		t.Fatalf("ReturnPending = %#v", r)
	}
	if r := ReturnBlock(work); r.Kind != ReturnedBlock || r.Future == nil || !r.Future(context.Background()).Value.BoolVal {
		t.Fatalf("ReturnBlock = %#v", r)
	}
}

func TestHostFunctionBodies(t *testing.T) {
	ctx := context.WithValue(context.Background(), struct{}{}, "ctx")
	call := NewCall("r", 9, nil)

	// Direct functions return immediately from CallSync and CallAsync.
	direct := NewDirectHostFunction(func(args []HostValue, c *Call) HostResult {
		if c != call {
			t.Error("direct fn got wrong call")
		}
		return OkResult(NumberValue(float64(len(args))))
	})
	if direct.IsAsync() || direct.CallType() != CallTypeSync {
		t.Fatal("direct fn flags")
	}
	if r := direct.CallSync([]HostValue{NullValue()}, call); r.Kind != ReturnedNow || r.Now.Value.NumVal != 1 {
		t.Fatalf("direct CallSync = %#v", r)
	}
	if r := direct.CallAsync(ctx, nil, call); r.Value.NumVal != 0 {
		t.Fatalf("direct CallAsync = %#v", r)
	}
	if direct.Thenable().CallType() != CallTypeSyncThenable {
		t.Fatal("direct Thenable CallType")
	}

	// Async functions called synchronously become pending futures using the given ctx.
	async := NewAsyncHostFunction(func(c context.Context, args []HostValue, _ *Call) HostResult {
		return OkResult(StringValue(c.Value(struct{}{}).(string) + string(rune('0'+len(args)))))
	})
	r := async.CallSync([]HostValue{NullValue(), NullValue()}, call)
	if r.Kind != ReturnedPending || r.Future == nil {
		t.Fatalf("async CallSync = %#v", r)
	}
	if got := r.Future(ctx); !got.Value.StrVal.EqualStr("ctx2") {
		t.Fatalf("async future = %#v", got)
	}

	// Sync functions called asynchronously await pending/blocking futures.
	for _, mk := range []func(func(context.Context) HostResult) Returned{ReturnPending, ReturnBlock} {
		pending := NewHostFunction(func([]HostValue, *Call) Returned {
			return mk(func(c context.Context) HostResult { return OkResult(StringValue(c.Value(struct{}{}).(string))) })
		})
		if got := pending.CallAsync(ctx, nil, call); !got.Value.StrVal.EqualStr("ctx") {
			t.Fatalf("sync pending CallAsync = %#v", got)
		}
	}
	throwing := NewHostFunction(func([]HostValue, *Call) Returned { return ReturnNow(ErrResult(StringValue("e"))) })
	if got := throwing.CallAsync(ctx, nil, call); !got.IsErr() {
		t.Fatalf("sync throw CallAsync = %#v", got)
	}

	// A lost function always throws an Error with its message.
	lost := &HostFunction{bodyKind: bodyLost, lostMessage: "function lost on resume"}
	lr := lost.CallSync(nil, call)
	if lr.Kind != ReturnedNow || !lr.Now.IsErr() || lr.Now.Thrown.Kind != HostKindError || lr.Now.Thrown.ErrVal.Error() != "Error: function lost on resume" {
		t.Fatalf("lost CallSync = %#v", lr)
	}
	if got := lost.CallAsync(ctx, nil, call); !got.IsErr() {
		t.Fatalf("lost CallAsync = %#v", got)
	}
}

func TestHostFunctionBuildersAreImmutable(t *testing.T) {
	base := NewHostFunction(func([]HostValue, *Call) Returned { return ReturnValue(UndefinedValue()) })
	if base.Name() != "" || base.String() != "[Function ]" || base.CallType() != CallTypeSync {
		t.Fatalf("base = %v", base)
	}
	if base.IsIdempotent() || base.IsConstructible() || base.AcceptsFunctions() || base.SuspendGuard() != nil || base.SnapshotHooks() != nil {
		t.Fatal("base should have no flags")
	}
	if props := base.GetProperties(); props == nil || len(props) != 0 {
		t.Fatalf("base GetProperties = %#v", props)
	}

	// Each builder returns a modified copy and leaves the receiver unchanged.
	named := base.Named("n")
	if named == base || base.Name() != "" || named.Name() != "n" || !named.ownName || base.ownName {
		t.Fatal("Named mutated receiver")
	}
	if l := base.Length(3); l.length != 3 || base.length != 0 {
		t.Fatal("Length mutated receiver")
	}
	if base.Thenable(); base.thenable {
		t.Fatal("Thenable mutated receiver")
	}
	if c := base.Constructible(); !c.IsConstructible() || base.IsConstructible() {
		t.Fatal("Constructible mutated receiver")
	}
	if tf := base.TakesFunctions(); !tf.AcceptsFunctions() || base.AcceptsFunctions() {
		t.Fatal("TakesFunctions mutated receiver")
	}
	guard := NewSuspendGuard("socket")
	if g := base.BlocksSuspend(guard); g.SuspendGuard() != guard || base.SuspendGuard() != nil {
		t.Fatal("BlocksSuspend mutated receiver")
	}
	if guard.Reason() != "socket" || !guard.IsActive() || guard.streamingResponse {
		t.Fatal("guard state")
	}

	// Properties are copied on input and on output.
	props := []HostProperty{{Key: NewHostString("a"), Value: NumberValue(1)}}
	withProps := base.Properties(props...)
	props[0].Value = NumberValue(2)
	got := withProps.GetProperties()
	if len(got) != 1 || got[0].Value.NumVal != 1 || len(base.GetProperties()) != 0 {
		t.Fatalf("Properties = %#v", got)
	}
	got[0].Value = NumberValue(3)
	if withProps.GetProperties()[0].Value.NumVal != 1 {
		t.Fatal("GetProperties aliased internal slice")
	}

	// Snapshot hooks are retrievable and invoke the provided callbacks.
	encode := func(v *HostValue) (HostValue, *HostError) { return StringValue("enc"), nil }
	decode := func(v HostValue) HostValue { return StringValue("dec") }
	snap := base.Snapshot(encode, decode)
	hooks := snap.SnapshotHooks()
	if hooks == nil || base.SnapshotHooks() != nil {
		t.Fatal("Snapshot hooks missing or receiver mutated")
	}
	if e, err := hooks.Encode(&HostValue{}); err != nil || !e.StrVal.EqualStr("enc") {
		t.Fatalf("Encode = (%#v, %v)", e, err)
	}
	if d := hooks.Decode(UndefinedValue()); !d.StrVal.EqualStr("dec") {
		t.Fatalf("Decode = %#v", d)
	}

	// Idempotent on an async function keeps it async; direct functions reject Idempotent.
	async := NewAsyncHostFunction(func(context.Context, []HostValue, *Call) HostResult { return OkResult(UndefinedValue()) })
	if idem := async.Idempotent(); !idem.IsIdempotent() || async.IsIdempotent() || idem.CallType() != CallTypeAsync {
		t.Fatal("Idempotent flags")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("direct.Idempotent should panic")
			}
		}()
		NewDirectHostFunction(func([]HostValue, *Call) HostResult { return OkResult(UndefinedValue()) }).Idempotent()
	}()
}

func TestDurableAndResolved(t *testing.T) {
	d := NewDurableFunction(nil, nil, nil)
	if d.Start != nil || d.Wait != nil || d.Cancel != nil || len(d.GetProperties()) != 0 {
		t.Fatalf("empty durable = %#v", d)
	}
	props := []HostProperty{{Key: NewHostString("p"), Value: NumberValue(1)}}
	dp := d.Properties(props...)
	props[0].Value = NumberValue(2)
	got := dp.GetProperties()
	if len(got) != 1 || got[0].Value.NumVal != 1 || len(d.GetProperties()) != 0 {
		t.Fatalf("durable Properties = %#v", got)
	}
	got[0].Value = NumberValue(3)
	if dp.GetProperties()[0].Value.NumVal != 1 {
		t.Fatal("durable GetProperties aliased")
	}

	fn := NewHostFunction(nil)
	if r := ResolveFunction(fn); r.Kind != ResolvedFunction || r.Function != fn || r.Durable != nil || r.Missing != nil {
		t.Fatalf("ResolveFunction = %#v", r)
	}
	if r := ResolveDurable(d); r.Kind != ResolvedDurable || r.Durable != d || r.Function != nil {
		t.Fatalf("ResolveDurable = %#v", r)
	}
	f := MissingFailure("m")
	if r := ResolveMissing(f); r.Kind != ResolvedMissing || r.Missing != f || f.Kind != "ExecutionFailure" {
		t.Fatalf("ResolveMissing = %#v", r)
	}

	// Namespace Keys can report a thrown value.
	thrown := StringValue("denied")
	ns := NewNamespace(func(path []HostString) ([]HostString, *HostValue) {
		if len(path) > 0 {
			return nil, &thrown
		}
		return nil, nil
	}, func([]HostString) Resolved { return ResolveFunction(fn) })
	if keys, err := ns.Keys([]HostString{NewHostString("x")}); keys != nil || err == nil || !err.StrVal.EqualStr("denied") {
		t.Fatalf("Keys thrown = (%v, %v)", keys, err)
	}
	if r := ns.Resolve(nil); r.Function != fn {
		t.Fatalf("Resolve = %#v", r)
	}
	if v := NamespaceValue(ns); v.NamespaceVal.String() != "[Namespace]" {
		t.Fatal("namespace String")
	}
}

func TestHostErrorAndFailureEdges(t *testing.T) {
	// WithCause copies the cause value; WithField appends in order.
	cause := NumberValue(1)
	e := NewHostError("m").WithCause(cause).WithField("a", NumberValue(1)).WithField("b", NumberValue(2))
	cause.NumVal = 2
	if e.Cause.NumVal != 1 || len(e.Fields) != 2 || !e.Fields[1].Key.EqualStr("b") || !e.Name.EqualStr("Error") {
		t.Fatalf("HostError = %#v", e)
	}
	var asErr error = e
	if asErr.Error() != "Error: m" {
		t.Fatalf("Error() = %q", asErr.Error())
	}
	ill := &HostError{Name: NewHostString("E"), Message: HostStringFromUTF16([]uint16{0xD800})}
	if ill.Error() != "E: �" {
		t.Fatalf("ill-formed message Error() = %q", ill.Error())
	}

	f := NewFailure("K", "msg").WithSuggestions()
	if f.Suggestions == nil || len(f.Suggestions) != 0 || f.Error() != "msg" {
		t.Fatalf("Failure = %#v", f)
	}
	if f.WithSuggestions("x").WithSuggestions("y", "z"); len(f.Suggestions) != 2 || !f.Suggestions[0].EqualStr("y") {
		t.Fatalf("WithSuggestions replace = %#v", f.Suggestions)
	}
}
