// WeakMap reads while the collector marks: allocation keeps a collection
// running, and each read of a live entry keeps its value alive.
const wm = new WeakMap()
const keys = []
for (let i = 0; i < 64; i++) { const k = {}; keys.push(k); wm.set(k, { i }) }
let sum = 0
let junk = []
for (let r = 0; r < 40000; r++) {
  junk.push({ r, a: [r, r + 1], s: "x" + r })
  if (junk.length > 20000) junk = []
  const k = keys[r % 64]
  sum += wm.get(k).i + wm.getOrInsert(k, null).i + wm.getOrInsertComputed(k, () => ({ i: 0 })).i
}
console.log(sum, wm.get(keys[3]).i)
