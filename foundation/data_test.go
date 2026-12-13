package foundation

import (
	"encoding/json"
	"math"
	"testing"
)

func TestHostStringSurrogatesAndUTF8(t *testing.T) {
	// Well-formed UTF-8 round-trips without unpaired surrogates.
	plain := NewHostString("hello 🌍")
	if s, ok := plain.AsUTF8(); !ok || s != "hello 🌍" {
		t.Fatalf("AsUTF8() = (%q, %v), want (%q, true)", s, ok, "hello 🌍")
	}
	if !plain.EqualString("hello 🌍") || plain.EqualString("other") {
		t.Fatalf("EqualString mismatch on plain HostString")
	}
	if got := HostStringFromUTF16(plain.UTF16()); !got.Equal(plain) {
		t.Fatalf("UTF16 round-trip failed: got %q", got.ToStringLossy())
	}

	// Unpaired high and low surrogates are preserved in UTF-16 and replaced with U+FFFD in lossy UTF-8.
	rawUnits := []uint16{'a', 0xd800, 'b', 0xdfff, 0xd83d, 0xde00}
	hs := HostStringFromUTF16(rawUnits)
	if _, ok := hs.AsUTF8(); ok {
		t.Fatalf("expected AsUTF8() false for unpaired surrogates")
	}
	if hs.EqualString("a\ufffdb\ufffd😀") {
		t.Fatalf("EqualString must be false for raw HostString")
	}
	if got := hs.ToStringLossy(); got != "a\ufffdb\ufffd😀" {
		t.Fatalf("ToStringLossy() = %q, want %q", got, "a\ufffdb\ufffd😀")
	}
	if got := hs.String(); got != "a\ufffdb\ufffd😀" {
		t.Fatalf("String() = %q, want %q", got, "a\ufffdb\ufffd😀")
	}

	// Verify equality semantics across raw and UTF-8 representations.
	hs2 := HostStringFromUTF16(rawUnits)
	if !hs.Equal(hs2) {
		t.Fatalf("identical raw HostStrings should be Equal")
	}
	if hs.Equal(plain) {
		t.Fatalf("raw and UTF-8 HostStrings should not be Equal")
	}
}

func TestDataScalarsAndAccessors(t *testing.T) {
	// Verify Null, Bool, Number, String, and FunctionMarker accessors.
	if !NullData().IsNull() {
		t.Fatalf("NullData().IsNull() = false")
	}
	if BoolData(true).IsNull() || FunctionMarkerData().IsNull() {
		t.Fatalf("non-null variants reported IsNull() = true")
	}
	if s, ok := TextData("abc").AsString(); !ok || !s.EqualString("abc") {
		t.Fatalf("TextData.AsString() = (%v, %v)", s, ok)
	}
	if _, ok := IntData(42).AsString(); ok {
		t.Fatalf("IntData.AsString() unexpectedly succeeded")
	}
	if !FloatData(math.NaN()).IsNull() || !FloatData(math.Inf(1)).IsNull() {
		t.Fatalf("non-finite FloatData should produce NullData")
	}
	if got := FloatData(1.5).ToJSONString(); got != "1.5" {
		t.Fatalf("FloatData(1.5) = %q, want 1.5", got)
	}

	// Verify ObjectData Get preserves keys and returns false for missing or non-object.
	obj := ObjectData([]Field{
		{Key: NewHostString("b"), Value: IntData(2)},
		{Key: NewHostString("a"), Value: TextData("one")},
	})
	if v, ok := obj.Get("a"); !ok || !v.Equal(TextData("one")) {
		t.Fatalf("Get(a) = (%v, %v)", v, ok)
	}
	if _, ok := obj.Get("missing"); ok {
		t.Fatalf("Get(missing) unexpectedly succeeded")
	}
	if _, ok := NullData().Get("a"); ok {
		t.Fatalf("NullData().Get() unexpectedly succeeded")
	}
}

