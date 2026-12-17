// limits: heap=3000000
// A global match whose results outgrow the heap limit ends the run at a
// measuring point.
console.log("start")
const s = "a".repeat(400000)
const m = s.match(/a/g)
console.log("never", m.length)
