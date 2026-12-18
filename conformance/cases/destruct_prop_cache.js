// Object destructuring reads through an inline cache slot: one site sees
// records of two shapes in turn, a record whose property is deleted, turned
// into a getter or made hidden between reads, inherited data and getters,
// a class instance, a primitive and a missing key, so a cached slot must
// never answer for a key or shape it was not filled for.
const P = { y: 'py', get g() { return 'g:' + this.x; } };
const a = { x: 1, y: 2 }, b = { y: 3, x: 4 };
const c = Object.create(P); c.x = 5;
class K { constructor() { this.x = 6; } get y() { return 'ky' + this.x; } }
const out = [];
for (let i = 0; i < 12; i++) {
  const src = [a, b, c, new K(), a, b][i % 6];
  const { x, y, g = '-', z = 'none' } = src;
  out.push(`${x}/${y}/${g}/${z}`);
  if (i === 6) { delete a.y; }
  if (i === 8) { Object.defineProperty(a, 'x', { get() { return 'gx'; }, configurable: true, enumerable: true }); }
  if (i === 10) { Object.defineProperty(b, 'x', { value: 'hid', enumerable: false }); }
}
console.log(out.join(' '));
const { length, at } = 'str';
console.log(length, typeof at);
let n = 0;
for (let i = 0; i < 200; i++) { const { p, q } = i % 2 ? { p: i, q: 1 } : { q: 2, p: -i }; n += p * q; }
console.log(n);
const pr = Promise.resolve(1);
const { then } = pr;
console.log(typeof then);
