const p = { hi() { return 'p' } }
const o = { __proto__: p, hi() { return super.hi() + 'o' } }
return o.hi()
