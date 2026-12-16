const p = { z: 6 }
const o = { get w() { return super.z } }
console.log(o.w)
Object.setPrototypeOf(o, p)
console.log(o.w)
