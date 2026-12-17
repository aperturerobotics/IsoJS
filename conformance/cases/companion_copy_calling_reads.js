// A copied built-in getter under another key, met where a built-in reads
// by calling (Iterator.from's Symbol.iterator, a set record's size and
// has), fails with the accessor error naming the key, a symbol as
// Symbol(Symbol.iterator).
const t = (n, f) => { try { console.log(n, String(f())) } catch (e) { console.log(n, 'threw', e.name, e.message) } }
const comp = Object.getOwnPropertyDescriptor(Map.prototype, 'size')
const it = {}
Object.defineProperty(it, Symbol.iterator, comp)
t('from', () => Iterator.from(it))
t('read', () => it[Symbol.iterator])
t('fromnull', () => Iterator.from(null))
const rec = { has: () => true, keys: () => [].values() }
Object.defineProperty(rec, 'size', comp)
t('union', () => new Set([1]).union(rec).size)
const rec2 = { size: 1, keys: () => [].values() }
Object.defineProperty(rec2, 'has', comp)
t('isSubset', () => new Set([1]).isSubsetOf(rec2))
