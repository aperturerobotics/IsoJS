let n = 0
a: b: while (n < 3) { n++; continue a }
l: for (const k in {x: 1, y: 2}) { n++; continue l }
m: do { n++ } while (false)
console.log(n)
