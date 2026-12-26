package syntax

import (
	"strings"
	"testing"
)

func BenchmarkSyntaxLexerStringsTemplatesKeywords(b *testing.B) {
	bt := string(rune(96))
	src := strings.Repeat("const msg = \"hello world from isojs\"; let tpl = "+bt+"plain template literal text"+bt+"; if (msg !== 'other') { return msg; }\n", 8)
	b.ReportAllocs()
	for b.Loop() {
		l := NewLexer(src)
		count := 0
		for {
			tok := l.Next()
			if tok.Kind == TokEOF {
				break
			}
			count++
		}
		if count == 0 {
			b.Fatal("no tokens")
		}
	}
}

func TestSyntaxLexerFastPathsWave108(t *testing.T) {
	bt := string(rune(96))
	src := "const a = \"plain\"; let b = \"esc\\n\"; " + bt + "rawtpl" + bt + "; " + bt + "a\r\nb$" + "{x}c" + bt
	l := NewLexer(src)
	var toks []Token
	for {
		tok := l.Next()
		toks = append(toks, tok)
		if tok.Kind == TokEOF {
			break
		}
	}
	if toks[0].Kind != TokConst || toks[3].Kind != TokString || toks[3].Value != "plain" {
		t.Fatalf("plain string mismatch: %+v", toks[:4])
	}
	if toks[8].Kind != TokString || toks[8].Value != "esc\n" {
		t.Fatalf("escaped string mismatch: %+v", toks[8])
	}
	if toks[10].Kind != TokNoSubTemplate || toks[10].Value != "rawtpl" || toks[10].RawValue != "rawtpl" {
		t.Fatalf("plain template mismatch: %+v", toks[10])
	}
	if toks[12].Kind != TokTemplateHead || toks[12].Value != "a\nb" || toks[12].RawValue != "a\nb" {
		t.Fatalf("CRLF template mismatch: %+v", toks[12])
	}
}
