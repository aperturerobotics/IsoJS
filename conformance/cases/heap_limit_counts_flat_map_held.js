// limits: heap=3000000
// Array.prototype.flatMap keeps each result while later callbacks run.
const parts = new Array(20000).fill("abcdefghij")
const xs = []
for (let i = 0; i < 40; i++) xs.push(i)
console.log(xs.flatMap(i => [parts.join(i)]).length)
