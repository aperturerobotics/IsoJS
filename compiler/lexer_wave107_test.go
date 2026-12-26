package compiler

import (
	"strings"
	"testing"
)

func BenchmarkLexerKeywordsAndIdents(b *testing.B) {
	src := strings.Repeat("function compute(alpha, beta, gamma) { const total = alpha + beta + 42; if (total > 100) { return total * 2; } return 0; }\n", 8)
	b.ReportAllocs()
	for b.Loop() {
		l := newLexer(src)
		count := 0
		for {
			tok := l.nextToken()
			if tok.kind == tokEOF {
				break
			}
			count++
		}
		if count == 0 {
			b.Fatal("no tokens")
		}
	}
}

func TestLexerFastPathsWave107(t *testing.T) {
	l := newLexer("const x1 = 42; const y = 1_000; #priv \\u0069f")
	t1 := l.nextToken()
	if t1.kind != tokConst || t1.text != "const" {
		t.Fatalf("t1 = %+v", t1)
	}
	t2 := l.nextToken()
	if t2.kind != tokIdent || t2.text != "x1" {
		t.Fatalf("t2 = %+v", t2)
	}
	_ = l.nextToken() // =
	t4 := l.nextToken()
	if t4.kind != tokNumber || t4.num != 42 {
		t.Fatalf("t4 = %+v", t4)
	}
	_ = l.nextToken() // ;
	_ = l.nextToken() // const
	_ = l.nextToken() // y
	_ = l.nextToken() // =
	t9 := l.nextToken()
	if t9.kind != tokNumber || t9.num != 1000 {
		t.Fatalf("t9 = %+v", t9)
	}
	_ = l.nextToken() // ;
	t11 := l.nextToken()
	if t11.kind != tokPrivateIdent || t11.text != "#priv" {
		t.Fatalf("t11 = %+v", t11)
	}
	t12 := l.nextToken()
	if t12.kind != tokIf || !t12.escaped || t12.text != "if" {
		t.Fatalf("t12 = %+v", t12)
	}
}
