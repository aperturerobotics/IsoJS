// A Map or Set stores a -0 key as +0, whichever way the key arrives, and
// finds it again by either zero.

const s = new Set([-0])
s.add(0)
for (const x of s) console.log(Object.is(x, 0), Object.is(x, -0))
console.log(s.size, s.has(0), s.has(-0), Object.is([...s][0], 0))
s.forEach(x => console.log('forEach', Object.is(x, 0)))

const m = new Map([[-0, 'a']])
m.set(0, 'b')
for (const [k, v] of m) console.log(Object.is(k, 0), v)
console.log(m.size, m.get(-0), m.get(0), Object.is([...m.keys()][0], 0))
m.forEach((v, k) => console.log('forEach', Object.is(k, 0), v))

// A -0 key added later, or after +0 was deleted, is still +0.
const t = new Map()
t.set(1, 1)
t.set(-0, 2)
t.delete(0)
t.set(-0, 3)
console.log(JSON.stringify([...t.keys()].map(k => Object.is(k, -0))))

// Map.groupBy keys a -0 group as +0.
const g = Map.groupBy([1, 2, 3], x => (x === 2 ? 0 : -0))
console.log(g.size, Object.is([...g.keys()][0], 0), JSON.stringify(g.get(0)))

// A Set built from an array of zeros keeps one +0.
const z = new Set([-0, 0, -0])
console.log(z.size, Object.is(z.values().next().value, 0))
