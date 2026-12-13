const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// U+2028 and U+2029 in string literals, JSON and regular expressions.
const s = 'a b c'
console.log(s.length, JSON.stringify(s), JSON.stringify(' '), /a.b/.test('a b'), /a.b/s.test('a b'), /^b/m.test('a b'))
console.log('a b'.split(/\s/).length, ' '.trim().length, 'a b'.length, JSON.parse('" "').length)
