// known-broken: Object.prototype builtins are enumerable, so for-in visits them
const o = { a: 1, b: 2 }
const s = []
for (const k in o) { s.push(k); delete o.b }
return s
