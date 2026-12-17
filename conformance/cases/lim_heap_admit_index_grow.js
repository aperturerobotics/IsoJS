// limits: heap=3000000
// Growing an array by index charges its holes without admitting them first,
// so the line prints and the run ends at the next measurement.
console.log("start")
const a = [1]
a[189999] = 2
console.log("made", a.length)
