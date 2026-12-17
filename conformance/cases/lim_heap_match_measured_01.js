// limits: heap=50000000
// A global match under a heap limit measures the heap every 256 matches and
// finishes within it.
const s = "ab".repeat(5000)
console.log(s.match(/a/g).length, [1, 2, 3].join("-"))
