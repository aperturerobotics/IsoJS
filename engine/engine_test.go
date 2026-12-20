package engine_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/aperturerobotics/isojs/core"
	"github.com/aperturerobotics/isojs/engine"
)

func TestSessionEndToEndJS(t *testing.T) {
	var out bytes.Buffer
	sess := engine.NewSession(&out)

	cases := []struct {
		name string
		code string
		want string
	}{
		{"arithmetic", "1 + 2 * 3", "7"},
		{"string concat", `'hello ' + 'isojs'`, `"hello isojs"`},
		{"template literal", "const who = 'world'; `hi ${who}!`", `"hi world!"`},
		{"let/const persistence", "let x = 10;", "undefined"},
		{"use persisted var", "x * 4 + 2", "42"},
		{"function declaration", "function fib(n) { if (n <= 1) return n; return fib(n-1) + fib(n-2); }", "undefined"},
		{"call persisted function", "fib(10)", "55"},
		{"closure", "function makeAdder(a) { return (b) => a + b; }", "undefined"},
		{"call closure", "makeAdder(7)(35)", "42"},
		{"array map filter reduce", "[1, 2, 3, 4, 5].filter(n => n % 2 === 1).map(n => n * 10).reduce((a, b) => a + b, 0)", "90"},
		{"array spread", "[...[1, 2], 3, ...[4, 5]].join('-')", `"1-2-3-4-5"`},
		{"object spread and keys", "const o = { a: 1, ...{ b: 2, c: 3 } }; Object.keys(o).join(',')", `"a,b,c"`},
		{"json roundtrip", `JSON.stringify(JSON.parse('{"k":[1,true,"x"]}'))`, `"{\"k\":[1,true,\"x\"]}"`},
		// Three prototype chains take turns in stringify's two entry toJSON cache.
		{"json proto cache", `(() => { const p = {toJSON: 1}; return JSON.stringify([new Date(0), {a: 1}, [1], Object.create(p), {b: 2}, [2], new Date(0), Object.create(p), [3]]) })()`, `"[\"1970-01-01T00:00:00.000Z\",{\"a\":1},[1],{},{\"b\":2},[2],\"1970-01-01T00:00:00.000Z\",{},[3]]"`},
		{"math", "Math.max(3, Math.sqrt(81), Math.pow(2, 4))", "16"},
		{"string methods", `'  isojs  '.trim().toUpperCase().split('').reverse().join('')`, `"SJOSI"`},
		{"for of loop", "let sum = 0; for (const n of [10, 20, 30]) { sum += n; } sum", "60"},
		{"try catch", "let caught = ''; try { throw new TypeError('boom'); } catch (e) { caught = e.message; } caught", `"boom"`},
		{"map and set", "const m = new Map(); m.set('a', 99); const s = new Set([1, 2, 2, 3]); m.get('a') + s.size", "102"},
		{"regexp", `/^iso[a-z]+$/i.test('IsoJS')`, "true"},
		{"optional chaining", "const u = null; u?.a?.b ?? 'fallback'", `"fallback"`},
		{"destructuring", "const [p, q] = [11, 31]; p + q", "42"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			val, err := sess.Eval(tc.code)
			if err != nil {
				t.Fatalf("Eval(%q) failed: %v", tc.code, err)
			}
			got := sess.Format(val)
			if got != tc.want {
				t.Fatalf("Eval(%q) = %s, want %s", tc.code, got, tc.want)
			}
		})
	}

	// Verify console.log writes to the session's stdout writer.
	if _, err := sess.Eval(`console.log('sum is', 40 + 2)`); err != nil {
		t.Fatalf("console.log failed: %v", err)
	}
	if !strings.Contains(out.String(), "sum is 42") {
		t.Fatalf("console.log output = %q, want 'sum is 42'", out.String())
	}
}

