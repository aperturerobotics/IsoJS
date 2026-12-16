const t = (f) => { try { const r = f(); return r === undefined ? 'undef' : String(r) } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x, (k, v) => (typeof v === 'bigint' ? v + 'n' : v))
// set from a typed array sharing the target's buffer, overlapping either way, and past the end.
const buf = new ArrayBuffer(16)
const u8 = new Uint8Array(buf)
u8.set([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16])
const head = new Uint8Array(buf, 0, 6), tail = new Uint8Array(buf, 4, 6)
console.log(t(() => u8.set(head, 3)), j([...u8]), t(() => u8.set(tail, 1)), j([...u8]), t(() => u8.set(tail, 12)), t(() => u8.set(head, -1)), t(() => u8.set(new Uint8Array(buf, 0, 0), 16)))
const big = new BigInt64Array(4)
big.set([1n, -2n, 3n, -4n])
console.log(t(() => big.set(big.subarray(0, 2), 2)), j([...big]), t(() => big.set(new BigUint64Array([5n, 2n ** 64n - 1n]), 1)), j([...big]), t(() => big.set(new BigInt64Array(3), 2)), t(() => big.set(new Uint8Array(2))), t(() => u8.set(big)))
const bu = new BigUint64Array(2)
console.log(t(() => bu.set(new BigInt64Array([-1n, 7n]))), j([...bu]), t(() => bu.set(bu, '1')), t(() => bu.set(new BigUint64Array([9n]), 1.7)), j([...bu]))
// Typed arrays of different element types: converted element by element, with the offset as a string or fraction.
const f32 = new Float32Array(4), i16 = new Int16Array([1, -2, 300, -32768])
console.log(t(() => f32.set(i16, '0')), j([...f32]), t(() => i16.set(new Float64Array([1.9, -1.9, 1e10]), 1)), j([...i16]), t(() => f32.set(new Uint8Array(5))), t(() => f32.set(new Int8Array([3]), 3.9)), j([...f32]))
// from and of with array-likes and mappers that read their index and throw.
const like = { length: 3, 0: 1, 1: '2', 2: { valueOf: () => 3 } }
console.log(j([...Float32Array.from(like, (v, i) => v * 10 + i)]), j([...Uint8Array.from(like)]), t(() => Int8Array.from(like, () => { throw new Error('map threw') })), j([...BigInt64Array.from({ length: 2, 0: 1n, 1: 2n }, (v) => v * 3n)]), t(() => BigInt64Array.from({ length: 1, 0: 1 })), j([...Uint16Array.from({ length: 2 })]), t(() => Uint8Array.from({ length: -1 })), t(() => Uint8Array.from({ length: 2 ** 32 })))
console.log(j([...Int32Array.from(new Set([1, 2]), function (v) { return v + this.k }, { k: 5 })]), j([...Uint8ClampedArray.from([300, -5, 1.5, 2.5])]), j([...Float64Array.from('123')]), t(() => Uint8Array.from(null)), t(() => Uint8Array.from(5)))
