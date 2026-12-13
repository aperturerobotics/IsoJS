const out = [];
const it = (log, a, b) => ({ *[Symbol.iterator]() { try { log.push('y1'); yield a; log.push('y2'); yield b; } finally { log.push('closed'); } } });
const consumers = [
  (log) => Array.from(it(log, 1, 2), (x) => { log.push('cb' + x); return x; }),
  (log) => Array.from(it(log, 1, 2), () => { throw new Error('m'); }),
  (log) => new Map(it(log, 1, 2)),
  (log) => new WeakMap(it(log, 1, 2)),
  (log) => new WeakSet(it(log, 'k', 2)),
  (log) => Object.fromEntries(it(log, 1, 2)),
  (log) => Math.sumPrecise(it(log, 'x', 2)),
];
for (const f of consumers) {
  const log = [];
  try { f(log); } catch (e) { log.push(e.name); }
  out.push(log);
}
function* inf() { let i = 0; while (true) yield i++; }
try { Array.from(inf(), (x) => { if (x > 2) throw new Error('stop'); return x; }); } catch (e) { out.push(e.message); }
const a = [1, 2];
out.push(Array.from(a, (x, i) => { if (i === 0) a.push(3); return x; }));
const o = { length: 2, 0: 1, 1: 2 };
out.push(Array.from(o, (x) => { o[1] = 9; return x; }));
out.push(Array.from({ length: 2, __proto__: { 0: 5 } }));
for (const src of [{ length: 1, get 0() { return 5; } }, { get length() { return 1; }, 0: 3 }]) {
  try { Array.from(src); } catch (e) { out.push(e.name + ': ' + e.message); }
  try { Array.from(src, (x) => x); } catch (e) { out.push(e.name + ': ' + e.message); }
}
return out;
