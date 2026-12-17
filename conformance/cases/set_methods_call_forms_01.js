// Set methods read a set-like's size, has and keys however they are called:
// directly, through call, and apply, and from callbacks.
const like = { size: 2, has(v) { return v === 1 || v === 5 }, keys() { return [1, 5][Symbol.iterator]() } }
const s = new Set([1, 2, 3])
const show = (r) => typeof r === "boolean" ? r : [...r].join()
const names = ["union", "intersection", "difference", "symmetricDifference", "isSubsetOf", "isSupersetOf", "isDisjointFrom"]
for (const n of names) {
  const f = Set.prototype[n]
  console.log(n, show(s[n](like)), show(f.call(s, like)), show(f.apply(s, [like])), [like].map((o) => show(s[n](o))).join())
}
// Group keys: an object key converts with its built-in form, a key whose
// toString is the program's converts by calling it.
console.log(JSON.stringify(Object.groupBy([1, 2, 3], (x) => [x % 2])), JSON.stringify(Object.groupBy([1, 2], () => new Date(0))))
console.log(JSON.stringify(Object.groupBy([1, 2], (x) => ({ toString() { return "k" + x } }))))
console.log([...Map.groupBy([1, 2, 3], (x) => x % 2)].map(([k, v]) => k + ":" + v).join(" "))
function* gen() { yield* { [Symbol.iterator]() { return { next: Set.prototype.union.bind(s, like) } } } }
try { for (const v of gen()) { console.log("got", show(v)); break } } catch (e) { console.log(e.name, e.message) }
