// Function.prototype.call itself as a method of a function, so the VM calls
// a built-in that steps a frame: as yield*'s next, return and throw, a
// getter, a conversion, toJSON and an iterator method.
async function main() {
  const out = []
  const t = (name, f) => { try { out.push([name, f()]) } catch (e) { out.push([name, e.name + ': ' + e.message]) } }
  const call = Function.prototype.call
  const done = (v) => { const f = function () { return { done: true, value: v } }; return f }
  t('yield* next', () => { const it = done('n'); it.next = call; function* g() { return yield* { [Symbol.iterator]: () => it } } return g().next() })
  t('yield* return', () => {
    const it = function () { return { done: false, value: 1 } }
    it.next = call
    it.return = call
    function* g() { yield* { [Symbol.iterator]: () => it } }
    const x = g(); x.next(); return x.return(9)
  })
  t('yield* throw', () => {
    const it = function () { return { done: true, value: 't' } }
    it.next = function () { return { done: false, value: 0 } }
    it.throw = call
    function* g() { return yield* { [Symbol.iterator]: () => it } }
    const x = g(); x.next(); return x.throw(1)
  })
  t('getter', () => { const f = function () { return 5 }; Object.defineProperty(f, 'x', { get: call }); return f.x })
  t('proto getter', () => { const f = function () { return 6 }; const o = Object.create(Object.defineProperty(function () {}, 'x', { get: call })); return Object.setPrototypeOf ? 0 : o.x })
  t('valueOf', () => { const f = function () { return 7 }; f.valueOf = call; return f * 2 })
  t('toString', () => { const f = function () { return 'S' }; f.toString = call; return `${f}` })
  t('toPrimitive', () => { const f = function () { return 8 }; f[Symbol.toPrimitive] = call; return f + 1 })
  t('toJSON', () => { const f = function () { return 'J' }; f.toJSON = call; return JSON.stringify({ f }) })
  t('iterator', () => { const f = function () { return [1, 2].values() }; f[Symbol.iterator] = call; return [...f] })
  t('for of', () => { const r = []; const f = function () { return [3].values() }; f[Symbol.iterator] = call; for (const v of f) r.push(v); return r })
  t('Array.from', () => { const f = function () { return [4].values() }; f[Symbol.iterator] = call; return Array.from(f) })
  t('destructure', () => { const f = function () { return [5, 6].values() }; f[Symbol.iterator] = call; const [a, b] = f; return a + b })
  t('next', () => { const n = function () { return { done: true } }; n.next = call; return [...{ [Symbol.iterator]: () => n }] })
  t('hasInstance', () => { const f = function () { return true }; Object.defineProperty(f, Symbol.hasInstance, { value: call }); return 1 instanceof f })
  t('then', () => { const f = function (r) { return 1 }; f.then = call; return typeof Promise.resolve(f) })
  out.push(['await thenable', await (async () => { const f = function (res) { res(11) }; f.then = call; try { return await f } catch (e) { return 'caught ' + e } })()])
  out.push(['for await', await (async () => { const r = []; const f = function () { return [1, 2].values() }; f[Symbol.iterator] = call; for await (const v of f) r.push(v); return r })()])
  out.push(['async yield*', await (async () => { const it = done('a'); it.next = call; async function* g() { return yield* { [Symbol.asyncIterator]: () => it } } return (await g().next()) })()])
  return out
}
main()
