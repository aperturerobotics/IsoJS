const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// String case mapping, trimming, charAt and code point construction.
console.log('abc'.charAt(1), JSON.stringify('abc'.charAt(5)), 'ABC'.toLowerCase(), 'abc'.toUpperCase(), 'İ'.toLocaleLowerCase().length, 'ß'.toLocaleUpperCase())
console.log(JSON.stringify(['  a  '.trim(), '  a  '.trimStart(), '  a  '.trimEnd(), '  a  '.trimLeft(), '  a  '.trimRight(), ' ﻿a '.trim()]))
console.log(String.fromCodePoint(0x1F600, 97), t(() => String.fromCodePoint(0x110000)), t(() => String.fromCodePoint(1.5)), String.fromCharCode(0x10041))
console.log('a\uD800'.isWellFormed(), 'ab'.isWellFormed(), 'a\uD800b'.toWellFormed().charCodeAt(1).toString(16))
console.log(['é', 'ﬁ', '①', 'Å'].map((s) => [s.normalize('NFD').length, s.normalize('NFKC'), s.normalize('NFKD').length].join('/')).join(' '), t(() => 'a'.normalize('x')))
