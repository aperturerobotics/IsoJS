// Object spread and rest over ordinary records, which copy straight from the
// property table, beside the sources that must take the general key walk:
// well-known symbols interleaved with strings, index keys, enumerable
// getters, hidden and read-only properties, repeated keys, rest exclusions
// and class and null-prototype records. The copies are read in a loop
// afterwards, so their shapes must name their keys.
const s1 = Symbol.iterator, s2 = Symbol.toStringTag;
const mixed = { a: 1, [s1]: 'x', b: 2, [s2]: 'y', c: 3 };
const m = { ...mixed };
console.log(Object.keys(m).join(), Object.getOwnPropertySymbols(m).map(String).join());
const idx = { b: 1, 2: 'two', a: 2, 0: 'zero' };
console.log(Object.keys({ ...idx }).join(), Object.keys({ z: 0, ...idx }).join());
let calls = 0;
const g = { a: 1, get b() { calls++; return this.a + 1; }, c: 3 };
console.log(JSON.stringify({ ...g }), calls);
const h = { a: 1 };
Object.defineProperty(h, 'hid', { value: 9, enumerable: false });
Object.defineProperty(h, 'ro', { value: 5, enumerable: true, writable: false });
const hc = { ...h };
hc.ro = 6;
console.log(JSON.stringify(hc), 'hid' in hc, JSON.stringify(Object.getOwnPropertyDescriptor(hc, 'ro')));
console.log(JSON.stringify({ a: 0, z: 9, ...{ b: 3, a: 2 } }), JSON.stringify({ ...{ a: 2, b: 3 }, a: 0 }));
const { b: _b, [s1]: _s, ...rest } = mixed;
console.log(Object.keys(rest).join(), Object.getOwnPropertySymbols(rest).map(String).join());
class P { constructor() { this.x = 1; this.y = 2; } get sum() { return this.x + this.y; } }
const pc = { ...new P() };
console.log(JSON.stringify(pc), pc.sum, Object.getPrototypeOf(pc) === Object.prototype);
const np = Object.create(null); np.q = 1; np.r = 2;
console.log(JSON.stringify({ ...np }));
const big = {}; for (let i = 0; i < 12; i++) big['k' + i] = i;
const bc = { ...big, extra: 1 };
console.log(Object.keys(bc).length, bc.k11, bc.extra);
const base = { a: 1, b: 2, c: 3 };
let t = 0;
for (let i = 0; i < 300; i++) {
  const o = i % 3 === 0 ? { ...base, e: i } : i % 3 === 1 ? { ...base } : { ...g, e: i };
  t += o.a + o.c + (o.e || 0) + (o.b || 0);
  if (i === 1) o.a = 100;
}
console.log(t, base.a, calls);
