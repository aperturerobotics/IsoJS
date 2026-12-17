// gc: on
// limits: heap=3000000
// With the collector on, a backing is admitted against the heap limit
// itself, not the ceiling a collection paces under: one past the limit is
// refused before it is made, as without the collector.
console.log("start")
const a = new ArrayBuffer(3100000)
console.log("made", a.byteLength)
