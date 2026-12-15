// Objects built alike share inline cache entries; every way one of them can
// stop matching must make the cached read miss.
class P { constructor(x, y) { this.x = x; this.y = y } sum() { return this.x + this.y } }
const out = []
const ps = [new P(1, 2), new P(3, 4), new P(5, 6), new P(7, 8)]
ps[1].sum = function () { return "own" }
delete ps[2].y
ps[2].y = 60
Object.defineProperty(ps[3], "x", { get() { return 70 } })
for (const p of ps) out.push(p.sum(), p.x)
P.prototype.sum = function () { return "patched" }
out.push(new P(0, 0).sum(), ps[2].sum())
const rs = [{ a: 1, b: 2 }, { b: 3, a: 4 }, { a: 5, b: 6 }]
for (let r = 0; r < 2; r++) for (const o of rs) out.push(o.a, o.b)
const big = {}
for (let i = 0; i < 80; i++) big["k" + i] = i
const big2 = {}
for (let i = 0; i < 80; i++) big2["k" + i] = i * 2
for (const o of [big, big2, big]) out.push(o.k3, o.k70)
const f = function () {}
f.x = 1
const g = { x: 2 }
for (const o of [g, f, g]) out.push(o.x)
const frozen = Object.freeze({ a: 1, b: 2 })
for (const o of [rs[0], frozen]) out.push(o.b)
const errs = []
for (let i = 0; i < 3; i++) { const e = new Error("m" + i); e.code = i; errs.push(e) }
for (const e of errs) out.push(e.code, e.stack.split("\n")[0])
const fns = [Math.floor, Math.ceil]
for (let i = 0; i < 3; i++) out.push(String.fromCharCode(97 + i), fns[i % 2](1.5))
Math.floor = function () { return "replaced" }
out.push(Math.floor(2.5))
return out
