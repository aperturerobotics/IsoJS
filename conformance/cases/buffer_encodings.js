const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// Buffer text encodings, including the ucs2, binary and latin1 aliases.
const b = Buffer.from('héllo')
console.log(b.toString('ucs2'), b.toString('binary'), b.toString('latin1'), b.toString('base64'), b.toString('base64url'))
console.log(Buffer.from('aGk', 'base64').toString(), Buffer.from('68c3a9', 'hex').toString(), Buffer.from('hi', 'ucs2').toString('hex'))
console.log(Buffer.byteLength('é', 'utf16le'), Buffer.byteLength('é'), Buffer.byteLength('aGk=', 'base64'), Buffer.from('é', 'latin1').toString('hex'))
console.log(t(() => Buffer.from('x', 'nope')))
