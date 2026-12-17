// limits: heap=3000000
// A backing past the heap limit is refused before it is made, so the run
// ends before the next line prints.
console.log("start")
const a = new Float64Array(400000)
console.log("made", a.length)
