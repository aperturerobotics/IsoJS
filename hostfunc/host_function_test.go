package hostfunc

import (
	"context"
	"encoding/binary"
	"math"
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
	overrun := &TypedArray{kind: TypedKindUint16, buf: &SharedBytes{data: []byte{1, 2, 3}}, start: 0, len: 2}
	overrun.WithBytes(func(b []byte) {
		if b != nil {
			t.Errorf("overrun WithBytes got %v", b)
		}
	})
	if overrun.ToVec() != nil && len(overrun.ToVec()) != 0 {
		t.Fatalf("overrun ToVec = %v", overrun.ToVec())
	}
	negStart := &TypedArray{kind: TypedKindUint8, buf: &SharedBytes{data: []byte{1, 2}}, start: -1, len: 1}
	negStart.WithBytes(func(b []byte) {
		if b != nil {
			t.Errorf("negative start WithBytes got %v", b)
		}
	})

	// An offset view exposes exactly its window, including at the buffer end.
	view := &TypedArray{kind: TypedKindUint8, buf: &SharedBytes{data: []byte{1, 2, 3, 4}}, start: 2, len: 2}
	if got := view.ToVec(); !slices.Equal(got, []byte{3, 4}) {
		t.Fatalf("offset view ToVec = %v", got)
	}
	if got := view.Values(); !slices.Equal(got, []float64{3, 4}) {
		t.Fatalf("offset view Values = %v", got)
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
