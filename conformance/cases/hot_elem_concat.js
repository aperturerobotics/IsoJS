// Computed keys built as a string constant plus a local: interned and
// missing keys, getters, prototype hits, arrays, strings, keys added
// between reads, and receivers that throw.
const o = {};
for (let i = 0; i < 50; i++) o['k' + i] = i * 2;
let s = 0;
for (let r = 0; r < 3; r++) for (let i = 0; i < 60; i++) { const v = o['k' + i]; s += v === undefined ? 1000 : v; }
console.log('sum', s);

const g = { get k1() { return 'getter'; } };
const p = Object.create({ k2: 'proto' });
for (let i = 0; i < 4; i++) console.log('g', i, g['k' + i], p['k' + i]);

const arr = [10, 20, 30];
arr.x1 = 'named';
for (let i = 0; i < 3; i++) console.log('arr', arr['' + i], arr['x' + i]);
for (let i = -1; i < 2; i++) console.log('neg', o['k' + i], { 'k-1': 'minus' }['k' + i]);
for (let i = 0; i < 2; i++) console.log('len', 'abc'['lengt' + 'h'], ['a', 'b']['' + i]);

const late = {};
for (let i = 0; i < 3; i++) console.log('late', late['zz' + i], (late['zz' + i] = i, late['zz' + i]));

for (let i = 0.5; i < 2; i++) console.log('frac', { 'k0.5': 'half', 'k1.5': 'one' }['k' + i]);
const big = 2 ** 60;
console.log('big', { ['k' + 2 ** 60]: 'b' }['k' + big]);
const nz = -0;
console.log('nz', o['k' + nz]);

for (let i = 0; i < 2; i++) {
  let r = null;
  try { r = i === 0 ? null['k' + i] : undefined['k' + i]; } catch (e) { console.log('throw', e instanceof TypeError); }
}
const thrower = { get k0() { throw new RangeError('bad k0'); } };
for (let i = 0; i < 1; i++) {
  try { thrower['k' + i]; } catch (e) { console.log('getter throw', e.message); }
}
function local(obj, n) { let t = ''; for (let i = 0; i < n; i++) t += obj['k' + i] + ','; return t; }
console.log('fn', local(o, 5));
const ta = new Uint8Array([7, 8]);
for (let i = 0; i < 3; i++) console.log('ta', ta['' + i], ta['-' + i]);
