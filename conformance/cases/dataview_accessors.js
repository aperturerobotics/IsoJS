// known-broken: DataView getBigInt64 and getBigUint64 return 0n
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// DataView's getters and setters across widths, byte orders and bounds.
const v = new DataView(new ArrayBuffer(16), 2, 12)
v.setUint8(0, 255); v.setUint16(1, 0xABCD); v.setUint32(3, 0xDEADBEEF, true); v.setInt8(7, -1); v.setFloat64(4, 1.5)
console.log(v.getUint8(0), v.getUint16(1), v.getUint32(3, true), v.getInt8(7), v.getUint32(0), v.getFloat64(4), v.byteOffset, v.byteLength)
v.setBigInt64(4, -2n); v.setFloat32(0, 0.1, true); v.setInt16(0, -300); v.setInt32(4, 7, true)
console.log(v.getBigInt64(4), v.getBigUint64(4), v.getFloat32(0, true), v.getInt16(0), v.getInt32(4, true), v.getUint16(0, true))
console.log(t(() => v.getUint32(10)), t(() => v.setUint8(-1, 0)), t(() => new DataView(new ArrayBuffer(2), 3)), t(() => DataView.prototype.getUint8.call({}, 0)))
console.log(typeof v.getFloat16, typeof v.setFloat16)
