const a = new Set([1, 2, 3, -0]), b = new Set([3, 4, 0])
const show = s => typeof s === "boolean" ? s : [...s]
const out = []
for (const n of ["union", "intersection", "difference", "symmetricDifference", "isSubsetOf", "isSupersetOf", "isDisjointFrom"]) {
  out.push(n, show(a[n](b)), show(b[n](a)), show(a[n](new Set())), show(new Set()[n](a)))
}
out.push(Set.prototype.union.length, Set.prototype.union.name, Object.getOwnPropertyDescriptor(Set.prototype, "union").enumerable)
const log = []
const like = (keys, size) => ({
  get size() { log.push("size"); return size },
  get has() { log.push("get has"); return x => { log.push("has " + x); return keys.includes(x) } },
  get keys() { log.push("get keys"); return () => { log.push("keys"); let i = 0; return { next() { log.push("next"); return i < keys.length ? { value: keys[i++], done: false } : { done: true } }, return() { log.push("return"); return {} } } } },
})
for (const n of ["union", "intersection", "difference", "symmetricDifference", "isSubsetOf", "isSupersetOf", "isDisjointFrom"]) {
  log.length = 0
  out.push(n, show(new Set([1, 2])[n](like([2, 5], 2))), log.join(","))
  log.length = 0
  out.push(n, show(new Set([1, 2, 7])[n](like([2, 5], 2))), log.join(","))
  log.length = 0
  out.push(n, show(new Set([2])[n](like([2, 5], 9))), log.join(","))
}
const errs = [5, {}, { size: NaN, has() {}, keys() {} }, { size: -1, has() {}, keys() {} }, { size: 1, has: 1, keys() {} }, { size: 1, has() {}, keys() { return 1 } }, { size: "2", has() {}, keys() { return [1, 2] } }, { size: -0.5, has() { return true }, keys() {} }]
for (const e of errs) { try { out.push(show(new Set([1]).union(e))) } catch (x) { out.push(x.constructor.name + ": " + x.message) } }
try { Set.prototype.union.call({}, new Set()) } catch (x) { out.push(x.message) }
function* g() { try { yield 1; yield 2 } finally { out.push("fin") } }
out.push(new Set([1]).isDisjointFrom({ size: 0, has() {}, keys: g }))
out.push(new Set([9]).isSupersetOf({ size: 0, has() {}, keys: () => new Map([[1, 2]]).keys() }))
const d = new Set([1, 2, 3])
out.push(show(d.difference({ size: 5, has(x) { d.delete(3); return x === 1 }, keys() {} })))
return out
