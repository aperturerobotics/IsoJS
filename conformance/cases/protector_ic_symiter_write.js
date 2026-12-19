// A computed write of Array.prototype[Symbol.iterator] through a function
// warmed on plain objects must reach for of and spread.
function put(o, k, f) { o[k] = f }
for (let i = 0; i < 50; i++) put({}, Symbol.iterator, i)
console.log("before", [...[1, 2]].join())
put(Array.prototype, Symbol.iterator, function* () { yield "own"; yield this.length })
const out = []
for (const x of [1, 2, 3]) out.push(x)
console.log("for of", out.join())
console.log("spread", [...[1, 2]].join())
const [p, q] = [7, 8, 9]
console.log("pattern", p, q)
