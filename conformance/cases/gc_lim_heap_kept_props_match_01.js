// gc: on
// limits: heap=3000000
// Each kept object counts its eight properties, so the match ends the run.
const keep = []
for (let i = 0; i < 10000; i++) keep.push({ a: i, b: i, c: i, d: i, e: i, f: i, g: i, h: i })
console.log("kept", keep.length)
const m = "ab".repeat(200000).match(/ab/g)
console.log("matched", m.length)
