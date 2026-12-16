package hostfunc

import (
	"math"
	"testing"
)

func TestParseJSONAndDiagnostics(t *testing.T) {
	// Valid JSON with duplicate object keys (last wins, preserving order) and surrogate pair.
	res := ParseJSON("{\"a\":1,\"b\":\"\\uD83D\\uDE00\",\"a\":2,\"arr\":[true,false,null,-3.5e1]}")
	if res.IsErr() {
		t.Fatalf("ParseJSON failed: %+v", res)
	}
	aVal, _ := res.Value.Get("a")
	bVal, _ := res.Value.Get("b")
	if aVal.NumVal != 2 || bVal.StrVal.ToStringLossy() != "😀" || len(res.Value.ObjectVal) != 3 {
		t.Fatalf("unexpected parsed object: %+v", res.Value)
	}

	// Specific host-compatible SyntaxError diagnostics.
	cases := []struct {
		input string
		want  string
	}{
		{"", "JSON Parse error: Unexpected EOF"},
		{"'hi'", "JSON Parse error: Single quotes (') are not allowed in JSON"},
		{"[1,]", "JSON Parse error: Unexpected comma at the end of array expression"},
		{"{\"a\" 1}", "JSON Parse error: Expected ':' before value in object property definition"},
		{"{\"a\":1, 2:3}", "JSON Parse error: Property name must be a string literal"},
		{"\"abc", "JSON Parse error: Unterminated string"},
		{"\"\\u123\"", "JSON Parse error: \\u must be followed by 4 hex digits"},
		{"1.", "JSON Parse error: Invalid digits after decimal point"},
		{"true false", "JSON Parse error: Unable to parse JSON string"},
	}
	for _, tc := range cases {
		if got := JSONParseError(tc.input); got != tc.want {
			t.Errorf("JSONParseError(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestParseJSONEscapesAndValues(t *testing.T) {
	ok := []struct {
		in   string
		want HostValue
	}{
		{"\"a\\nb\"", StringValue("a\nb")},
		{"\"\\r\\t\\b\\f\"", StringValue("\r\t\b\f")},
		{"\"\\\\\\\"\\/\"", StringValue("\\\"/")},
		{"\"\\u0041\\u00e9\"", StringValue("Aé")},
		{"\"\\uD834\\uDD1E\"", StringValue("\U0001D11E")},
		{"\"héllo\"", StringValue("héllo")},
		{"-0", NumberValue(0)},
		{"-12", NumberValue(-12)},
		{"1.5e3", NumberValue(1500)},
		{"2E-2", NumberValue(0.02)},
		{"7e+1", NumberValue(70)},
		{" \t\r\n42 ", NumberValue(42)},
		{"true", BoolValue(true)},
		{"false", BoolValue(false)},
		{"null", NullValue()},
	}
	for _, tc := range ok {
		res := ParseJSON(tc.in)
		if res.IsErr() {
			t.Errorf("ParseJSON(%q) failed: %+v", tc.in, res.Thrown)
			continue
		}
		if res.Value.Kind != tc.want.Kind || res.Value.StrVal.ToStringLossy() != tc.want.StrVal.ToStringLossy() || res.Value.NumVal != tc.want.NumVal || res.Value.BoolVal != tc.want.BoolVal {
			t.Errorf("ParseJSON(%q) = %+v, want %+v", tc.in, res.Value, tc.want)
		}
	}

	// Overflowing numbers become ±Inf.
	if r := ParseJSON("1e400"); r.IsErr() || !math.IsInf(r.Value.NumVal, 1) {
		t.Errorf("1e400 = %+v, want +Inf", r)
	}
	if r := ParseJSON("-1e400"); r.IsErr() || !math.IsInf(r.Value.NumVal, -1) {
		t.Errorf("-1e400 = %+v, want -Inf", r)
	}
	// Exponent marker without digits is left for the trailing-token check.
	if r := ParseJSON("1e"); !r.IsErr() {
		t.Errorf("1e should fail")
	}

	// Nested arrays and objects.
	r := ParseJSON("{\"a\":[[],{},[1,{\"b\":null}]],\"c\":{}}")
	if r.IsErr() {
		t.Fatalf("nested parse failed: %+v", r.Thrown)
	}
	a, _ := r.Value.Get("a")
	if len(a.ArrayVal) != 3 || a.ArrayVal[0].Kind != HostArray || a.ArrayVal[1].Kind != HostObject || len(a.ArrayVal[2].ArrayVal) != 2 {
		t.Errorf("nested a = %+v", a)
	}
	if b, ok := a.ArrayVal[2].ArrayVal[1].Get("b"); !ok || b.Kind != HostNull {
		t.Errorf("nested b = %+v", b)
	}
}

func TestParseJSONErrors(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"\"\\x\"", "Invalid escape character x"},
		{"\"\\", "Unterminated string"},
		{"\"\\uZZZZ\"", "\\u must be followed by 4 hex digits"},
		{"\"\\u12", "\\u must be followed by 4 hex digits"},
		{"\"a\nb\"", "Unterminated string"},
		{"\"\\q", "Invalid escape character q"},
		{"-", "Invalid number"},
		{"-a", "Invalid number"},
		{"1.e5", "Invalid digits after decimal point"},
		{"undefined", "Unexpected identifier \"undefined\""},
		{"nul", "Unexpected identifier \"nul\""},
		{"abc_1$", "Unexpected identifier \"abc_1$\""},
		{"]", "Unexpected token ']'"},
		{"@", "Unrecognized token '@'"},
		{"é", "Unrecognized token 'é'"},
		{"[", "Unexpected EOF"},
		{"[1", "Expected ']'"},
		{"[1 2]", "Expected ']'"},
		{"[1,", "Unexpected EOF"},
		{"[@]", "Unrecognized token '@'"},
		{"[1@", "Unrecognized token '@'"},
		{"[1,@", "Unrecognized token '@'"},
		{"[1,x]", "Unexpected identifier \"x\""},
		{"{", "Expected '}'"},
		{"{@", "Unrecognized token '@'"},
		{"{1:2}", "Expected '}'"},
		{"{\"a\"", "Expected ':' before value in object property definition"},
		{"{\"a\"@", "Unrecognized token '@'"},
		{"{\"a\":@", "Unrecognized token '@'"},
		{"{\"a\":}", "Unexpected token '}'"},
		{"{\"a\":1@", "Unrecognized token '@'"},
		{"{\"a\":1 \"b\"", "Expected '}'"},
		{"{\"a\":1,", "Property name must be a string literal"},
		{"{\"a\":1,@", "Unrecognized token '@'"},
		{"{} []", "Unable to parse JSON string"},
		{"1 @", "Unable to parse JSON string"},
	}
	for _, tc := range cases {
		want := "JSON Parse error: " + tc.want
		if got := JSONParseError(tc.input); got != want {
			t.Errorf("JSONParseError(%q) = %q, want %q", tc.input, got, want)
		}
		if res := ParseJSON(tc.input); !res.IsErr() || res.Thrown.ErrVal.Name.ToStringLossy() != "SyntaxError" {
			t.Errorf("ParseJSON(%q) should be SyntaxError, got %+v", tc.input, res)
		}
	}

	// JSONParseError on valid input returns the generic message.
	if got := JSONParseError("[1]"); got != "JSON Parse error: Unable to parse JSON string" {
		t.Errorf("JSONParseError(valid) = %q", got)
	}
}

func TestParseJSONUnicodeEscapesAndUnderflow(t *testing.T) {
	for in, want := range map[string]string{
		"\"\\u00e9\"":        "é",
		"\"\\u00E9\"":        "é",
		"\"\\uD83D\\uDE00\"": "😀",
	} {
		if r := ParseJSON(in); r.IsErr() || r.Value.StrVal.ToStringLossy() != want {
			t.Errorf("ParseJSON(%q) = %+v, want %q", in, r, want)
		}
	}
	for _, in := range []string{"\"\\u12G4\"", "\"\\u12\"", "\"\\u-123\""} {
		if got := JSONParseError(in); got != "JSON Parse error: \\u must be followed by 4 hex digits" {
			t.Errorf("JSONParseError(%q) = %q", in, got)
		}
	}
	if r := ParseJSON("1e-400"); r.IsErr() || r.Value.NumVal != 0 {
		t.Errorf("1e-400 = %+v, want 0", r)
	}
}

func TestParseJSONKeepsLoneSurrogates(t *testing.T) {
	// A lone surrogate from an escape survives, as in the reference, and keys
	// differing only in one stay apart.
	r := ParseJSON("{\"\\uD800\":1,\"\\uDC00\":2}")
	if r.IsErr() || len(r.Value.ObjectVal) != 2 {
		t.Fatalf("ParseJSON lone surrogate keys = %+v", r)
	}
	if _, ok := r.Value.ObjectVal[0].Key.AsStr(); ok {
		t.Errorf("key %+v lost its lone surrogate", r.Value.ObjectVal[0].Key)
	}
}
