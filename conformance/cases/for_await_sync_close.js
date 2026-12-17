// for await over sync iterables (arrays, sets, map and string iterators,
// generators, custom iterators) closing early, with a non-callable return
// on an async iterator (ops.rs 3464) and yield* in an async generator.
async function run() {
  const out = [];
  for await (const x of [1, 2, 3]) { out.push(x); if (x === 2) break; }
  for await (const x of new Set(['s1', 's2'])) { out.push(x); break; }
  const m = new Map([[1, 'a'], [2, 'b']]);
  for await (const x of m.values()) out.push(x);
  for await (const x of 'hi') { out.push(x); break; }
  function* g() { try { yield 'g1'; yield 'g2'; } finally { out.push('gfin'); } }
  for await (const x of g()) { out.push(x); break; }
  const it = g(); it.next();
  try { for await (const x of { [Symbol.iterator]() { return it; } }) { out.push(x); break; } } catch (e) { out.push(String(e)); }
  try { for await (const x of { [Symbol.iterator]() { return 1; } }) out.push(x); } catch (e) { out.push(e.constructor.name); }
  try { for await (const x of { [Symbol.asyncIterator]() { return { next() { return Promise.resolve({ value: 'r', done: false }); }, return: 5 }; } }) { out.push(x); break; } } catch (e) { out.push(e.constructor.name); }
  try { for await (const x of { [Symbol.asyncIterator]() { return { next: undefined }; } }) out.push(x); } catch (e) { out.push(e.constructor.name); }
  const nat = { [Symbol.iterator]() { return [7, 8].values(); } };
  for await (const x of nat) { out.push(x); break; }
  async function* ag() { try { yield 'a1'; yield 'a2'; } finally { out.push('afin'); } }
  for await (const x of ag()) { out.push(x); break; }
  async function* outer() { yield* ag(); yield* [5, 6]; yield* g(); }
  for await (const x of outer()) out.push(x);
  const custom = { [Symbol.iterator]() { let i = 0; return { next() { i++; return { value: i, done: i > 2 }; }, return() { out.push('cret'); return {}; } }; } };
  for await (const x of custom) { out.push(x); break; }
  return out.join(' ');
}
run().then(s => console.log(s), e => console.log('err', String(e)))
