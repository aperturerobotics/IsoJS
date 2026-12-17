// limits: heap=3000000
// Array.prototype.map keeps each result in its out array while later
// callbacks run, so the results it has mapped count toward the heap limit.
const parts = new Array(20000).fill("abcdefghij")
try {
  console.log([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
    21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40].map(x => parts.join(x)).length)
} finally {
  console.log("finally")
}
