const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Buffer copy, compare and search with source and target ranges.
const b = Buffer.from([1, 2, 3, 4, 5]); const tb = Buffer.alloc(5)
console.log(b.copy(tb, 1, 2, 4), tb.toString('hex'), b.compare(tb), b.compare(Buffer.from([2]), 0, 1, 1, 2))
console.log(b.equals(Buffer.from([1, 2, 3, 4, 5])), b.indexOf(3), b.lastIndexOf(5), b.includes(9), Buffer.compare(b, Buffer.from([1])))
console.log(Buffer.concat([b, tb], 7).length, JSON.stringify(b.toJSON()), Buffer.isBuffer(b), Buffer.isEncoding('UTF-8'), Buffer.isEncoding('nope'))
console.log(Buffer.allocUnsafeSlow(3).length, Buffer.allocUnsafe(2).length, t(() => b.copy(tb, -1)))
