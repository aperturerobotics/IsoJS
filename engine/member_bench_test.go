package engine_test

import (
	"strings"
	"testing"
)

// memberCases are programs over class members, each written for a private and
// a public spelling of the same member: every § is # in one and _ in the other.
var memberCases = []struct{ name, code string }{
	{"Counter", `
class C { §n = 0; inc() { this.§n = this.§n + 1; return this.§n } }
const c = new C(); let s = 0; for (let i = 0; i < 100000; i++) s += c.inc(); return s`},
	{"Many", `
class P { §x; §y; constructor(x, y) { this.§x = x; this.§y = y } dot(o) { return this.§x * o.§x + this.§y * o.§y } }
const ps = []; for (let i = 0; i < 1000; i++) ps.push(new P(i, 1)); let s = 0
for (let r = 0; r < 50; r++) for (let i = 1; i < 1000; i++) s += ps[i].dot(ps[i - 1]); return s`},
	{"Method", `
class C { §n = 0; §add(k) { this.§n += k } get §v() { return this.§n } run(k) { this.§add(k); return this.§v } }
const c = new C(); let s = 0; for (let i = 0; i < 50000; i++) s += c.run(1); return s`},
	{"New", `
class N { §a = 1; §b = 2; sum() { return this.§a + this.§b } }
let s = 0; for (let i = 0; i < 50000; i++) s += new N().sum(); return s`},
}

// BenchmarkMembers compares private members with public ones.
func BenchmarkMembers(b *testing.B) {
	for _, c := range memberCases {
		for _, kind := range []struct{ name, mark string }{{"Private", "#"}, {"Public", "_"}} {
			b.Run(c.name+"/"+kind.name, func(b *testing.B) {
				code := strings.ReplaceAll(c.code, "§", kind.mark)
				b.ReportAllocs()
				for b.Loop() {
					s := pluginSession()
					if _, err := s.Eval(code); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
