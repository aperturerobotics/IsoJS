// Spreading iterables whose parts are reached through getters: the
// iterator method, the iterator's next, a result's done and value, and an
// iterator method that hands back a built-in iterator.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const counter = (n) => { let i = 0; return { next() { return i < n ? { value: i++, done: false } : { value: undefined, done: true } } } }
  t(() => [...{ get [Symbol.iterator]() { return () => counter(3) } }])
  t(() => [...{ [Symbol.iterator]() { const c = counter(2); return { get next() { return c.next } } } }])
  t(() => [...{ [Symbol.iterator]() { return { get next() { return 5 } } } }])
  t(() => [...{ [Symbol.iterator]() { return { next: 5 } } }])
  t(() => [...{ [Symbol.iterator]() { return [7, 8, 9].values() } }])
  t(() => [...{ [Symbol.iterator]() { return new Map([[1, 2]]).entries() } }])
  t(() => [...{ [Symbol.iterator]() { let i = 0; return { next() { i++; return { get done() { return i > 2 }, get value() { return i * 10 } } } } } }])
  t(() => [...{ [Symbol.iterator]() { return { next() { return { get done() { throw new RangeError('done') } } } } } }])
  t(() => [...{ [Symbol.iterator]() { let i = 0; return { next() { i++; return { done: i > 2, get value() { return 'v' + i } } } } } }])
  t(() => [...{ get [Symbol.iterator]() { throw new RangeError('getter') } }])
  t(() => [...{ get [Symbol.iterator]() { return 1 } }])
  t(() => [...{ [Symbol.iterator]() { return 1 } }])
  t(() => [...{ [Symbol.iterator]: 1 }])
  t(() => Math.max(...{ [Symbol.iterator]() { return [4, 9, 2].values() } }))
  return out
}
main()
