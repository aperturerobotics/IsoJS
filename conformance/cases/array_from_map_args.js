// Array.from's mapping function sees each value and its index, whatever
// parameters it declares, over iterables, array-likes and strings.

const s = new Set([10, 20, 30])
console.log(JSON.stringify(Array.from(s, x => x + 1)))
console.log(JSON.stringify(Array.from(s, (x, i) => x * i)))
console.log(JSON.stringify(Array.from(s, (x, i, extra) => [x, i, extra === undefined])))
console.log(JSON.stringify(Array.from(s, () => 7)))
console.log(JSON.stringify(Array.from(s, function () { return arguments.length + ':' + arguments[1] })))
console.log(JSON.stringify(Array.from(s, function (x) { return this.k + x }, { k: 1 })))
console.log(JSON.stringify(Array.from(s, (x, ...rest) => rest.length)))
console.log(JSON.stringify(Array.from(s, String)), JSON.stringify(Array.from(['1', '2', '3'], Number)))

// Mapping that grows the Set sees the new values, in order.
const g = new Set([1, 2])
console.log(JSON.stringify(Array.from(g, x => { if (x < 4) g.add(x + 2); return x * 10 })))

// A throwing mapping function closes the iterator and propagates.
let closed = 0
const it = {
  [Symbol.iterator]() {
    let n = 0
    return { next: () => ({ value: n++, done: n > 5 }), return() { closed++; return {} } }
  },
}
try {
  Array.from(it, x => { if (x === 2) throw new Error('stop at ' + x); return x })
} catch (e) {
  console.log(e.message, closed)
}

// Map entries, array-likes, strings and a generator.
const m = new Map([['a', 1], ['b', 2]])
console.log(JSON.stringify(Array.from(m, ([k, v], i) => k + v + i)))
console.log(JSON.stringify(Array.from({ length: 3, 0: 'x', 2: 'z' }, (x, i) => String(x) + i)))
console.log(JSON.stringify(Array.from('héllo', (c, i) => c + i)))
function* gen() { yield 1; yield 2; yield 3 }
console.log(JSON.stringify(Array.from(gen(), x => x * x)))

// Results that are objects stay distinct and reachable.
const objs = Array.from(new Set([1, 2, 3]), x => ({ x }))
console.log(objs.map(o => o.x).join(','), objs[0] !== objs[1])

// A large Set mapped many times.
const big = new Set()
for (let i = 0; i < 1000; i++) big.add(i)
let t = 0
for (let r = 0; r < 50; r++) t += Array.from(big, (x, i) => x + i)[999]
console.log(t)
