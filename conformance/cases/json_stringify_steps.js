// JSON.stringify's walk past its depth, with toJSON found through a getter
// on an object and on BigInt.prototype, and with a replacer that writes
// nothing at the top.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  t(() => { let o = 1; for (let i = 0; i < 120; i++) o = { o }; return JSON.stringify(o).length })
  t(() => { let o = 1; for (let i = 0; i < 120; i++) o = [o]; return JSON.stringify(o).length })
  t(() => { let o = 1; for (let i = 0; i < 99; i++) o = [o]; return JSON.stringify(o).length })
  t(() => JSON.stringify({ a: 1, b: { get toJSON() { return () => 'got' } }, c: 2 }))
  t(() => JSON.stringify({ a: 1, b: { get toJSON() { throw new RangeError('getter') } } }))
  t(() => JSON.stringify([{ get toJSON() { return 5 } }, { get toJSON() { return function (k) { return k + '!' } } }]))
  t(() => JSON.stringify({ x: { get toJSON() { return () => undefined } } }))
  t(() => { BigInt.prototype.toJSON = function () { return this.toString() + 'n' }; try { return JSON.stringify({ a: 1n, b: [2n] }) } finally { delete BigInt.prototype.toJSON } })
  t(() => { Object.defineProperty(BigInt.prototype, 'toJSON', { get() { return () => 'g' }, configurable: true }); try { return JSON.stringify([3n, { c: 4n }]) } finally { delete BigInt.prototype.toJSON } })
  t(() => { Object.defineProperty(BigInt.prototype, 'toJSON', { get() { throw new TypeError('bg') }, configurable: true }); try { return JSON.stringify(5n) } finally { delete BigInt.prototype.toJSON } })
  t(() => JSON.stringify({ a: [1, { b: 2 }] }, (k, v) => (k === '' ? undefined : v)))
  t(() => JSON.stringify({ a: { get toJSON() { return () => 'x' } } }, (k, v) => (k === '' ? undefined : v)))
  t(() => JSON.stringify({ a: [1, 2], b: 'x' }, (k, v) => (k === 'b' ? undefined : v), 2))
  return out
}
main()
