package compiler

import (
	"fmt"
	"strings"
	"testing"
)

func jsBound(code string) int {
	return NestingBound(code, false)
}

func TestNestingBracketsInStringsCommentsTemplatesAndRegexesDoNotCount(t *testing.T) {
	// Brackets inside string literals, comments, template text, and regexes do not inflate the bound.
	if jsBound("return 1") != jsBound("return \")))(((\" // (((((") {
		t.Fatalf("string/comment brackets changed bound")
	}
	if jsBound("return 1") != jsBound("/* ((( */ return 1") {
		t.Fatalf("block comment brackets changed bound")
	}
	if jsBound("return \x60${1}\x60") != jsBound("return \x60((( ${1} )))\x60") {
		t.Fatalf("template text brackets changed bound")
	}
	if jsBound("return 1") != jsBound("return /[)\\]]((/g") {
		t.Fatalf("regex brackets changed bound")
	}
}

func TestNestingGrowsWithEveryForm(t *testing.T) {
	// Every recursive syntax form increases the bound by at least one per repetition.
	forms := []struct {
		head, open, close string
	}{
		{"return ", "(", ")"},
		{"return ", "[", "]"},
		{"", "{", "}"},
		{"return ", "!", ""},
		{"return ", "- ", ""},
		{"return ", "a ? 1 : ", "0"},
		{"let a; return ", "a = ", "1"},
		{"return ", "() => ", "1"},
		{"return 1", " + 1", ""},
		{"return o", ".a()", ""},
		{"return ", "\x60${", "}\x60"},
		{"let a = 1; ", "if (a) ", "a = 2"},
		{"let a = 1; ", "if (a)\n", "a = 2"},
		{"let a = 1; ", "if (a) a = 1; else ", "a = 2"},
		{"let a = 1;\n", "if (a) a = 1\nelse ", "a = 2"},
		{"", "do ", "x; while (a)"},
		{"", "a: ", "x"},
		{"return ", "function () { return ", " }"},
	}

	for _, f := range forms {
		at := func(n int) int {
			return jsBound(f.head + strings.Repeat(f.open, n) + "1" + strings.Repeat(f.close, n))
		}
		if diff := at(200) - at(100); diff < 100 {
			t.Fatalf("%q grew by only %d (want >= 100)", f.open, diff)
		}
	}
}

func TestNestingStatementsOnOwnLinesDoNotAddUp(t *testing.T) {
	// Repeated top-level statements separated by newlines or semicolons keep a bounded depth.
	line := "if (event.type === \"x\") { const s = await tools.git.status(); return { s } }\n"
	calls := "f(x)\nlet y = 1\nconsole.log(y)\n"
	if b := jsBound(strings.Repeat(line, 200)); b >= 30 {
		t.Fatalf("repeated if-blocks bound = %d, want < 30", b)
	}
	if b := jsBound(strings.Repeat(calls, 200)); b >= 30 {
		t.Fatalf("repeated calls bound = %d, want < 30", b)
	}
	if b := jsBound(strings.Repeat("x = 1;", 1000)); b >= 10 {
		t.Fatalf("repeated assignments bound = %d, want < 10", b)
	}
}

func TestNestingUnclearTokensNeverHideNesting(t *testing.T) {
	// Ambiguous slashes, non-ASCII spaces, HTML comments, and unterminated literals preserve depth.
	const n = 400
	d := strings.Repeat("(", n) + "1" + strings.Repeat(")", n)
	typeofs := strings.Repeat("typeof\u00a0", n)
	cases := []string{
		fmt.Sprintf("let a = 1, g = 1; a++ / %s / g", d),
		fmt.Sprintf("let a = 1, g = 1; a-- /%s/ g", d),
		fmt.Sprintf("function f(s) { if (s) {} /}/.test(s); return %s }", d),
		fmt.Sprintf("function f(s) { if (s) {} /))))/.test(s); return [%s] }", d),
		fmt.Sprintf("const o = {} / %s / 2", d),
		fmt.Sprintf("let await = 1, g = 1; await / %s / g", d),
		fmt.Sprintf("let of = 1, g = 1; of / %s / g", d),
		fmt.Sprintf("const x = {}; x.return / %s / 2", d),
		fmt.Sprintf("let a = 1; a\u00a0/ %s /\u00a01", d),
		fmt.Sprintf("return %s1", typeofs),
		fmt.Sprintf("x = 1 <!-- %s", d),
		fmt.Sprintf("x = 1\n--> %s", d),
		fmt.Sprintf("// note\u2028%s", d),
		fmt.Sprintf("/* note */ %s", d),
		fmt.Sprintf("const s = 'unterminated\n%s", d),
		fmt.Sprintf("const r = /unterminated\n%s", d),
		fmt.Sprintf("let a = 1; a++ / \x60${1}\n${%s}\x60 / 1", d),
		fmt.Sprintf("let a = 1; a++ / 1 /* ((( \n */ %s", d),
		fmt.Sprintf("let a = 1; x = a++ / 'x\\\n%s'", d),
	}

	for _, c := range cases {
		if b := jsBound(c); b < n {
			preview := c
			if len(preview) > 70 {
				preview = preview[:70]
			}
			t.Fatalf("%q bounded by %d, want >= %d", preview, b, n)
		}
	}
}

