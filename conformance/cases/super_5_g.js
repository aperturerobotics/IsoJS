const o = { get w() { return super.z }, set w(v) {} }
Object.setPrototypeOf(o, { z: 1 })
try { console.log(o.w) } catch (e) { console.log(e.message) }
