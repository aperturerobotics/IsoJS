// A rest array without an arguments object takes the frame's extra arguments
// as its elements; check it stays a separate, mutable array per call.
function grab(a, ...r) { r.push(a); r[0] = "z"; return r }
console.log(JSON.stringify(grab(1, 2, 3)), JSON.stringify(grab(1)), JSON.stringify(grab()))
const keep = []
function hold(...r) { keep.push(r); return r.length }
hold(1, 2); hold(3); hold()
keep[0].pop()
console.log(JSON.stringify(keep))
function withArgs(a, ...r) { r[0] = "changed"; return [r.join(), arguments.length, arguments[1]].join("|") }
console.log(withArgs(1, 2, 3))
function arrowArgs(a, ...r) { const f = () => arguments[1]; r[0] = "x"; return f() + "|" + r }
console.log(arrowArgs(1, 2, 3))
function* gen(...r) { yield r.length; r.push("g"); yield r.join() }
const it = gen(7, 8)
console.log(it.next().value, it.next().value)
async function as(...r) { await null; r.push(9); return r.join() }
function deep(...r) { return r.length > 3 ? r : deep(...r, r.length) }
console.log(JSON.stringify(deep()))
const big = []
for (let i = 0; i < 40; i++) big.push(i)
function sum(...xs) { let s = 0; for (const x of xs) s += x; xs.length = 1; return s + "/" + xs.length }
console.log(sum(...big), sum(...big))
class P { constructor(...r) { this.r = r } }
class Q extends P {}
const q1 = new Q(1, 2), q2 = new Q(3)
q1.r.push(0)
console.log(JSON.stringify(q1.r), JSON.stringify(q2.r))
console.log("async", await as(1, 2))
