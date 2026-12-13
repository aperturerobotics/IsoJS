package modules

import (
	"slices"
	"strings"
	"testing"
)

// parseOK parses code as a module, failing the test on a syntax error.
func parseOK(t *testing.T, code string, typescript bool) *parsedModule {
	t.Helper()
	parsed, err := parseModule(code, "m.js", typescript)
	if err != nil {
		t.Fatalf("parse %q: %s", code, err.Message)
	}
	return parsed
}

// parseErr parses code expecting a syntax error and returns its reason, line and column.
func parseErr(t *testing.T, code string, typescript bool) (string, uint32, uint32) {
	t.Helper()
	_, err := parseModule(code, "m.js", typescript)
	if err == nil {
		t.Fatalf("parse %q: expected a syntax error", code)
	}
	if err.Kind != ModuleErrorParse || err.Diag == nil || err.Diag.Location == nil {
		t.Fatalf("parse %q: malformed error %+v", code, err)
	}
	return err.Message, err.Diag.Location.Line, err.Diag.Location.Column
}

// wantErr checks that code fails to parse with a reason containing want.
func wantErr(t *testing.T, code string, typescript bool, want string) {
	t.Helper()
	reason, _, _ := parseErr(t, code, typescript)
	if !strings.Contains(reason, want) {
		t.Errorf("parse %q: reason %q does not contain %q", code, reason, want)
	}
}

// lowerOK lowers code as a module, failing the test on error.
func lowerOK(t *testing.T, code string, typescript bool, kind LowerKind) LoweredModule {
	t.Helper()
	lowered, err := lowerModule(code, "m.js", typescript, kind, func(string) bool { return true })
	if err != nil {
		t.Fatalf("lower %q: %s", code, err.Message)
	}
	return lowered
}

// hasTLA reports whether code awaits at its top level.
func hasTLA(t *testing.T, code string) bool {
	t.Helper()
	analysis, err := analyzeModule(code, "m.js", false)
	if err != nil {
		t.Fatalf("analyze %q: %s", code, err.Message)
	}
	return analysis.LocalHasTLA
}

// importsOf returns the runtime import specifiers of code, with JSON imports marked.
func importsOf(t *testing.T, code string, typescript bool) []string {
	t.Helper()
	analysis, err := analyzeModule(code, "m.js", typescript)
	if err != nil {
		t.Fatalf("analyze %q: %s", code, err.Message)
	}
	var out []string
	for _, imp := range analysis.StaticImports {
		label := imp.Specifier
		if imp.Kind == ImportKindJSON {
			label += "#json"
		}
		out = append(out, label)
	}
	return out
}

// exportNames returns exported=local for every export of every declaration in a parsed module.
func exportNames(p *parsedModule) []string {
	var out []string
	for _, decl := range p.decls {
		for _, entry := range decl.exports {
			out = append(out, entry.exported+"="+entry.local)
		}
	}
	return out
}

// prologueAndBody splits lowered code at the end of its one-line prologue.
func prologueAndBody(code string) (string, string) {
	newline := strings.IndexByte(code, '\n')
	return code[:newline], code[newline+1:]
}

func TestLowerPositions(t *testing.T) {
	// Lines and UTF-16 columns count from one, astral runes as two units.
	code := "ab\n😀x\né"
	cases := []struct {
		offset       int
		line, column uint32
	}{
		{0, 1, 1}, {2, 1, 3}, {3, 2, 1}, {7, 2, 3}, {8, 2, 4}, {9, 3, 1}, {100, 3, 2}, {-5, 1, 1},
	}
	for _, tc := range cases {
		if line, column := lineColumn(code, tc.offset); line != tc.line || column != tc.column {
			t.Errorf("lineColumn(%d) = %d:%d, want %d:%d", tc.offset, line, column, tc.line, tc.column)
		}
	}

	// An offset inside a UTF-8 sequence moves back to its start.
	if runeBoundary(code, 5) != 3 || runeBoundary(code, 11) != 11 || runeBoundary(code, 10) != 9 || runeBoundary(code, 99) != len(code) {
		t.Fatalf("runeBoundary = %d %d %d", runeBoundary(code, 5), runeBoundary(code, 11), runeBoundary(code, 10))
	}
	if utf16Width("a😀é") != 4 || utf16Width("") != 0 {
		t.Fatal("utf16Width")
	}

	// A parse error reports where it happened.
	_, line, column := parseErr(t, "let s = '😀';\n  )", false)
	if line != 2 || column != 3 {
		t.Fatalf("error at %d:%d", line, column)
	}
	_, err := parseModule("😀 )", "pos.js", false)
	if err.Diag.Location.Column != 4 || !strings.Contains(err.Diag.Message, "SyntaxError: Unexpected token ')'\n    at pos.js:1:4") {
		t.Fatalf("diag = %+v", err.Diag)
	}
}

