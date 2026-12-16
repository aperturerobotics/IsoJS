// for await over an object whose Symbol.asyncIterator is a getter: one giving
// nothing falls back to the sync iterator, one giving a built-in method opens
// it at once, and one giving a program method calls it.
async function main() {
  const out = []
  const t = async (f) => { try { out.push(await f()) } catch (e) { out.push(e.name + ': ' + e.message) } }
  const each = async (src) => { const r = []; for await (const x of src) r.push(x); return r }
  const withGetter = (src, get) => Object.defineProperty(src, Symbol.asyncIterator, { get })
  await t(() => each(withGetter([1, Promise.resolve(2), 3], () => undefined)))
  await t(() => each(withGetter([4, 5], () => null)))
  await t(() => each(withGetter(new Set([6, 7]), () => undefined)))
  await t(() => each(withGetter(new Map([[8, 9]]), () => undefined)))
  await t(() => each(withGetter([10, 11], () => Array.prototype.values)))
  await t(() => each(withGetter(new Set(['s']), () => Set.prototype.values)))
  await t(() => each(withGetter({}, () => Math.max)))
  await t(() => each(withGetter({}, () => undefined)))
  await t(() => each(withGetter([12], function () { return async function* () { yield* this }.call(this) })))
  await t(() => each(withGetter('ab', () => undefined)))
  return out
}
main()
