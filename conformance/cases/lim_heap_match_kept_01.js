// limits: heap=3000000
// With the heap nearly full of kept objects, a global match ends the run at
// a budget point inside its loop, before it returns.
const keep = []
for (let i = 0; i < 10000; i++) keep.push({ a: i, b: i, c: i, d: i, e: i, f: i, g: i, h: i })
console.log("kept", keep.length)
const m = "ab".repeat(200000).match(/ab/g)
console.log("matched", m.length)
