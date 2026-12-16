const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
const log = []
const A = () => new Set([1, 2, 3])
const methods = ['union', 'intersection', 'difference', 'symmetricDifference', 'isSubsetOf', 'isSupersetOf', 'isDisjointFrom']
const run = (other) => methods.map((m) => { const r = t(() => A()[m](other)); return r instanceof Set ? j([...r]) : r })
// Set-like objects whose keys come from a generator, an array, a plain iterator with getters, and a getter for next.
function* gen(xs) { try { for (const x of xs) yield x } finally { log.push('gen closed') } }
console.log(j(run({ size: 2, has: (x) => x === 2, keys: () => gen([2, 4]) })), j(log.splice(0)))
console.log(j(run({ size: 2, has: (x) => x === 1, keys: () => [1, 5] })))
const plain = (xs, extra = {}) => ({ size: xs.length, has: (x) => xs.includes(x), keys() { let i = 0; return Object.assign({ next() { return i < xs.length ? { get done() { return false }, get value() { return xs[i++] } } : { done: true } }, return() { log.push('ret'); return {} } }, extra) } })
console.log(j(run(plain([3, 9]))), j(log.splice(0)))
console.log(j(run(plain([7, 8], { get next() { log.push('getnext'); let i = 0; return () => (i++ < 1 ? { value: 2, done: false } : { done: true }) } }))), j(log.splice(0)))
// Early closes through return getters, a missing, non-callable or bad return, and a generator closing in finally.
console.log(j(run(plain([1, 2, 3, 4], { get return() { log.push('getret'); return () => ({}) } }))), j(log.splice(0)))
console.log(j(run(plain([1, 4], { return: undefined }))), j(run(plain([1, 4], { return: 5 }))), j(run(plain([1, 4], { return() { return 1 } }))))
function* closing() { try { yield 1; yield 4 } finally { yield 'late' } }
console.log(j(run({ size: 2, has: () => false, keys: closing })))
// Bad records: keys result not an object, next not callable, results not objects, throwing has and size forms.
console.log(j(run({ size: 1, has: () => true, keys: () => 5 })), j(run({ size: 1, has: () => true, keys: () => ({ next: 5 }) })), j(run({ size: 1, has: () => true, keys: () => ({ next: () => 3 }) })))
console.log(j(run({ size: 1, has() { throw new Error('h') }, keys: () => [].values() })), j(run({ size: NaN, has: () => 1, keys: () => [] })), j(run({ size: -1, has: () => 1, keys: () => [] })), j(run({ size: 1, has: 5, keys: () => [] })), j(run({ size: 1, has: () => 1, keys: 5 })), j(run(5)))
console.log(j(run(new Map([[2, 'x'], [9, 'y']]))), j(run(new Set([3]))), j(run({ size: Infinity, has: Set.prototype.has.bind(new Set([1, 2, 3, 4])), keys: () => [4].values() })))
const ord = []
const rec = { get size() { ord.push('size'); return 1 }, get has() { ord.push('has'); return () => true }, get keys() { ord.push('keys'); return () => [1].values() } }
console.log(j([...A().union(rec)]), j(ord))
// The receiver mutated while a has callback runs.
const mut = new Set([1, 2, 3])
console.log(j([...mut.difference({ size: 9, has: (x) => { if (x === 1) mut.delete(2); return false }, keys: () => [].values() })]), j([...new Set([1, 2]).intersection({ size: 9, has: (x) => { log.push(x); return true }, keys: () => [].values() })]), j(log.splice(0)))
// Grouping into a Map and an object, with keys converted and a throwing callback.
console.log(j([...Map.groupBy([1, 2, 3, 4], (x) => (x % 2 ? 'odd' : 'even'))]), j(Object.groupBy([1, 2, 3], (x) => ({ toString() { return 'k' + (x % 2) } }))), j([...Map.groupBy('abca', (c) => c)].map(([k, v]) => k + v.length)), j([...Map.groupBy([-0, 0, NaN, NaN], (x) => x)].map(([k, v]) => [Object.is(k, -0), v.length])), t(() => Object.groupBy([1], () => { throw new Error('g') })), t(() => Map.groupBy(null, () => 1)), t(() => Object.groupBy([1], 5)), j(Object.groupBy(gen([1, 2]), (x) => x)), j(log.splice(0)))
console.log(j(Object.groupBy([1, 2], (x) => Symbol.iterator === x)), j(Object.groupBy([1], () => ({ toString: 5, valueOf() { return 'vo' } }))), t(() => Object.groupBy([1], () => ({ toString() { return {} }, valueOf() { return {} } }))))
