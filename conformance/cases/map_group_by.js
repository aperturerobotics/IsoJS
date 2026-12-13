const out = [];
const m = Map.groupBy([1, -0, 0, NaN, NaN, 'a', 2, 3], (x) => typeof x === 'number' && x > 1 ? 'big' : x);
out.push([...m.keys()].map((k) => Object.is(k, -0) ? '-0' : String(k)), [...m.values()].map((v) => v.length));
const k = {};
out.push(Map.groupBy([1, 2], () => k).get(k), Map.groupBy.length, Map.groupBy.name);
try { Map.groupBy(null, (x) => x); } catch (e) { out.push(e.name + ': ' + e.message); }
try { Map.groupBy([1], 5); } catch (e) { out.push(e.name + ': ' + e.message); }
for (const groupBy of [Map.groupBy, Object.groupBy]) {
  const log = [];
  const it = { *[Symbol.iterator]() { try { log.push('y1'); yield 1; log.push('y2'); yield 2; } finally { log.push('closed'); } } };
  groupBy(it, (x) => { log.push('cb' + x); return x; });
  function* inf() { let i = 0; while (true) yield i++; }
  try { groupBy(inf(), (x) => { if (x > 3) throw new Error('stop'); return x; }); } catch (e) { log.push(e.message); }
  out.push(log);
}
return out;
