// limits: heap=3000000
// gc: on
// The strings a global match makes count once the result array holds
// them, so the match returns and the run ends at the next measure.
const m = "ab".repeat(200000).match(/ab/g)
console.log("matched", m.length)
