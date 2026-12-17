// Async generators delegating with yield* to sync iterables (a generator, an
// array, iterators with and without return and throw) take next, return and
// throw requests.
const out = [];
function* g() { try { yield 'g1'; yield 'g2'; } finally { out.push('gfin'); } }
const custom = () => ({ [Symbol.iterator]() { let i = 0; return { next(v) { i++; out.push('n' + String(v)); return { value: i, done: i > 3 }; }, return(v) { out.push('cret' + v); return { value: v, done: true }; }, throw(e) { out.push('cthrow'); return { value: 'caught', done: false }; } }; } });
const plain = () => ({ [Symbol.iterator]() { let i = 0; return { next() { i++; return { value: i, done: i > 3 }; } }; } });
async function* viaG() { yield* g(); }
async function* viaArr() { yield* [1, 2, 3]; }
async function* viaCustom() { yield* custom(); }
async function* viaPlain() { yield* plain(); }
async function step(mk, act, arg) {
  const it = mk();
  try {
    const a = await it.next('x');
    out.push('first ' + a.value);
    const b = await it[act](arg);
    out.push(act + ' ' + String(b.value) + ' ' + b.done);
  } catch (e) { out.push(act + ' threw ' + (e && e.message ? e.message : String(e))); }
}
async function main() {
  for (const mk of [viaG, viaArr, viaCustom, viaPlain]) {
    await step(mk, 'return', 'R');
    await step(mk, 'throw', new Error('T'));
    await step(mk, 'next', 'N');
  }
  return out.join(' | ');
}
main().then(s => console.log(s))