func TestDataToJSONAndToJSONString(t *testing.T) {
	// Verify FunctionMarker omission in objects and null rendering in arrays/top-level.
	unpaired := HostStringFromUTF16([]uint16{'x', 0xd800, '"', '\\', '\n', '\b', '\f', '\r', '\t', 0x01})
	obj := ObjectData([]Field{
		{Key: NewHostString("fn"), Value: FunctionMarkerData()},
		{Key: NewHostString("arr"), Value: ArrayData([]Data{NullData(), BoolData(false), BoolData(true), IntData(7), FunctionMarkerData()})},
		{Key: unpaired, Value: StringData(unpaired)},
		{Key: NewHostString("keep"), Value: TextData("<&>\"\\\n\t\x00")},
	})

	wantJSON := "{\"arr\":[null,false,true,7,null],\"x\\ud800\\\"\\\\\\n\\b\\f\\r\\t\\u0001\":\"x\\ud800\\\"\\\\\\n\\b\\f\\r\\t\\u0001\",\"keep\":\"<&>\\\"\\\\\\n\\t\\u0000\"}"
	if got := obj.ToJSONString(); got != wantJSON {
		t.Fatalf("ToJSONString() =\n%s\nwant:\n%s", got, wantJSON)
	}
	if got := obj.String(); got != wantJSON {
		t.Fatalf("String() mismatch")
	}
	if raw, err := obj.MarshalJSON(); err != nil || string(raw) != wantJSON || !json.Valid(raw) {
		t.Fatalf("MarshalJSON() = (%q, %v), want %q", string(raw), err, wantJSON)
	}
	if got := FunctionMarkerData().ToJSONString(); got != "null" {
		t.Fatalf("FunctionMarkerData().ToJSONString() = %q, want null", got)
	}

	// Verify ToJSON converts to standard Go JSON values with lossy UTF-8 and omitted FunctionMarker.
	j := obj.ToJSON()
	m, ok := j.(map[string]any)
	if !ok {
		t.Fatalf("ToJSON() type = %T, want map[string]any", j)
	}
	if _, exists := m["fn"]; exists {
		t.Fatalf("FunctionMarker key should be omitted from ToJSON() map")
	}
	if m[unpaired.ToStringLossy()] != unpaired.ToStringLossy() {
		t.Fatalf("lossy surrogate key/value mismatch in ToJSON()")
	}
}

func TestDataFromJSONRoundTrip(t *testing.T) {
	// Convert nested Go JSON structures into Data and back to JSON text.
	in := map[string]any{
		"nil":   nil,
		"bool":  true,
		"int":   42,
		"int64": int64(-9),
		"u64":   uint64(100),
		"float": 2.25,
		"num":   json.Number("1e10"),
		"str":   "ok",
		"arr":   []any{nil, false, "z"},
	}
	d := FromJSON(in)
	got := d.ToJSONString()
	want := "{\"arr\":[null,false,\"z\"],\"bool\":true,\"float\":2.25,\"int\":42,\"int64\":-9,\"nil\":null,\"num\":1e10,\"str\":\"ok\",\"u64\":100}"
	if got != want {
		t.Fatalf("FromJSON().ToJSONString() = %s, want %s", got, want)
	}
}

func TestDataDeepCopyAndKept(t *testing.T) {
	// Build a structure nested deeper than copyLevels (64) to exercise copyDeep.
	const depth = 150
	cur := TextData("leaf")
	for i := 0; i < depth; i++ {
		if i%2 == 0 {
			cur = ArrayData([]Data{cur, IntData(int64(i))})
		} else {
			cur = ObjectData([]Field{{Key: NewHostString("k"), Value: cur}})
		}
	}

	copied := cur.Copy()
	if !cur.Equal(copied) {
		t.Fatalf("deep Copy() result is not Equal to original")
	}

	// Mutate the copy and verify the original is unaffected.
	copied.Object[0].Value = NullData()
	if cur.Equal(copied) {
		t.Fatalf("mutating deep copy should not affect original")
	}

	// Verify Kept.IntoInner extracts the value and clears the wrapper to NullData.
	kept := NewKept(cur)
	extracted := kept.IntoInner()
	if !extracted.Equal(cur) {
		t.Fatalf("Kept.IntoInner() did not return wrapped Data")
	}
	if !kept.Data.IsNull() {
		t.Fatalf("Kept.Data was not cleared to NullData after IntoInner()")
	}
}

