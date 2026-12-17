// limits: array=3
// toArray stops at the array limit, closing the iterator it read.
let s = '';
function t(name, f) { try { s += name + ':' + f() + ' '; } catch (e) { s += name + '!' + e.constructor.name + ':' + e.message + ' '; } }
t('values', () => [1, 2, 3, 4].values().toArray());
t('fits', () => [1, 2, 3].values().map(x => x).toArray().length);
t('custom', () => Iterator.from({ i: 0, next() { return { value: this.i++, done: false }; }, return() { s += 'closed '; return {}; } }).toArray());
function* g() { try { for (let i = 0; ; i++) yield i; } finally { s += 'fin '; } }
t('gen', () => g().toArray());
s
