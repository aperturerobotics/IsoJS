// known-broken: Uint8Array.fromBase64 lastChunkHandling message
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Uint8Array.fromBase64, toBase64 and setFromBase64 with their options.
const u = Uint8Array.fromBase64('aGVsbG8=')
console.log(String(u), u.toBase64(), u.toBase64({ alphabet: 'base64url', omitPadding: true }), u.toBase64({ omitPadding: false }))
console.log(Uint8Array.fromBase64('aGVsbG8', { lastChunkHandling: 'loose' }).length, Uint8Array.fromBase64('aGVsbG8', { lastChunkHandling: 'stop-before-partial' }).length)
console.log(t(() => Uint8Array.fromBase64('aGVsbG8', { lastChunkHandling: 'strict' })), t(() => Uint8Array.fromBase64('a-_b', { alphabet: 'base64' })), Uint8Array.fromBase64('a-_b', { alphabet: 'base64url' }).length)
const a = new Uint8Array(4); const r = a.setFromBase64('AQIDBAUG')
console.log(JSON.stringify(r), String(a), t(() => a.setFromBase64('!!')), t(() => Uint8Array.fromBase64(1)), t(() => u.toBase64({ alphabet: 'x' })))
console.log(Uint8Array.fromBase64(' aG Vs\nbG8= ').length, t(() => Uint8Array.fromBase64('aGVsbG8=', { lastChunkHandling: 'x' })))
