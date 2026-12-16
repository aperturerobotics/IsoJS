const t = (f) => { try { return f() } catch (e) { return e.name + ": " + e.message } }
const o = (n) => ({ valueOf() { console.log("valueOf", n); return n } })
for (const K of [Uint8Array, Int8Array, Float32Array, BigInt64Array]) {
  const big = K === BigInt64Array
  const a = big ? new K([1n, 2n, 3n, 4n, 5n]) : new K([1, 2, 3, 4, 5])
  console.log(K.name, t(() => a.copyWithin(o(1), undefined, o(2)).join()))
  console.log(K.name, t(() => a.copyWithin(0, o(3), undefined).join()))
  console.log(K.name, t(() => a.copyWithin(o(0), null, -1).join()))
  console.log(K.name, t(() => a.copyWithin({ toString() { return "2" } }, "-2").join()))
}