func TestNestingTypeScriptHidesNoNesting(t *testing.T) {
	// TypeScript generic lists, type continuations, non-null assertions, and const/void types are bounded safely.
	const n = 400
	d := strings.Repeat("(", n) + "1" + strings.Repeat(")", n)
	cases := []string{
		fmt.Sprintf("type X = %sB%s", strings.Repeat("A<0, ", n), strings.Repeat(">", n)),
		fmt.Sprintf("const x = %s1", strings.Repeat("<T,>(a: T) => ", n)),
		fmt.Sprintf("const x = f<%sB%s>()", strings.Repeat("A<0,\n", n), strings.Repeat(">", n)),
		fmt.Sprintf("type X = %sB", strings.Repeat("keyof\n", n)),
		fmt.Sprintf("type X = %sB", strings.Repeat("abstract\nnew () => ", n)),
		fmt.Sprintf("type X = %sD", strings.Repeat("A\nextends B ? C :\n", n)),
		fmt.Sprintf("const x = 1%s", strings.Repeat(" as\nunknown", n)),
		fmt.Sprintf("const x = f<T> / %s / 1", d),
		fmt.Sprintf("const x = a! / %s / 1", d),
		fmt.Sprintf("const x = 1 as const / %s / 1", d),
		fmt.Sprintf("const x = 1 as void / %s / 1", d),
	}

	for _, c := range cases {
		if b := NestingBound(c, true); b < n {
			preview := c
			if len(preview) > 70 {
				preview = preview[:70]
			}
			t.Fatalf("TS %q bounded by %d, want >= %d", preview, b, n)
		}
	}

	// Ordinary TypeScript comparisons stay bounded without inflating across lines.
	lines := "const narrow = width < 80\nconst wide = width > 120\nif (narrow) { f<A, B>(a, b) }\n"
	if b := NestingBound(strings.Repeat(lines, 200), true); b >= 40 {
		t.Fatalf("ordinary TS lines bound = %d, want < 40", b)
	}
}

func TestNestingRegexesDivisionsAndUnmatchedClosers(t *testing.T) {
	// Unambiguous regexes and divisions remain cheap.
	if b := jsBound("const r = /[(]+/g; const q = a / b / c; return r.test(q)"); b >= 20 {
		t.Fatalf("plain regex/division bound = %d, want < 20", b)
	}
	if b := jsBound("if (a) { b() }\nconst c = d / e"); b >= 20 {
		t.Fatalf("after-block division bound = %d, want < 20", b)
	}

	// Unmatched closing brackets never reduce the bound.
	deep := "return " + strings.Repeat("(", 300) + "1" + strings.Repeat(")", 300)
	base := jsBound(deep)
	if jsBound(deep+" ]]]}}}}") < base {
		t.Fatalf("trailing unmatched closers lowered bound")
	}
	if jsBound("]]]}}}} "+deep) < base {
		t.Fatalf("leading unmatched closers lowered bound")
	}

	// Shebangs, numeric exponents, hex numbers, and for-await loops scan cleanly.
	if b := jsBound("#!/usr/bin/env node\nconst n = 1e+10 + 0x1a + .5\nfor await (const x of xs) { f(x) }\n"); b < 1 {
		t.Fatalf("unexpected bound %d for shebang/numbers/for-await", b)
	}
}

func TestNestingAdditionalBranches(t *testing.T) {
	// Unterminated and multiline block comments, escaped string continuations, and template escapes.
	if b := jsBound("/* unterminated (((("); b < 1 {
		t.Fatalf("unterminated block comment bound = %d", b)
	}
	if b := jsBound("a\n/* line1\nline2 */ b"); b < 1 {
		t.Fatalf("multiline block comment bound = %d", b)
	}
	if b := jsBound("const s = 'a\\\r\nb\\'c'"); b < 1 {
		t.Fatalf("escaped string bound = %d", b)
	}
	if b := jsBound("const s = 'unterminated"); b < 1 {
		t.Fatalf("unterminated string bound = %d", b)
	}
	if b := jsBound("const t = \x60escaped \\\x60 and unterminated"); b < 1 {
		t.Fatalf("unterminated template bound = %d", b)
	}

	// Regex ending with escaped newline, U+2028, and EOF trigger raw fallback safely.
	for _, src := range []string{"/abc\\\n/", "/abc\u2028/", "/abc\\"} {
		if b := jsBound(src); b < 1 {
			t.Fatalf("malformed regex %q bound = %d", src, b)
		}
	}

	// TypeScript raw scan with '<', plus prefix/value/keyword classifications.
	if b := NestingBound("const x = a++ / T<A<B<C>>>", true); b < 5 {
		t.Fatalf("TS raw angle scan bound = %d", b)
	}
	if b := jsBound("const o = { get x() { return this && null || true && false }, static: 1 }; void 0; o.if"); b < 1 {
		t.Fatalf("keyword/prefix classification bound = %d", b)
	}

	// Ambiguous '/' after '}' on a line with a closed single-line template literal
	// must not jump to EOF and count subsequent statements as one item.
	padded := "{\n  if (a) {\n    x = 1;\n  }\n  /^[-+*/]$/.test(s) && (f = `(${f})`);\n}\n" + strings.Repeat("const z = 1;\n", 1000)
	if b := jsBound(padded); b > 200 {
		t.Fatalf("closed backtick on ambiguous slash line inflated bound to %d", b)
	}
}
