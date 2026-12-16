const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
const log = []
// Copying shaped objects of every size with spread, Object.assign and rest destructuring that excludes keys.
const make = (n, p = 'k') => { const o = {}; for (let i = 0; i < n; i++) o[p + i] = i; return o }
for (const n of [1, 2, 3, 5, 8, 9, 16, 17, 32, 33, 64, 65]) {
  const src = make(n)
  const spread = { ...src }
  const assigned = Object.assign({ pre: 1 }, src)
  const { k0, k1, ...rest } = src
  const into = Object.assign(make(3, 'z'), src)
  const mixed = { ...src, 5: 'idx', ...make(2, 'm') }
  console.log(n, Object.keys(spread).length, Object.keys(assigned).join('').length, Object.keys(rest).length, k0, k1, Object.keys(into).length, Object.keys(mixed).slice(0, 3).join(','))
}
const withIdx = { b: 1, 2: 'two', a: 3, 1: 'one' }
const withSym = { s: 1, [Symbol.iterator]: 2 }
const { a: _a, ...ri } = withIdx
console.log(j({ ...withIdx }), j(Object.assign({}, withIdx)), j(ri), Object.getOwnPropertySymbols({ ...withSym }).length, j(Object.assign({ x: 0 }, { x: 1, y: 2 }, null, undefined, 'st', [9])))
const frozen = Object.freeze({ k0: 'f' })
console.log(t(() => Object.assign(frozen, make(3))), t(() => Object.assign(Object.preventExtensions({}), { n: 1 })), j(Object.assign(Object.preventExtensions({ k0: 1 }), { k0: 2 })))
// Assigning deep, wide and shared graphs into objects and arrays, which checks for cycles.
const deep = {}
let cur = deep
for (let i = 0; i < 300; i++) { cur.next = { i, side: [{ v: i }] }; cur = cur.next }
const wide = { kids: [] }
for (let i = 0; i < 200; i++) wide.kids.push({ i, kid: { i, arr: [i, { i }] } })
const shared = { s: 1 }
const holder = { a: shared, b: shared, c: [shared, shared], d: { e: shared } }
const box = {}
box.deep = deep; box.wide = wide; box.holder = holder; box.again = holder
const arr = []
arr.push(deep); arr[3] = wide; arr.unshift(holder)
const m = new Map([[1, deep]])
console.log(Object.keys(box).length, arr.length, m.get(1).next.i, j(holder).length, box.deep.next.next.i)
const ring = { name: 'ring' }
const outerBox = { inner: { inner2: { inner3: {} } } }
outerBox.inner.inner2.inner3.ref = { name: 'ring' }
ring.peer = { deep: { deeper: [outerBox.inner.inner2] } }
console.log(ring.peer.deep.deeper[0].inner3.ref.name)
// Async iteration over sync iterables: yield* delegation with return and throw, rejected values and missing methods.
const syncIt = (extra) => ({ [Symbol.iterator]() { let i = 0; return Object.assign({ next(v) { log.push('next' + v); return { value: i < 2 ? Promise.resolve('p' + i) : i, done: i++ > 2 } } }, extra) } })
async function* ag(src) { const r = yield* src; log.push('done ' + r) }
async function drive() {
  const a = ag(syncIt({ return(v) { log.push('ret' + v); return { value: 'rv', done: true } }, throw(e) { log.push('thr' + e); return { value: 'tv', done: true } } }))
  const out = [await a.next('x'), await a.next('y'), await a.return('R'), await a.next()]
  const b = ag(syncIt({ throw(e) { log.push('thr' + e); return { value: 'tv2', done: false } } }))
  await b.next(); out.push(await b.throw('E'))
  const c = ag(syncIt({}))
  await c.next()
  out.push(await c.throw('E2').catch((e) => 'caught ' + (e && e.message ? e.message : e)))
  const d = ag(syncIt({}))
  await d.next(); out.push(await d.return('RR'))
  const e = ag(syncIt({ return() { return 5 } }))
  await e.next(); out.push(await e.return('x').catch((er) => 'bad ' + er.name))
  const f = ag(syncIt({ return: 7 }))
  await f.next(); out.push(await f.return('x').catch((er) => 'bad ' + er.name))
  const g = ag({ [Symbol.iterator]() { return { next() { return { value: Promise.reject(new Error('rej')), done: false } }, return() { log.push('closed on reject'); return {} } } } })
  out.push(await g.next().catch((er) => 'rejected ' + er.message))
  const h = ag({ [Symbol.iterator]() { return { next() { return 5 } } } })
  out.push(await h.next().catch((er) => 'bad ' + er.name))
  const k = ag({ [Symbol.iterator]() { return { next() { throw new Error('nx') } } } })
  out.push(await k.next().catch((er) => 'threw ' + er.message))
  const vals = []
  for await (const v of [Promise.resolve(1), 2, Promise.resolve(3)]) vals.push(v)
  for await (const v of syncIt({})) vals.push(v)
  try { for await (const v of [Promise.reject(new Error('fa'))]) vals.push(v) } catch (er) { vals.push('caught ' + er.message) }
  const closeIt = { [Symbol.iterator]() { return { next: () => ({ value: 1, done: false }), return() { log.push('for-await closed'); return {} } } } }
  for await (const v of closeIt) { vals.push(v); break }
  console.log(j(out), j(vals), log.splice(0).join(' '))
}
// Loose equality across kinds, instanceof with bound functions and prototype chains, and string concatenation of mixed values.
const lo = [[null, undefined], [null, 0], ['', 0], ['0', false], [1n, '1'], [1n, 1], [{ valueOf() { return 1 } }, 1], [{ toString() { return 'a' } }, 'a'], [[1], 1], [[1, 2], '1,2'], [NaN, NaN], [Symbol.iterator, Symbol.iterator], [true, 1n], [{}, '[object Object]'], [new Date(0), new Date(0).toString()], [2n, 2.5], ['x', 1n], [undefined, 0]]
console.log(lo.map(([a, b]) => (a == b ? 1 : 0) + '' + (b == a ? 1 : 0)).join(' '))
class Ctor {}
const bound = Ctor.bind(null)
const bb = bound.bind(null)
console.log(t(() => new Ctor() instanceof bound), t(() => new Ctor() instanceof bb), t(() => Object.create(Ctor.prototype) instanceof Ctor), Object.create(null) instanceof Object, t(() => ({}) instanceof (() => 1)), 5 instanceof Number, [] instanceof Object, t(() => ({}) instanceof Object.assign(function () {}, { prototype: 5 })))
console.log(t(() => '' + [1, [2, [3]]] + null + undefined + 1n + true + { toString() { return 'ts' } } + [] + {} + (() => 1)), '' + [1, [2, [3]]] + null + undefined + 1n + true + { toString() { return 'ts' } } + [] + {} + Symbol.iterator.description, t(() => '' + Symbol.iterator), `${[null, undefined]}`, String([null, undefined, [null]]))
await drive()
