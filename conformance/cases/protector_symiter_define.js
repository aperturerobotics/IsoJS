// Defining Array.prototype[Symbol.iterator] as a getter or deleting it
// takes effect for for of, spread and patterns.
const values = Array.prototype.values
console.log("start", [...[1, 2]].join())
let gets = 0
Object.defineProperty(Array.prototype, Symbol.iterator, { get() { gets++; return values }, configurable: true })
console.log("getter", [...[1, 2]].join(), gets)
const [a] = [3]
console.log("pattern", a, gets)
delete Array.prototype[Symbol.iterator]
try { console.log([...[1]]) } catch (e) { console.log("deleted spread throws", e.constructor.name) }
try { for (const x of [1]) console.log(x) } catch (e) { console.log("deleted for of throws", e.constructor.name) }
Array.prototype[Symbol.iterator] = values
console.log("restored", [...[4, 5]].join())
