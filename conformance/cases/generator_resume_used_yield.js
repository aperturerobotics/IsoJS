// for of, destructuring and rest over generators resumed at a yield whose
// value is used (vm.rs 7755, 7892, 7933), with array iterator holes.
function* g() { const a = yield 1; const b = yield [a]; console.log('got', a, b); return 9; }
for (const x of g()) console.log('of', x);
const [p, q, r] = g();
console.log(p, q, r);
console.log([...g()]);
function* h() { let s = 0; while (s < 3) { const v = yield s; s += 1 + (v === undefined ? 0 : 1); } }
console.log([...h()].join());
for (const x of h()) console.log('h', x);
const it = g(); it.next();
console.log([...it]);
const it2 = h(); it2.next(); it2.next();
console.log(Array.from(it2), [...h()].length);
const [first, ...rest] = g();
console.log(first, rest);
function* k() { const a = yield 1; const b = yield 2; yield a + '/' + b; }
const [k1, ...krest] = k();
console.log(k1, krest);
const sp = [1, , 3]; sp[9] = 4;
for (const x of sp) console.log('sp', x);
for (const x of [1, , 3]) console.log('hole', x);
