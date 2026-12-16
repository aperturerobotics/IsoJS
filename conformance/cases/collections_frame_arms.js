async function main() {
  const out = []
  const t = async (f) => { try { out.push(await f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  await t(() => { const m = new Map([['0', 'z'], ['12345', 'w']]); m.toJSON = Map.prototype.get; return JSON.stringify([m, 1, 2]) })
  await t(() => { const m = new Map([['0', 'z']]); m.toJSON = Map.prototype.has; const a = []; a[12345] = m; return JSON.stringify(a).slice(-20) })
  await t(() => { const m = new Map(); m.toJSON = Map.prototype.get; return JSON.stringify({ ['q' + 'r' + 1]: m }) })
  await t(() => [...new Map([{ get 0() { return 'k' }, get 1() { return 'v' } }])])
  await t(() => { class E { get 0() { return 'a' } get 1() { return 'b' } } return [...new Map([new E()])] })
  await t(() => { const s = []; new Map([[1, 2]]).forEach(() => { throw new Error('fe') }); return s })
  await t(() => { new Set([1]).forEach(() => { throw new Error('se') }) })
  await t(() => new Promise(Promise.all))
  await t(() => new Promise(Promise.try))
  await t(async () => { const old = Array.prototype[Symbol.iterator]; Array.prototype[Symbol.iterator] = function () { throw new Error('it') }; try { return await Promise.all([1, 2]) } finally { Array.prototype[Symbol.iterator] = old } })
  await t(async () => { const o = { valueOf: Promise.try }; return o + 1 })
  await t(async () => { const o = { toString: Promise.try }; return `${o}` })
  await t(async () => { const o = { [Symbol.toPrimitive]: Promise.try }; return String(o) })
  return out
}
main()
