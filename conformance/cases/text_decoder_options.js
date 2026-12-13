const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// TextDecoder's fatal, ignoreBOM and stream options, and TextEncoder.encodeInto.
const bytes = new Uint8Array([0xEF, 0xBB, 0xBF, 0x68, 0xC3, 0xA9])
console.log(new TextDecoder().decode(bytes), new TextDecoder('utf-8', { ignoreBOM: true }).decode(bytes).length)
const d = new TextDecoder('utf-8', { fatal: true })
console.log(d.fatal, d.ignoreBOM, d.encoding, t(() => d.decode(new Uint8Array([0xFF]))), new TextDecoder().decode(new Uint8Array([0xFF, 0x41])))
const s = new TextDecoder(); const part = s.decode(new Uint8Array([0x68, 0xC3]), { stream: true }); console.log(JSON.stringify(part), s.decode(new Uint8Array([0xA9])))
const e = new TextEncoder(); const buf = new Uint8Array(4); const res = e.encodeInto('aé😀', buf); console.log(JSON.stringify(res), String(buf))
console.log(new TextDecoder('UTF8').encoding, new TextDecoder('unicode-1-1-utf-8').encoding, t(() => new TextDecoder('utf-16le').encoding), t(() => new TextDecoder('nope')))
const td = new TextDecoder('utf-8', { fatal: true }); const desc = Object.getOwnPropertyDescriptor(TextDecoder.prototype, 'fatal')
console.log(Object.getOwnPropertyNames(TextDecoder.prototype).join(), desc.get.name, desc.enumerable, t(() => TextDecoder.prototype.encoding), t(() => { td.fatal = false }), t(() => td.decode('x')), t(() => td.decode(new Uint8Array(1), 5)))
console.log(JSON.stringify(td.decode(new Uint8Array([0x68, 0xE2, 0x82]), { stream: true }) + td.decode(new Uint8Array([0xAC]))), t(() => { td.decode(new Uint8Array([0xE2]), { stream: true }); return td.decode() }))
const ld = new TextDecoder(); console.log(JSON.stringify([ld.decode(new Uint8Array([0xEF, 0xBB]), { stream: true }), ld.decode(new Uint8Array([0xBF, 0x41]), { stream: true }), ld.decode(new Uint8Array([0xEF, 0xBB, 0xBF, 0x42])), ld.decode(new Uint8Array([0x41, 0xC3, 0x28, 0xE2, 0x82]))]))
console.log([new TextDecoder(), new TextEncoder(), crypto, Math, JSON, Object.create(Math)].map((x) => Object.prototype.toString.call(x)).join())
