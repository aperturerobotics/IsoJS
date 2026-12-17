// host: fixture
const ns = host.ns
const t = (n, f) => { try { const r = f(); console.log(n, typeof r === 'object' && r !== null ? JSON.stringify(r) : String(r)) } catch (e) { console.log(n, 'threw', e.name, e.message) } }
for (const [n, f] of [
  ['keys', () => Object.keys(ns)], ['values', () => Object.values(ns)], ['entries', () => Object.entries(ns)],
  ['gopn', () => Object.getOwnPropertyNames(ns)], ['gops', () => Object.getOwnPropertySymbols(ns)],
  ['gopd', () => Object.getOwnPropertyDescriptor(ns, 'tools')], ['gopds', () => Object.getOwnPropertyDescriptors(ns)],
  ['dp', () => Object.defineProperty(ns, 'x', { value: 1 })], ['dps', () => Object.defineProperties(ns, { x: { value: 1 } })],
  ['gpo', () => Object.getPrototypeOf(ns)], ['spo', () => Object.setPrototypeOf],
  ['create', () => Object.create(ns)], ['assign to', () => Object.assign(ns, { a: 1 })], ['assign from', () => Object.assign({}, ns)],
  ['freeze', () => Object.freeze(ns)], ['isFrozen', () => Object.isFrozen(ns)], ['seal', () => Object.seal(ns)], ['isSealed', () => Object.isSealed(ns)],
  ['pe', () => Object.preventExtensions(ns)], ['isExt', () => Object.isExtensible(ns)], ['is', () => Object.is(ns, ns)],
  ['fromEntries', () => Object.fromEntries(ns)], ['groupBy', () => Object.groupBy(ns, x => x)],
  ['hasOwn', () => Object.hasOwn(ns, 'tools')], ['hop', () => Object.prototype.hasOwnProperty.call(ns, 'tools')],
  ['pie', () => Object.prototype.propertyIsEnumerable.call(ns, 'tools')], ['ipo', () => Object.prototype.isPrototypeOf.call(ns, {})],
  ['ipo2', () => Object.prototype.isPrototypeOf.call(Object.prototype, ns)],
  ['ts', () => Object.prototype.toString.call(ns)], ['tls', () => Object.prototype.toLocaleString.call(ns)], ['vo', () => Object.prototype.valueOf.call(ns)],
  ['in', () => 'tools' in ns], ['instanceof', () => ns instanceof Object], ['delete', () => delete ns.tools],
  ['set', () => { ns.q = 1; return ns.q }], ['spread', () => ({ ...ns })], ['forin', () => { const k = []; for (const x in ns) k.push(x); return k }],
  ['json', () => JSON.stringify(ns)], ['sc', () => structuredClone(ns)], ['str', () => String(ns)], ['tmpl', () => `${ns}`],
  ['arrfrom', () => Array.from(ns)], ['eq', () => ns == 1], ['plus', () => ns + 1],
]) t(n, f)
