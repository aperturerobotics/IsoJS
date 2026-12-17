// Object spread of a lone non-enumerable property and rest over a string
// (ops.rs 2285, 2325), for in over a prototype chain with shadowed keys
// (2349), and an async generator return and throw while suspended.
const q = {}; Object.defineProperty(q, 'h', { value: 1 });
console.log(JSON.stringify({ ...q }), JSON.stringify({ t: 1, ...q }));
const { 0: f, ...r } = 'abc'; console.log(f, JSON.stringify(r));
const p = { a: 1, s: 0 }; const c = Object.create(p); c.b = 2; c.s = 5;
const ks = []; for (const k in c) ks.push(k); console.log(ks.join());
const gc = Object.create(c); gc.z = 1; const ks2 = []; for (const k in gc) ks2.push(k); console.log(ks2.join());
async function* ag() { try { yield 1; yield 2; } finally { console.log('fin'); } }
const it = ag();
it.next().then(r1 => { console.log('n', r1.value); return it.return(9); }).then(r2 => { console.log('r', r2.value, r2.done); return it.throw(new Error('x')).catch(e => console.log('t', e.message)); })
