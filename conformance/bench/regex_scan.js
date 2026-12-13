// known-broken: String.prototype.matchAll missing
const text = 'id=42; name=bob; id=7; '.repeat(2000)
let s = 0
for (const m of text.matchAll(/id=(\d+)/g)) s += Number(m[1])
return s
