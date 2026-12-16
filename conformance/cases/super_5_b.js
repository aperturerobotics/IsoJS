const o = { m() {}, get w() { return super.z } }
Object.setPrototypeOf(o, { z: 1 })
try { console.log(o.w) } catch (e) { console.log(e.message) }
