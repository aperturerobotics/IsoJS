// One character strings compare by text however they were made: shared
// ASCII characters from a string walk or a literal, and the same text built
// by slicing, joining, decoding or a native.
const out = []
const s = 'hello o'
let n = 0
for (const c of s) if (c === 'o') n++
out.push(n)
const made = [
  'xoy'.slice(1, 2), String.fromCharCode(111), ['o'].join(''), 'o'.repeat(1),
  JSON.parse('"o"'), ('p' + 'o').slice(1), `${'o'}`, 'O'.toLowerCase(),
  [...'zo'][1], 'oo'.charAt(1), 'oo'[0], decodeURIComponent('%6F'), Object.keys({ o: 1 })[0], (() => { for (const k in { o: 1 }) return k })(),
]
out.push(made.map(m => [m === 'o', m !== 'o', 'o' === m, m === 'p', s[4] === m].join(' ')).join(' | '))
let pairs = 0
for (const a of 'abcab') for (const b of 'cab') if (a === b) pairs++
out.push(pairs)
out.push(['\u00e9' === '\u0065\u0301', '\u00e9' === 'e\u0301'.normalize(), 'a' === 'a\0'.slice(0, 1), '' === 'a'.slice(1)].join(' '))
const sw = c => { switch (c) { case 'a': return 1; case 'b': return 2; default: return 0 } }
out.push(['a', 'b', 'c', 'xa'.slice(1), String.fromCharCode(98)].map(sw).join(''))
console.log(out.join('\n'))
