const t = (f) => { try { return f() } catch (e) { return [e.name, e.message] } }
// The names psychoscript's crate quotes only in Rust: "compiler" and "wasm32"
// in cfg attributes, "Run" and "metadata" in Run's Debug impl, "Derivations"
// and "groupKey" in doc comments. Each is probed where a program could see a
// name: as an unbound identifier, as a property of every builtin and its
// prototype, in property name lists, and in error text and stacks. groupKey's
// comment describes groupBy's fuel, so groupBy runs over that key too.
const names = ['compiler', 'wasm32', 'Run', 'metadata', 'Derivations', 'groupKey']
const out = []
out.push([t(() => typeof compiler), t(() => typeof wasm32), t(() => typeof Run),
  t(() => typeof metadata), t(() => typeof Derivations), t(() => typeof groupKey)])
const roots = [
  ['Object', () => Object], ['Function', () => Function], ['Array', () => Array], ['String', () => String],
  ['Number', () => Number], ['Boolean', () => Boolean], ['Symbol', () => Symbol], ['BigInt', () => BigInt],
  ['Math', () => Math], ['JSON', () => JSON], ['Reflect', () => Reflect], ['Promise', () => Promise],
  ['Map', () => Map], ['Set', () => Set], ['WeakMap', () => WeakMap], ['WeakSet', () => WeakSet],
  ['Error', () => Error], ['TypeError', () => TypeError], ['RegExp', () => RegExp], ['Date', () => Date],
  ['Iterator', () => Iterator], ['Buffer', () => Buffer], ['TextEncoder', () => TextEncoder],
  ['TextDecoder', () => TextDecoder], ['URL', () => URL], ['crypto', () => crypto], ['console', () => console],
  ['process', () => process], ['require', () => require],
]
const probe = (o) => names.filter((n) => o != null && (n in Object(o) || Object.getOwnPropertyNames(Object(o)).includes(n)))
for (const [label, get] of roots) {
  out.push([label, t(() => { const o = get(); return [probe(o), probe(o && o.prototype)] })])
}
out.push(t(() => {
  const values = [{}, [], '', 0, true, () => 1, async () => 1, function* () {}, new Error('e'), /x/, new Date(0),
    new Map(), new Set(), Promise.resolve(), [].values(), new Map().entries(), (function () { return arguments })()]
  return values.map((v) => t(() => probe(v)))
}))
out.push(t(() => names.filter((n) => JSON.stringify(Object.getOwnPropertyNames(Object.prototype)).includes(n))))
out.push(t(() => {
  const texts = []
  try { null.x } catch (e) { texts.push(String(e), String(e.stack)) }
  try { undefinedName } catch (e) { texts.push(String(e), String(e.stack)) }
  try { [1].values().map(() => { throw new Error('m') }).toArray() } catch (e) { texts.push(String(e.stack)) }
  texts.push(String(Object.groupBy), String(Map.groupBy), String(Promise.prototype.then), String(Array.from))
  return names.map((n) => [n, texts.some((s) => s.includes(n))])
}))
const items = [{ groupKey: 'a', v: 1 }, { groupKey: 'b', v: 2 }, { groupKey: 'a', v: 3 }]
out.push(t(() => Object.groupBy(items, (x) => x.groupKey)))
out.push(t(() => [...Map.groupBy(items, (x) => x.groupKey)].map(([k, v]) => [k, v.map((x) => x.v)])))
out.push(t(() => Object.groupBy([1, 2], () => ({ toString: () => 'groupKey' }))))
out.push(t(() => Object.groupBy([1], () => { throw new Error('groupKey') })))
out.push(t(() => Object.keys(Object.groupBy(['Run', 'metadata', 'compiler'], (x) => x))))
return out
