// union, difference and symmetricDifference copy a receiver that has
// deleted entries, keeping its order without the deleted items, and leave
// the receiver unchanged; -0 from keys() is stored as +0.
const a = new Set([5, 'x', 1, 2, 3, 4, -0, 'y'])
a.delete(1)
a.delete('x')
a.add(1)
const b = new Set([2, 9, 'y', 0, 10])
const out = []
for (const r of [a.union(b), a.difference(b), a.symmetricDifference(b), a.intersection(b)]) {
  out.push([...r].map(String), r.size)
}
const big = new Set()
for (let i = 0; i < 200; i++) big.add(i)
for (let i = 0; i < 200; i += 2) big.delete(i)
const u = big.union(new Set([0, 1, 300]))
u.add(301)
out.push(u.size, [...u].slice(0, 3), [...u].slice(-3), big.size, big.has(0), u.has(0))
out.push([...a].map(String), a.isSupersetOf(new Set([1, 2])), a.isDisjointFrom(new Set([7])))
return out
