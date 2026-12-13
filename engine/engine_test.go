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
