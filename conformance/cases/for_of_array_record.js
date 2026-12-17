// for-of loops over plain arrays and for-in loops step an array in place;
// each case checks a behavior the iterator protocol fixes.
const out = [];

// Holes read undefined; a sparse array's far elements are read too.
for (const x of [1, , 3]) out.push(String(x));
const sp = [];
sp[2] = "two";
sp[100000] = "far";
let n = 0;
for (const x of sp) if (x !== undefined) out.push(x + "@" + n++); else n++;
out.push(n);

// A push in the body extends the walk; a shrink ends it.
const grow = [1, 2];
for (const x of grow) if (grow.length < 5) grow.push(x * 10);
out.push(grow.join("|"));
const shrink = [1, 2, 3, 4];
const seen = [];
for (const x of shrink) { seen.push(x); if (x === 2) shrink.length = 2; }
out.push(seen.join("|"));

// Break, continue, throw and return leave the loop and step no further.
const brk = [];
for (const x of [1, 2, 3, 4]) { if (x === 2) continue; if (x === 4) break; brk.push(x); }
out.push(brk.join("|"));
try {
  for (const x of [1, 2, 3]) if (x === 2) throw new Error("boom" + x);
} catch (e) {
  out.push(e.message);
}
function first(a) { for (const x of a) return x; return "none"; }
out.push(first([7, 8]), first([]));

// Nested loops over one array keep separate positions.
const pairs = [];
const ab = ["a", "b"];
for (const x of ab) for (const y of ab) pairs.push(x + y);
out.push(pairs.join("|"));

// A generator suspended inside the loop resumes at its position.
function* gen(a) { for (const x of a) yield x * 2; }
const g = gen([1, 2, 3]);
out.push(g.next().value);
out.push([...g].join("|"));

// An array with its own iterator, or a replaced prototype iterator, runs it.
const own = [1, 2];
own[Symbol.iterator] = function* () { yield "own"; };
for (const x of own) out.push(x);
const saved = Array.prototype[Symbol.iterator];
Array.prototype[Symbol.iterator] = function* () { yield "proto"; };
for (const x of [1, 2]) out.push(x);
Array.prototype[Symbol.iterator] = saved;
for (const x of [5]) out.push(x);

// A loop's array is the array, not a copy: writes ahead are read.
const w = [1, 2, 3];
const ws = [];
for (const x of w) { ws.push(x); w[2] = 30; }
out.push(ws.join("|"));

// for-in steps the key list taken at its start; a key added is not
// visited.
const o = { a: 1, b: 2, c: 3 };
const ks = [];
for (const k in o) { ks.push(k); if (k === "a") o.d = 4; }
out.push(ks.join("|"));
const ai = [];
for (const k in ["x", "y"]) ai.push(typeof k + k);
out.push(ai.join("|"));
let empty = 0;
for (const k in {}) empty++;
for (const k in null) empty++;
out.push(empty);
function firstKey(x) { for (const k in x) return k; }
out.push(firstKey({ q: 1, r: 2 }));

// A hot loop sums with an index and its elements.
let sum = 0;
const big = [];
for (let i = 0; i < 1000; i++) big.push(i);
for (let r = 0; r < 3; r++) for (const x of big) sum += x;
out.push(sum);

console.log(out.join(","));