// TestSessionTrailingStatement checks that a REPL turn captures a value only
// from a trailing expression statement, as the parser bounds it.
func TestSessionTrailingStatement(t *testing.T) {
	cases := []struct {
		name string
		code string
		want string
	}{
		{"trailing block after statement", "let x = 1; { let a = 1; x += a }", "undefined"},
		{"block after try on new line", "try {} catch (e) {}\n{ 2 }", "undefined"},
		{"declaration after assignments", "let a = 1\na = 2; a = 3\nconst re = 3", "undefined"},
		{"expression after declaration", "let a = 1\nconst re = a + 2\nre", "3"},
		{"regex holding separators", "const r = /;}/; r.source // trailing", `";}"`},
		{"template holding brace", "let s = `${\"}\"}`; s.length", "1"},
		{"expression across lines", "let q = 1\nq +\n  41", "42"},
		// Only top-level declarations and hoisted vars persist; a name bound
		// in a block or nested function stays out of the turn's result.
		{"const inside block", "{\n  const o = {}\n  o.x = 1\n}", "undefined"},
		{"let inside function", "function f() {\n  let h = 2\n  return h\n}\nf()", "2"},
		{"var hoisted from block", "if (true) {\n  var v = 5\n}\nv", "5"},
		{"destructured names", "const { a, b: [c] } = { a: 1, b: [2] }\na + c", "3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sess := engine.NewSession(&bytes.Buffer{})
			val, err := sess.Eval(tc.code)
			if err != nil {
				t.Fatalf("Eval(%q) failed: %v", tc.code, err)
			}
			if got := sess.Format(val); got != tc.want {
				t.Fatalf("Eval(%q) = %s, want %s", tc.code, got, tc.want)
			}
		})
	}
}

func TestConstantLeftArithmetic(t *testing.T) {
	// A constant left of + or * over a numeric operator compiles to an
	// immediate on the right; results and errors stay those of the source
	// order, signed zeros and NaN included.
	cases := []struct{ code, want string }{
		{"let i = 30; 97 + i % 26", "101"},
		{"let x = 3; 2 * -x", "-6"},
		{"let x = 5; 1 + ~x", "-5"},
		{"let x = 4; 2 + x ** 2", "18"},
		{"let x = 0; Object.is(0 + -x * 1, 0)", "true"},
		{"let x = 0; Object.is(1 * (-x * 1), -0)", "true"},
		{"let x = NaN; 1 + (x - 1)", "NaN"},
		{"let s = '4'; 1 + s * 2", "9"},
		{"let b = 2n, r; try { 1 + b * 3n } catch (e) { r = e.constructor.name }; r", `"TypeError"`},
		{"let b = 2n, r; try { 2 * (b - 1n) } catch (e) { r = e.constructor.name }; r", `"TypeError"`},
	}
	for _, tc := range cases {
		sess := engine.NewSession(&bytes.Buffer{})
		val, err := sess.Eval(tc.code)
		if err != nil {
			t.Fatalf("Eval(%q) failed: %v", tc.code, err)
		}
		if got := sess.Format(val); got != tc.want {
			t.Fatalf("Eval(%q) = %s, want %s", tc.code, got, tc.want)
		}
	}
}

func TestCompoundAssignReadsTargetFirst(t *testing.T) {
	// A compound assignment reads its target before its right side runs,
	// even when the right side assigns the target itself or through a
	// closure; a local target the right side leaves alone may be read late.
	cases := []struct{ code, want string }{
		{"let s = 'a'; s += (s = 'b', 'c'); s", `"ac"`},
		{"let s = 1; const f = () => { s = 10; return 1 }; s += f(); s", "2"},
		{"let s = 2; s **= (s = 3); s", "8"},
		{"let s = ''; for (let i = 0; i < 3; i++) s += String.fromCharCode(97 + i); s", `"abc"`},
		{"let n = 5; let m = 3; n -= m; n *= m; n", "6"},
		{"let x = 1n; x += 2n; x", "3n"},
	}
	for _, tc := range cases {
		sess := engine.NewSession(&bytes.Buffer{})
		val, err := sess.Eval(tc.code)
		if err != nil {
			t.Fatalf("Eval(%q) failed: %v", tc.code, err)
		}
		if got := sess.Format(val); got != tc.want {
			t.Fatalf("Eval(%q) = %s, want %s", tc.code, got, tc.want)
		}
	}
}

