const t = (f) => { try { const r = f(); return r === undefined ? 'undef' : JSON.stringify(r) } catch (e) { return e.name + ': ' + e.message } }
// setFromBase64 into targets of every size, with each alphabet and last chunk handling, on valid and broken text.
const texts = ['', '  ', 'QUJD', 'QU JD\n', 'QUI', 'QUI=', 'QUI= ', 'QQ', 'QQ=', 'QQ==', 'QQ= =', 'QQ==x', 'Q', 'Q===', '=', 'QUJDRA', 'QUJDREVG', 'QUJé', 'QUJ\ud800', 'ab+/', 'ab-_', 'QR==', 'QUM=', 'QUJDRE==', 'QUJD\tREVG\fR0g=', 'Zm9v YmFy', 'QUJDREVGRw']
const opts = [undefined, { alphabet: 'base64url' }, { lastChunkHandling: 'strict' }, { lastChunkHandling: 'stop-before-partial' }, { alphabet: 'base64url', lastChunkHandling: 'strict' }]
for (const size of [0, 1, 2, 3, 4, 8]) {
  const rows = []
  for (const s of texts) for (const o of opts) {
    const u = new Uint8Array(size)
    rows.push(t(() => { const r = u.setFromBase64(s, o); return [r.read, r.written, [...u].join('.')] }))
  }
  console.log(size, rows.join(' '))
}
console.log(texts.map((s) => opts.map((o) => t(() => [...Uint8Array.fromBase64(s, o)].join('.'))).join(' ')).join(' | '))
// setFromHex into short targets and on odd or invalid text.
for (const s of ['', 'ab', 'abcd', 'ABCDEF', 'abc', 'zz', 'a b', 'abcdef0123']) console.log(s, [0, 1, 2, 4].map((n) => t(() => { const u = new Uint8Array(n); const r = u.setFromHex(s); return [r.read, r.written, [...u].join('.')] })).join(' '), t(() => [...Uint8Array.fromHex(s)].join('.')))
