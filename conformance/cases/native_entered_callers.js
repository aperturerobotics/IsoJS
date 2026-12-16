// Built-ins that step their own frames (Array.prototype.toLocaleString,
// Iterator.prototype.toArray, Function.prototype.call) called by the VM as a
// getter, a conversion, toJSON or an iterator method.
function main() {
  const out = []
  const t = (name, f) => { try { out.push([name, f()]) } catch (e) { out.push([name, e.name + ': ' + e.message]) } }
  const tls = Array.prototype.toLocaleString
  const toArray = Iterator.prototype.toArray
  t('getter tls', () => { const a = [1, 'b', { toLocaleString() { return 'L' } }]; Object.defineProperty(a, 'x', { get: tls }); return a.x })
  t('getter toArray', () => { const it = [1, 2].values(); Object.defineProperty(it, 'x', { get: toArray }); return it.x })
  t('proto getter tls', () => { const p = Object.defineProperty([], 'x', { get: tls }); const a = [1, 2]; Object.setPrototypeOf(a, p); return a.x })
  t('valueOf tls', () => { const a = [3, 4]; a.valueOf = tls; return a + '' })
  t('toString tls', () => { const a = [3, { toLocaleString() { return 'Q' } }]; a.toString = tls; return `${a}` })
  t('toPrimitive tls', () => { const a = [5]; a[Symbol.toPrimitive] = tls; return a * 2 })
  t('toJSON tls', () => { const a = [6, 7]; a.toJSON = tls; return JSON.stringify({ a }) })
  t('toJSON toArray', () => { const it = [8, 9].values(); it.toJSON = toArray; return JSON.stringify(it) })
  t('iterator toArray', () => { const it = [1, 2].values(); return [...{ [Symbol.iterator]: toArray.bind(it) }] })
  t('next call', () => { const o = { [Symbol.iterator]() { return { next: Function.prototype.call.bind(() => ({ done: true })) } } }; return [...o] })
  t('iter call', () => { const o = { [Symbol.iterator]: Function.prototype.call.bind(() => [7][Symbol.iterator]()) }; return [...o] })
  t('for of call', () => { const r = []; for (const v of { [Symbol.iterator]: Function.prototype.call.bind(() => [1, 2].values()) }) r.push(v); return r })
  t('hasInstance tls', () => { const f = function () {}; Object.defineProperty(f, Symbol.hasInstance, { value: tls }); return [] instanceof f })
  t('Array.from iter call', () => Array.from({ [Symbol.iterator]: Function.prototype.call.bind(() => [3].values()) }))
  t('Map iter call', () => [...new Map({ [Symbol.iterator]: Function.prototype.call.bind(() => [[1, 2]].values()) })])
  return out
}
main()
