// Set methods walk a built-in Map or Set iterator from keys() in Go; a
// patched next, entries from keys(), and a Map argument must still behave
// as the iterator protocol does.
const a = new Set([1, 2, 3, 4])
const b = new Set([3, 4, 5, -0])
const out = []
out.push([...a.union(b)].join())
out.push([...a.symmetricDifference(b)].join())
out.push(a.isSupersetOf(new Set([2, 3])))
out.push(a.isDisjointFrom(new Set([9, 8, 7, 6, 5])))
const m = new Map([[4, 'x'], [6, 'y'], [7, 'z'], [8, 'w'], [9, 'v']])
out.push([...a.union(m)].join())
out.push([...a.difference(m)].join())
const pairs = { size: 9, has: () => false, keys: () => m.entries() }
out.push(JSON.stringify([...a.union(pairs)]))
const setIterProto = Object.getPrototypeOf(new Set().keys())
const orig = setIterProto.next
let calls = 0
setIterProto.next = function () { calls++; return orig.call(this) }
out.push([...a.union(b)].length, calls)
out.push(a.isSupersetOf(new Set([1, 9])), calls)
setIterProto.next = orig
const it = b.keys()
it.next = () => ({ done: true })
out.push([...a.union({ size: 1, has: () => true, keys: () => it })].join())
return out
