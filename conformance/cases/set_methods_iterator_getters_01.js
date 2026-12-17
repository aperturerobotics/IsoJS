// A set-like whose keys iterator reads next and return through getters,
// and one whose iterator stops early or throws, for each Set method.
const mk = (vals, log) => ({
  size: vals.length,
  has(v) { return vals.includes(v) },
  keys() {
    let i = 0
    return {
      get next() { log.push("next"); return () => i < vals.length ? { value: vals[i++], done: false } : { value: undefined, done: true } },
      get return() { log.push("return"); return () => { log.push("closed"); return {} } },
    }
  },
})
const s = new Set([1, 2, 3])
for (const n of ["union", "intersection", "difference", "symmetricDifference", "isSubsetOf", "isSupersetOf", "isDisjointFrom"]) {
  for (const vals of [[1, 5], [5, 6], [1, 2, 3, 4]]) {
    const log = []
    try { const r = s[n](mk(vals, log)); console.log(n, vals.join(), typeof r === "boolean" ? r : [...r].join(), log.join(" ")) } catch (e) { console.log(n, e.name, e.message, log.join(" ")) }
  }
}
const throwing = { size: 9, has() { return true }, keys() { return { next() { throw new RangeError("stop") }, return() { return {} } } } }
for (const n of ["union", "isSupersetOf", "isDisjointFrom", "symmetricDifference"]) {
  try { s[n](throwing) } catch (e) { console.log(n, e.name, e.message) }
}
