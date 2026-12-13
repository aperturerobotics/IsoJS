package mobile

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/core"
)

func TestParseInputScalars(t *testing.T) {
	cases := []struct {
		text string
		want core.HostValue
	}{
		{"null", core.Null()},
		{"true", core.BoolValue(true)},
		{" false ", core.BoolValue(false)},
		{"0", core.NumberValue(0)},
		{"-12", core.NumberValue(-12)},
		{"3.25", core.NumberValue(3.25)},
		{"1e3", core.NumberValue(1000)},
		{"18446744073709551615", core.NumberValue(18446744073709551615)},
		{"\"hi\"", core.StringValue("hi")},
		{"\"\\u00e9\\n\"", core.StringValue("\u00e9\n")},
		{"\"\"", core.StringValue("")},
	}
	for _, c := range cases {
		got, err := ParseInput(c.text)
		if err != nil {
			t.Fatalf("ParseInput(%q): %v", c.text, err)
		}
		if got.Kind != c.want.Kind || got.Bool != c.want.Bool || got.Number != c.want.Number || got.Str != c.want.Str {
			t.Fatalf("ParseInput(%q) = %+v, want %+v", c.text, got, c.want)
		}
	}
}

func TestParseInputArrays(t *testing.T) {
	got, err := ParseInput("[]")
	if err != nil || got.Kind != core.KindArray || got.Array == nil || len(got.Array) != 0 {
		t.Fatalf("empty array = %+v, %v", got, err)
	}
	got, err = ParseInput("[1, \"a\", null, [true], {}]")
	if err != nil || got.Kind != core.KindArray || len(got.Array) != 5 {
		t.Fatalf("array = %+v, %v", got, err)
	}
	if got.Array[0].Number != 1 || got.Array[1].Str != "a" || got.Array[2].Kind != core.KindNull {
		t.Fatalf("array items = %+v", got.Array)
	}
	if inner := got.Array[3]; inner.Kind != core.KindArray || len(inner.Array) != 1 || !inner.Array[0].Bool {
		t.Fatalf("nested array = %+v", inner)
	}
	if obj := got.Array[4]; obj.Kind != core.KindObject || len(obj.Object) != 0 {
		t.Fatalf("nested object = %+v", obj)
	}
}

func TestParseInputObjectsKeepOrder(t *testing.T) {
	got, err := ParseInput(`{"z":1,"a":{"y":[2,3],"b":"s"},"m":null}`)
	if err != nil || got.Kind != core.KindObject {
		t.Fatalf("object = %+v, %v", got, err)
	}
	keys := []string{}
	for _, f := range got.Object {
		keys = append(keys, f.Key)
	}
	if strings.Join(keys, ",") != "z,a,m" {
		t.Fatalf("keys = %v", keys)
	}
	inner := got.Object[1].Value
	if inner.Kind != core.KindObject || len(inner.Object) != 2 || inner.Object[0].Key != "y" || inner.Object[1].Key != "b" {
		t.Fatalf("inner = %+v", inner)
	}
	if y := inner.Object[0].Value; len(y.Array) != 2 || y.Array[1].Number != 3 {
		t.Fatalf("inner.y = %+v", y)
	}
	if got.Object[2].Value.Kind != core.KindNull {
		t.Fatalf("m = %+v", got.Object[2].Value)
	}

	// Repeated keys stay repeated, in source order.
	got, err = ParseInput(`{"k":1,"j":2,"k":3}`)
	if err != nil || len(got.Object) != 3 {
		t.Fatalf("duplicates = %+v, %v", got, err)
	}
	if got.Object[0].Key != "k" || got.Object[0].Value.Number != 1 || got.Object[2].Key != "k" || got.Object[2].Value.Number != 3 {
		t.Fatalf("duplicates = %+v", got.Object)
	}
}

func TestParseInputErrors(t *testing.T) {
	for _, text := range []string{
		"",
		"   ",
		"1 2",
		"{} []",
		"null x",
		"{bad",
		"[1,",
		"[1 2]",
		"{\"a\" 1}",
		"{\"a\":}",
		"{1:2}",
		"]",
		"}",
		"[}",
		"{]",
		"tru",
		"\"unterminated",
		"NaN",
	} {
		got, err := ParseInput(text)
		if err == nil {
			t.Fatalf("ParseInput(%q) = %+v, want an error", text, got)
		}
		if got.Kind != core.KindUndefined {
			t.Fatalf("ParseInput(%q) gave %+v with its error", text, got)
		}
	}
	if _, err := ParseInput("1 2"); err == nil || !strings.Contains(err.Error(), "trailing") {
		t.Fatalf("trailing token error = %v", err)
	}
}

func TestDecodeJSONTokenUnexpected(t *testing.T) {
	// Delimiters and token types the decoder never yields as a value start are refused.
	if _, err := decodeJSONToken(nil, json.Delim('}')); err == nil || !strings.Contains(err.Error(), "unexpected delimiter") {
		t.Fatalf("closing delimiter = %v", err)
	}
	if _, err := decodeJSONToken(nil, json.Delim(']')); err == nil {
		t.Fatal("closing bracket accepted")
	}
	if _, err := decodeJSONToken(nil, 42); err == nil || !strings.Contains(err.Error(), "unexpected token") {
		t.Fatalf("int token = %v", err)
	}
	if v, err := decodeJSONToken(nil, math.Inf(1)); err != nil || !math.IsInf(v.Number, 1) {
		t.Fatalf("float token = %+v, %v", v, err)
	}
}
