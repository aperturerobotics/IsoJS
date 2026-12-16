// Spreading or rest-copying a Map, a Set, a function or a built-in with no
// own enumerable properties copies nothing; one given a property copies it.
function main() {
  const out = []
  const f = function named(a, b) {}
  const arrow = () => 1
  out.push({ ...new Map([[1, 2]]) }, { ...new Set([1]) }, { ...f }, { ...arrow }, { ...Math.max }, { ...class K {} })
  const { ...r1 } = new Map([[1, 2]]); const { ...r2 } = f; const { ...r3 } = Math.min
  out.push(r1, r2, r3)
  const m = new Map(); m.tag = 'm'; const g = () => 2; g.tag = 'g'
  out.push({ ...m }, { ...g }, Object.assign({}, new Set([3]), Math.abs))
  return out
}
main()
