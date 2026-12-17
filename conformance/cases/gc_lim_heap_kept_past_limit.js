// gc: on
// limits: heap=3000000
// A loop that keeps more than the heap limit runs to its end: a collection
// the collector's own pacing starts frees garbage but does not measure for
// the limit, which ends the run only where psychoscript measures, here as
// the program body returns.
const keep = []
for (let i = 0; i < 9800; i++) keep.push({ a: i, b: i, c: i, d: i, e: i, f: i, g: i, h: i })
console.log("kept", keep.length)
