// Map.prototype.get and has installed as a Map's own conversion and protocol
// hooks, which the engine calls with the Map as this: valueOf, toString,
// Symbol.toPrimitive, toJSON and Symbol.hasInstance.
function main() {
  const out = []
  const t = (f) => { try { out.push(f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const mk = () => new Map([[undefined, 7], ['default', 8], ['number', 9], ['string', 's'], ['k', 'K'], [3, 'three']])
  t(() => { const m = mk(); m.valueOf = Map.prototype.get; return m + 1 })
  t(() => { const m = mk(); m.toString = Map.prototype.get; m.valueOf = undefined; return `${m}` })
  t(() => { const m = mk(); m[Symbol.toPrimitive] = Map.prototype.get; return [m + 1, m * 1, `${m}`] })
  t(() => { const m = mk(); m[Symbol.toPrimitive] = Map.prototype.has; return [m + 1, `${m}`] })
  t(() => { const m = mk(); m.toJSON = Map.prototype.get; return JSON.stringify({ k: m, z: [m] }) })
  t(() => { const m = mk(); m.toJSON = Map.prototype.has; return JSON.stringify({ k: m }) })
  t(() => { const m = mk(); m[Symbol.hasInstance] = Map.prototype.has; return [3 instanceof m, 4 instanceof m] })
  t(() => { const m = mk(); m.toString = Map.prototype.get; m.valueOf = undefined; return String(m) })
  t(() => { const m = mk(); m.valueOf = Map.prototype.get; return [m > 8, m == 8, Number(m)] })
  t(() => { const m = mk(); m[Symbol.toPrimitive] = Map.prototype.get; return [String(m), Number(m), { [m]: 1 }] })
  return out
}
main()
