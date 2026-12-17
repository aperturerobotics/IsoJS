// Method calls on a local receiver, a stored value read through, and a
// returned conditional, through their cached and uncached paths.
const out = []
function callOn(r) { try { return r.m(2) } catch (e) { return e.constructor.name + ": " + e.message } }
class A { m(x) { return "A" + x } }
class B { m(x) { return "B" + x } }
const getterM = { get m() { return (x) => "got" + x } }
const recv = [new A(), new B(), new A(), { m: (x) => x * 3 }, getterM, Object.create(new B()), { n: 1 }, null, undefined, 5]
for (const r of recv) out.push(callOn(r))
function prim(s) { return s.toUpperCase() + s.slice(1) }
out.push(prim("abc"))
function numM(n) { return n.toFixed(1) }
out.push(numM(2))
function thisOf(o) { return o.self() === o }
out.push(thisOf({ self() { return this } }))
function lenOf(a, b) { return Math.max(a, b.indexOf(3)) }
out.push(lenOf(0, [1, 2, 3]))
// A value stored and read through in the same expression.
function tee(make) {
  try { const o = make(); return o.x } catch (e) { return e.constructor.name + ": " + e.message }
}
const makers = [() => ({ x: 1 }), () => ({ y: 2, x: 3 }), () => Object.create({ x: "inh" }), () => ({ get x() { return "get" } }),
  () => "str", () => 7, () => null, () => undefined, () => [1, 2]]
for (const m of makers) out.push(tee(m))
function teeKeep(make) { const o = make(); const v = o.x; o.x = 9; return [v, o.x] }
out.push(teeKeep(() => ({ x: 4 })))
let sum = 0
for (const r of [{ v: 1 }, { v: 2 }, { w: 0, v: 3 }, { v: 4 }]) sum += r.v
out.push(sum)
// Warm caches: the same shapes again, so the cached paths run.
const pts = []
for (let i = 0; i < 6; i++) pts.push({ v: i, w: 10 * i, self() { return this } })
let both = 0, selfs = 0
for (const r of pts) { both += r.v; both += r.w; if (r.self() === r) selfs++ }
function readTwice(make) { const o = make(); const a = o.v; return a + o.w }
for (let i = 0; i < 4; i++) both += readTwice(() => pts[i])
out.push(both, selfs)
// Calls whose last argument is a local: closures run inline, natives,
// generators, async and bound functions and class constructors leave
// for the cold step, and a local that is no function names itself.
function twice(x) { return 2 * x }
function* upTo(n) { for (let i = 0; i < n; i++) yield i }
async function later(x) { return x + 1 }
class Box { constructor(v) { this.v = v } }
const boundAdd = function (a, b) { return this.k + a + b }.bind({ k: 100 })
function callArgs(f, x, y) { return [f(x), f(x, y), f(y)] }
let callSum = 0
for (let i = 0; i < 50; i++) { const x = i; callSum += twice(x) + Math.abs(-x) }
const viaNative = []
for (const x of [-3, 4]) viaNative.push(Math.abs(x), String(x), [x].concat(x).length)
const gens = []
for (let k = 1; k < 4; k++) { const n = k; gens.push([...upTo(n)].join(",")) }
const notFn = 5
let notFnMsg = ""
try { const x = 1; notFn(x) } catch (e) { notFnMsg = e.constructor.name + ":" + e.message }
let ctorMsg = ""
try { const x = 1; Box(x) } catch (e) { ctorMsg = e.constructor.name }
const one = 1, two = 2
out.push(callSum, viaNative, gens, notFnMsg, ctorMsg, boundAdd(one, two),
  callArgs((...a) => a.length, one, two), callArgs(twice, one, two))
later(two).then((v) => out.push("later" + v))
// Calls in statement position drop their results: a left over or missing
// slot would shift the operands of the sums around them.
let ticks = 0
function tick(n) { ticks += n; return 1000 }
const bag = []
function dropped(a, b) {
  let s = 0
  for (let i = 0; i < 20; i++) {
    tick(i)
    bag.push(i)
    s += twice(a) + (tick(1), bag.push(b), b)
  }
  return [s, twice(a) - (Math.max(a, b), tick(0), b)]
}
function* stepper() { tick(1); yield ticks; tick(2); return ticks }
const st = stepper()
out.push(dropped(3, 4), ticks, bag.length, st.next().value, st.next().value)
// A local compared with a literal and branched on: numbers in hot loops,
// then strings, BigInts, NaN, undefined and objects that convert.
function small(n) { if (n < 2) return "lt"; if (n >= 7) return "ge"; return "mid" }
let smalls = ""
for (let i = 0; i < 10; i++) { const k = i; if (k < 5) smalls += small(k)[0]; else smalls += "-" }
let calls = 0
const conv = { valueOf() { calls++; return 1 } }
const bad = { valueOf() { throw new RangeError("no number") } }
function second(pad, n) { if (n < 2) return "lt"; return "ge" }
const cmpOut = [second(100, "1"), second(-5, "9"), second("x", 0), smalls, small("1"), small("9"), small(3n), small(NaN), small(undefined), small(conv), calls]
try { small(bad) } catch (e) { cmpOut.push(e.name + ":" + e.message) }
let back = 0
do { back++ } while (back < 4)
let w = 0
while (w < 6) { w += 2 }
out.push(cmpOut, back, w)
// Returned conditionals.
function pick(a, b, c) { return a ? b : c }
function pick3(n) { return n < 0 ? "neg" : n === 0 ? "zero" : n < 10 ? "small" : "big" }
function inTry(a) { try { return a ? "t" : "f" } finally { out.push("fin" + a) } }
function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2) }
out.push(pick(1, "b", "c"), pick(0, "b", "c"), pick3(-1), pick3(0), pick3(5), pick3(50), inTry(true), inTry(false), fib(15))
const arrow = (x) => x ? [x] : null
out.push(arrow(2), arrow(0))
function* gen(a) { return a ? 1 : 2 }
out.push(gen(true).next().value, gen(false).next().value)
async function af(a) { return a ? "y" : "n" }
af(true).then((v) => { out.push(v); console.log(JSON.stringify(out)) })
