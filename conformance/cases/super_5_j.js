const o = { set w(v) { console.log(super.z) } }
Object.setPrototypeOf(o, { z: 1 })
o.w = 1
