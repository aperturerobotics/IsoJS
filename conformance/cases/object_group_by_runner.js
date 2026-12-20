// Object.groupBy calls an arrow, a plain function or a native callback with
// each item and its index, orders integer keys first, keeps string keys in
// first-seen order, and stops at a callback's throw.
const out = []
const g1 = Object.groupBy(['b', 'a', 'b', 'c', 'a'], (x, i) => x + (i % 2))
out.push(Object.keys(g1), Object.values(g1).map((v) => v.join('')))
const g2 = Object.groupBy([3, 1, 2, 10, 1], String)
out.push(Object.keys(g2), g2['1'].length)
const g3 = Object.groupBy(new Set(['x', 'yy', 'zzz', 'w']), function (s) { return s.length > 1 ? 'long' : 'short' })
out.push(JSON.stringify(g3))
let seen = 0
try {
  Object.groupBy([1, 2, 3, 4], (x) => { seen++; if (x === 3) throw new Error('stop'); return 'k' })
} catch (e) { out.push(e.message, seen) }
const g4 = Object.groupBy('hello', (c, i) => (i < 2 ? 'head' : 'tail'))
out.push(JSON.stringify(g4))
return out
