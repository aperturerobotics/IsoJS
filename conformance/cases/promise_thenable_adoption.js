const out = [];
const getter = (log, then) => ({ get then() { log.push('get'); return then; } });
{
  const log = [];
  Promise.resolve(getter(log, (r) => r(1)));
  new Promise((r) => r(getter(log, (r) => r(2))));
  Promise.all([getter(log, (r) => r(3))]);
  log.push('sync');
  await null; await null;
  out.push(log);
}
{
  const log = [];
  (async () => { await { then(r) { log.push('then'); r(1); } }; log.push('after'); })();
  log.push('sync');
  await null; await null; await null;
  out.push(log);
}
try { await { then() { throw new Error('t'); } }; } catch (e) { out.push(e.message); }
{
  const log = [];
  const t = getter(log, 5);
  out.push([await Promise.resolve(t) === t, log]);
}
{
  const t = { get then() { throw new Error('g'); } };
  try { await Promise.resolve(t); } catch (e) { out.push(e.message); }
}
try { await Promise.race([]); } catch (e) { out.push(e.name + ': ' + e.message); }
async function* g() { yield await getter([], (r) => r(3)); }
for await (const x of g()) out.push(x);
return out;
