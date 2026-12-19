// Object.entries and Object.values read an ordinary object of data
// properties in one pass over its table; an integer key, which sorts
// first, or a getter, which may delete a later key, takes the general path.
const o = { b: 1, a: 2 }
o.c = 3
delete o.a
o.a = 4
Object.defineProperty(o, 'h', { value: 5, enumerable: false })
o[Symbol.toStringTag] = 6
let out = []
for (const [k, v] of Object.entries(o)) out.push(k + '=' + v)
out.push(Object.values(o).join(','))
const n = { z: 1, 2: 'two', y: 3, 0: 'zero' }
out.push(Object.entries(n).map((e) => e.join(':')).join(' '))
const g = { x: 1, get y() { delete this.z; return 2 }, z: 3, w: 4 }
out.push(JSON.stringify(Object.entries(g)))
const big = {}
for (let i = 0; i < 40; i++) big['k' + i] = i
const e = Object.entries(big)
out.push(e.length + ' ' + e[0] + ' ' + e[39])
e[0][1] = 99
out.push(big.k0)
out.push(Object.entries({}).length)
console.log(out.join(' | '))
