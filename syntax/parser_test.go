package syntax_test

import (
	"testing"

	"github.com/aperturerobotics/isojs/syntax"
)

func TestLexerAndParserCoreConstructs(t *testing.T) {
	// Parse a representative JS program covering literals, operators, control flow, and functions.
	src := "const hex = 0xFF; const big = 1_000n; const re = /foo\\d+/g; function add(a, b = 1) { return a + b; }"
	prog, err := syntax.Parse(src, syntax.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse failed: %s at %d", err.Message, err.Offset)
	}
	if len(prog.Body) != 4 {
		t.Fatalf("expected 4 top-level statements, got %d", len(prog.Body))
	}

	// Verify scope analysis resolves parameters and local bindings.
	sc := syntax.Analyze(prog)
	if len(sc.Symbols) < 6 {
		t.Fatalf("expected at least 6 resolved symbols, got %d", len(sc.Symbols))
	}
}

func TestScopeCaptureAndArgumentsTracking(t *testing.T) {
	// Verify closures mark outer variables as captured and track implicit arguments usage.
	src := "function outer(x) { const a = () => arguments; return () => x + a.length; }"
	prog, err := syntax.Parse(src, syntax.ParseOptions{})
	if err != nil {
		t.Fatalf("Parse failed: %s", err.Message)
	}
	sc := syntax.Analyze(prog)

	capturedX := false
	for _, sym := range sc.Symbols {
		if sym.Name == "x" && sym.Captured {
			capturedX = true
		}
	}
	if !capturedX {
		t.Fatalf("expected parameter x to be marked captured")
	}

	fd := prog.Body[0].(*syntax.FuncDecl)
	viaArrow, ok := sc.ArgsOwner[fd.Func.ScopeID]
	if !ok || !viaArrow {
		t.Fatalf("expected outer function scope to own arguments via arrow, got ok=%v viaArrow=%v", ok, viaArrow)
	}
}

func TestParseErrorReporting(t *testing.T) {
	// Verify syntax errors return a non-nil ParseError with offset.
	cases := []string{
		"const x;",
		"function (",
		"\"unterminated",
		"/unterminated",
	}
	for _, src := range cases {
		if _, err := syntax.Parse(src, syntax.ParseOptions{}); err == nil {
			t.Errorf("expected ParseError for %q", src)
		}
	}
}

func TestParseParenthesizedTemplateSubstitution(t *testing.T) {
	// Arrow lookahead skips parenthesized templates; a substitution's closing
	// brace must resume the template rather than open a new one.
	cases := []string{
		"(`a${R}b`);",
		"(await f(`cd ${R} && git diff --stat`)).output;",
		"(f(`${x}`, `${{ a: 1 }.a} ${`n${y}`}`));",
		"const g = (s = `${x}`) => s;",
	}
	for _, src := range cases {
		if _, err := syntax.Parse(src, syntax.ParseOptions{}); err != nil {
			t.Errorf("Parse(%q): %s at %d", src, err.Message, err.Offset)
		}
	}
}

// TestParseParenthesizedRegexEscapesNoHang verifies that backslash escapes
// inside parenthesized regex literals (which trigger looksLikeArrowParams
// speculative scanning) never loop infinitely in Lexer.Next and parse cleanly.
func TestParseParenthesizedRegexEscapesNoHang(t *testing.T) {
	validCases := []string{
		`display((t2.match(/receipts,\n/g) || []).length)`,
		`const n = (s.match(/\d+/g) || []).length`,
		`const q = (s.match(/don't/g) || []).length`,
		`(/\s+/.test(x))`,
	}
	for _, src := range validCases {
		if _, err := syntax.Parse(src, syntax.ParseOptions{}); err != nil {
			t.Fatalf("Parse(%q) unexpected error: %v", src, err)
		}
	}

	// Stray backslashes or bad Unicode escapes inside parens must terminate
	// with a syntax error rather than hanging.
	invalidCases := []string{
		`(\n)`,
		`(\uZZ)`,
	}
	for _, src := range invalidCases {
		if _, err := syntax.Parse(src, syntax.ParseOptions{}); err == nil {
			t.Fatalf("Parse(%q) expected syntax error, got nil", src)
		}
	}
}

func TestRegexLineTerminatorUnterminated(t *testing.T) {
	// A line terminator ends a regex literal unterminated, U+2028 and U+2029
	// and one after a backslash included.
	for _, src := range []string{"x = /a\n/", "x = /a\u2028/", "x = /a\u2029/", "x = /a\\\n/", "x = /a\\\u2028/"} {
		_, err := syntax.Parse(src, syntax.ParseOptions{})
		if err == nil || err.Message != "Unterminated regular expression" {
			t.Fatalf("Parse(%q) = %v, want Unterminated regular expression", src, err)
		}
	}
}

func TestBadUnicodeEscapeEndsAtTheBacktick(t *testing.T) {
	// A tagged template may hold a bad \u, and the text after it is ordinary.
	for _, src := range []string{"f(r`\\u{`, 1)", "f(r`\\u`, 1)", "f(r`\\u{zz}`, 1)", "f(r`\\u{110000}`, 1)", "f(r`\\u0`, 1)"} {
		prog, err := syntax.Parse(src, syntax.ParseOptions{})
		if err != nil {
			t.Fatalf("Parse(%q): %v", src, err)
		}
		call := prog.Body[0].(*syntax.ExprStmt).Expr.(*syntax.CallExpr)
		if len(call.Args) != 2 {
			t.Fatalf("Parse(%q) read %d arguments, want 2", src, len(call.Args))
		}
	}
}

func TestMissingOperandIsAnError(t *testing.T) {
	for _, src := range []string{",,", "= ?", "x = { []: 1 }", "({ [default", "class A { [ }", "(`\\u{"} {
		if _, err := syntax.Parse(src, syntax.ParseOptions{}); err == nil {
			t.Fatalf("Parse(%q) succeeded, want a syntax error", src)
		}
	}
}
