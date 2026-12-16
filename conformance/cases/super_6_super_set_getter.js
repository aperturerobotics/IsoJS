const p = { set q(v) { this.seen = v } }
const o = { __proto__: p, w(v) { super.q = v } }
o.w(4)
console.log(o.seen, Object.hasOwn(o, "seen"))
