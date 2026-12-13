const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Buffer's fixed width integer and float accessors in both byte orders.
const b = Buffer.alloc(16)
b.writeUInt16BE(0x1234, 0); b.writeUint16LE(0x1234, 2); b.writeInt32LE(-2, 4); b.writeDoubleBE(1.5, 8)
console.log(b.toString('hex'), b.readUint16BE(0), b.readUInt16BE(0), b.readUint16LE(2), b.readInt32LE(4), b.readDoubleBE(8))
const c = Buffer.alloc(8)
c.writeFloatLE(0.1, 0); c.writeInt16BE(-1, 4); c.writeUint8(255, 6); c.writeInt16LE(258, 6)
console.log(c.toString('hex'), c.readFloatLE(0), c.readInt16BE(4), c.readInt16LE(6), c.readUint32BE(0), c.readUInt32BE(4), c.readUint32LE(0))
const d = Buffer.alloc(8)
d.writeUint32BE(1, 0); d.writeUint32LE(1, 4); d.writeUInt32LE(2, 0); d.writeUint16BE(3, 2); d.writeUInt16LE(4, 4); d.writeInt32BE(-1, 4)
console.log(d.toString('hex'), d.readInt8(4), d.readUint8(0), d.readUInt8(0))
console.log(t(() => Buffer.alloc(2).writeUint16BE(70000)), t(() => Buffer.alloc(2).readUint32LE(0)), t(() => Buffer.alloc(2).readInt8(5)))
