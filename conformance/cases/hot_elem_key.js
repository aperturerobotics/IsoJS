// String keyed element reads in hot loops: own data properties of ordinary
// objects answer in the loop, and every other receiver or key falls back.
const proto = { inh: 5 };
const o = Object.create(proto);
o.a = 1; o.b = 2; o[7] = 3; o['x y'] = 4;
Object.defineProperty(o, 'g', { get() { return 10 }, enumerable: true });
Object.defineProperty(o, 'h', { value: 6, enumerable: false });
const keys = ['a', 'b', '7', 'x y', 'g', 'h', 'inh', 'missing', 'never' + 'Interned' + 1, 'toString'];
let sum = 0, out = [];
for (let r = 0; r < 300; r++) {
  for (let i = 0; i < keys.length; i++) {
    const v = o[keys[i]];
    if (typeof v === 'number') sum += v;
    else if (r === 0) out.push(keys[i] + ':' + typeof v);
  }
}
console.log(sum, out.join(' '));

// A rope key reads the same property as its flat spelling.
const pad = 'q';
const rk = {};
rk['abcdefghijklmnopqrstuvwxyz0123456789' + pad] = 9;
let rs = 0;
for (let i = 0; i < 200; i++) {
  const k = 'abcdefghijklmnopqrstuvwxyz0123456789'.repeat(1) + pad;
  rs += rk[k];
}
console.log(rs);

// Arrays, functions and strings take string keys through the slow path.
const arr = [4, 5, 6];
function fn() {}
let as = 0, ns = '';
for (let i = 0; i < 100; i++) {
  as += arr['length'] + arr['1'];
  ns = fn['name'] + 'abc'['length'];
}
console.log(as, ns);

// for-in reads every own and inherited enumerable key; a value changed
// during the walk reads as it is now.
const rec = { a: 1, b: 2, c: 3, d: 4 };
let t = 0, seen = '';
for (let r = 0; r < 100; r++) {
  for (const k in rec) {
    t += rec[k];
    if (r === 0) seen += k;
  }
}
console.log(t, seen);
const ch = Object.create({ up: 100 });
ch.own = 1;
let ct = 0;
for (let r = 0; r < 50; r++) for (const k in ch) ct += ch[k];
console.log(ct);
const mut = { m: 1, n: 2 };
let ms = 0;
for (let r = 0; r < 100; r++) {
  for (const k in mut) ms += mut[k];
  if (r === 50) mut.n = 20;
}
console.log(ms);
const keysSeen = [];
for (const k in { z: 1, 2: 2, y: 3, 1: 4 }) keysSeen.push(k);
console.log(keysSeen.join(','), typeof keysSeen[0], keysSeen[0] === '1');

// A chain whose prototypes list no key leaves only the source's own
// enumerable string keys; a listed key on any prototype, a prototype of
// another kind, or a non-ordinary source takes the full walk.
class Pt { constructor() { this.x = 1; this.y = 2; } len() { return 0; } }
const pt = new Pt();
Object.defineProperty(pt, 'hid', { value: 3, enumerable: false });
pt[Symbol.toStringTag] = 'P';
const bare = Object.create(null);
bare.b = 1; bare[0] = 2;
const onArr = Object.create([7, 8]);
onArr.own = 1;
const arrSrc = [1, , 3];
arrSrc.extra = 4;
const mp = new Map([[1, 2]]);
mp.tag = 'm';
const list = (o) => { const r = []; for (const k in o) r.push(k); return r.join(','); };
const before = [list(pt), list(bare), list(onArr), list(arrSrc), list(mp)];
Object.prototype.leak = 1;
const during = [list(pt), list(bare), list({ q: 1 }), list(Object.create({ leak: 2 }))];
delete Object.prototype.leak;
const after = [list(pt), list({ q: 1 })];
console.log(before.join(' | '));
console.log(during.join(' | '));
console.log(after.join(' | '));