func TestCompoundAssignStatementOnLocal(t *testing.T) {
	// A compound assignment statement to a function local stores the result
	// straight into the local. Each operator, string joins, an object's
	// valueOf, BigInts and a throw that leaves the local unchanged give the
	// results the unfused operator gives, through the fast and generic paths.
	cases := []struct{ body, want string }{
		{"let t = 7; const o = {x: 3}; t += o.x; t -= o.x * 2; t *= o.x; t /= o.x; return t", "4"},
		{"let t = 7; const o = {x: 3}; t %= o.x; t **= o.x + 1; return t", "1"},
		{"let t = 6; const o = {x: 3}; t &= o.x + 0; t |= o.x * 4; t ^= o.x - 1; return t", "12"},
		{"let t = -16; const o = {x: 2}; t <<= o.x - 0; t >>= o.x + 1; t >>>= o.x - 1; return t", "2147483644"},
		{"let s = 'a'; const o = {x: 'b'}; for (let i = 0; i < 3; i++) s += o.x; return s", `"abbb"`},
		{"let s = 'n'; const o = {x: 1}; s += o.x; s -= o.x; return s", "NaN"},
		{"let t = 1; const o = {valueOf() { return 41 }}; t += [o][0]; return t", "42"},
		{"let t = 2n; const o = {x: 3n}; t *= o.x; t -= o.x; return t", "3n"},
		{"let t = 2n; const o = {x: 1}; try { t += o.x } catch (e) { return t + ' ' + e.name } return 0", `"2 TypeError"`},
		{"let t = 1, u = 2; t += u; t *= u; t -= u; t /= u; return t", "2"},
		{"let s = 'x', u = 'y'; s += u; s += u; return s", `"xyy"`},
		{"let t = 1, u = 5; const o = {x: 1}; t = u + o.x; return t", "6"},
		{"let t = 1, u = 5, w = 2; t = u * w; return t", "10"},
		{"let s = 0; for (let i = 0; i < 10; i += 3) s += i; for (let j = 9; j > 0; j -= 4) s += j; return s", "33"},
		{"const f = s => { s += 1; return s }; return f('x')", `"x1"`},
		{"const f = d => { d += 1; return typeof d + d.slice(-1) }; return f(new Date(0))", `"string1"`},
		{"const f = t => { t -= 1; return t }; return f({valueOf() { return 4 }})", "3"},
		{"const f = t => { try { t += 1 } catch (e) { return t + ' ' + e.name } return 0 }; return f(2n)", `"2 TypeError"`},
		{"const f = t => { try { t -= 1 } catch (e) { return t + ' ' + e.name } return 0 }; return f(2n)", `"2 TypeError"`},
	}
	for _, tc := range cases {
		code := "(function () { " + tc.body + " })()"
		sess := engine.NewSession(&bytes.Buffer{})
		val, err := sess.Eval(code)
		if err != nil {
			t.Fatalf("Eval(%q) failed: %v", code, err)
		}
		if got := sess.Format(val); got != tc.want {
			t.Fatalf("Eval(%q) = %s, want %s", code, got, tc.want)
		}
	}
}

func TestFieldLiteral(t *testing.T) {
	// An object literal of plain fields, built after its values, keeps
	// source key order, lets a repeated key replace the earlier value,
	// names an arrow by its key, leaves nothing behind when a value throws,
	// ignores an inherited setter, resumes across yields and nests. Sites
	// rerun in loops, so each later run takes the site's cached shape: two
	// sites with the same keys in another order, two sites whose shapes one
	// prototype read sees, a site with a repeated key, and a site whose
	// objects are reshaped after construction.
	cases := []struct{ body, want string }{
		{"return JSON.stringify({b: 1, a: 2, b: 3, 1: 4})", `"{\"1\":4,\"b\":3,\"a\":2}"`},
		{"return ({f: () => 1}).f.name", `"f"`},
		{"let o = 0; try { o = {a: 1, b: (() => { throw 7 })()} } catch (e) { return o + ' ' + e } return 1", `"0 7"`},
		{"Object.defineProperty(Object.prototype, 'zz', {set() { throw 1 }, configurable: true}); const v = ({zz: 2}).zz; delete Object.prototype.zz; return v", "2"},
		{"function* g() { return {a: yield 1, b: yield 2} }; const it = g(); it.next(); it.next('x'); return JSON.stringify(it.next('y').value)", `"{\"a\":\"x\",\"b\":\"y\"}"`},
		{"let n = 0; for (let i = 0; i < 100; i++) { const x = i; const o = {a: i, b: {c: x}}; n += o.b.c + o.a } return n", "9900"},
		{"let s = ''; for (let i = 0; i < 3; i++) { const p = {x: i, y: 1}; const q = {y: i, x: 2}; s += Object.keys(p).join('') + Object.keys(q).join('') + p.x + q.y } return s", `"xyyx00xyyx11xyyx22"`},
		{"Object.prototype.a = 'P'; const get = o => o.a; let s = ''; for (let i = 0; i < 3; i++) { const p = {x: i, y: 1}; const q = {a: i, b: 2}; s += get(p) + get(q) } delete Object.prototype.a; return s", `"P0P1P2"`},
		{"let s = ''; for (let i = 0; i < 3; i++) { s += JSON.stringify({a: i, b: 1, a: 2}) } return s", `"{\"a\":2,\"b\":1}{\"a\":2,\"b\":1}{\"a\":2,\"b\":1}"`},
		{"let s = ''; for (let i = 0; i < 3; i++) { const o = {a: i, b: i}; o.c = i; delete o.a; s += JSON.stringify(o) } return s", `"{\"b\":0,\"c\":0}{\"b\":1,\"c\":1}{\"b\":2,\"c\":2}"`},
	}
	for _, tc := range cases {
		code := "(function () { " + tc.body + " })()"
		sess := engine.NewSession(&bytes.Buffer{})
		val, err := sess.Eval(code)
		if err != nil {
			t.Fatalf("Eval(%q) failed: %v", code, err)
		}
		if got := sess.Format(val); got != tc.want {
			t.Fatalf("Eval(%q) = %s, want %s", code, got, tc.want)
		}
	}
}

