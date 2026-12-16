const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
// Searches with a string needle, with and without a position, on ASCII and
// non-ASCII subjects.
const s = 'abcabc', u = 'éaéb😀aé'
console.log(s.indexOf('b'), s.indexOf('b', 2), s.indexOf('', 9), u.indexOf('é'), u.indexOf('é', 1), u.indexOf('', 3), u.indexOf('zz', 1), u.indexOf('é', 99))
console.log(s.lastIndexOf('b', 3), s.lastIndexOf('b', NaN), s.lastIndexOf('b', -4), s.lastIndexOf('', 2), u.lastIndexOf('é', 3), u.lastIndexOf('é', NaN), u.lastIndexOf('', 99), u.lastIndexOf('éaéb😀aéx'), u.lastIndexOf('a', { valueOf() { return 2 } }))
console.log(s.includes('c', 3), s.includes('a', 4), u.includes('é', 3), u.includes('😀', 5), s.startsWith('ab'), s.startsWith('bc', 1), u.startsWith('éa'), u.startsWith('a', 1), u.startsWith('😀', 4), u.startsWith('é', 99))
console.log(s.endsWith('bc'), s.endsWith('ab', 2), u.endsWith('aé'), u.endsWith('b', 4), u.endsWith('é', undefined), u.endsWith('éa', 2), u.endsWith('x', -1))
// Single characters, case mapping and slices.
console.log('x'.toUpperCase(), 'Y'.toLowerCase(), 'é'.toUpperCase(), 'xY'.toUpperCase(), 'Xy'.toLowerCase(), 'abc'.charAt(-1) === '', 'abc'.charCodeAt(9), 'abc'.codePointAt(9), 'abc'.at(-9))
console.log(u.slice(1, 4), u.slice(4, 6).length, u.slice(5, 2), u.substring(2, 5), 'abcdef'.substring(1, 3), 'aé'.slice(0, 1), u.slice(-3))
// Split: no separator, a limit of zero, a limit that converts to undefined,
// a separator not found, a first piece only, multi-character separators,
// and lone surrogates.
console.log(j('a,b'.split()), j('a,b'.split(undefined, 0)), j('a,b'.split(',', 0)), j('a,b,c'.split(',', { valueOf() { return undefined } })), j('abc'.split('x')), j('a,b,c'.split(',', 1)), j('a::b::c'.split('::')), j('a::b::c::'.split('::', 2)), j('a::b'.split('::', 9)))
console.log(j('ab'.split('')), j('ab😀'.split('', 2).length), j('a\uD800b\uD800c'.split('\uD800')), j('a\uD800b\uD800c'.split('\uD800', 2)), j('x\uDC00'.split('x')), j('a😀b'.split('\uDE00')))
// Replace with templates: every $ form, an empty pattern, replaceAll, and
// non-ASCII subjects that replace by code units.
console.log('abc'.replace('b', '[$$|$&|$`|$\'|$1|$]'), 'abc'.replace('', '<$&$`>'), 'abc'.replaceAll('', '-'), 'abc'.replaceAll('', '$`.'), 'abcb'.replaceAll('b', '($\')'), 'abcb'.replaceAll('b', 'X'), 'abc'.replace('', '-'), 'abc'.replace('z', 'X'))
console.log('éaéb'.replace('é', '[$&$`$\'$$]'), 'éaéb'.replaceAll('é', '<$`>'), 'éa'.replaceAll('', '.'), 'éa'.replace('', '$\'!'), 'a😀'.replaceAll('\uDE00', 'X'), 'éaé'.replace('x', 'y'), 'aé'.replaceAll('é', 'E$'), '😀😀'.replace('😀', (m, p) => m + p))
console.log('abc'.replace('z', () => 'X'), 'abab'.replaceAll('b', (m, p, all) => p + all.length), 'ab'.replace('b', () => ({ toString() { return 'O' } })), 'éé'.replaceAll('é', (m, p) => p), 'ab'.replaceAll('', (m, p) => p))
// Conversions of this, normalize forms and wellformed strings.
console.log(String.prototype.toString.call('s'), t(() => String.prototype.toString.call(1)), 'é'.normalize(), 'abc'.normalize('NFD'), 'ok'.toWellFormed(), [...String.prototype[Symbol.iterator].call(12)].join('+'), t(() => new String('a')), String(), String.raw({ raw: 'xyz' }, 1, 2), String.raw({ raw: [] }))
console.log(['b', 'a', 'é', 'e', 'z'].sort((a, b) => a.localeCompare(b)).join(''), 'a'.localeCompare('B', 'en', { caseFirst: 'upper' }), 'a'.localeCompare('A', 'en', { sensitivity: 'base' }), 'a2'.localeCompare('a10', 'en', { numeric: true }), t(() => 'a'.localeCompare('b', 'en', { collation: '!' })), 'a'.localeCompare('b', undefined, { numeric: {} }))
// Number conversions and methods.
console.log(Number(), Number(10n), (1e21).toFixed(2), (255).toString(), (255).toString(undefined), (1e21).toPrecision(3), Number.prototype.valueOf.call(4), t(() => Number.prototype.valueOf.call('4')), (12.5).toString(10))
// Math with missing, object and edge arguments.
const o = { valueOf() { return 3 } }
console.log(Math.atan2(o, 1).toFixed(6), Math.pow(o, 2), Math.imul(o, 5), Math.imul(3), Math.imul(), Math.max(o, NaN, 1), Math.min(), Math.min(1, o), Math.min(NaN, 1), Math.min(0, -0) === -0 && 1 / Math.min(0, -0), Math.max(-0, 0), Math.fround(o), Math.round(o), Math.round(2 ** 53), Math.sqrt(o))
console.log(Math.hypot(), Math.hypot(-3), Math.hypot(3, 4), Math.hypot(1, 2, 2), Math.hypot(0, 0, 0), Math.hypot(1, 2, 3, 4), Math.hypot(0, 0, 0, 0), Math.hypot(NaN, Infinity), Math.hypot(o, 4), Math.hypot(1e200, 1e200, 1e200, 1e200))
const r = [Math.random(), Math.random()]
console.log(r.every((x) => typeof x === 'number' && x >= 0 && x < 1), r[0] !== r[1])
// Defaults and edge arms: pad fillers, non-finite precision, NaN in min and
// max, hypot with NaN, and the collator's caseFirst false.
console.log(j('a'.padStart(3, undefined)), j('a'.padEnd(3)), (NaN).toPrecision(2), (-Infinity).toPrecision(), Math.round(Infinity), Math.round(NaN), Math.min(5, 2), Math.max(1, NaN), Math.min(1, NaN, o), Math.max(o, 1, NaN), Math.hypot(NaN, 1), Math.imul(3, 4))
console.log('abc'.replace('b', 'X'), 'abc'.replace('', () => '-'), 'a'.localeCompare('A', 'en', { caseFirst: 'false' }), [...String.prototype[Symbol.iterator].call({ toString() { return 'ab' } })].join('+'))
