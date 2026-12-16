// A non-enumerable property counts toward the four the flat copy allows.
const o = { b: 1, c: 2 }
Object.defineProperty(o, "h", { value: 0 })
o[1] = "y"
o[0] = "z"
o
