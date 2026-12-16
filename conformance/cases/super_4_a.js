const o = { __proto__: { z: 5 }, get w() { return super.z } }
console.log(Object.getPrototypeOf(o).z, o.w)
