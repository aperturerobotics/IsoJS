// Copying the own properties of an object whose accessors are native
// functions: spread, object rest and Object.entries call each getter in key
// order and copy only what is enumerable when reached.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const src = { a: 1 }
  Object.defineProperty(src, 'g', { get: Object.prototype.toString, enumerable: true })
  Object.defineProperty(src, 'h', { get: Object.prototype.toString, enumerable: false })
  src.b = 2
  Object.defineProperty(src, 'n', { get: Number.prototype.valueOf.bind(7), enumerable: true })
  t(() => ({ ...src }))
  t(() => { const { a, ...rest } = src; return [a, rest] })
  t(() => Object.entries(src))
  t(() => Object.values(src))
  t(() => { const s2 = { x: 1, y: 2 }; Object.defineProperty(s2, 'z', { get: Array.prototype.join.bind([1, 2]), enumerable: true }); s2.w = 3; const { y, ...r } = s2; return [y, r, Object.entries(s2)] })
  t(() => { const s3 = {}; Object.defineProperty(s3, 'bad', { get: Number.prototype.valueOf, enumerable: true }); return { ...s3 } })
  t(() => { const s4 = { [Symbol.iterator]: 1 }; Object.defineProperty(s4, 'q', { get: Object.prototype.toString, enumerable: true }); const c = { ...s4 }; return [Object.keys(c), typeof c[Symbol.iterator]] })
  return out
}
main()
