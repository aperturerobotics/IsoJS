// Built-in for...of loops close their iterators: a return getter, null,
// a non-function, a throwing or primitive return, generator finally blocks,
// and an already finished generator.
let out = [];
function mk(v, ret) {
  const it = { next() { return { value: v, done: false }; } };
  if (ret === 'getter') Object.defineProperty(it, 'return', { get() { out.push('get'); return function () { out.push('ret'); return {}; }; } });
  if (ret === 'getnull') Object.defineProperty(it, 'return', { get() { out.push('getnull'); return null; } });
  if (ret === 'getbad') Object.defineProperty(it, 'return', { get() { out.push('getbad'); return 5; } });
  if (ret === 'throws') it.return = function () { out.push('throws'); throw new Error('ret'); };
  if (ret === 'prim') it.return = function () { out.push('prim'); return 1; };
  if (ret === 'bad') it.return = 7;
  if (ret === 'none') {}
  return { [Symbol.iterator]() { return it; } };
}
function t(name, f) { try { out.push(name + ':' + String(f())); } catch (e) { out.push(name + '!' + e.constructor.name + ':' + e.message); } }
for (const r of ['getter', 'getnull', 'getbad', 'throws', 'prim', 'bad', 'none']) {
  t('map-' + r, () => new Map(mk(1, r)).size);
  t('some-' + r, () => Iterator.prototype.some.call(mk(1, r)[Symbol.iterator](), x => true));
  t('find-' + r, () => Iterator.prototype.find.call(mk(1, r)[Symbol.iterator](), x => true));
  t('from-' + r, () => Array.from(mk(1, r), x => { throw new Error('m'); }).length);
  t('fe-' + r, () => Object.fromEntries(mk(1, r)));
}
function* g1() { try { yield 1; yield 2; } finally { out.push('fin'); } }
function* g2() { try { yield 1; } finally { throw new Error('finthrow'); } }
function* g3() { yield 1; }
t('gmap1', () => new Map(g1()).size);
t('gmap2', () => new Map(g2()).size);
t('gsome1', () => Iterator.prototype.some.call(g1(), x => true));
t('gsome2', () => Iterator.prototype.some.call(g2(), x => true));
const d = g3(); [...d];
t('gdone', () => new Map(d).size);
t('gdone2', () => Array.from(d).length);
const u = new URLSearchParams('a=1&b=2');
t('usp', () => u.forEach(() => { throw new Error('cb'); }));
console.log(out.join('\n'));
