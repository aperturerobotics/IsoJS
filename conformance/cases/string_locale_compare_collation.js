const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
// String.prototype.localeCompare through ICU4X collation: the root order, tag keywords, tailorings and options.
const c = (a, b, l, o) => t(() => a.localeCompare(b, l, o))
const sort = (xs, l, o) => [...xs].sort((x, y) => x.localeCompare(y, l, o)).join(' ')
// The root order without locales or options, including lone surrogates.
console.log(sort(['b', 'A', 'a', 'B', 'á', 'Á', 'ä', '_a', '-b', ' c', '1', '10', '2', 'ß', 'ss', 'æ', 'ae']))
console.log(c('\uD800', 'a'), c('a', '\uD800'), c('\uD800', '\uDC00'), c('\uDBFF', '�'), c('x\uD800', 'x\uD801'), c('😀', '\uD800'))
console.log(c('K', 'K'), c('é', 'é'), c('가', '가'), c('가', '각'), c('क्ष', 'क'))
// Keywords in the tag, and options overriding them.
console.log(c('2', '10', 'en-u-kn'), c('2', '10', 'en-u-kn-false'), c('2', '10', 'en-u-kn', { numeric: false }), c('a', 'A', 'en-u-kf-upper'), c('a', 'A', 'en-u-kf-upper', { caseFirst: 'lower' }))
console.log(sort(['a2b', 'a10b', 'a02b', 'a1b', 'a 1b'], 'en', { numeric: true }), sort(['x1.5', 'x1.10', 'x1.9'], 'en', { numeric: true }))
// Tailored locales and collation types.
console.log(sort(['ö', 'o', 'z', 'oe'], 'de'), '|', sort(['ö', 'o', 'z', 'oe'], 'sv'), '|', sort(['ö', 'o', 'z', 'oe'], 'de-u-co-phonebk'), '|', sort(['ö', 'o', 'z', 'oe'], 'de', { collation: 'phonebk' }))
console.log(sort(['ch', 'cz', 'h', 'c', 'd'], 'cs'), '|', sort(['ll', 'lz', 'l', 'm'], 'es-u-co-trad'), '|', sort(['ñ', 'n', 'o'], 'es'), '|', sort(['å', 'a', 'z', 'ä'], 'fi'))
console.log(sort(['中', '国', '人', '大'], 'zh'), '|', sort(['中', '国', '人', '大'], 'zh-u-co-stroke'), '|', sort(['あ', 'ア', 'か', 'カ'], 'ja'), '|', sort(['ㄱ', '가', '나', 'ㄴ'], 'ko'))
console.log(sort(['ç', 'c', 'd'], 'tr'), '|', sort(['ı', 'i', 'I', 'İ'], 'tr'), '|', sort(['côte', 'coté', 'cote', 'côté'], 'fr-CA'), '|', sort(['côte', 'coté', 'cote', 'côté'], 'fr'))
console.log(sort(['ä', 'a', 'z'], 'xx'), '|', sort(['ä', 'a', 'z'], 'und'), '|', sort(['ä', 'a', 'z'], ['zz', 'sv']), '|', sort(['ä', 'a', 'z'], 'sv-u-co-search'))
// Search usage, sensitivity and punctuation.
console.log(c('ä', 'a', 'sv', { usage: 'search', sensitivity: 'base' }), c('ä', 'a', 'de', { usage: 'search', sensitivity: 'base' }), c('a', 'A', 'en', { usage: 'search' }))
console.log(['base', 'accent', 'case', 'variant'].map((s) => [c('á', 'A', 'en', { sensitivity: s }), c('a b', 'ab', 'en', { sensitivity: s, ignorePunctuation: true })].join(',')).join(' '))
console.log(c('a-b', 'a b', 'en', { ignorePunctuation: true }), c('a-b', 'a_b', 'en', { ignorePunctuation: true }), c('$1', '1', 'en', { ignorePunctuation: true }), c('a.', 'a', 'th'))
console.log(sort(['resume', 'résumé', 'Resume', 'Résumé', 'RESUME'], 'en'), '|', sort(['resume', 'résumé', 'Resume', 'Résumé', 'RESUME'], 'en', { caseFirst: 'upper' }))
