// for-of steps at the bottom of the loop: fast arrays, holes, other
// iterables, continue, labeled continue, break with close, an iterator
// that throws on a later step, and a body that grows the array.
const out = []
for (const x of [1, 2, 3]) out.push(x)
for (const x of [1, , 3]) out.push(x)
const grow = [1, 2]
for (const x of grow) { if (grow.length < 5) grow.push(x * 10); out.push(x) }
function* gen() { yield "a"; yield "b"; yield "c" }
for (const s of gen()) { if (s === "b") continue; out.push(s) }
for (const [k, v] of new Map([["p", 1], ["q", 2]])) out.push(k + v)
for (const ch of "héllo") out.push(ch)
outer: for (const i of [1, 2, 3]) {
  for (const j of [1, 2, 3]) { if (j === 2) continue outer; out.push(i * 10 + j) }
}
let closed = 0
const closing = {
  [Symbol.iterator]() {
    let n = 0
    return { next() { return { value: n++, done: n > 5 } }, return() { closed++; return {} } }
  },
}
for (const x of closing) { if (x === 2) break; out.push("c" + x) }
const throwing = {
  [Symbol.iterator]() {
    let n = 0
    return { next() { if (++n === 3) throw new Error("step " + n); return { value: n, done: false } } }
  },
}
try { for (const x of throwing) out.push("t" + x) } catch (e) { out.push(e.message) }
let sum = 0
for (const x of [1, 2, 3, 4]) { if (x % 2) continue; sum += x }
out.push(sum)
const empty = []
for (const x of empty) out.push("never")
for (const k in { a: 1, b: 2, c: 3 }) { if (k === "b") continue; out.push(k) }
let last
for (last of [7, 8, 9]);
out.push(last)
const fns = []
for (const x of [1, 2, 3]) fns.push(() => x)
out.push(fns.map((f) => f()).join(""))
console.log(out.join(","), closed)
