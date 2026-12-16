const o = { __proto__: { z: 5 }, get w() { return () => super.z } }
console.log(o.w())
