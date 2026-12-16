const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x, (k, v) => (typeof v === 'bigint' ? v + 'n' : v))
const kinds = [Int8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, Float32Array, Float64Array]
// slice, fill, reverse, at and join on each element size.
for (const K of kinds) {
  const a = new K([3, -1, 2, 0, 5])
  console.log(K.name, j([...a.slice(1, -1)]), j([...a.slice(-2)]), j([...a.slice(4, 1)]), a.slice(1).constructor === K, j([...new K(5).fill(7, 1, 3)]), j([...new K(3).fill(-2)]), j([...new K(4).fill(1.5, -2)]), j([...a.slice().reverse()]), a.at(-1), a.at(9), a.at(-9), a.join('-'), a.join(), String(a))
}
const b64 = new BigInt64Array([3n, -1n, 2n])
console.log(j([...b64.slice(1)]), j([...new BigInt64Array(3).fill(-5n, 1)]), j([...new BigUint64Array(2).fill(9n)]), j([...b64.slice().reverse()]), b64.join('|'), t(() => new BigInt64Array(1).fill(1)), t(() => new Int16Array(1).fill(1n)))
// indexOf, lastIndexOf and includes with NaN, -0, from positions and other value kinds.
const f = new Float64Array([1, NaN, -0, 2, 1])
console.log(f.indexOf(1), f.indexOf(1, 1), f.indexOf(1, -1), f.indexOf(NaN), f.indexOf(0), f.indexOf('1'), f.indexOf(1, 99), f.lastIndexOf(1), f.lastIndexOf(1, 3), f.lastIndexOf(1, -2), f.lastIndexOf(1, -99), f.lastIndexOf('1'), f.lastIndexOf(2, 99), f.includes(NaN), f.includes(0), f.includes(2, 4), f.includes(1, -1), f.includes('2'), f.includes(2, 99))
const i32 = new Int32Array([5, -5, 5])
console.log(i32.indexOf(-5), i32.lastIndexOf(5), i32.includes(5.5), i32.indexOf(5n), b64.indexOf(2n), b64.indexOf(2), b64.lastIndexOf(3n), b64.includes(-1n), b64.includes(7n), new BigUint64Array([2n ** 64n - 1n]).indexOf(2n ** 64n - 1n), b64.lastIndexOf(3n, -9), b64.lastIndexOf(2n, 1.5))
// Default sort orders negatives, -0, NaN and BigInts; comparators and toSorted copy.
console.log(j([...new Float64Array([3, NaN, -0, 0, -Infinity, 1, -2]).sort()].map((x) => Object.is(x, -0) ? '-0' : x)), j([...new Int8Array([3, -1, 2, -128]).sort()]), j([...new Uint16Array([300, 2, 65535]).sort()]), j([...new Int32Array([5, -5, 0]).sort((x, y) => y - x)]), j([...new BigInt64Array([3n, -5n, 0n]).sort()]), j([...new BigUint64Array([3n, 1n]).sort()]), j([...new Float32Array([2.5, -1.5]).sort()]))
const orig = new Int16Array([3, 1, 2])
console.log(j([...orig.toSorted()]), j([...orig]), j([...orig.toSorted((x, y) => y - x)]), j([...new BigInt64Array([2n, 1n]).toSorted()]), t(() => orig.sort(5)), t(() => orig.toSorted('x')), j([...new Float64Array([1, 2, 3]).sort((x, y) => (y > x ? 1 : -1))]))
// Constructor, of and buffer offsets out of range.
console.log(t(() => new Float64Array(-1)), t(() => new Int16Array(2 ** 53)), t(() => Int16Array.of.call(Array, 1)), j([...Float32Array.of(1, 2)]), t(() => new Int16Array(new ArrayBuffer(4), 1)), t(() => new Int16Array(new ArrayBuffer(4), 8)), t(() => new Int16Array(new ArrayBuffer(4), -1)), t(() => new Int16Array(new ArrayBuffer(4), Symbol.iterator)), t(() => new Int16Array(new ArrayBuffer(4), 'abc')), t(() => new Int32Array(new ArrayBuffer(6))), j([...new Int16Array(new ArrayBuffer(4), 2)]), t(() => new Int16Array(new ArrayBuffer(4), 0, 3)))
// Receivers that are not typed arrays.
console.log(t(() => Float64Array.prototype.slice.call([])), t(() => Float64Array.prototype.fill.call({}, 1)), t(() => Int16Array.prototype.reverse.call(null)), t(() => Int16Array.prototype.indexOf.call(5, 1)), t(() => Int16Array.prototype.includes.call('s')), t(() => Int16Array.prototype.join.call({})), t(() => Int16Array.prototype.sort.call([])), t(() => Int16Array.prototype.at.call(new Float64Array([4]), 0)))
// Empty fills, sorting two NaNs, toReversed, with, copyWithin and the callback walkers.
const w = new Int16Array([1, 2, 3, 4])
console.log(j([...w.fill(9, 3, 1)]), j([...w.fill(9, 9)]), j([...new Float64Array([NaN, 1, NaN]).sort()]), j([...new Float64Array([NaN, NaN]).toSorted()]), j([...new BigInt64Array(0).toSorted()]), j([...w.toReversed()]), j([...new BigInt64Array([1n, 2n]).toReversed()]), j([...w.with(-1, 7)]), j([...w.with(undefined, 5)]), j([...w.with({ valueOf() { return 1 } }, { valueOf() { return 8 } })]), t(() => w.with(4, 1)), t(() => w.with(-5, 1)), t(() => new BigInt64Array(1).with(0, 1)))
console.log(j([...new Int32Array([1, 2, 3, 4, 5]).copyWithin(0, 3)]), j([...new Int32Array([1, 2, 3, 4, 5]).copyWithin(1, 0, 2)]), j([...new Int32Array([1, 2, 3, 4, 5]).copyWithin(-2, -4, -3)]), j([...new Int32Array([1, 2, 3]).copyWithin({ valueOf() { return 1 } }, undefined)]), j([...new Float64Array([1, 2]).copyWithin(0, 1, undefined)]), j([...new Int32Array([1, 2]).copyWithin(5, 0)]))
const fl = new Float32Array([1, 2, 3, 4])
const seen = []
fl.forEach((x, i, a) => seen.push(x + ':' + i + ':' + (a === fl)))
console.log(j([...fl.filter((x) => x % 2)]), j(seen), fl.every((x) => x > 0), fl.every((x) => x > 1), fl.find((x) => x > 2), fl.find((x) => x > 9), fl.findIndex((x) => x > 2), fl.findIndex((x) => x > 9), fl.findLast((x) => x < 3), fl.findLastIndex((x) => x < 3), fl.findLastIndex((x) => x > 9), fl.some((x) => x > 3), j([...fl.map((x) => x * 1.5)]), fl.reduce((a, b) => a + b), fl.reduceRight((a, b) => a + '' + b), t(() => fl.filter(5)), t(() => fl.every()), j([...new BigInt64Array([1n, 2n]).filter((x) => x > 1n)]))