func TestLowerLexerValidation(t *testing.T) {
	// Unterminated literals and comments.
	wantErr(t, "let s = 'abc", false, "Unterminated string constant")
	wantErr(t, "let s = 1; /* open", false, "Unterminated comment")
	wantErr(t, "let r = /abc", false, "Unterminated regular expression")
	wantErr(t, "let t = `abc", false, "Unterminated template literal")

	// Delimiters must balance.
	wantErr(t, "f(]", false, "Unexpected token ']'")
	wantErr(t, ")", false, "Unexpected token ')'")
	wantErr(t, "if (x) {", false, "'{' is never closed")

	// Template substitutions are lexed and checked too.
	wantErr(t, "let t = `${ 'open }`", false, "Unterminated")
	wantErr(t, "let t = `${ (a }`", false, "'(' is never closed")
	wantErr(t, "let t = `${ a) }`", false, "Unexpected token ')'")
	wantErr(t, "let t = `a ${ b", false, "Unterminated template literal")

	// Well-formed literals pass, including escapes, classes and nested templates.
	for _, code := range []string{
		"let s = 'a\\\\';",
		"let r = /[/]\\//g;",
		"let t = `a\\`${ {x: 1}.x } ${`in ${'n'} ${\"q\"}`} $ {}`;",
		"let c = 1; // trailing comment without newline",
		"/* block */ let d = 1; /* another */",
		"#!/usr/bin/env node\nlet e = 1;",
		"#!/only/a/hashbang",
	} {
		parseOK(t, code, false)
	}

	// Syntax-error directives in line and block comments fail with their reason.
	reason, line, _ := parseErr(t, "let a = 1;\n// @syntax-error: Custom reason\n", false)
	if reason != "Custom reason" || line != 2 {
		t.Fatalf("directive = %q at %d", reason, line)
	}
	wantErr(t, "/*  @syntax-error: Block reason\nmore */", false, "Block reason")
	reason, _, _ = parseErr(t, "/* @syntax-error: First line\n second line */", false)
	if reason != "First line" {
		t.Fatalf("multi-line directive reason = %q", reason)
	}
	parseOK(t, "// not @syntax-error: here\n", false)
}

func TestLowerLiteralHelpers(t *testing.T) {
	// A regex ends at an unescaped slash outside a character class.
	for text, want := range map[string]bool{
		"/a/": true, "/[/]/": true, "/\\//": true, "/[]]/": true,
		"/[/]": false, "/a\n/": false, "/abc": false, "/\\": false,
	} {
		if got := regexClosed(text); got != want {
			t.Errorf("regexClosed(%q) = %v", text, got)
		}
	}

	// A string closes with an unescaped copy of its opening quote.
	for text, want := range map[string]bool{"'a'": true, "'": false, "'a\"": false, "'a\\'": false, "'a\\\\'": true} {
		if got := stringClosed(text); got != want {
			t.Errorf("stringClosed(%q) = %v", text, got)
		}
	}

	// Template parts report their end and substitution spans.
	code := "x=`a${b}c${ {d} }\\${e}`;"
	end, subs, closed := templateParts(code, 2)
	if !closed || end != len(code)-1 || len(subs) != 2 || code[subs[0][0]:subs[0][1]] != "b" || code[subs[1][0]:subs[1][1]] != " {d} " {
		t.Fatalf("templateParts = %d %v %v", end, subs, closed)
	}
	nested := "`${ '}' + \"}\" + `${1}` + \\x }`"
	if _, subs, closed := templateParts(nested, 0); !closed || len(subs) != 1 {
		t.Fatalf("nested = %v %v", subs, closed)
	}
	if end, subs, closed := templateParts("`${ a", 0); closed || end != 5 || len(subs) != 1 || subs[0] != [2]int{3, 5} {
		t.Fatalf("open substitution = %d %v %v", end, subs, closed)
	}
	if _, _, closed := templateParts("`abc", 0); closed {
		t.Fatal("open template")
	}
}

func TestLowerTopLevelAwait(t *testing.T) {
	cases := map[string]bool{
		// Plain top-level awaits, including for await and awaits nested in blocks and calls.
		"await x;":                        true,
		"for await (const x of y) {}":     true,
		"if (a) { await b; }":             true,
		"f(await g());":                   true,
		"label: { await x; }":             true,
		"const o = { [await k]: 1 };":     true,
		"class A extends (await base) {}": true,
		"while (await next()) {}":         true,
		"for (;;) { await x; }":           true,
		"switch (a) { case 1: await x; }": true,
		"try {} catch (e) { await x; }":   true,
		"(a) { await x; }":                true,

		// Awaits in functions, methods, arrows and class bodies are not top level.
		"async function f() { await x; }":           false,
		"const f = async function () { await x; };": false,
		"const f = async () => { await x; };":       false,
		"const f = async () => await x;":            false,
		"const f = async x => await x, y = 1;":      false,
		"class A { async m() { await x; } }":        false,
		"class A { static { await; } }":             false,
		"const o = { async m() { await x; } };":     false,
		"const o = { async [k]() { await x; } };":   false,
		"const o = { async *g() { await x; } };":    false,
		"m(a) { await x; }":                         false,
		"f<T>(a) { await x; }":                      false,

		// Await as a property or label is not an await.
		"x.await;":  false,
		"await: 1;": false,

		// An arrow body ends at a comma, semicolon, closing delimiter, ternary colon or line break.
		"const f = async () => await a, b = await c;":           true,
		"f(async () => await a); await b;":                      true,
		"[async () => await a]; await b;":                       true,
		"const o = { f: async () => await a }; await b;":        true,
		"const g = async () => c ? await a : await b; await d;": true,
		"const g = async () => c ? await a : await b;":          false,
		"const g = async () => c?.d ? await a : b\nawait c":     true,
		"const g = async () => await a\nawait b":                true,
		"const g = async () => await a\n+ b":                    false,
		"const g = async () => x\ntypeof y; await z":            true,
		"const g = async () => x\nin y; await z":                true,
		"const g = async () => x\ninstanceof Y":                 false,
		"const g = async () => (await a);":                      false,
		"x ? async () => await y : await z;":                    true,

		// Template substitutions inherit their enclosing scope.
		"const s = `${await x}`;":                     true,
		"async function f() { return `${await x}`; }": false,
		"const f = async () => `${await x}`;":         false,
		"const s = `${ `${await x}` }`;":              true,
	}
	for code, want := range cases {
		if got := hasTLA(t, code); got != want {
			t.Errorf("hasTLA(%q) = %v, want %v", code, got, want)
		}
	}

	// Top-level return is recorded outside functions only.
	if p := parseOK(t, "if (a) return;", false); !p.scope.hasReturn {
		t.Fatal("top-level return")
	}
	for _, code := range []string{"function f() { return 1; }", "x.return;", "return: 1;", "const f = () => { return 1; };"} {
		if p := parseOK(t, code, false); p.scope.hasReturn {
			t.Errorf("%q should not record a top-level return", code)
		}
	}
}

