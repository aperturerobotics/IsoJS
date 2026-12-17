// Cached own property writes through o.k = v and this.k = v: plain data
// properties, the assignment's value, and targets that must refuse or
// divert the write after the cache has filled.
"use strict"
const out = []
function put(o, v) { o.a = v; return o.a }
function putVal(o, v) { return (o.a = v) }
class P { constructor() { this.n = 0; this.s = "" } bump() { this.n++; this.s += "x" } }
const p = new P()
for (let i = 0; i < 300; i++) p.bump()
out.push(p.n, p.s.length)
const o = { a: 0, b: 1 }
for (let i = 0; i < 300; i++) put(o, i)
out.push(o.a, putVal(o, "s"), o.a, putVal(o, null), putVal(o, undefined), o.a)
const f = Object.freeze({ a: 1 })
try { put(f, 2); out.push("no throw", f.a) } catch (e) { out.push(e.constructor.name, f.a) }
function putRo(o, v) { o.a = v }
const ro = { a: 1 }
putRo(ro, 1)
Object.defineProperty(ro, "a", { writable: false })
try { putRo(ro, 3); out.push("no throw", ro.a) } catch (e) { out.push(e.constructor.name, ro.a) }
const fz = { a: 1 }
putRo(fz, 1)
Object.freeze(fz)
try { putRo(fz, 2); out.push("no throw", fz.a) } catch (e) { out.push(e.constructor.name, fz.a) }
class F { constructor() { this.v = 0 } set(v) { this.v = v } }
const fc = new F()
fc.set(1)
Object.freeze(fc)
try { fc.set(2); out.push("no throw", fc.v) } catch (e) { out.push(e.constructor.name, fc.v) }
const sealed = Object.seal({ a: 1 })
out.push(put(sealed, 4))
let seen = 0
const acc = { set a(v) { seen = v }, get a() { return -1 } }
out.push(put(acc, 5), seen)
const grown = { a: 0 }
put(grown, 1)
grown.c = 9
out.push(put(grown, 6), grown.c)
const child = Object.create({ a: 7 })
out.push(put(child, 8), Object.getPrototypeOf(child).a, Object.hasOwn(child, "a"))
const inner = { x: 1 }
out.push(put(o, inner) === inner, o.a.x)
class Q { constructor() { this.v = 1 } set(v) { this.v = v; return this.v } }
const q = new Q()
let t = 0
for (let i = 0; i < 300; i++) t += q.set(i)
out.push(t, q.set(1n) === 1n, q.set("k"))
console.log(JSON.stringify(out, (k, v) => typeof v === "bigint" ? v + "n" : v === undefined ? "u" : v))
