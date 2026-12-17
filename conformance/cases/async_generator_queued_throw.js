// An async generator asked to throw while its first next() is still
// queued: the throw meets the generator at its yield, and at a yield* it
// is forwarded to the inner generator (vm.rs 7624-7628).
async function* inner() { try { yield 'i1'; yield 'i2'; } catch (e) { console.log('inner caught', e); yield 'i3'; } }
async function* outer() { const r = yield* inner(); console.log('r', r); yield 'o'; }
async function* plain() { try { yield 1; } catch (e) { console.log('plain caught', e); } }
async function* arr() { yield* [1, 2]; }
const out = [];
const log = (p, t) => p.then(v => out.push(t + ' ' + JSON.stringify(v)), e => out.push(t + ' rej ' + String(e)));
const all = [];
{ const q = outer(); all.push(log(q.next(), 'q1'), log(q.throw('qq'), 'q2'), log(q.next(), 'q3')); }
{ const p = plain(); all.push(log(p.next(), 'p1'), log(p.throw('pp'), 'p2')); }
{ const s = outer(); all.push(log(s.next(), 's1'), log(s.return('ss'), 's2')); }
{ const a = arr(); all.push(log(a.next(), 'a1'), log(a.throw('aa'), 'a2')); }
Promise.all(all).then(() => console.log(out.join('\n')));
