package engine_test

import (
	"io"
	"testing"

	"github.com/aperturerobotics/isojs/engine"
)

type benchCase struct {
	name string
	code string
}

var representativeBenchCases = []benchCase{
	{
		// NewSession measures what every session pays before running code:
		// realm and builtin installation, then one trivial evaluation.
		name: "NewSession",
		code: `return 0`,
	},
	{
		name: "NumericLoop",
		code: `let sum = 0
for (let i = 0; i < 300000; i++) sum = (sum + i * 3) % 1000003
return sum`,
	},
	{
		name: "ClosureRecursionFib22",
		code: `const fib = (n) => (n < 2 ? n : fib(n - 1) + fib(n - 2))
return fib(22)`,
	},
	{
		name: "ArrayCallbacks50k",
		code: `const items = Array.from({ length: 50000 }, (_, i) => (i * 7919) % 50000)
const mapped = items.map((x) => x * 2).filter((x) => x % 3 !== 0)
const total = mapped.reduce((a, b) => a + b, 0)
const sorted = mapped.slice(0, 20000).sort((a, b) => a - b)
return [total, sorted[0], sorted[sorted.length - 1]]`,
	},
	{
		name: "JSONRoundTrip",
		code: `const make = (depth) => depth === 0 ? { a: 1, b: "two", c: [1, 2, 3], d: null } : { left: make(depth - 1), right: make(depth - 1), list: [depth, String(depth)] }
let size = 0
for (let i = 0; i < 20; i++) size += JSON.stringify(JSON.parse(JSON.stringify(make(9)))).length
return size`,
	},
	{
		name: "StringBuilding",
		code: `let out = ""
for (let i = 0; i < 50000; i++) out += String.fromCharCode(97 + (i % 26))
const parts = []
for (let i = 0; i < 20000; i++) parts.push(` + "`item-${i}`" + `)
return out.length + parts.join(",").length`,
	},
	{
		name: "MapSetOps",
		code: `const map = new Map()
const set = new Set()
for (let i = 0; i < 30000; i++) { map.set("k" + (i % 5000), i); set.add(i % 7000) }
let sum = 0
for (const [k, v] of map) sum += v
for (const v of set) sum += v
for (let i = 0; i < 5000; i++) { map.delete("k" + i); set.delete(i) }
return sum + map.size + set.size`,
	},
}

func BenchmarkIsoJS(b *testing.B) {
	for _, tc := range representativeBenchCases {
		b.Run(tc.name, func(b *testing.B) {
			// Verify correctness on warmup before timing.
			warmup := engine.NewSession(io.Discard)
			if _, err := warmup.Eval(tc.code); err != nil {
				b.Fatalf("%s warmup failed: %v", tc.name, err)
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				sess := engine.NewSession(io.Discard)
				if _, err := sess.Eval(tc.code); err != nil {
					b.Fatalf("%s failed: %v", tc.name, err)
				}
			}
		})
	}
}
