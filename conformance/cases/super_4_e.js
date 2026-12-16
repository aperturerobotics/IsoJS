const k = "w"
const o = { __proto__: { z: 5 }, get [k]() { return super.z }, [k + "m"]() { return super.z } }
console.log(o.w, o.wm())
