// known-broken: structuredClone global missing
const o = { a: [1, { b: 2 }] }
const c = structuredClone(o)
c.a[1].b = 3
return [o.a[1].b, c.a[1].b]
