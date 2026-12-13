// known-broken: object spread does not invoke getters
const o = { a: 1, get b() { return this.a + 1 } }
const c = { ...o }
o.a = 10
return c.b
