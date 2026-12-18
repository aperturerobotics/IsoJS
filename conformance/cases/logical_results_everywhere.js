// &&, || and ?? leave the deciding operand as their result: the left one
// when they short circuit, else the right one. Each runs in a callback
// (outside loops), in a hot loop, and as a logical assignment to a local,
// a property, an element and a super property.
const vals = [undefined, null, true, false, 0, -0, 1, NaN, "", "a", 0n, 2n, {}, [], () => 1]
const show = x => typeof x == "function" ? "fn" : Array.isArray(x) ? "arr" : typeof x == "object" && x ? "obj" : typeof x == "bigint" ? `${x}n` : Object.is(x, -0) ? "-0" : `${x}`
const and = (a, b) => a && b
const or = (a, b) => a || b
const nul = (a, b) => a ?? b
const out = []
for (const a of vals) out.push(`${show(a)}:${show(and(a, 7))},${show(or(a, 7))},${show(nul(a, 7))}`)
let s = 0, t = 0, u = 0
for (let i = 0; i < 200; i++) {
  const a = vals[i % vals.length]
  if ((a && 1) === 1) s++
  if ((a || 1) === 1) t++
  if ((a ?? 1) === 1) u++
}
out.push(s, t, u)
// An operand on the stack below the logical expression must stay put.
const nn = [1, null, 2, undefined, 0]
let w = 0, w2 = 0, w3 = 0
for (let i = 0; i < 200; i++) {
  w += 2 * (nn[i % 5] ?? 3)
  w2 += 2 * (nn[i % 5] && 3)
  w3 += 2 * (nn[i % 5] || 3)
}
out.push(w, w2, w3)
const chain = (a, b, c) => a && b || c
out.push(show(chain(1, 0, "c")), show(chain(0, 1, "c")), show(chain(1, 2, 3)), show(1 && 2 && 3), show(0 || "" || null))
const calls = []
const f = (x, tag) => (calls.push(tag), x)
out.push(show(f(0, "a") && f(1, "b")), show(f(1, "c") || f(2, "d")), show(f(null, "e") ?? f(3, "g")), calls.join(""))
const assign = vals.map(a => {
  let x = a, y = a, z = a
  x &&= 5; y ||= 5; z ??= 5
  const o = { p: a }, arr = [a]
  o.p ||= 6; arr[0] &&= 6
  return `${show(x)}${show(y)}${show(z)}${show(o.p)}${show(arr[0])}`
})
out.push(assign.join(" "))
class B { get v() { return this._v } set v(x) { this._v = x } }
class D extends B {
  run(a) { this._v = a; super.v ||= "s"; super.v &&= show(super.v) + "!"; return show(this._v) }
}
out.push(vals.map(a => new D().run(a)).join(" "))
let n = 0
for (let i = 0; i < 300; i++) n += [i % 3 && i, i % 5 || -1, i % 7 ? null : i].reduce((p, c) => p + (c ?? 0), 0)
out.push(n)
console.log(out.join(" "))
