// Nested for-of loops over plain arrays run whole in the hot loop; each
// case leaves it somewhere different and must still match the language.
const rows = []
for (let i = 0; i < 50; i++) rows.push([i, i + 1, i + 2])
let s = 0
for (let r = 0; r < 3; r++) for (const row of rows) for (const x of row) s += x
console.log(s)
// An empty inner array, a hole, a sparse tail and a Set as inner sources.
const holey = [1, , 3]
holey.length = 5
const mixed = [[], [1, 2], holey, new Set([4, 5]), [6]]
let seen = []
for (const row of mixed) for (const x of row) seen.push(x)
console.log(JSON.stringify(seen))
// Growing the array being walked, and replacing the outer array's next row.
const grow = [[1], [2]]
let n = 0
for (const row of grow) {
  for (const x of row) {
    n += x
    if (row.length < 3) row.push(x * 10)
  }
  if (grow.length < 4) grow.push([100])
}
console.log(n, grow.length)
// A throw from a getter inside the inner body reaches the catch, and the
// iterators close as the loops unwind.
const bad = { get v() { throw new Error('boom') } }
const cells = [[{ v: 1 }, { v: 2 }], [{ v: 3 }, bad, { v: 4 }]]
let t = 0
try {
  for (const row of cells) for (const c of row) t += c.v
} catch (e) {
  console.log(e.message, t)
}
// The loops run again after the throw, with the handler stack restored.
t = 0
for (const row of cells.slice(0, 1)) for (const c of row) t += c.v
console.log(t)
// Destructuring heads and a counted loop around both.
const pairs = [[[1, 2], [3, 4]], [[5, 6]]]
let p = 0
for (let k = 0; k < 2; k++) for (const group of pairs) for (const [a, b] of group) p += a * b
console.log(p)
// Break and continue in the inner loop.
let q = 0
for (const row of rows.slice(0, 5)) {
  for (const x of row) {
    if (x % 2) continue
    if (x > 4) break
    q += x
  }
}
console.log(q)
