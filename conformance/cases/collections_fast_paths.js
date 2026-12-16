const t = (f) => { try { return f() } catch (e) { return e.name + ': ' + e.message } }
const j = (x) => JSON.stringify(x)
const log = []
// Map and Set methods called through call, apply and stored references, with keys never seen.
const m = new Map([[1, 'a'], ['k', 'b'], [NaN, 'n']])
const { get, has } = Map.prototype
const del = Map.prototype.delete
console.log(get.call(m, 1), get.call(m, 'nope-never-interned-key'), get.call(m, {}), get.call(m, NaN), get.apply(m, [-0]), has.call(m, 'zz-unseen'), has.call(m, 'k'), del.call(m, 'yy-unseen'), del.call(m, 'k'), m.size)
const s = new Set([1, 'x'])
const sh = Set.prototype.has, sd = Set.prototype.delete
console.log(sh.call(s, 'x'), sh.call(s, 'ww-unseen'), sd.call(s, 'vv-unseen'), sd.call(s, 1), s.size, t(() => get.call(s, 1)), t(() => sh.call(m, 1)), t(() => Set.prototype.clear.call(m)))
Set.prototype.clear.call(s)
console.log(s.size, [m.clear(), m.size].join())
// forEach visits entries added during the walk and skips deleted ones, with thisArg and a throwing callback.
const fm = new Map([[1, 1], [2, 2], [3, 3]])
Map.prototype.forEach.call(fm, function (v, k, map) { log.push(k + ':' + v + ':' + (this === fm) + (map === fm)); if (k === 1) { fm.delete(2); fm.set(4, 4) } }, fm)
const fs = new Set(['a', 'b'])
fs.forEach((v, k, set) => { log.push(v + k + (set === fs)); if (v === 'a') fs.add('c') })
console.log(j(log.splice(0)), t(() => fm.forEach(5)), t(() => fm.forEach((v) => { throw new Error('fe' + v) })), t(() => Map.prototype.forEach.call({}, () => 1)))
const big = new Map(); for (let i = 0; i < 40; i++) big.set(i, i)
let sum = 0; big.forEach((v, k) => { sum += v; if (k < 20) big.delete(k + 20) })
console.log(sum, big.size)
// getOrInsert and getOrInsertComputed on Map and WeakMap.
const go = new Map([['a', 1]])
console.log(go.getOrInsert('a', 9), go.getOrInsert('b', 2), go.get('b'), Map.prototype.getOrInsert.call(go, 'c'), go.has('c'), t(() => Map.prototype.getOrInsert.call(new Set(), 1, 2)), t(() => Map.prototype.getOrInsert.call(new WeakMap(), {}, 1)))
console.log(go.getOrInsertComputed('d', (k) => k + '!'), go.getOrInsertComputed('d', () => 'no'), t(() => go.getOrInsertComputed('e', 5)), t(() => go.getOrInsertComputed('e', () => { throw new Error('gic') })), go.has('e'), go.getOrInsertComputed('f', (k) => { go.set('f', 'inner'); return 'outer' }), go.get('f'))
const wk = {}, wm = new WeakMap()
console.log(wm.getOrInsert(wk, 1), wm.getOrInsert(wk, 2), wm.getOrInsertComputed({}, () => 3), t(() => wm.getOrInsert(1, 1)), t(() => wm.getOrInsertComputed('x', () => 1)), wm.get(1), wm.get({}), wm.get(wk), wm.has(Symbol.iterator), wm.delete(5), new WeakSet().has(1))
// Promise.try, finally and the constructor without an executor.
console.log(t(() => Promise()), t(() => new Promise()), t(() => new Promise(5)), t(() => new Promise(Math.max)), t(() => Promise.prototype.finally.call({}, () => 1)), t(() => Promise.prototype.then.call(5)))
Promise.try((a, b) => a + b, 1, 2).then((v) => log.push('try ' + v))
Promise.try(() => { throw new Error('tt') }).catch((e) => log.push('try ' + e.message))
Promise.try(5).catch((e) => log.push('try5 ' + e.message))
Promise.try(async () => 'as').then((v) => log.push('try ' + v))
Promise.resolve(1).finally(5).then((v) => log.push('fin ' + v))
Promise.reject(new Error('r')).finally(undefined).catch((e) => log.push('fin ' + e.message))
Promise.resolve(2).finally(() => { throw new Error('fx') }).catch((e) => log.push('fin ' + e.message))
Promise.resolve(3).finally(() => Promise.reject(new Error('fr'))).catch((e) => log.push('fin ' + e.message))
Promise.reject(new Error('r2')).finally(() => 'ignored').catch((e) => log.push('fin ' + e.message))
Promise.all([]).then((v) => log.push('all ' + j(v)))
Promise.allSettled([]).then((v) => log.push('settled ' + j(v)))
Promise.any([]).catch((e) => log.push('any ' + e.name + ' ' + j(e.errors)))
Promise.race([]).then(() => log.push('never'))
Promise.all('ab').then((v) => log.push('all ' + j(v)))
Promise.all(5).catch((e) => log.push('all5 ' + e.name))
Promise.any([Promise.reject(1), Promise.reject(2)]).catch((e) => log.push('any ' + j(e.errors)))
setTimeout(() => console.log(j(log)), 0)
