const p = { a: 1 }
const o = Object.create(p)
o.b = 2
Object.defineProperty(o, "h", { value: 1, enumerable: false })
const out = []
for (const k in o) out.push(k)
console.log(out)
