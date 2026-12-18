// Adding properties to fresh instances follows cached shape transitions and a
// per-class size hint; a setter that later appears on the chain, a sealed
// receiver or a constructor returning another object must still be honored.
const out = []
class P { constructor(a) { this.a = a; this.b = a + 1 } sum() { return this.a + this.b } }
for (let i = 0; i < 4; i++) out.push(new P(i).sum())

// A setter defined on the prototype after the adds were cached takes the write.
Object.defineProperty(P.prototype, "b", { set(v) { this._b = v * 10 }, get() { return this._b }, configurable: true })
const p = new P(5)
out.push(p.sum(), Object.keys(p).join())
delete P.prototype.b
out.push(new P(6).sum(), Object.keys(new P(6)).join())

// A setter higher on the chain, on Object.prototype, also takes the write.
class Q { constructor() { this.q1 = 1; this.q2 = 2 } }
for (let i = 0; i < 3; i++) out.push(Object.keys(new Q()).join())
Object.defineProperty(Object.prototype, "q2", { set(v) { out.push("q2 setter " + v) }, configurable: true })
out.push(Object.keys(new Q()).join())
delete Object.prototype.q2
out.push(Object.keys(new Q()).join())

// A literal's setter spliced into the chain, and a class accessor on a new parent.
class RB {}
class R extends RB { constructor() { super(); this.r = 1 } }
for (let i = 0; i < 3; i++) new R()
Object.defineProperty(RB.prototype, "r", Object.getOwnPropertyDescriptor({ set r(v) { out.push("literal " + v) } }, "r"))
out.push(Object.keys(new R()).join())
class Base { set s(v) { out.push("class setter " + v) } }
const plain = () => { const o = {}; o.s = 7; return Object.keys(o).join() }
out.push(plain(), plain())
const swapped = Object.create(Base.prototype)
swapped.s = 8
out.push(Object.keys(swapped).join())

// A receiver that stopped being extensible refuses the add.
class S { constructor(lock) { if (lock === 1) Object.preventExtensions(this); if (lock === 2) Object.freeze(this); this.x = 1 } }
for (let i = 0; i < 3; i++) out.push(Object.keys(new S(0)).join())
for (const lock of [1, 2]) { try { out.push(Object.keys(new S(lock)).join()) } catch (e) { out.push(e.constructor.name) } }

// An instance whose key was deleted takes the slow path and stays right.
const t = new P(1)
delete t.a
t.a = 9
out.push(Object.keys(t).join(), t.sum())

// Instances of varying size, a large one, and a constructor returning another object.
class V { constructor(n) { for (let i = 0; i < n; i++) this["k" + i] = i } }
for (const n of [1, 5, 2, 80, 3, 0, 100]) { const o = new V(n); out.push(Object.keys(o).length, o["k" + (n - 1)]) }
class W { constructor(r) { this.w = 1; if (r) return { other: true } } }
for (const r of [false, true, false]) out.push(Object.keys(new W(r)).join())
class X extends P { constructor(a) { super(a); this.c = a * 2 } }
for (let i = 0; i < 3; i++) { const x = new X(i); out.push(x.sum(), x.c, Object.keys(x).join()) }
// Overwriting a key on a shape whose cached transition adds another key.
const over = (o, k) => { o[k] = 50; o.b = 60; return Object.keys(o).join() + ":" + o.sum() }
out.push(over(new P(1), "a"), over(new X(1), "c"))
console.log(JSON.stringify(out))