func TestLowerScopeHelpers(t *testing.T) {
	ident := func(text string) token { return token{kind: tokIdent, text: text} }
	punct := func(text string) token { return token{kind: tokPunct, text: text} }
	type tokCase struct {
		tok  token
		want bool
	}

	// Callable owners: names other than control keywords, and ] > * punctuators.
	for _, tc := range []tokCase{
		{ident("f"), true}, {ident("if"), false}, {ident("await"), false}, {punct("]"), true}, {punct(">"), true},
		{punct("*"), true}, {punct("="), false}, {token{kind: tokNumber, text: "1"}, false},
	} {
		if callableOwner(tc.tok) != tc.want {
			t.Errorf("callableOwner(%+v)", tc.tok)
		}
	}

	// Tokens that can end an expression and tokens that can only start a statement.
	for _, tc := range []tokCase{
		{ident("x"), true}, {ident("in"), false}, {token{kind: tokNumber}, true}, {token{kind: tokString}, true},
		{token{kind: tokTemplate}, true}, {token{kind: tokRegex}, true}, {punct(")"), true}, {punct("]"), true},
		{punct("}"), true}, {punct("++"), true}, {punct("--"), true}, {punct("+"), false}, {token{kind: tokEOF}, false},
	} {
		if endsExpression(tc.tok) != tc.want {
			t.Errorf("endsExpression(%+v)", tc.tok)
		}
	}
	for _, tc := range []tokCase{
		{ident("x"), true}, {ident("instanceof"), false}, {token{kind: tokNumber}, true}, {token{kind: tokString}, true},
		{punct("("), false}, {token{kind: tokTemplate}, false},
	} {
		if startsStatement(tc.tok) != tc.want {
			t.Errorf("startsStatement(%+v)", tc.tok)
		}
	}

	// A line break ends a statement only between such tokens.
	p := parseOK(t, "a\nb c\n(d) e\n in", false)
	tok := p.tokens
	if !p.asiBreak(tok[0], tok[1]) || p.asiBreak(tok[1], tok[2]) || p.asiBreak(tok[2], tok[3]) || p.asiBreak(tok[6], tok[7]) {
		t.Fatal("asiBreak")
	}
	if p.asiBreak(tok[1], tok[0]) {
		t.Fatal("asiBreak with reversed tokens")
	}

	// An arrow body ends at its terminators; a colon only once its ternaries close.
	w := &scopeWalker{module: p}
	arrow := &arrowFrame{}
	for _, text := range []string{",", ";", ")", "]", "}", ":"} {
		if !w.endsArrowBody(arrow, tok[0], punct(text), 1) {
			t.Errorf("endsArrowBody(%q)", text)
		}
	}
	if w.endsArrowBody(&arrowFrame{ternaries: 1}, tok[0], punct(":"), 1) || w.endsArrowBody(arrow, tok[0], punct("+"), 1) {
		t.Fatal("endsArrowBody should continue")
	}
	if !w.endsArrowBody(arrow, tok[0], tok[1], 1) || w.endsArrowBody(arrow, tok[0], tok[1], 0) {
		t.Fatal("endsArrowBody at a line break")
	}

	// Unexpected tokens and end of input are named.
	if err := p.unexpected(1); err.Message != "Unexpected token 'b'" {
		t.Fatalf("unexpected = %q", err.Message)
	}
	if err := p.unexpected(99); err.Message != "Unexpected end of input" {
		t.Fatalf("unexpected eof = %q", err.Message)
	}
	if !isTypeModifierFollower(ident("A")) || !isTypeModifierFollower(token{kind: tokString}) || isTypeModifierFollower(ident("as")) || isTypeModifierFollower(punct("}")) {
		t.Fatal("isTypeModifierFollower")
	}
	if jsonExportMissing("./d.json", "x") != "JSON module './d.json' does not provide an export named 'x'." {
		t.Fatal("jsonExportMissing")
	}
}

func TestLowerDynamicImports(t *testing.T) {
	// Each import( names this module as the referrer and keeps its arguments and lines.
	code := "const a = import(\"./a\");\nconst b = import(spec);\nconst c = import(\"./c\", { with: { type: \"json\" } });\nconst d = import\n(\"./d\");\nx.import(1); import.meta.url;"
	p := parseOK(t, code, false)
	if len(p.scope.dynamicImports) != 4 || len(p.decls) != 0 {
		t.Fatalf("dynamic imports = %d decls = %d", len(p.scope.dynamicImports), len(p.decls))
	}
	lowered := lowerOK(t, code, false, LowerKind{})
	_, body := prologueAndBody(lowered.Code)
	for _, want := range []string{
		"__ps_mod.import(\"m.js\",\"./a\")",
		"__ps_mod.import(\"m.js\",spec)",
		"__ps_mod.import(\"m.js\",\"./c\", { with: { type: \"json\" } })",
		"__ps_mod.import(\"m.js\",\n\"./d\")",
		"x.import(1); import.meta.url;",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("lowered body %q lacks %q", body, want)
		}
	}
	if strings.Count(body, "\n") != strings.Count(code, "\n")+1 || len(lowered.StaticImports) != 0 {
		t.Fatalf("lines or static imports changed: %q", lowered.Code)
	}

	// An entry with only a dynamic import is still lowered; one without module syntax is not.
	if got := lowerOK(t, "import('./a');", false, LowerKind{IsEntry: true}); !strings.HasPrefix(got.Code, "\"use strict\";\n") {
		t.Fatalf("entry = %q", got.Code)
	}
	if got := lowerOK(t, "let x = 1;", false, LowerKind{IsEntry: true}); got.Code != "let x = 1;" || got.PrologueLines != 0 {
		t.Fatalf("plain entry = %+v", got)
	}

	// Dynamic imports inside template substitutions are found too.
	if p := parseOK(t, "`${import('./t')}`", false); len(p.scope.dynamicImports) != 1 {
		t.Fatal("dynamic import in a template")
	}
}