func TestCoreRuntimeDefaultEngine(t *testing.T) {
	rt := core.NewRuntime()
	compiled, diag := rt.Compile("21 * 2")
	if diag != nil {
		t.Fatalf("Compile failed: %v", diag)
	}
	out := rt.Execute(compiled)
	if out.Diagnostic != nil {
		t.Fatalf("Execute failed: %v", out.Diagnostic)
	}
	if out.Data.Value.Kind != core.KindNumber || out.Data.Value.Number != 42 {
		t.Fatalf("Execute(21*2) = %+v, want 42", out.Data.Value)
	}
}

func TestCompileSyntaxErrorNamesTokenAndShowsSource(t *testing.T) {
	// Each unexpected token is named the way V8 names it.
	e := engine.New()
	cases := []struct {
		code string
		want string
	}{
		{"return 1 +", "SyntaxError: Unexpected end of input. Code must be plain JavaScript written as a program body."},
		{"x = 1 'a'", "SyntaxError: Unexpected string. Code must be plain JavaScript written as a program body."},
		{"x = 1 2", "SyntaxError: Unexpected number. Code must be plain JavaScript written as a program body."},
		{"x = 1 if", "SyntaxError: Unexpected token 'if'. Code must be plain JavaScript written as a program body."},
		{"x = 1 été", "SyntaxError: Unexpected identifier 'été'. Code must be plain JavaScript written as a program body."},
		{"a ) b", "SyntaxError: Unexpected token ')'. Code must be plain JavaScript written as a program body."},
	}
	for _, c := range cases {
		_, diag := e.Compile(c.code)
		if diag == nil {
			t.Fatalf("Compile(%q) succeeded, want %q", c.code, c.want)
		}
		if got, _, _ := strings.Cut(diag.Message, "\n"); got != c.want {
			t.Errorf("Compile(%q) reason = %q, want %q", c.code, got, c.want)
		}
	}

	// A located parse error ends with the frame line and the source lines around it.
	_, diag := e.Compile("const a = 1\nconst b = 2\nreturn a +* b")
	want := "SyntaxError: Unexpected token '*'. Code must be plain JavaScript written as a program body.\n    at <program>:3:11\n\n  2 | const b = 2\n> 3 | return a +* b\n    |           ^"
	if diag == nil || diag.Message != want || diag.Line == nil || *diag.Line != 3 || *diag.Column != 11 {
		t.Fatalf("Compile diagnostic = %+v, want %q at 3:11", diag, want)
	}

	// A long line shows the 120 UTF-16 units around the error, without the line before.
	long := "const a = 1\n\t" + strings.Repeat("x", 200) + " ) " + strings.Repeat("y", 200)
	_, diag = e.Compile(long)
	frame := strings.Split(diag.Message, "\n")[3:]
	wantFrame := []string{
		"> 2 | …" + strings.Repeat("x", 59) + " ) " + strings.Repeat("y", 58) + "…",
		"    | " + strings.Repeat(" ", 61) + "^",
	}
	if strings.Join(frame, "\n") != strings.Join(wantFrame, "\n") {
		t.Fatalf("long line frame = %q, want %q", frame, wantFrame)
	}
}

