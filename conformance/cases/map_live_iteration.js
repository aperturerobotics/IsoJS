// known-broken: Map iteration does not see entries added during it
const m = new Map([[1, 1], [2, 2]])
const r = []
for (const [k] of m) { r.push(k); if (k < 5) m.set(k + 2, 0) }
return r
