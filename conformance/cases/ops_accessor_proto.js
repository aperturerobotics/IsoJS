const p = { get v() { return this.w }, w: 1 }
const o = Object.create(p)
o.w = 5
console.log(o.v)
const q = { set v(x) { this.z = x } }
const r = Object.create(q)
r.v = 3
console.log(r.z, Object.hasOwn(r, "v"))
