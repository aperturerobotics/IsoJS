// limits: steps=461
// The step limit runs out as Iterator.prototype.map pushes its closure
// callback's frame: the run ends there, so the helper closes nothing and
// no finally runs (iterator.rs close_throw with the fatal set).
const src = {
  next() { return { value: 1, done: false } },
  return() { console.log("closed"); return {} },
  [Symbol.iterator]() { return this },
}
try {
  Iterator.from(src).map(x => x).toArray()
} finally {
  console.log("finally")
}
