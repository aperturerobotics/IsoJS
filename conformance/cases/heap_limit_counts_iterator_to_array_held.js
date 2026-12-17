// limits: heap=3000000
// Iterator.prototype.toArray keeps each value in its out array while later
// steps run, so once the kept results pass the limit the run ends inside
// the helper step, which closes nothing, and no finally runs.
console.log("start")
const src = {
  next() { return { value: 1, done: false } },
  return() { console.log("closed"); return {} },
  [Symbol.iterator]() { return this },
}
const parts = new Array(20000).fill("abcdefghij")
const join = Function.prototype.call.bind(Array.prototype.join, parts)
try {
  console.log(Iterator.from(src).map(join).take(40).toArray().length)
} finally {
  console.log("finally")
}
