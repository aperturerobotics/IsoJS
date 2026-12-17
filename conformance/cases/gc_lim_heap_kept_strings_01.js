// gc: on
// limits: heap=3000000
// Kept strings count 16 bytes each plus their text.
const keep = []
for (let i = 0; i < 100000; i++) keep.push(String(i))
console.log(keep.length)