func TestDataEqualAndEqualJSONEdgeCases(t *testing.T) {
	// Verify Data.Equal across mismatched kinds, lengths, and payloads.
	if NullData().Equal(BoolData(false)) {
		t.Fatalf("null should not equal bool")
	}
	if !BoolData(true).Equal(BoolData(true)) || BoolData(true).Equal(BoolData(false)) {
		t.Fatalf("bool Equal mismatch")
	}
	if IntData(1).Equal(IntData(2)) || TextData("a").Equal(TextData("b")) {
		t.Fatalf("scalar Equal mismatch")
	}
	if ArrayData([]Data{IntData(1)}).Equal(ArrayData([]Data{IntData(1), IntData(2)})) {
		t.Fatalf("array length mismatch should not be Equal")
	}
	if ArrayData([]Data{IntData(1)}).Equal(ArrayData([]Data{IntData(2)})) {
		t.Fatalf("array element mismatch should not be Equal")
	}
	objA := ObjectData([]Field{{Key: NewHostString("a"), Value: IntData(1)}})
	objB := ObjectData([]Field{{Key: NewHostString("b"), Value: IntData(1)}})
	objC := ObjectData([]Field{{Key: NewHostString("a"), Value: IntData(1)}, {Key: NewHostString("b"), Value: IntData(2)}})
	if objA.Equal(objB) || objA.Equal(objC) {
		t.Fatalf("object key/length mismatch should not be Equal")
	}
	if (Data{Kind: DataKind(99)}).Equal(Data{Kind: DataKind(99)}) {
		t.Fatalf("unknown DataKind should not be Equal")
	}

	// Verify Data.EqualJSON across all standard Go JSON types.
	if !NullData().EqualJSON(nil) || NullData().EqualJSON(false) {
		t.Fatalf("NullData EqualJSON mismatch")
	}
	if !BoolData(true).EqualJSON(true) || BoolData(true).EqualJSON(false) || BoolData(true).EqualJSON("true") {
		t.Fatalf("BoolData EqualJSON mismatch")
	}
	if !IntData(42).EqualJSON(json.Number("42")) || !IntData(42).EqualJSON(42) || !IntData(42).EqualJSON(int64(42)) || !IntData(42).EqualJSON(uint64(42)) || !IntData(42).EqualJSON(float64(42)) {
		t.Fatalf("IntData EqualJSON mismatch")
	}
	if IntData(42).EqualJSON(math.NaN()) || IntData(42).EqualJSON(math.Inf(1)) || IntData(42).EqualJSON("42") {
		t.Fatalf("IntData EqualJSON should reject non-finite or non-numeric")
	}
	if !TextData("hi").EqualJSON("hi") || TextData("hi").EqualJSON("bye") || TextData("hi").EqualJSON(1) {
		t.Fatalf("TextData EqualJSON mismatch")
	}
	if FunctionMarkerData().EqualJSON(nil) {
		t.Fatalf("FunctionMarkerData should not equal JSON null")
	}
	arr := ArrayData([]Data{IntData(1), TextData("x")})
	if !arr.EqualJSON([]any{1, "x"}) || arr.EqualJSON([]any{1}) || arr.EqualJSON([]any{1, "y"}) || arr.EqualJSON("not-arr") {
		t.Fatalf("ArrayData EqualJSON mismatch")
	}

	// Small object EqualJSON: matching, missing key, duplicate key, and raw surrogate key.
	if !objA.EqualJSON(map[string]any{"a": 1}) || objA.EqualJSON(map[string]any{"b": 1}) || objA.EqualJSON("not-obj") {
		t.Fatalf("small ObjectData EqualJSON mismatch")
	}
	dupSmall := ObjectData([]Field{
		{Key: NewHostString("a"), Value: IntData(1)},
		{Key: NewHostString("a"), Value: IntData(1)},
	})
	if dupSmall.EqualJSON(map[string]any{"a": 1, "b": 1}) {
		t.Fatalf("duplicate key in small object should fail EqualJSON")
	}
	rawKeyObj := ObjectData([]Field{{Key: HostStringFromUTF16([]uint16{0xd800}), Value: IntData(1)}})
	if rawKeyObj.EqualJSON(map[string]any{"\ufffd": 1}) {
		t.Fatalf("unpaired surrogate key should fail EqualJSON")
	}

	// Large object (> 16 keys) EqualJSON: matching, duplicate key, and raw surrogate key.
	largeFields := make([]Field, 20)
	largeMap := make(map[string]any, 20)
	for i := range 20 {
		k := string(rune('a' + i))
		largeFields[i] = Field{Key: NewHostString(k), Value: IntData(int64(i))}
		largeMap[k] = i
	}
	if !ObjectData(largeFields).EqualJSON(largeMap) {
		t.Fatalf("large ObjectData EqualJSON should match")
	}
	largeFields[19] = largeFields[0]
	if ObjectData(largeFields).EqualJSON(largeMap) {
		t.Fatalf("duplicate key in large object should fail EqualJSON")
	}
	largeFields[19] = Field{Key: HostStringFromUTF16([]uint16{0xdc00}), Value: IntData(19)}
	if ObjectData(largeFields).EqualJSON(largeMap) {
		t.Fatalf("unpaired surrogate key in large object should fail EqualJSON")
	}
}

