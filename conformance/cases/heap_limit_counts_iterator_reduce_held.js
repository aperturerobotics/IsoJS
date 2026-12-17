// limits: heap=3000000
// Iterator.prototype.reduce keeps its accumulator while next() runs.
const parts = new Array(20000).fill("abcdefghij")
let i = 0
let made = []
const src = {
  next() { i++; made = [parts.join(i)]; return { value: i, done: i > 40 } },
  [Symbol.iterator]() { return this },
}
console.log(Iterator.from(src).reduce((acc, x) => acc.concat(made), []).length)
