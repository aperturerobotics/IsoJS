// known-broken: TextDecoder option getters, streaming and messages
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// TextDecoder's fatal, ignoreBOM and stream options, and TextEncoder.encodeInto.
const bytes = new Uint8Array([0xEF, 0xBB, 0xBF, 0x68, 0xC3, 0xA9])
console.log(new TextDecoder().decode(bytes), new TextDecoder('utf-8', { ignoreBOM: true }).decode(bytes).length)
const d = new TextDecoder('utf-8', { fatal: true })
console.log(d.fatal, d.ignoreBOM, d.encoding, t(() => d.decode(new Uint8Array([0xFF]))), new TextDecoder().decode(new Uint8Array([0xFF, 0x41])))
const s = new TextDecoder(); const part = s.decode(new Uint8Array([0x68, 0xC3]), { stream: true }); console.log(JSON.stringify(part), s.decode(new Uint8Array([0xA9])))
const e = new TextEncoder(); const buf = new Uint8Array(4); const res = e.encodeInto('aé😀', buf); console.log(JSON.stringify(res), String(buf))
console.log(new TextDecoder('UTF8').encoding, new TextDecoder('unicode-1-1-utf-8').encoding, t(() => new TextDecoder('utf-16le').encoding), t(() => new TextDecoder('nope')))