func TestArrayConstructorRejectsInvalidLength(t *testing.T) {
	// The Array constructor fails before allocating a fractional, negative, NaN, or over-cap length.
	sess := engine.NewSession(&bytes.Buffer{})
	for _, code := range []string{"Array(-1)", "Array(1.5)", "Array(NaN)", "Array(16777217)", "Array(1e12)"} {
		probe := "(() => { try { " + code + "; return 'no error' } catch (e) { return e instanceof RangeError && e.message } })()"
		val, err := sess.Eval(probe)
		if err != nil || sess.Format(val) != `"Invalid array length."` {
			t.Errorf("Eval(%q) = %v, %v; want RangeError: Invalid array length.", code, sess.Format(val), err)
		}
	}

	// A valid length still makes an array of that many holes.
	val, err := sess.Eval("Array(3).length")
	if err != nil || sess.Format(val) != "3" {
		t.Fatalf("Array(3).length = %v, %v; want 3", sess.Format(val), err)
	}
}

func TestLocalLengthReads(t *testing.T) {
	// A local's .length translates to OpGetLenLocal, which answers dense
	// arrays in the hot loop and reads every other receiver as a property.
	sum := "function f(x) { let s = 0; for (let i = 0; i < 3; i++) { s += x.length } return s }; "
	cases := []struct{ code, want string }{
		{sum + "f([1, 2, 3, 4])", "12"},
		{sum + "f([1, , 3])", "9"},
		{sum + "let a = [1]; a.length = 5; f(a)", "15"},
		{sum + "let a = []; a[100] = 1; f(a)", "303"},
		{sum + "f('abcd')", "12"},
		{sum + "f({length: 7})", "21"},
		{sum + "f(new Uint8Array(2))", "6"},
		{sum + "f(function (a, b) {})", "6"},
		{"function g(a) { let n = 0; for (let i = 0; i < a.length; i++) { if (i < 3) a.push(i); n++ } return n }; g([0])", "4"},
		{"let r; try { (function (x) { return x.length })(null) } catch (e) { r = e.constructor.name }; r", `"TypeError"`},
	}
	for _, tc := range cases {
		sess := engine.NewSession(&bytes.Buffer{})
		val, err := sess.Eval(tc.code)
		if err != nil {
			t.Fatalf("Eval(%q) failed: %v", tc.code, err)
		}
		if got := sess.Format(val); got != tc.want {
			t.Fatalf("Eval(%q) = %s, want %s", tc.code, got, tc.want)
		}
	}
}

func TestHotOwnPropReads(t *testing.T) {
	// A property read in a hot loop answers an own data property from
	// the inline cache, and a changed shape, accessor, deletion or
	// prototype read still answers as the property lookup does. The
	// loops read a local, a local just stored by for-of (the tee read)
	// and an element on the stack.
	loops := []string{
		"function f(rs) { let s = 0; for (let i = 0; i < rs.length; i++) { const o = rs[i]; s += o.x } return s }; ",
		"function f(rs) { let s = 0; for (const o of rs) { s += o.x } return s }; ",
		"function f(rs) { let s = 0; for (let i = 0; i < rs.length; i++) { s += rs[i].x } return s }; ",
	}
	cases := []struct{ code, want string }{
		{"f([{x: 1}, {x: 2}, {x: 3}])", "6"},
		{"f([{x: 1}, {y: 0, x: 2}, {x: 3}])", "6"},
		{"f([{x: 1}, {get x() { return 10 }}, {x: 3}])", "14"},
		{"let p = {x: 1}; let q = {x: 5}; delete q.x; f([p, q, p])", "NaN"},
		{"let b = {x: 4}; f([{x: 1}, Object.create(b), {x: 1}])", "6"},
		{"let o = {x: 1}; let rs = [o, o, o]; Object.defineProperty(o, 'x', {get() { return 2 }}); f(rs)", "6"},
		{"f([{x: 1}, 5, 'x', {x: 1}])", "NaN"},
	}
	for _, loop := range loops {
		for _, tc := range cases {
			code := loop + tc.code
			sess := engine.NewSession(&bytes.Buffer{})
			val, err := sess.Eval(code)
			if err != nil {
				t.Fatalf("Eval(%q) failed: %v", code, err)
			}
			if got := sess.Format(val); got != tc.want {
				t.Fatalf("Eval(%q) = %s, want %s", code, got, tc.want)
			}
		}
	}
}