func TestLowerImportForms(t *testing.T) {
	code := strings.Join([]string{
		"import def from './default';",
		"import * as ns from './ns';",
		"import { a, b as c, 'str name' as d, default as e } from './named';",
		"import './side';",
		"import def2, { f } from './combo';",
		"import def3, * as ns3 from './combo-ns'",
		"import {} from './empty';",
		"import data from './d.json' with { type: 'json' };",
		"import * as data2 from './d.json' with { 'type': \"json\", };",
		"import { default as data3 } from './d.json' with { type: 'json' };",
		"import from from './from';",
		"import x = require('./ignored');",
		"obj.import;",
	}, "\n")
	p := parseOK(t, code, false)
	if len(p.decls) != 11 {
		t.Fatalf("decls = %d", len(p.decls))
	}
	wantImports := []string{"./default", "./ns", "./named", "./side", "./combo", "./combo-ns", "./empty", "./d.json#json", "./from"}
	if got := importsOf(t, code, false); !slices.Equal(got, wantImports) {
		t.Fatalf("imports = %v", got)
	}

	// Each binding names the export it reads.
	named := p.decls[2].bindings
	if len(named) != 4 || named[1].local != "c" || named[1].imported != "b" || named[2].imported != "str name" || named[2].local != "d" || named[3].imported != "default" {
		t.Fatalf("named = %+v", named)
	}
	if b := p.decls[5].bindings; len(b) != 2 || b[0].local != "def3" || !b[1].namespace || b[1].local != "ns3" {
		t.Fatalf("default + namespace = %+v", b)
	}

	// Lowering binds each name from a loaded namespace and loads side-effect imports bare.
	lowered := lowerOK(t, code, false, LowerKind{})
	prologue, body := prologueAndBody(lowered.Code)
	for _, want := range []string{
		"const __ps_0=__ps_mod.require(\"m.js\",\"./default\",\"js\");const def=__ps_0.default;",
		"const ns=__ps_1;",
		"const a=__ps_2.a,c=__ps_2.b,d=__ps_2[\"str name\"],e=__ps_2.default;",
		"__ps_mod.require(\"m.js\",\"./side\",\"js\");",
		"const def2=__ps_3.default,f=__ps_3.f;",
		"__ps_mod.require(\"m.js\",\"./empty\",\"js\");",
		"__ps_mod.require(\"m.js\",\"./d.json\",\"json\")",
		"const from=",
	} {
		if !strings.Contains(prologue, want) {
			t.Fatalf("prologue %q lacks %q", prologue, want)
		}
	}
	if !strings.HasPrefix(prologue, "(function(__ps_mod, __ps_exports) {\"use strict\";") {
		t.Fatalf("prologue = %q", prologue)
	}
	if strings.Contains(body, "import def") || !strings.Contains(body, "import x = require('./ignored');") || !strings.HasSuffix(body, "\n});") {
		t.Fatalf("body = %q", body)
	}
	if lines := strings.Split(body, "\n"); len(lines) != strings.Count(code, "\n")+2 || len(lines[0]) != len("import def from './default';") {
		t.Fatalf("lines not preserved: %q", body)
	}
	wantStatic := []string{"./default", "./ns", "./named", "./side", "./combo", "./combo-ns", "./empty", "./d.json", "./d.json", "./d.json", "./from"}
	if !slices.Equal(lowered.StaticImports, wantStatic) {
		t.Fatalf("static imports = %v", lowered.StaticImports)
	}

	// Imports inside blocks are not declarations.
	if p := parseOK(t, "{ import('./a'); }\nif (x) { y.import; }", false); len(p.decls) != 0 {
		t.Fatal("nested import")
	}
}

