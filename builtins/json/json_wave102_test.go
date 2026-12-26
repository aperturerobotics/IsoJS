package json

import (
	"strings"
	"testing"

	jsvm "github.com/aperturerobotics/isojs/vm"
)

func BenchmarkQuoteControlEscapes(b *testing.B) {
	s := "line1\n\t\"quoted\"\\\x00\x01\x1fline2\x07\x0b\x1bend"
	b.ReportAllocs()
	for b.Loop() {
		var sb textBuf
		writeString(&sb, s)
		if sb.Len() == 0 {
			b.Fatal("empty")
		}
	}
}

func BenchmarkParseEscapedString(b *testing.B) {
	raw := "\"" + strings.Repeat("hello \\\"world\\\"\\n\\t\\r\\\\\\/\\b\\f\\u0041", 8) + "\""
	m := jsvm.NewDefault()
	b.ReportAllocs()
	for b.Loop() {
		p := parser{v: m, text: raw}
		s, _, err := p.str()
		if err != nil || len(s) == 0 {
			b.Fatal(err)
		}
	}
}

func BenchmarkStringifyIndentedTree(b *testing.B) {
	m := jsvm.NewDefault()
	Install(m)
	raw := "{\"a\":{\"b\":{\"c\":[1,2,3],\"d\":{\"e\":\"x\",\"f\":\"y\"}},\"g\":[10,20,30]},\"h\":{\"i\":{\"j\":true}}}"
	val, _, err := parseText(m, raw, false)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		out, err := stringify(m, val, options{indent: "  "})
		if err != nil || out.Kind != jsvm.KindStr {
			b.Fatal(err)
		}
	}
}

func TestJSONQuoteParseStringifyWave102(t *testing.T) {
	var sb textBuf
	writeString(&sb, "a\"b\\c\b\f\n\r\t\x00\x1f")
	if got, want := sb.String(), "\"a\\\"b\\\\c\\b\\f\\n\\r\\t\\u0000\\u001f\""; got != want {
		t.Fatalf("writeString = %q, want %q", got, want)
	}

	m := jsvm.NewDefault()
	Install(m)
	p := parser{v: m, text: "\"hi\\n\\t\\\"\\u0041\\u00e9\""}
	s, _, err := p.str()
	if err != nil || s != "hi\n\t\"A\u00e9" {
		t.Fatalf("str = %q, err=%v", s, err)
	}
	bad := parser{v: m, text: "\"\\u00ZZ\""}
	if _, _, err := bad.str(); err == nil {
		t.Fatal("expected invalid hex4 error")
	}

	val, _, err := parseText(m, "{\"a\":{\"b\":1}}", false)
	if err != nil {
		t.Fatal(err)
	}
	out, err := stringify(m, val, options{indent: "  "})
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"a\": {\n    \"b\": 1\n  }\n}"
	if got := m.Text(out.Str()); got != want {
		t.Fatalf("stringify = %q, want %q", got, want)
	}
}
