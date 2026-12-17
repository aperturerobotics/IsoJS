// limits: array=3
// With the array limit at 3, a regexp match, matchAll result or split that
// would make a fourth element is a RangeError.
let out = '';
const t = (name, f) => { let r; try { r = String(f()); } catch (e) { r = e.constructor.name + ': ' + e.message; } out += name + ' ' + r + '\n'; };
t('match-3', () => 'aaa'.match(/a/g).length);
t('match-4', () => 'aaaa'.match(/a/g).length);
t('match-empty', () => 'ab'.match(/(?:)/g).length);
t('split-3', () => 'a,b,c'.split(/,/).length);
t('split-4', () => 'a,b,c,d'.split(/,/).length);
t('split-lim', () => 'a,b,c,d'.split(/,/, 2).length);
t('matchall-4', () => [...'aaaa'.matchAll(/a/g)].length);
t('replace-4', () => 'aaaa'.replace(/a/g, 'b'));
t('str-split-4', () => 'a,b,c,d'.split(',').length);
console.log(out);
