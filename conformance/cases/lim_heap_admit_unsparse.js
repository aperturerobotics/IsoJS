// limits: heap=3000000
// A backing past the heap limit is refused before it is made, so the run
// ends before the next line prints.
console.log("start")
const a = []
a[10000000] = 1
a.length = 190000
console.log("made", a.length)
