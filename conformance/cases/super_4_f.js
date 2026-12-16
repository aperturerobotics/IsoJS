const o = { __proto__: { z: 5 }, get w() { return super.z } }
const d = Object.getOwnPropertyDescriptor(o, "w")
console.log(d.get.call({}), d.get.call(o))
