// gc: on
// limits: heap=1000000
// Each kept empty object counts 64 bytes and its element 16, and the
// array 64: 12499 of them fit in the limit.
const k = []
for (let i = 0; i < 12499; i++) k.push({})
console.log(k.length)