func TestLowerImportErrors(t *testing.T) {
	cases := map[string]string{
		"import * from './a';":                                                 "Unexpected token 'from'",
		"import * as 'x' from './a';":                                          "Unexpected token 'as'",
		"import { a b } from './a';":                                           "Unexpected token 'b'",
		"import { a as } from './a';":                                          "Unexpected token '}'",
		"import { , } from './a';":                                             "Unexpected token ','",
		"import a from b;":                                                     "Unexpected token 'from'",
		"import a":                                                             "Unexpected end of input",
		"import a { b } from './a';":                                           "Unexpected token '{'",
		"import a, from './a';":                                                "Unexpected token 'from'",
		"import defer * as ns from './a';":                                     "This form of `import` is not supported.",
		"import source wasm from './a.wasm';":                                  "This form of `import` is not supported.",
		"import a from './a' with { type: 1 };":                                "Import attribute values must be string literals.",
		"import a from './a' with { type };":                                   "Unexpected token 'type'",
		"import a from './a' with { type: 'json' type: 'json' };":              "Unexpected token 'type'",
		"import a from './a' with { type: 'json', type: 'json' };":             "Duplicate import attribute 'type' on './a'.",
		"import a from './a' with { mode: 'x' };":                              "Unsupported import attribute 'mode' on './a'.",
		"import a from './a' with { type: 'css' };":                            "Unsupported import attribute 'type: css' on './a'.",
		"import a from './a' assert { type: 'json' };":                         "Import assertions (`assert`) are not supported",
		"import { x } from './d.json' with { type: 'json' };":                  "JSON module './d.json' does not provide an export named 'x'.",
		"import d, { default as e, y } from './d.json' with { type: 'json' };": "does not provide an export named 'y'.",
	}
	for code, want := range cases {
		wantErr(t, code, false, want)
	}

	// The error points at the offending specifier.
	_, _, column := parseErr(t, "import { default as x, bad } from './d.json' with { type: 'json' };", false)
	if column != 24 {
		t.Fatalf("json error column = %d", column)
	}

	// Default bindings named after a phase keyword are still default bindings.
	for _, code := range []string{"import defer from './a';", "import source, { a } from './a';", "import defer, * as ns from './a';"} {
		if got := importsOf(t, code, false); !slices.Equal(got, []string{"./a"}) {
			t.Errorf("%q imports %v", code, got)
		}
	}
}

func TestLowerTypeScriptImports(t *testing.T) {
	code := strings.Join([]string{
		"import type T from './t1';",
		"import type { U } from './t2';",
		"import type * as V from './t3';",
		"import { type W, value } from './mixed';",
		"import { type X, type Y } from './types-only';",
		"import { type as alias } from './type-binding';",
		"import { type } from './type-name';",
		"import type from './default-type';",
		"import def, { type Z } from './default-and-type';",
		"import { type J } from './j.json' with { type: 'json' };",
		"export type { T as T2 };",
		"export type * from './t4';",
		"export { type W as W2 };",
		"export { type K } from './k';",
		"export interface I {}",
		"export default interface DI {}",
		"export const enum E { A }",
		"export type Alias = string;",
	}, "\n")
	got := importsOf(t, code, true)
	want := []string{"./mixed", "./type-binding", "./type-name", "./default-type", "./default-and-type"}
	if !slices.Equal(got, want) {
		t.Fatalf("ts imports = %v", got)
	}
	p := parseOK(t, code, true)
	if !p.decls[0].typeOnly || !p.decls[4].typeOnly || p.decls[3].typeOnly || !p.decls[3].bindings[0].typeOnly {
		t.Fatalf("type-only flags = %+v", p.decls[:5])
	}
	if b := p.decls[5].bindings[0]; b.imported != "type" || b.local != "alias" || b.typeOnly {
		t.Fatalf("type as alias = %+v", b)
	}

	// Lowering drops type-only names and blanks every declaration.
	lowered := lowerOK(t, code, true, LowerKind{})
	prologue, body := prologueAndBody(lowered.Code)
	if strings.Contains(prologue, "W=") || strings.Contains(prologue, "./t1") || !strings.Contains(prologue, "value=") || !strings.Contains(prologue, "const def=") {
		t.Fatalf("ts prologue = %q", prologue)
	}
	if strings.Contains(prologue, "\"W2\"") || strings.Contains(prologue, "\"K\"") || strings.Contains(prologue, "\"T2\"") {
		t.Fatalf("type exports leaked: %q", prologue)
	}
	for _, kept := range []string{"interface I {}", "interface DI {}", "const enum E { A }", "type Alias = string;"} {
		if !strings.Contains(body, kept) || strings.Contains(body, "export "+kept) {
			t.Fatalf("ts body %q around %q", body, kept)
		}
	}

	// In JavaScript, type is an ordinary name.
	if got := importsOf(t, "import { type } from './a';", false); !slices.Equal(got, []string{"./a"}) {
		t.Fatalf("js type import = %v", got)
	}
}

func TestLowerExportForms(t *testing.T) {
	code := strings.Join([]string{
		"const a = 1, b = 2;",
		"export { a, b as c };",
		"export { a as \"str name\" } from './m';",
		"export * from './star';",
		"export * as ns from './ns';",
		"export * as 'quoted ns' from './qns';",
		"export function f() {}",
		"export async function g() {}",
		"export function* h() {}",
		"export class C {}",
		"export const { p, q: r, s: [t, ...u], ...rest } = obj;",
		"export let [x, , y = 1, { z }, ...more] = arr;",
		"export var v1 = 1, v2;",
		"export { default } from './def';",
		"export { j } from './j.json' with { type: 'json' };",
	}, "\n")
	wantErr(t, code, false, "JSON module './j.json' does not provide an export named 'j'.")
	code = strings.Replace(code, "export { j }", "export { default as j }", 1)
	p := parseOK(t, code, false)
	names := exportNames(p)
	for _, want := range []string{"a=a", "c=b", "str name=a", "f=f", "g=g", "h=h", "C=C", "p=p", "r=r", "t=t", "u=u", "rest=rest",
		"x=x", "y=y", "z=z", "more=more", "v1=v1", "v2=v2", "default=default", "j=default"} {
		if !slices.Contains(names, want) {
			t.Fatalf("exports %v lack %q", names, want)
		}
	}
	if slices.Contains(names, "q=q") || slices.Contains(names, "s=s") {
		t.Fatalf("pattern keys exported: %v", names)
	}
	if got := importsOf(t, code, false); !slices.Equal(got, []string{"./m", "./star", "./ns", "./qns", "./def", "./j.json#json"}) {
		t.Fatalf("export imports = %v", got)
	}

	// Lowering turns each export into a live getter and star re-exports into one runtime call.
	lowered := lowerOK(t, code, false, LowerKind{})
	prologue, body := prologueAndBody(lowered.Code)
	for _, want := range []string{
		"Object.defineProperty(__ps_exports,\"c\",{enumerable:true,get(){return b;}});",
		"Object.defineProperty(__ps_exports,\"str name\",{enumerable:true,get(){return __ps_0.a;}});",
		"Object.defineProperty(__ps_exports,\"ns\",{enumerable:true,get(){return __ps_2;}});",
		"Object.defineProperty(__ps_exports,\"quoted ns\",{enumerable:true,get(){return __ps_3;}});",
		"Object.defineProperty(__ps_exports,\"rest\",{enumerable:true,get(){return rest;}});",
		"__ps_mod.reexportAll(__ps_exports,[__ps_1]);",
	} {
		if !strings.Contains(prologue, want) {
			t.Fatalf("prologue %q lacks %q", prologue, want)
		}
	}
	for _, kept := range []string{"       function f() {}", "       async function g() {}", "       class C {}", "       let [x, , y = 1"} {
		if !strings.Contains(body, kept) {
			t.Fatalf("body %q lacks %q", body, kept)
		}
	}

	// Export * from a JSON module re-exports nothing but is allowed, as is a namespace of it.
	for _, code := range []string{
		"export * from './d.json' with { type: 'json' };",
		"export * as data from './d.json' with { type: 'json' };",
	} {
		if got := importsOf(t, code, false); !slices.Equal(got, []string{"./d.json#json"}) {
			t.Fatalf("%q imports %v", code, got)
		}
	}
}

