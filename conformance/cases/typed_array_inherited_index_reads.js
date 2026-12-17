const u = new Uint8Array([4, 5])
const o = Object.create(u)
console.log(o[0], o[1], o[2], 0 in o, '1' in o)
try { console.log(o.length) } catch (e) { console.log(e.message) }
console.table([o], ['0', '1'])
const a = Object.create([5, 6])
console.log(a[0], 0 in a)
Object.prototype[0] = 'p0'
Object.prototype[7] = 'p7'
Object.prototype['1.5'] = 'pf'
const q = Object.create(new Uint8Array([4, 5]))
console.log(q[0], q[7], q["1.5"], q["-0"])
const p = Object.create(q)
console.log(p[0], p[1])
q[0] = 9
console.log(q[0], Object.keys(q))
