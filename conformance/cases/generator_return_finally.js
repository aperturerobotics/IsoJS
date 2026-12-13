// known-broken: generator objects are not iterable
const r = []
function* g() { try { yield 1; yield 2 } finally { r.push('cleanup') } }
for (const x of g()) { r.push(x); break }
return r