func TestLowerExportDefault(t *testing.T) {
	cases := []struct {
		code   string
		kind   declKind
		local  string
		semiAt int
	}{
		{"export default function named() {}", declExportDefaultNamed, "named", -1},
		{"export default async function named() {}", declExportDefaultNamed, "named", -1},
		{"export default function* gen() {}", declExportDefaultNamed, "gen", -1},
		{"export default class Name {}", declExportDefaultNamed, "Name", -1},
		{"export default class Name extends Base {}", declExportDefaultNamed, "Name", -1},
		{"export default abstract class Abs {}", declExportDefaultNamed, "Abs", -1},
		{"export default function () {}", declExportDefaultExpr, "", len("export default function () {}")},
		{"export default function ({ a } = {}) { return a; } f()", declExportDefaultExpr, "", len("export default function ({ a } = {}) { return a; }")},
		{"export default async function () {}", declExportDefaultExpr, "", len("export default async function () {}")},
		{"export default class {}", declExportDefaultExpr, "", len("export default class {}")},
		{"export default class extends Base { m() {} }", declExportDefaultExpr, "", len("export default class extends Base { m() {} }")},
		{"export default class extends mix([A], {b: 1}) {}", declExportDefaultExpr, "", len("export default class extends mix([A], {b: 1}) {}")},
		{"export default 1 + 2;", declExportDefaultExpr, "", -1},
		{"export default async\nfunction f() {}", declExportDefaultExpr, "", -1},
		{"export default", declExportDefaultExpr, "", -1},
	}
	for _, tc := range cases {
		p := parseOK(t, tc.code, true)
		if len(p.decls) == 0 {
			t.Fatalf("%q: no declaration", tc.code)
		}
		d := p.decls[0]
		if d.kind != tc.kind || d.semicolonAt != tc.semiAt {
			t.Errorf("%q: kind %d semicolonAt %d", tc.code, d.kind, d.semicolonAt)
		}
		if tc.local != "" && (len(d.exports) != 1 || d.exports[0].local != tc.local || d.exports[0].exported != "default") {
			t.Errorf("%q: exports %+v", tc.code, d.exports)
		}
	}

	// An anonymous declaration ends the source when its tokens run out.
	p := parseOK(t, "export default function", false)
	if p.decls[0].semicolonAt != len(p.code) || p.declarationEnd(2) != len(p.code) {
		t.Fatalf("open function end = %d", p.decls[0].semicolonAt)
	}

	// Named defaults keep their declaration; expressions assign the default helper, padded to their column.
	lowered := lowerOK(t, "export default function named() {}", false, LowerKind{})
	if !strings.Contains(lowered.Code, "get(){return named;}") || !strings.Contains(lowered.Code, "\n               function named() {}") {
		t.Fatalf("named default = %q", lowered.Code)
	}
	lowered = lowerOK(t, "export default 40 + 2;", false, LowerKind{})
	if !strings.Contains(lowered.Code, "let __ps_d;") || !strings.Contains(lowered.Code, "\n__ps_d=        40 + 2;") {
		t.Fatalf("expression default = %q", lowered.Code)
	}
	lowered = lowerOK(t, "export default class {}", false, LowerKind{})
	if !strings.Contains(lowered.Code, "\n__ps_d=        class {};") {
		t.Fatalf("anonymous class default = %q", lowered.Code)
	}
	lowered = lowerOK(t, "export\ndefault\n  42", false, LowerKind{})
	if !strings.Contains(lowered.Code, "\n__ps_d=\n\n  42") {
		t.Fatalf("multi-line default = %q", lowered.Code)
	}

	// In an entry, exports collect into an object the program returns unless it returns itself.
	lowered = lowerOK(t, "export default 1;", false, LowerKind{IsEntry: true})
	if !strings.HasPrefix(lowered.Code, "\"use strict\";let __ps_d;const __ps_e=Object.create(null);") || !strings.HasSuffix(lowered.Code, "\nreturn __ps_e;") {
		t.Fatalf("entry default = %q", lowered.Code)
	}
	lowered = lowerOK(t, "export const a = 1;\nreturn 5;", false, LowerKind{IsEntry: true})
	if strings.HasSuffix(lowered.Code, "return __ps_e;") {
		t.Fatalf("entry with return = %q", lowered.Code)
	}
}

