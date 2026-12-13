// known-broken: localeCompare ignores locales and collator options
const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// String.prototype.localeCompare with collator options and locales.
const c = (a, b, l, o) => t(() => a.localeCompare(b, l, o))
console.log(['base', 'accent', 'case', 'variant'].map((s) => [c('a', 'á', 'en', { sensitivity: s }), c('a', 'A', 'en', { sensitivity: s })].join(',')).join(' '))
console.log(c('a', 'A', 'en', { caseFirst: 'upper' }), c('a', 'A', 'en', { caseFirst: 'lower' }), c('2', '10', 'en', { numeric: true }), c('2', '10', 'en'), c('a-b', 'ab', 'en', { ignorePunctuation: true }))
console.log(['b', 'a', 'B', 'á', '10', '2'].sort((x, y) => x.localeCompare(y, 'en', { numeric: true })).join(''), c('e', 'é', 'en', { usage: 'search', sensitivity: 'base' }))
console.log(c('ä', 'z', 'de'), c('ä', 'z', 'sv'), c('ch', 'h', 'es-u-co-trad'), c('ä', 'ae', 'de-u-co-phonebk'), c('a', 'b', 'xx-invalid-!!'), c('a', 'b', 'en', { sensitivity: 'x' }))
console.log(c('Å', 'Å'), c('', 'a'), c('a', ''), c('résumé', 'resume', 'fr'), c('Ω', 'ω', 'el', { sensitivity: 'base' }))
