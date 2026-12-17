function* g() { yield 1; }
const it = g();
it.next(); it.next();
for (const call of [
  () => it.throw.call(it, 'a'),
  () => [ 'c' ].forEach(it.throw, it),
  () => it.throw.apply(it, ['d']),
]) {
  try { console.log(call()); } catch (e) { console.log('threw', e); }
}
const it2 = g();
try { [ 'e' ].map(it2.throw, it2); } catch (e) { console.log('fresh threw', e); }