func TestLowerExportErrorsAndFallthrough(t *testing.T) {
	cases := map[string]string{
		"export * as 1 from './a';":                    "Unexpected token '1'",
		"export * './a';":                              "Unexpected token ''./a''",
		"export { a } from b;":                         "Unexpected token 'from'",
		"export { a b };":                              "Unexpected token 'b'",
		"export { a } from './a' with { x: 'y' };":     "Unsupported import attribute 'x' on './a'.",
		"export * from './a' assert { type: 'json' };": "Import assertions",
	}
	for code, want := range cases {
		wantErr(t, code, false, want)
	}

	// A JSON re-export may name its default export and, in TypeScript, types.
	parseOK(t, "export { default, type T } from './d.json' with { type: 'json' };", true)
	wantErr(t, "export { type T } from './d.json' with { type: 'json' };", false, "Unexpected token 'T'")

	// Unknown follow-ups and nested exports are left alone.
	for _, code := range []string{"export = x;", "export;", "{ export const a = 1; }", "x.export = 1;"} {
		if p := parseOK(t, code, false); len(p.decls) != 0 {
			t.Errorf("%q: decls %+v", code, p.decls)
		}
	}

	// Other identifiers after export are TypeScript declarations that keep their text.
	p := parseOK(t, "export declare const a: number;\nexport namespace N {}\nexport abstract class A {}\nexport enum E {}", true)
	kinds := []declKind{p.decls[0].kind, p.decls[1].kind, p.decls[2].kind, p.decls[3].kind}
	if !slices.Equal(kinds, []declKind{declExportKeyword, declExportKeyword, declExportBinding, declExportKeyword}) {
		t.Fatalf("ts export kinds = %v", kinds)
	}
	if p.decls[2].exports[0].local != "A" {
		t.Fatalf("abstract class = %+v", p.decls[2].exports)
	}
}

func TestLowerPatternNames(t *testing.T) {
	cases := map[string][]string{
		"export const a = 1;": {"a"},
		"export let m: Map<string, Array<number>>, n: Set<1, 2>;":       {"m", "n"},
		"export let cmp: (a: number, b: number) => boolean, other;":     {"cmp", "other"},
		"export const a: Map<string, number> = new Map(), b = 2;":       {"a", "b"},
		"export let a!: number;":                                        {"a"},
		"export const { a, b: c, d: [e, ...f], ...rest } = x;":          {"a", "c", "e", "f", "rest"},
		"export const { a = 1, b: { c = 2 } = {}, [k]: d, [m] } = x;":   {"a", "c", "d"},
		"export let [x, , y = 1, { z }, ...more] = arr;":                {"x", "y", "z", "more"},
		"export let [[a, b], [c]] = arr, { d } = o;":                    {"a", "b", "c", "d"},
		"export var a = f(1, 2), b = [1, 2], c = { d: 1 }\nconst z = 1": {"a", "b", "c"},
		"export const { 'quoted': q, 1: n } = x;":                       {"q", "n"},
		"export const [, , ] = x;":                                      nil,
		"export const 1 = 2;":                                           nil,
	}
	for code, want := range cases {
		p := parseOK(t, code, true)
		var got []string
		for _, entry := range p.decls[0].exports {
			got = append(got, entry.local)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q names %v, want %v", code, got, want)
		}
	}

	// Malformed patterns still terminate.
	p := parseOK(t, "export const { a: } = x; export const [ ... ] = y;", false)
	if len(p.decls) != 2 {
		t.Fatalf("decls = %d", len(p.decls))
	}
	if names, next := p.objectPatternNames(len(p.tokens) - 1); names != nil || next != len(p.tokens)+1 {
		t.Fatalf("object pattern at end = %v %d", names, next)
	}
	if names, next := p.arrayPatternNames(len(p.tokens) - 1); names != nil || next != len(p.tokens)+1 {
		t.Fatalf("array pattern at end = %v %d", names, next)
	}

	// Function and class names, including generators and heritage.
	q := parseOK(t, "async function* g() {} function () {} class extends B {} class implements I {} abstract class A {} class 1", true)
	if !slices.Equal(q.functionName(0), []string{"g"}) || q.functionName(8) != nil {
		t.Fatal("functionName")
	}
	if q.className(13) != nil || q.className(18) != nil || !slices.Equal(q.className(23), []string{"A"}) || q.className(28) != nil {
		t.Fatalf("className tokens = %v", q.tokens[13:])
	}
}

