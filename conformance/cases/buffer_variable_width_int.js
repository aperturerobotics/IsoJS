const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Buffer's variable width integer accessors.
const b = Buffer.alloc(12)
b.writeIntLE(-123456, 0, 3); b.writeUIntBE(0xabcdef, 3, 3); b.writeUintLE(5, 6, 6)
console.log(b.toString('hex'), b.readIntBE(0, 3), b.readIntLE(0, 3), b.readUintBE(3, 3), b.readUintLE(6, 6))
const c = Buffer.alloc(6)
c.writeUintBE(0x010203040506, 0, 6); c.writeIntBE(-1, 0, 2)
console.log(c.toString('hex'), c.readIntBE(0, 6), c.readUIntLE(0, 6))
console.log(t(() => c.writeIntLE(1, 0, 7)), t(() => c.readUintBE(0, 0)), t(() => c.writeUIntBE(256, 0, 1)))
