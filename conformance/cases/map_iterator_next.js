// Map and Set iterators step through Iterator.prototype.next.
const m = new Map([[1, 'a'], [2, 'b']])
const out = []
const ks = m.keys()
out.push(ks.next())
m.set(3, 'c')
out.push(ks.next(), ks.next(), ks.next())
out.push(m.values().next(), m.entries().next())
const s = new Set(['x', 'y'])
const es = s.entries()
out.push(es.next(), s.values().next())
s.delete('y')
out.push(es.next())
let msg
try { Object.getPrototypeOf(ks).next.call({}) } catch (e) { msg = e.message }
out.push(msg, ks[Symbol.iterator]() === ks)
return out
