// known-broken: Set iteration ignores changes made during it
const s = new Set([1, 2, 3])
const r = []
for (const x of s) { if (x === 1) { s.delete(2); s.add(4) } r.push(x) }
return r
