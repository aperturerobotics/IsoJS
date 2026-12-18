// for-in over objects that share a shape, while attribute changes,
// deletes and re-adds give some of them other keys.
function keys(o) {
  const out = [];
  for (const k in o) out.push(k);
  return out.join(",");
}

// Two literals of one shape list the same keys until one hides a key.
const a = { x: 1, y: 2, z: 3 };
const b = { x: 4, y: 5, z: 6 };
console.log(keys(a), keys(b));
Object.defineProperty(b, "y", { enumerable: false });
console.log(keys(a), keys(b));
Object.defineProperty(b, "y", { enumerable: true });
console.log(keys(a), keys(b));

// An accessor that stays enumerable, and one that does not.
const c = { x: 1, y: 2, z: 3 };
Object.defineProperty(c, "x", { get() { return 9; }, enumerable: true });
Object.defineProperty(c, "z", { get() { return 9; }, enumerable: false });
console.log(keys(a), keys(c));

// A deleted and re-added key moves to the end.
const d = { x: 1, y: 2, z: 3 };
delete d.x;
d.x = 1;
console.log(keys(a), keys(d));

// Instances built by assignment, and index keys listed first in order.
class P { constructor(i) { this.q = i; this.r = i; } }
const ps = [new P(1), new P(2), new P(3)];
Object.defineProperty(ps[1], "q", { enumerable: false });
console.log(ps.map(keys).join(" "));
const n1 = { b: 1, 2: 1, a: 1, 1: 1 };
const n2 = { b: 1, 2: 1, a: 1, 1: 1 };
n2[0] = 1;
console.log(keys(n1), keys(n2), keys(n1));

// The same changes inside a hot nested loop.
const recs = [];
for (let i = 0; i < 40; i++) recs.push({ x: i, y: i, z: i });
Object.defineProperty(recs[7], "x", { enumerable: false });
Object.freeze(recs[9]);
delete recs[11].z;
recs[13].w = 0;
let line = [];
for (let r = 0; r < 3; r++) {
  for (const o of recs) {
    let s = "";
    for (const k in o) s += k;
    line.push(s);
  }
}
console.log(line.slice(0, 40).join(" "));
console.log(line.slice(40).join(" ") === line.slice(0, 40).concat(line.slice(0, 40)).join(" "));
