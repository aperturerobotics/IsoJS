// Redefining a slot with its own value keeps iteration as it was; a
// getter, a new value or a delete through each define path takes effect.
const AIP = Object.getPrototypeOf([][Symbol.iterator]())
const orig = AIP.next
const sum = a => { let s = 0; for (const x of a) s += x; return s }
console.log("start", sum([1, 2, 3]))
Object.defineProperty(AIP, "next", { value: orig })
console.log("same value", sum([1, 2, 3]))
Object.defineProperty(Array.prototype, Symbol.iterator, { value: Array.prototype.values })
console.log("same values", sum([1, 2, 3]))
let gets = 0
Object.defineProperty(AIP, "next", { get() { gets++; return orig }, configurable: true })
console.log("getter", sum([1, 2, 3]), gets > 0)
Object.defineProperty(AIP, "next", { value: orig, writable: true, configurable: true })
console.log("value again", sum([1, 2, 3]))
Object.assign(AIP, { next() { const r = orig.call(this); if (!r.done) r.value *= 10; return r } })
console.log("assign", sum([1, 2, 3]))
const key = "ne" + "xt"; AIP[key] = orig
console.log("computed set", sum([1, 2, 3]))
delete AIP.next
try { console.log("deleted", sum([1, 2, 3])) } catch (e) { console.log("deleted throws", e.constructor.name) }