func TestLowerEntryAndPrologue(t *testing.T) {
	// A module with top-level await becomes an async factory that awaits async dependencies, never JSON.
	lowered, err := lowerModule("import a from './a';\nimport b from './b';\nimport j from './j.json' with { type: 'json' };\nawait a;",
		"m.js", false, LowerKind{HasTLA: true}, func(spec string) bool { return spec == "./a" || spec == "./j.json" })
	if err != nil {
		t.Fatal(err.Message)
	}
	for _, want := range []string{"(async function(", "=await __ps_mod.require(\"m.js\",\"./a\",\"js\")", "=__ps_mod.require(\"m.js\",\"./b\",\"js\")", "=__ps_mod.require(\"m.js\",\"./j.json\",\"json\")"} {
		if !strings.Contains(lowered.Code, want) {
			t.Fatalf("tla module %q lacks %q", lowered.Code, want)
		}
	}
	if lowered.PrologueLines != 1 {
		t.Fatal("prologue lines")
	}

	// Without top-level await, or without a dependency predicate, loads are synchronous.
	for _, kind := range []LowerKind{{}, {HasTLA: true}} {
		var pred func(string) bool
		if !kind.HasTLA {
			pred = func(string) bool { return true }
		}
		got, _ := lowerModule("import a from './a';", "m.js", false, kind, pred)
		if strings.Contains(got.Code, "await ") {
			t.Fatalf("%+v: %q", kind, got.Code)
		}
	}

	// Helper names avoid identifiers already in the source.
	got := lowerOK(t, "import a from './a';\nconst __ps_x = 1;", false, LowerKind{IsEntry: true})
	if !strings.Contains(got.Code, "const __ps1_0=") || strings.Contains(got.Code, "return") {
		t.Fatalf("prefixed entry = %q", got.Code)
	}

	// A hashbang is blanked in place.
	got = lowerOK(t, "#!/usr/bin/env node\nexport const a = 1;", false, LowerKind{})
	if !strings.Contains(got.Code, "\n                   \n       const a = 1;") {
		t.Fatalf("hashbang = %q", got.Code)
	}

	// Blanking keeps the UTF-16 width of every rune.
	got = lowerOK(t, "import { '😀' as e } from './e'; e;", false, LowerKind{})
	if !strings.Contains(got.Code, "\n"+strings.Repeat(" ", utf16Width("import { '😀' as e } from './e';"))+" e;") {
		t.Fatalf("utf16 blank = %q", got.Code)
	}

	// Parse errors surface from both entry points.
	if _, err := lowerModule("import {", "m.js", false, LowerKind{}, nil); err == nil {
		t.Fatal("lower should fail")
	}
	if _, err := analyzeModule("import {", "m.js", false); err == nil {
		t.Fatal("analyze should fail")
	}

	// Duplicate runtime imports are analyzed once per kind.
	if got := importsOf(t, "import './a'; import './a'; export * from './a'; import j from './a' with { type: 'json' };", false); !slices.Equal(got, []string{"./a", "./a#json"}) {
		t.Fatalf("deduplicated imports = %v", got)
	}
}

func TestLowerApplySourceEdits(t *testing.T) {
	// Edits apply back to front; an overlapping edit is skipped and offsets snap to rune starts.
	code := "abcdef😀g"
	got := applySourceEdits(code, []sourceEdit{
		{start: 0, end: 1, text: "A"},
		{start: 2, end: 4, text: "CD"},
		{start: 3, end: 5, text: "X"},
		{start: 8, end: 9, text: "E"},
		{start: 11, end: 11, text: "!"},
	})
	if got != "AbcXfE😀g!" {
		t.Fatalf("applySourceEdits = %q", got)
	}

	// Of two edits at one start, the longer applies first and an insertion still lands before it.
	if got := applySourceEdits("abc", []sourceEdit{{start: 1, end: 1, text: "+"}, {start: 1, end: 2, text: "B"}}); got != "a+Bc" {
		t.Fatalf("same-start edits = %q", got)
	}

	// A multi-line declaration is blanked line by line.
	lowered := lowerOK(t, "import {\n  a,\n} from './a'; a;", false, LowerKind{})
	if _, body := prologueAndBody(lowered.Code); !strings.HasPrefix(body, "        \n    \n"+strings.Repeat(" ", len("} from './a';"))+" a;") {
		t.Fatalf("multi-line blank = %q", body)
	}

	// A declaration whose initializer runs to the end of the source still names its bindings.
	if p := parseOK(t, "export let a = b + c", false); !slices.Equal(exportNames(p), []string{"a=a"}) {
		t.Fatalf("trailing initializer = %v", exportNames(p))
	}
}

// TestLowerNestingLimit checks delimiters and template substitutions nested past maxNesting are a syntax error at
// the innermost offending token, that nesting at the limit still lowers, and that deeply nested templates keep their
// substitution tokens at the right offsets now that nested templates are skipped through the ends memo.
func TestLowerNestingLimit(t *testing.T) {
	// Nesting at the limit parses; one level past it is refused, for delimiters and for templates.
	nested := func(open, close string, levels int) string {
		return "export const x = " + strings.Repeat(open, levels) + "1" + strings.Repeat(close, levels) + ";"
	}
	for _, shape := range [][2]string{{"(", ")"}, {"[", "]"}, {"`${", "}`"}, {"`${(", ")}`"}} {
		levels := maxNesting
		if len(shape[0]) == 4 {
			levels /= 2
		}
		parseOK(t, nested(shape[0], shape[1], levels), false)
		_, err := parseModule(nested(shape[0], shape[1], levels+1), "m.js", false)
		if err == nil || err.Message != nestingTooDeep {
			t.Fatalf("%s nested %d deep: err = %v", shape[0], levels+1, err)
		}
	}

	// A refusal points at the token that went one level too deep.
	code := nested("(", ")", maxNesting+5)
	_, err := parseModule(code, "m.js", false)
	if want := uint32(len("export const x = ")+maxNesting) + 1; err == nil || err.Diag.Location.Column != want {
		t.Fatalf("location = %+v, want column %d", err.Diag.Location, want)
	}

	// Every level of a deep template nest records the one substitution it holds, at its own offset.
	const levels = 300
	code = strings.Repeat("`a${", levels) + "x" + strings.Repeat("}`", levels)
	parsed := parseOK(t, code, false)
	for level := range levels {
		subs := parsed.templates[4*level]
		if len(subs) != 1 || len(subs[0]) == 0 || subs[0][0].start != 4*(level+1) {
			t.Fatalf("level %d substitutions = %+v", level, subs)
		}
	}
	if inner := parsed.templates[4*(levels-1)][0]; len(inner) != 1 || inner[0].text != "x" {
		t.Fatalf("innermost substitution = %+v", inner)
	}
}
