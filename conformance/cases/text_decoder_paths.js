const t = (f) => { try { const r = f(); return typeof r === 'string' ? JSON.stringify(r) : String(r) } catch (e) { return e.name + ': ' + e.message } }
// Streamed decoding split at every byte of multi-byte, invalid and truncated sequences, fatal and not.
const seqs = [[0xe2, 0x82, 0xac], [0xf0, 0x9f, 0x98, 0x80], [0xc3, 0xa9], [0xe0, 0x80, 0x80], [0xed, 0xa0, 0x80], [0xf4, 0x90, 0x80, 0x80], [0xf0, 0x80], [0xc0, 0xaf], [0xff], [0x80], [0xe2, 0x28, 0xa1], [0xef, 0xbb, 0xbf, 0x41], [0x41, 0xf0, 0x9f], [0xf5, 0x41]]
for (const fatal of [false, true]) for (const ignoreBOM of [false, true]) {
  const out = []
  for (const s of seqs) for (let cut = 0; cut <= s.length; cut++) {
    const d = new TextDecoder('utf-8', { fatal, ignoreBOM })
    out.push(t(() => d.decode(new Uint8Array(s.slice(0, cut)), { stream: true }) + '|' + d.decode(new Uint8Array(s.slice(cut)))))
  }
  console.log(fatal, ignoreBOM, out.join(' '))
}
// Inputs of every kind, options of every kind, and the decoder's own properties.
const d = new TextDecoder()
const buf = new Uint8Array([104, 105, 0xe2, 0x82, 0xac]).buffer
console.log(t(() => d.decode()), t(() => d.decode(undefined)), t(() => d.decode(buf)), t(() => d.decode(new DataView(buf, 1))), t(() => d.decode(new Uint16Array(buf, 0, 2))), t(() => d.decode(null)), t(() => d.decode('x')), t(() => d.decode(5)), t(() => d.decode([1])), t(() => d.decode({})))
console.log(t(() => d.decode(new Uint8Array([0xe2]), null)), t(() => d.decode(new Uint8Array([0x82, 0xac]), { get stream() { return 0 } })), t(() => d.decode(new Uint8Array([65]), 5)), t(() => d.decode(new Uint8Array([65]), 'x')))
console.log(d.encoding, d.fatal, d.ignoreBOM, t(() => TextDecoder.prototype.decode.call({}, new Uint8Array(1))), t(() => new TextDecoder('latin1')), t(() => new TextDecoder('UTF8').encoding), t(() => new TextDecoder(undefined, null).fatal), t(() => new TextDecoder('utf-8', 5)), t(() => new TextDecoder('utf-8', { fatal: 1, ignoreBOM: '' }).fatal))
const sd = new TextDecoder('utf-8', { fatal: true })
console.log(t(() => sd.decode(new Uint8Array([0xf0, 0x9f]), { stream: true })), t(() => sd.decode()), t(() => sd.decode(new Uint8Array([0xf0]), { stream: true }) + sd.decode(new Uint8Array([0x41]))), t(() => sd.decode(new Uint8Array([0x41]))))
console.log(t(() => new TextDecoder('utf-8', { get fatal() { return true } })), t(() => new TextDecoder('utf-8', { fatal: true, get ignoreBOM() { return true } })))
