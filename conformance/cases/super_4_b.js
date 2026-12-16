const o = { get w() { return super.z }, __proto__: { z: 5 } }
console.log(o.w)
