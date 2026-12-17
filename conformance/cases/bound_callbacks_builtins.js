function T(name, f) { try { const r = f(); console.log(name, typeof r === 'string' ? r : JSON.stringify(r)); } catch (e) { console.log(name, 'throws', e.constructor.name, e.message); } }
function id(x) { return x; }
function cmp(a, b) { return a - b; }
function seven() { return 7; }
function gen() { return [1, 2][Symbol.iterator](); }
const B = (f, ...a) => f.bind(null, ...a);
T('sort', () => [3, 1, 2].sort(B(cmp)));
T('replace', () => 'abc'.replace(/b/, B(() => 'X')));
T('replaceAll', () => 'abcb'.replaceAll('b', B(() => 'Y')));
T('reviver', () => JSON.parse('{"a":1}', B((k, v) => v)));
T('replacer', () => JSON.stringify({ a: 1 }, B((k, v) => v)));
T('toJSON', () => JSON.stringify({ toJSON: B(seven) }));
T('toPrim', () => ({ [Symbol.toPrimitive]: B(seven) }) * 2);
T('valueOf', () => ({ valueOf: B(seven) }) * 2);
T('toString', () => String({ toString: B(seven) }));
T('fromMap', () => Array.from([1, 2], B(id)));
T('groupBy', () => Object.groupBy([1, 2], B(seven)));
T('mapGroupBy', () => [...Map.groupBy([1, 2], B(seven))]);
T('find', () => [1, 2].findLast(B(id)));
T('reduce', () => [1, 2].reduce(B(cmp)));
T('flatMap', () => [1, 2].flatMap(B(id)));
T('every', () => [1, 2].every(B(id)));
T('mapEach', () => { let n = 0; new Map([[1, 2]]).forEach(B(() => n++)); return n; });
T('setEach', () => { let n = 0; new Set([1]).forEach(B(() => n++)); return n; });
T('iterMap', () => [1, 2].values().map(B(id)).toArray());
T('iterNextBound', () => { const it = { next: B(() => ({ done: true })), [Symbol.iterator]() { return this; } }; return [...it]; });
T('iterReturnBound', () => { const it = { next: () => ({ value: 1, done: false }), return: B(() => ({})), [Symbol.iterator]() { return this; } }; for (const x of it) break; const [a] = it; return a; });
T('iterFrom', () => Iterator.from({ next: B(() => ({ done: true })) }).toArray());
T('setSub', () => new Set([1]).isSubsetOf({ size: 1, has: B(seven), keys: B(gen) }));
T('setUnion', () => [...new Set([1]).union({ size: 1, has: B(seven), keys: B(gen) })]);
T('setDiff', () => [...new Set([1, 5]).difference({ size: 9, has: B(() => false), keys: B(gen) })]);
T('newBound', () => new (B(function (x) { this.x = x; }, 4))());
T('instanceofBound', () => ({}) instanceof B(Object));
T('typedFrom', () => Array.from(Uint8Array.from([1, 2], B(id))));
T('arrFromIter', () => Array.from({ [Symbol.iterator]: B(gen) }));
T('spreadIter', () => [...{ [Symbol.iterator]: B(gen) }]);
T('destructIter', () => { const [a, b] = { [Symbol.iterator]: B(gen) }; return [a, b]; });
T('mapCtor', () => [...new Map({ [Symbol.iterator]: () => [[1, 2]][Symbol.iterator]() })]);
T('setCtorBound', () => [...new Set({ [Symbol.iterator]: B(gen) })]);
T('objFromEntries', () => Object.fromEntries({ [Symbol.iterator]: B(() => [['a', 1]][Symbol.iterator]()) }));
T('promiseAllIter', () => typeof Promise.all({ [Symbol.iterator]: B(gen) }));
T('getterBound', () => { const o = {}; Object.defineProperty(o, 'x', { get: B(seven) }); return [o.x, JSON.stringify(o), Object.assign({}, o), { ...o }]; });
T('setterBound', () => { const o = {}; let s; Object.defineProperty(o, 'x', { set: B((v) => { s = v; }), enumerable: true }); o.x = 3; Object.assign(o, { x: 4 }); return s; });
T('nativeBound', () => [B(Math.max, 3)(1), B(Math.abs)(-2), [-1].map(B(Math.abs))]);
T('boundBound', () => B(B(cmp, 5), 2)());
T('callApply', () => [B(cmp).call(null, 5, 2), B(cmp).apply(null, [5, 1]), Function.prototype.call.call(B(cmp), null, 9, 1)]);
T('taggedBound', () => B((s) => s.raw)`a${1}b`);
T('lastIndex', () => { const r = /a/g; r.lastIndex = { valueOf: B(seven) }; return r.exec('aaaaaaaaa').index; });
T('strMatchAll', () => [...'aba'.matchAll({ [Symbol.matchAll]: B(gen) })]);
T('strSplit', () => 'a,b'.split({ [Symbol.split]: B(() => ['q']) }));
T('strSearch', () => 'ab'.search({ [Symbol.search]: B(seven) }));
T('hasInstance', () => [] instanceof { [Symbol.hasInstance]: B(seven) });
T('finally', () => typeof Promise.resolve(1).finally(B(seven)));
