const m = new Map([["a", 1], ["b", 2], ["c", 3]])
let s = ""
for (const [k, v] of m) s += k + v
console.log(s)
let t = 0
for (const [a, b, c] of [[1, 2], [3], [], [4, 5, 6, 7]]) t += (a ?? 10) + (b ?? 100) + (c ?? 1000)
console.log(t)
const mixed = [[1, 2], new Set([3, 4]), "xy", (function* () { yield 5; yield 6 })(), [7, , 9]]
let out = []
for (const [p, q] of mixed) out.push(String(p) + String(q))
console.log(out.join(","))
let n = 0
for (let i = 0; i < 1000; i++) { const [x, y] = [i, i * 2]; n += x + y }
console.log(n)
const o = { a: 1, b: 2 }
let u = 0
for (const [k, v] of Object.entries(o)) u += v + k.length
console.log(u)
let closed = 0
const it = { [Symbol.iterator]() { let i = 0; return { next() { return { value: i++, done: false } }, return() { closed++; return {} } } } }
for (let r = 0; r < 3; r++) { const [z0, z1] = it; n += z0 + z1 }
console.log(n, closed)
const sp = []; sp[5] = 1
for (const [h0, h1] of [sp, sp]) out.push(h0, h1)
console.log(out.length, out.slice(-2))
let w = 0
for (const [k, v] of m) { if (k === "b") break; w += v }
console.log(w)
try { for (const [e1] of [[1], null]) w += e1 } catch (e) { console.log(e.constructor.name, w) }
const arr = [[1, 2]]
for (const [x0, x1] of arr) { arr.push([x0 + 1, x1]); if (arr.length > 5) break }
console.log(arr.length, arr[5].join(":"))

// A binding read before its declaration in a hot loop body throws each pass.
{
  let caught = 0, sum = 0
  for (let i = 0; i < 1000; i++) {
    try { sum += early } catch (e) { if (e instanceof ReferenceError) caught++ }
    const [early] = [i]
    sum += early
  }
  console.log(caught, sum)
}
