// known-broken: Object.prototype builtins are enumerable, so for-in visits them
const p = { x: 1 }
const o = Object.create(p)
o.y = 2
const r = []
for (const k in o) r.push(k)
return r
