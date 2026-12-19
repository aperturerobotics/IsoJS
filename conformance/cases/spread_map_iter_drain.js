// Spreading a Map or Set, or one of their iterators, yields each live entry
// in insertion order from the iterator's cursor, and leaves the iterator done.

const s = new Set([1, 2, 3, 4, 5])
console.log(JSON.stringify([...s]), JSON.stringify([0, ...s, 6]))
s.delete(2)
s.delete(5)
s.add(2)
console.log(JSON.stringify([...s]), JSON.stringify([...s.keys()]), JSON.stringify([...s.values()]))
console.log(JSON.stringify([...s.entries()]))

// A partly stepped iterator spreads the rest, then is done.
const it = s.values()
console.log(it.next().value)
console.log(JSON.stringify([...it]), JSON.stringify(it.next()), JSON.stringify([...it]))

// A Map spreads its entries as pairs; its keys and values as they are.
const m = new Map([['a', 1], ['b', { n: 2 }], ['c', 3]])
m.delete('a')
m.set('d', 4)
console.log(JSON.stringify([...m]), JSON.stringify([...m.keys()]), JSON.stringify([...m.values()]))
const mv = m.values()
mv.next()
console.log(JSON.stringify([...mv]), mv.next().done)

// An emptied, cleared or empty collection spreads nothing.
const e = new Set([1])
e.delete(1)
const c = new Map([[1, 2]])
const ci = c.keys()
c.clear()
console.log(JSON.stringify([...e]), JSON.stringify([...ci]), JSON.stringify([...new Set()]), JSON.stringify([...new Map().values()]))

// Values keep their identity and kind.
const o = {}
const k = new Set([o, 'x', 1.5, null, undefined, -0, NaN, 10n])
const got = [...k]
console.log(got[0] === o, got.length, Object.is(got[5], 0), Number.isNaN(got[6]), typeof got[7])

// A spread in a call and in an array of many entries.
const big = new Set()
for (let i = 0; i < 2000; i++) big.add(i)
for (let i = 0; i < 2000; i += 3) big.delete(i)
const arr = [...big]
console.log(arr.length, arr[0], arr[arr.length - 1], Math.max(...big))
