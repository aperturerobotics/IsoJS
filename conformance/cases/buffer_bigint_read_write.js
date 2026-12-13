// known-broken: Buffer 64 bit BigInt reads return 0n
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Buffer's 64 bit BigInt accessors.
const b = Buffer.alloc(16)
b.writeBigUint64BE(2n ** 63n + 5n, 0); b.writeBigUInt64LE(7n, 8)
console.log(b.toString('hex'), b.readBigUint64BE(0), b.readBigInt64BE(0), b.readBigUint64LE(8), b.readBigUInt64LE(8))
const c = Buffer.alloc(16)
c.writeBigUint64LE(1n, 0); c.writeBigUInt64BE(2n ** 64n - 1n, 8)
console.log(c.toString('hex'), c.readBigInt64LE(8))
console.log(t(() => c.writeBigUint64BE(-1n)), t(() => c.writeBigUint64LE(1)), t(() => c.readBigUint64BE(12)))
