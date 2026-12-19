// String methods that read their receiver by position, on ASCII receivers
// read as text and on other receivers read through the string table.

// A receiver built by appending, a rope until something flattens it.
let r = ''
for (let i = 0; i < 40; i++) r += 'ab' + (i % 10)
console.log(r.slice(3, 9), r.slice(-4), r.slice(0) === r, r.length)
console.log(r.indexOf('b9'), r.lastIndexOf('a0'), r.startsWith('b1', 4), r.endsWith('9'))
console.log(r.substring(10, 4), r.substr(-5, 3), r.at(-1), r.charAt(7), r.includes('a3b'))

// Keep appending after reads, so a flattened receiver grows again.
let g = 'x'
const seen = []
for (let i = 0; i < 30; i++) {
  g += String.fromCharCode(97 + (i % 26))
  if (i % 7 === 0) seen.push(g.slice(-3) + ':' + g.indexOf('c') + ':' + g.at(-2))
}
console.log(seen.join(' '), g.length)

// An ASCII receiver searched for text that is not ASCII, repeatedly.
const plain = 'hello world'
let hits = 0
for (let i = 0; i < 1000; i++) {
  if (plain.startsWith('é')) hits++
  if (plain.indexOf('ü') >= 0) hits++
  if (plain.endsWith('dé')) hits++
  if (plain.includes('o w')) hits++
}
console.log(hits, plain.lastIndexOf('ö'), plain.indexOf('😀'))

// Bounds that are negative, fractional, out of range or not numbers.
const w = 'abcdefgh'
console.log(w.slice(-3, -1), w.slice(2.7, 5.2), w.slice(5, 2), w.slice(-100, 100), w.slice(NaN, 3))
console.log(w.slice('2', '4'), w.slice(true), w.slice(null, 2), w.slice(Infinity), w.slice(-Infinity, 2))
console.log(w.substring(6, -1), w.substring(NaN), w.substr(2.9, 2.9), w.indexOf('c', -5), w.indexOf('c', 1e10))
console.log(w.startsWith('cd', 2.5), w.endsWith('ef', 6.9), w.lastIndexOf('h', -1), w.at(8), w.at(-9), w.charAt(-0))

// Receivers that are not ASCII keep reading by UTF-16 unit.
const u = 'aé😀b'
console.log(u.slice(1, 3), u.slice(2, 4).length, u.indexOf('b'), u.at(2) === '\ud83d', u.lastIndexOf('é'))
console.log(u.startsWith('😀', 2), u.endsWith('b'), u.substring(3), u.substr(-2), JSON.stringify(u.slice(3, 4)))

// A whole slice is the receiver itself.
const z = 'zz'
console.log(z.slice() === z, z.substring(0, 9) === z, ''.slice(0, 1) === '', 'abc'.at(1))
