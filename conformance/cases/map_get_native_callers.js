// Map.prototype.get and has run as plain natives when the engine calls them
// itself rather than from a call instruction: as a getter, as a callback of
// a built-in, and as a promise reaction.
async function main() {
  const out = []
  const t = async (f) => { try { out.push(await f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const m = new Map([[undefined, 'u'], [1, 'one'], ['a', 'A']])
  await t(() => { Object.defineProperty(m, 'x', { get: Map.prototype.get }); return m.x })
  await t(() => { Object.defineProperty(m, 'y', { get: Map.prototype.has }); return m.y })
  await t(() => Promise.resolve(1).then(m.get.bind(m)))
  await t(() => Promise.resolve('a').then(Map.prototype.get.bind(m)))
  await t(() => 'xay'.replace(/a/, m.get.bind(m)))
  await t(() => JSON.stringify({ a: 1 }, m.has.bind(m)))
  await t(() => Array.from([1, 'a', 2], m.get, m))
  await t(() => [1, 'a'].flatMap(m.get, m))
  await t(() => { const r = []; m.forEach(Map.prototype.has, m); return r })
  await t(() => [1, 'a', 3].filter(m.has, m))
  await t(() => [3, 1].sort(m.get.bind(m)))
  await t(() => Object.groupBy([1, 'a'], m.get.bind(m)))
  return out
}
main()
