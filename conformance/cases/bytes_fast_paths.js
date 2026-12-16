const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const s = (x) => (x && typeof x === 'object' && 'length' in x ? '[' + Array.from(x).join(',') + ']' : String(x))
// Uint8Array's own statics and methods.
const u = Uint8Array.from([5, 1, 300, -1, 3.7])
console.log(s(u), s(Uint8Array.from('123')), s(Uint8Array.from([1, 2], (x, i) => x * 10 + i)), s(Uint8Array.from({ length: 2, 0: 7 })), t(() => Uint8Array.from([1], 5)), s(Uint8Array.of(1, 256, -2)), s(Uint8Array.of()))
console.log(s(u.slice(1, 3)), s(u.slice(-2)), s(u.slice()), s(u.slice(4, 1)), s(new Uint8Array(4).fill(7, 1, 3)), s(new Uint8Array(3).fill(258)), s(new Uint8Array(3).fill(1, -1)))
console.log(s(Uint8Array.of(1, 2, 3).reverse()), s(Uint8Array.of(3, 10, 2).sort()), s(Uint8Array.of(3, 10, 2).sort((a, b) => b - a)), s(Uint8Array.of(3, 1, 2).toSorted()), s(Uint8Array.of(1, 2, 3).toReversed()), s(Uint8Array.of(1, 2).with(-1, 9)), s(Uint8Array.of(1, 2).with(undefined, 4)), t(() => Uint8Array.of(1).with(3, 1)))
console.log(s(Uint8Array.of(1, 2, 3, 4, 5).copyWithin(0, 3)), s(Uint8Array.of(1, 2, 3, 4, 5).copyWithin(2, 0)), s(Uint8Array.of(1, 2, 3, 4, 5).copyWithin(1, 3, 4)), s(Uint8Array.of(1, 2, 3).copyWithin(-1, 0)))
const f = Uint8Array.of(1, 2, 3, 2, 1)
console.log(f.indexOf(2), f.indexOf(2, 2), f.indexOf(2.5), f.indexOf('2'), f.indexOf(9), f.lastIndexOf(2), f.lastIndexOf(2, 2), f.lastIndexOf(1, -1), f.lastIndexOf(1, -9), f.includes(3), f.includes(3, 3), f.includes(NaN), f.indexOf(1, -2))
console.log(s([...f.keys()]), s([...f.entries()].map((e) => e.join(':'))), f.findIndex((x) => x > 1), f.findLast((x) => x < 3), f.findLastIndex((x) => x === 2), f.findLastIndex((x) => x > 9), f.some((x) => x > 2), f.some((x) => x > 9), f.every((x) => x > 0), f.every((x) => x > 1), f.find((x) => x > 9))
console.log(f.reduce((a, x) => a + x), f.reduce((a, x, i) => a + i, 10), f.reduceRight((a, x) => a + '' + x), f.reduceRight((a, x) => a + x, ''), t(() => new Uint8Array(0).reduce((a, x) => a)), new Uint8Array(0).reduce((a, x) => a, 'z'), f.join(), f.join(''), f.join({ toString() { return '|' } }))
console.log(s(f.filter((x) => x > 1)), s(f.map((x) => x * 100)), f.at(-1), f.at(9), s(f.subarray(1, 3)), String(f), f.toString())
// Element kinds: 32 and 64 bit, clamped, Float16 and DataView.
const u32 = new Uint32Array([4294967295, -1, 2 ** 32 + 5]), i32 = new Int32Array([2 ** 31, -1.5]), c = new Uint8ClampedArray([1.5, 2.5, -3, 300, NaN])
console.log(s(u32), s(i32), s(c), s(new BigInt64Array([2n ** 63n, -1n])), s(new BigUint64Array([-1n, 5n])), s(new Float32Array([1.1, 1e40])))
const h = new Float16Array([1, 65504, 65520, 1e-8, 6e-8, -0, NaN, Infinity, 1 / 3, 2 ** -14, 2 ** -24, 100000])
console.log(s(h), Object.is(h[5], -0))
const dv = new DataView(new ArrayBuffer(16))
dv.setUint32(0, 4294967295); dv.setInt32(4, -2); dv.setFloat16(8, 1.5); dv.setBigInt64(8, -3n); dv.setBigUint64(0, 2n ** 64n - 1n)
console.log(dv.getUint32(0), dv.getInt32(4), dv.getBigInt64(8), dv.getBigUint64(0), dv.getFloat16(10), dv.getUint32(4, true))
u32[0] = 1.9; u32[1] = -0.5; u32[2] = Infinity; i32[0] = NaN
console.log(s(u32), s(i32))
// base64 and hex in and out, with every padding and alphabet error.
const b64 = (x, o) => t(() => s(Uint8Array.fromBase64(x, o)))
console.log(b64('AQID'), b64('AQI='), b64('AQ=='), b64('AQ'), b64('AQ', { lastChunkHandling: 'strict' }), b64('AQ', { lastChunkHandling: 'stop-before-partial' }), b64('AQI', { lastChunkHandling: 'stop-before-partial' }), b64('A'), b64('AQ=x'), b64('-_8', { alphabet: 'base64url' }), b64('+/8', { alphabet: 'base64url' }), b64('-_8'), b64('A Q I D'), b64('AR=='), b64('AR==', { lastChunkHandling: 'strict' }), b64('AQ=', {}), b64('AQ==AQ=='))
const into = new Uint8Array(4)
console.log(JSON.stringify(into.setFromBase64('AQIDBA==')), s(into), t(() => JSON.stringify(new Uint8Array(1).setFromBase64('AQID'))), t(() => JSON.stringify(new Uint8Array(2).setFromBase64('AQ=x'))), t(() => into.setFromBase64(5)), t(() => into.setFromHex(5)), t(() => JSON.stringify(new Uint8Array(1).setFromHex('abcd'))), t(() => JSON.stringify(new Uint8Array(4).setFromHex('ab0'))), t(() => Uint8Array.fromHex('zz')))
console.log(Uint8Array.of(251, 255).toBase64(), Uint8Array.of(251, 255).toBase64({ alphabet: 'base64url' }), Uint8Array.of(1).toBase64({ omitPadding: true }), Uint8Array.of(171).toHex())
// TextEncoder and TextDecoder: streams that split a sequence, fatal and BOM.
const te = new TextEncoder(), td = new TextDecoder()
console.log(s(te.encode()), s(te.encode('é')), td.decode(), td.decode(undefined), td.decode(null === null ? new Uint8Array(0) : 0))
const bytes = te.encode('a€😀\u{10000}é'), sd = new TextDecoder()
let out = ''
for (let i = 0; i < bytes.length; i++) out += sd.decode(bytes.subarray(i, i + 1), { stream: true })
out += sd.decode()
console.log(out, out === 'a€😀\u{10000}é')
const bad = [[0xe0, 0x80], [0xed, 0xa0, 0x80], [0xf0, 0x80], [0xf4, 0x90], [0xc3], [0xe2, 0x82]]
console.log(bad.map((b) => { const d = new TextDecoder(); return [...d.decode(Uint8Array.from(b), { stream: true }) + d.decode()].map((c) => c.charCodeAt(0).toString(16)).join('.') }).join(' '))
console.log(bad.map((b) => t(() => new TextDecoder('utf-8', { fatal: true }).decode(Uint8Array.from(b)))).join(' | '))
const fs = new TextDecoder('utf-8', { fatal: true }); console.log(JSON.stringify(fs.decode(Uint8Array.of(0xe2, 0x82), { stream: true })), t(() => fs.decode()))
console.log(new TextDecoder().decode(Uint8Array.of(0xef, 0xbb, 0xbf, 0x41)), new TextDecoder('utf-8', { ignoreBOM: true }).decode(Uint8Array.of(0xef, 0xbb, 0xbf, 0x41)).length, t(() => TextDecoder.prototype.decode.call({}, new Uint8Array(1))), t(() => new TextDecoder().decode(5)))