func TestHostStringAndFromJSONAdditionalBranches(t *testing.T) {
	// Verify HostString.UTF16 and JSON serialization for raw strings with surrogates and control chars.
	raw := HostStringFromUTF16([]uint16{0xd83d, 0xde00, 0xdc00, 0xd800, '\n', 0x01, 'A'})
	units := raw.UTF16()
	if len(units) != 7 || units[2] != 0xdc00 || units[3] != 0xd800 {
		t.Fatalf("raw.UTF16() = %x", units)
	}
	if got := StringData(raw).ToJSONString(); got != "\"😀\\udc00\\ud800\\n\\u0001A\"" {
		t.Fatalf("raw ToJSONString() = %s", got)
	}

	// Verify UTF-8 JSON escaping with multi-byte characters and empty json.Number fallback.
	if got := TextData("café\x02").ToJSONString(); got != "\"café\\u0002\"" {
		t.Fatalf("UTF-8 ToJSONString() = %s", got)
	}
	if got := NumberData("").ToJSONString(); got != "0" {
		t.Fatalf("empty NumberData ToJSONString() = %s, want 0", got)
	}
	if got := (Data{Kind: DataKind(99)}).ToJSON(); got != nil {
		t.Fatalf("unknown DataKind ToJSON() = %v, want nil", got)
	}

	// Verify FromJSON across int, int64, uint64, json.Number, and unsupported types.
	if !FromJSON(int(7)).Equal(IntData(7)) || !FromJSON(int64(-3)).Equal(IntData(-3)) {
		t.Fatalf("FromJSON int/int64 mismatch")
	}
	if !FromJSON(uint64(18)).Equal(NumberData("18")) || !FromJSON(json.Number("3.5")).Equal(NumberData("3.5")) {
		t.Fatalf("FromJSON uint64/json.Number mismatch")
	}
	if !FromJSON(struct{}{}).IsNull() {
		t.Fatalf("FromJSON unsupported type should produce NullData")
	}
}
