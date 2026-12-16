// A symbol value leaves the root to the fast copy: index keys first, the
// symbol as an empty object.
const o = { b: Symbol.iterator }
o[0] = "z"
o
