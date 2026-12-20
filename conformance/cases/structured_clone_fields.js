// structuredClone copies holes, far indices and named properties of arrays,
// arguments objects and shared references, and refuses a function after
// copying the entries before it.
const out = []
const a = [1, , 3]
a.name = 'arr'
const far = []
far[5000] = 'x'
const shared = { v: 1 }
const o = { a, far, p: shared, q: shared, nested: { deep: [shared] } }
const c = structuredClone(o)
out.push(c.a.length, 1 in c.a, c.a.name, Object.keys(c.a).join(','))
out.push(c.far.length, c.far[5000], c.p === c.q, c.nested.deep[0] === c.p, c.p === shared)
const args = (function () { return arguments })(1, 'two')
const ca = structuredClone(args)
out.push(Array.isArray(ca), JSON.stringify(ca))
const sym = { a: [1, { b: 2 }], f: () => 1 }
try { structuredClone(sym) } catch (e) { out.push(e.name, e.message) }
return out
