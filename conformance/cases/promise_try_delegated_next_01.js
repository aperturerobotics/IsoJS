const inner = { [Symbol.iterator]() { return this }, next: Promise.try }
function* g() { yield* inner }
const G = g()
const a = G.next()
console.log(a.done, typeof a.value)
const b = G.next(() => { console.log("callback ran"); return 5 })
console.log(b.done, typeof b.value)
const c = G.next(() => { throw new Error("boom") })
console.log(c.done, typeof c.value)
Promise.resolve().then(() => console.log("tick"))
