// limits: heap=3000000
// Each kept string counts sixteen bytes before its text, so many short
// strings reach the heap limit.
const keep = []
for (let i = 0; i < 150000; i++) keep.push("k" + i)
console.log(keep.length)
