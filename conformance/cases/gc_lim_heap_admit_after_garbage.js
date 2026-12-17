// gc: on
// limits: heap=3000000
// Garbage the debt still counts does not refuse a backing that fits beside
// what is live: admission measures the live heap first.
let junk = []
for (let i = 0; i < 20000; i++) junk.push({ a: i, b: i })
junk = null
const a = new ArrayBuffer(2000000)
console.log("made", a.byteLength)
