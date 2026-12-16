const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
// Pattern errors and edge escapes under no flag, u and v.
const pats = ['*', 'a{2,1}', 'a{99999999999}', 'a{1', '(?x)', '(?<1a>x)', '(?<a>x)(?<a>y)', '\\k<b>(?<a>x)', '\\k', '(?<a', 'x]', 'x}', '[b-a]', '[\\d-z]', '\\1(a)', '\\2(a)', '\\01', '\\8', '\\c1', '\\c', '\\ca', '[\\c_]', '[\\c1]', '\\x4', '\\xZZ', '\\u12', '\\u{110000}', '\\u{1F600}', '\\u{', '\\uD83D\\uDE00', '\\uD83D', '\\p{L}', '\\p{Lu', '\\p{Script=Greek}', '\\p{Foo}', '\\P{RGI_Emoji}', '\\p{RGI_Emoji}', '[^\\p{RGI_Emoji}]', '[\\q{abc|d}]', '[\\q{a', '[a&&b]', '[a--b]', '[a&&&b]', '[[a]&&[b]]', '[a-z&&b]', '[(]', '[a-]', '[-a]', '[\\w-a]', '[a-\\w]', '\\-', '\\/', '\\a', '\\_', '(?i:a)', '(?-i:a)', '(?i-i:a)', '(?ii:a)', '(?z:a)', '(?=a)*', '(?<=a)+', 'a**', '(', ')', '[', '[]]', '\\b+', '^*', '(?<𝒜>x)', '(?<\\u0061>x)', '(?<\\u{61}b>x)', '(?<a\\u0>x)', '[\\B]', '[\\b]', '\\0', '\\00', '[\\-]', '[a-b-c]', '[\\q{}]', '[^\\q{ab}]', '[a!!b]', '[a##]', '[\\]', '{', 'a{,2}', '\\k<a>']
const mode = (f) => pats.map((p) => { try { new RegExp(p, f); return 'ok' } catch (e) { return e.message.replace(/^Invalid regular expression: /, '') } })
const rows = [mode(''), mode('u'), mode('v')]
pats.forEach((p, i) => console.log(p, '|', rows[0][i], '|', rows[1][i], '|', rows[2][i]))
console.log(t(() => new RegExp('a', 'gg')), t(() => new RegExp('a', 'uv')), t(() => new RegExp('a', 'x')))
// Escapes that match: control, hex, unicode and identity.
console.log(/\cJ/.test('\n'), /[\cJ]/.test('\n'), /\x41/.test('A'), /\u{1F600}/u.test('😀'), /^😀$/u.test('😀'), /\//.test('/'), /\a/.test('a'), /[\b]/.test('\b'), /\0/.test('\0'), /[\c_]/.test('\x1f'), /\c1/.test('\\c1'), /\p{Lu}/u.test('A'), /[\q{abc|d}]/v.exec('xabc')[0], /[\p{L}--[a-z]]/v.test('a'), /[[a-z]&&[aeiou]]/v.test('e'))
// Constructor from a RegExp: flags kept, replaced or cleared, and source escaping.
const re = /a\/b/gi
console.log(new RegExp(re).flags, new RegExp(re, 'm').flags, new RegExp(re, '').flags, RegExp(re) === re, RegExp(re, 'g') === re, new RegExp(re).source, new RegExp('a\nb c /').source, new RegExp().source, new RegExp(undefined, 'g').source, String(new RegExp('/', 'g')), new RegExp('[/]').source, new RegExp('  \r').source)
// Replacement templates with captures, names and out-of-range digits.
const d = /(\d)(\d)?(?<x>z)?/
console.log('a12b'.replace(d, "[$1|$2|$3|$4|$01|$10|$11|$00|$<x>|$<y>|$&|$`|$'|$$|$]"), 'a1b'.replace(/(\d)/, '$12'), 'abc'.replace(/(b)/, '$<x>'), 'a1b'.replace(/(?<n>\d)/, '<$<n>><$<n'), 'aaa'.replace(/a/g, '$`'), 'ab'.replace(/(a)|(b)/g, '[$1$2]'), 'abc'.replace(/b/, "$'$`$"), 'a1'.replace(/(\d)/, '$0$9$99'))
console.log('x1y2'.replace(/(?<d>\d)/g, (...a) => j(a[a.length - 1])), 'x1y'.replace(/(\d)(z)?/, (m, p1, p2, off, s) => [m, p1, p2, off, s].join(',')), 'xy'.replace(/(?<a>x)(?<b>q)?/, (...a) => j(a.at(-1))), 'ab'.replace(/z/, () => 'never'), 'ab'.replace(/a/, () => ({ toString() { return 'T' } })))
// Empty matches under the unicode flag step by code points.
console.log(j('😀a'.match(/(?:)/gu)), j('😀a'.match(/(?:)/g).length), j([...'😀a'.matchAll(/(?:)/gu)].map((m) => m.index)), j('😀a'.split(/(?:)/u)), j('😀a'.split(/(?:)/)), j('a😀'.replace(/(?:)/gu, '-')), j('a😀'.replace(/(?:)/g, '-').length))
// split with captures, limits, a leading match and no match.
console.log(j('a1b2c'.split(/(\d)/)), j('a1b2c'.split(/(\d)/, 2)), j('a1b'.split(/\d/, 0)), j('1ab'.split(/\d/)), j('abc'.split(/x/)), j(''.split(/x/)), j(''.split(/(?:)/)), j('ab'.split(/(?:)/, 1)), j('a,b'.split(/,/, { valueOf() { return 1 } })), j('a1b'.split(/(\d)(x)?/)), j('a1b'.split(/\d/, -1)))
// exec and lastIndex with global and sticky.
const g = /a/g; g.lastIndex = 5; const st = /a/y; st.lastIndex = 1
console.log(g.exec('aa'), g.lastIndex, st.exec('ba')?.index, st.lastIndex, st.exec('ba'), st.lastIndex, /(a)|(b)/.exec('b').length, j(/(a)|(b)/.exec('b')), j(/(?<n>a)|b/.exec('b').groups))
// The pattern converts without its own methods; flags must be a string.
console.log(new RegExp({ toString() { return 'a' } }).source, new RegExp(['a', 'b']).source, t(() => new RegExp('a', { toString() { return 'g' } })), t(() => new RegExp(5, null)), new RegExp(5).source)
const plain = /p/
plain.constructor = Object
console.log(RegExp(plain) === plain, RegExp(plain).source, t(() => { class R extends RegExp {} return 'ok' }))
