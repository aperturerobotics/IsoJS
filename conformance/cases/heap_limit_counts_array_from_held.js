// limits: heap=3000000
// Array.from keeps each mapped value while later mapping calls run, so the
// values it has made count toward the heap limit.
const parts = new Array(20000).fill("abcdefghij")
console.log(Array.from({ length: 40 }, (_, i) => parts.join(i)).length)
