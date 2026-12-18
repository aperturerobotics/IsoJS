// Spread arguments go onto the operand stack under a running count; check
// arity, order, holes, nesting, suspension and unwinding around them.
function list(...a) { return a.map(String).join(",") + " #" + a.length }
const arr = [1, , 3]
console.log(list(...arr))
console.log(list(0, ...arr, 4, ...[], 5, ...arr))
console.log(list(...[], ...""))
console.log(list(..."héllo😀"))
console.log(list(...new Set([7, 8]), ...new Map([[1, 2]]).keys()))
console.log(list(...list(...[1, 2]).split("")))
console.log(Math.max(...[3, 9, 2], ...[4]), Math.min(...[]))
function* gen() { yield 1; yield 2; return 3 }
console.log(list(...gen(), "x", ...gen()))
const custom = { [Symbol.iterator]() { let i = 0; return { next: () => ({ done: i >= 3, value: i++ * 10 }) } } }
console.log(list("a", ...custom, "b"))
function* mid() { const r = list("p", ...[1, 2], yield "y", ...[3]); console.log("mid", r) }
const it = mid()
console.log(it.next().value)
it.next("resumed")
const bad = { [Symbol.iterator]() { return { next() { throw new Error("boom") } } } }
let caught
try { list(1, 2, ...bad) } catch (e) { caught = e.message }
console.log(caught, list(...[1], 2))
function rest(a, ...r) { return a + "|" + r.join(",") + "|" + r.length }
console.log(rest(...[1, 2, 3]), rest(...[]), rest(0, ...[9]))
class Base { constructor(...xs) { this.xs = xs } }
class Kid extends Base { constructor(...xs) { super(0, ...xs, 9) } }
console.log(new Kid(1, 2).xs.join(","), new Kid().xs.length)
class E extends Error { constructor(...m) { super(...m) } }
console.log(new E("msg").message)
class Pt { constructor(x, y) { this.s = x + "," + y } }
console.log(new Pt(...[4, 5]).s, new Pt(1, ...[2]).s)
const o = { n: 3, m(...a) { return this.n + a.length } }
console.log(o.m(...[1, 2]), o?.m(...[]))
let order = []
const t = (x) => (order.push(x), x)
list(t(1), ...[t(2)], t(3))
console.log(order.join(""))
