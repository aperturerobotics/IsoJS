const o = { __proto__: { z: 5 }, set w(v) { console.log(super.z, v) } }
o.w = 1
