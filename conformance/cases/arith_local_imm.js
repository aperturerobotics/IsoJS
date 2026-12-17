// A local read followed by an integer immediate operator runs as one fused
// op. Each operator keeps the full semantics for every operand type, both
// once and in a counting loop, where a local that changes type mid loop
// leaves the hot path.
function each(x) {
  return [x + 1, x - 2, x * 3, x / 4, x % 5, x & 6, x | 8, x ^ 3, x << 2, x >> 1, x >>> 28];
}
for (const x of [7, -7, 0, -0, 2.5, -3.5, NaN, Infinity, 2147483648, "9", "a", true, null, undefined, { valueOf() { return 11; } }]) {
  console.log(String(x), each(x).map((r) => Object.is(r, -0) ? "-0" : String(r)).join());
}
try { let b = 3n; b = b + 1; console.log(String(b)); b = b * 2; } catch (e) { console.log(e.constructor.name); }
try { let b = 3n; console.log(b % 2); } catch (e) { console.log(e.constructor.name); }
let s = 0, t = 0, u = "";
for (let i = 0; i < 1000; i++) { s = (s + i * 7) % 1003; t += i & 3; }
console.log(s, t);
let v = 1;
for (let i = 0; i < 40; i++) { if (i === 20) v = "z"; u = u + (v + 1).length; v = v + 0; }
console.log(u.length, v.length);
let w = -5;
for (let i = 0; i < 10; i++) { w = w % 3 - 1; }
console.log(Object.is(w, -0), w);
let z = 0;
for (let i = 0; i < 10; i++) { z += (i - 5) % 4; }
console.log(z);
function inc(a) { a += 2; a -= 1; return a; }
console.log(inc(1), inc("x"));
