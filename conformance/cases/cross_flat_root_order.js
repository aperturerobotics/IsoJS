// A root of at most four primitive data properties crosses in insertion
// order even with index keys; undefined is left out and NaN is null.
const o = { b: 1, u: undefined }
o[2] = NaN
o[0] = "z"
o
