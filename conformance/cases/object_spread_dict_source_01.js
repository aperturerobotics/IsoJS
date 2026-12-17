// Spread and rest copies from dictionary-backed sources: the target is sized
// before its keys arrive, and every key still lands in order.
const dict = { a: 1, b: 2, c: 3, d: 4 }
delete dict.b
const acc = {}
Object.defineProperty(acc, "g", { get() { return 7 }, enumerable: true })
acc.h = 8
acc.i = 9
const big = {}
for (let i = 0; i < 70; i++) big["k" + i] = i
const copies = [{ ...dict }, { ...acc }, { ...big }]
const { a, ...rest } = dict
const { g, ...rest2 } = acc
const { k0, k1, ...rest3 } = big
for (const o of [...copies, rest, rest2, rest3]) {
  console.log(Object.keys(o).length, Object.keys(o).slice(0, 3), JSON.stringify(o).length)
  o.extra = 1
  delete o.extra
  console.log(Object.entries(o).slice(-1))
}
const many = []
for (let i = 0; i < 2000; i++) many.push({ ...dict, n: i })
console.log(many.length, many[1999].n, a, g, k0, k1)
