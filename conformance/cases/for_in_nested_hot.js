// A for-in nested in a for-of or a counted loop runs in the hot loop; its
// keys must still be listed as the language lists them.
const recs = []
for (let i = 0; i < 20; i++) recs.push({ a: i, b: 2, c: 3 })
let s = 0
for (let r = 0; r < 3; r++) for (const o of recs) for (const k in o) s += o[k]
console.log(s)
// Inherited keys, a shadowed key, a non-enumerable key, an array, a
// string, null and undefined as sources.
const base = { inherited: 1, shadow: 2 }
const kid = Object.create(base)
kid.own = 3
kid.shadow = 4
Object.defineProperty(kid, 'hidden', { value: 5, enumerable: false })
const sources = [kid, [7, , 9], 'hi', null, undefined, {}]
const out = []
for (const src of sources) for (const k in src) out.push(k)
console.log(out.join())
// Values read through the keys, the record replaced between rounds.
let t = 0
const pool = [{ p: 1 }, { q: 2, r: 3 }]
for (let i = 0; i < 4; i++) for (const o of pool) for (const k in o) t += o[k] * i
console.log(t)
