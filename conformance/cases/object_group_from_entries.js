const out = [];
const log = (s) => out.push(s);
function* gen(xs) { try { for (const x of xs) { log('yield'); yield x; } } finally { log('close'); } }
const e = { get 0() { log('get0'); return { toString() { log('key'); return 'k'; } }; }, get 1() { log('get1'); return 1; } };
out.push(JSON.stringify(Object.fromEntries(gen([e, ['b', 2]]))));
try { Object.fromEntries(gen([['a', 1], 5, ['c', 3]])); } catch (x) { log(x.constructor.name + ':' + x.message); }
try { Object.fromEntries(gen([{ get 0() { throw new Error('g0'); } }])); } catch (x) { log(x.message); }
out.push(JSON.stringify(Object.groupBy(gen([1, 2, 3]), (x, i) => { log('cb' + i); return x % 2 ? 'odd' : { toString() { log('ks'); return 'even'; } }; })));
try { Object.groupBy(gen([1, 2]), (x) => { if (x === 1) throw new Error('cbt'); return x; }); } catch (x) { log(x.message); }
const m = Map.groupBy([0, -0, 1, NaN, NaN], (x) => x);
out.push([...m].map(([k, v]) => [Object.is(k, -0) ? '-0' : String(k), v.length]));
const ko = {};
out.push(Map.groupBy([1, 2], () => ko).get(ko).length);
out.push(Object.keys(Object.groupBy('abca', (c) => c)).join());
try { Object.groupBy(null, (x) => x); } catch (x) { log(x.message); }
try { Map.groupBy([1], 5); } catch (x) { log(x.message); }
try { Object.fromEntries(5); } catch (x) { log(x.message); }
out
