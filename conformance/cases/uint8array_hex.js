// known-broken: Uint8Array hex odd length message and partial setFromHex writes
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Uint8Array.fromHex, toHex and setFromHex.
const h = Uint8Array.fromHex('0aFF10')
console.log(String(h), h.toHex(), new Uint8Array([]).toHex())
console.log(t(() => Uint8Array.fromHex('abc')), t(() => Uint8Array.fromHex('zz')), t(() => Uint8Array.fromHex(5)))
const c = new Uint8Array(2); const s = c.setFromHex('ab01ff')
console.log(JSON.stringify(s), String(c))
const d = new Uint8Array(3)
console.log(t(() => d.setFromHex('01zz')), String(d), t(() => d.setFromHex('012')), String(d))
