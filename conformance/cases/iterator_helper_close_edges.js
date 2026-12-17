// Iterator helpers: Iterator.from with no call site and native getters,
// callbacks that fail before they run, return getters and non-function
// returns on the source, native next methods and finished generators.
const out = [];
function t(name, f) { try { out.push(name + ':' + String(f())); } catch (e) { out.push(name + '!' + e.constructor.name + ':' + e.message); } }
const src = (ret) => {
  const it = Object.create(Iterator.prototype); it.i = 0;
  it.next = function () { return this.i < 3 ? { value: this.i++, done: false } : { value: undefined, done: true }; };
  if (ret === 'getter') Object.defineProperty(it, 'return', { get() { out.push('get'); return function () { out.push('ret'); return {}; }; } });
  if (ret === 'bad') it.return = 5;
  if (ret === 'throws') it.return = function () { out.push('rthrow'); throw new Error('r'); };
  return it;
};
t('from-nosite', () => [[1, 2]].map(Iterator.from)[0].toArray().join());
t('from-nosite-getter', () => [{ get [Symbol.iterator]() { return function () { return [7][Symbol.iterator](); }; } }].map(Iterator.from)[0].toArray().join());
t('from-nosite-bad', () => [{ [Symbol.iterator]: 5 }].map(Iterator.from)[0]);
t('from-getter-throws', () => Iterator.from({ get [Symbol.iterator]() { throw new Error('g'); } }));
t('map-native-throws', () => ['{'].values().map(JSON.parse).toArray());
t('flat-proxy', () => [1].values().flatMap(x => new Proxy({}, { get() { throw new Error('p'); } })).toArray());
t('flat-bad', () => [1].values().flatMap(x => ({ [Symbol.iterator]: 5 })).toArray());
t('flat-native', () => [1].values().flatMap(x => ({ [Symbol.iterator]: JSON.parse })).toArray());
t('ret-getter', () => { const h = src('getter').map(x => x); h.next(); return JSON.stringify(h.return()); });
t('ret-bad', () => { const h = src('bad').map(x => x); h.next(); return JSON.stringify(h.return()); });
t('ret-throws', () => { const h = src('throws').map(x => x); h.next(); return JSON.stringify(h.return()); });
t('cb-throw-getter', () => src('getter').map(x => { throw new Error('cb'); }).toArray());
t('cb-throw-throws', () => src('throws').map(x => { throw new Error('cb'); }).toArray());
t('cb-throw-bad', () => src('bad').map(x => { throw new Error('cb'); }).toArray());
function* g() { yield 1; yield 2; }
t('gen-done', () => { const x = g(); [...x]; return x.map(v => v).toArray().length; });
t('gen-drop', () => g().drop(1).toArray().join());
const nn = Object.create(Iterator.prototype); nn.next = Math.max;
t('native-next', () => Iterator.from(nn).take(1).toArray());
const ai = [1, 2][Symbol.iterator](); ai.next = function () { return 5; };
t('arr-own-next', () => Iterator.from(ai).drop(0).toArray());
t('arr-native-next', () => { const a = [1, 2][Symbol.iterator](); a.next = Math.random; return Iterator.from(a).drop(0).toArray(); });
t('flat-gen', () => [1].values().flatMap(x => g()).toArray().join());
t('flat-close', () => { const h = [1, 2].values().flatMap(x => src('getter')); h.next(); return JSON.stringify(h.return()); });
t('flat-close2', () => { const h = [1, 2].values().flatMap(x => src('throws')); h.next(); return JSON.stringify(h.return()); });
t('flat-close3', () => { const h = src('throws').flatMap(x => src('throws')); h.next(); return JSON.stringify(h.return()); });
t('ret-gen', () => { function* q() { h2.return(); yield 1; } const h2 = q().map(x => x); return h2.next(); });
t('ret-gen2', () => { let h3; function* q() { yield 1; h3.return(); } h3 = q().map(x => x); h3.next(); return JSON.stringify(h3.next()); });

t('map-class', () => [1].values().map(class A {}).toArray());
t('flat-class', () => [1].values().flatMap(x => ({ [Symbol.iterator]: class B {} })).toArray());
t('flat-native-getter', () => [1].values().flatMap(x => { const o = {}; Object.defineProperty(o, Symbol.iterator, { get: JSON.parse }); return o; }).toArray());
t('ret-getter0', () => JSON.stringify(src('getter').map(x => x).return()));
t('ret-bad0', () => JSON.stringify(src('bad').map(x => x).return()));
t('ret-throws0', () => JSON.stringify(src('throws').map(x => x).return()));
t('native-random', () => { const a = [1, 2][Symbol.iterator](); a.next = Math.random; return a.map(x => x).toArray(); });
t('native-valueof', () => { const a = [1, 2][Symbol.iterator](); a.next = Object.prototype.valueOf; a.done = true; return a.map(x => x).toArray().length; });
t('gen-running', () => { let h; function* q() { yield 1; return JSON.stringify(h.return()); } const g = q(); h = g.map(x => x); h.next(); return JSON.stringify(g.next()); });
t('toarray-call', () => Iterator.prototype.toArray.call({ next() { return { done: true }; } }).length);
t('toarray-reflect', () => Reflect.apply(Iterator.prototype.toArray, { next() { return { done: true }; } }, []).length);
t('from-map', () => [{ next() { return { done: true }; } }].map(Iterator.from)[0].toArray().length);
t('toarray-getnext', () => Iterator.prototype.toArray.call({ get next() { return function () { return { done: true }; }; } }).length);
t('toarray-native-getnext', () => [{ get next() { return function () { return { done: true }; }; } }].map(Function.prototype.call, Iterator.prototype.toArray)[0].length);
t('deep', () => { let d = 0; function r() { d++; return [1].values().map(r).next(); } try { r(); } catch (e) { return e.constructor.name; } });
t('from-native-getter', () => { const o = { next() { return { done: true }; } }; Object.defineProperty(o, Symbol.iterator, { get: Function.prototype }); return Iterator.from(o).toArray().length; });
t('from-native-getter-next', () => { const o = {}; Object.defineProperty(o, 'next', { get() { return function () { return { value: 3, done: o.k++ > 0 }; }; } }); o.k = 0; Object.defineProperty(o, Symbol.iterator, { get: Function.prototype }); return Iterator.from(o).toArray().join(); });
t('deep-chain', () => { let h = [1].values(); for (let i = 0; i < 20000; i++) h = h.map(x => x); try { h.next(); return 'ok'; } catch (e) { return e.constructor.name + ':' + e.message; } });
console.log(out.join('\n'));
