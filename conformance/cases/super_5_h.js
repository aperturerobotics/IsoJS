const o = { get w() { return super.z } }
const p = Object.getOwnPropertyDescriptor(o, "w").get
console.log(typeof p, p.name)
Object.setPrototypeOf(o, { z: 1 })
try { console.log(p.call(1)) } catch (e) { console.log(e.message) }
