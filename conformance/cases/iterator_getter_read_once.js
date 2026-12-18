// An array's own Symbol.iterator getter runs once per for-of, spread or
// array pattern, and its result is the iterator method.
const a = [1, 2]
let n = 0
Object.defineProperty(a, Symbol.iterator, { get() { n++; return function* () { yield 9 } } })
let s = 0
for (const x of a) s += x
console.log(n, s)
console.log([...a].join(), n)
const [d] = a
console.log(d, n)
// A getter that returns the built-in method still runs once.
const b = [3, 4]
let m = 0
Object.defineProperty(b, Symbol.iterator, { get() { m++; return Array.prototype.values } })
for (const x of b) s += x
console.log(s, m, [...b].join(), m)
