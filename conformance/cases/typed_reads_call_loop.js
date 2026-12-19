// Typed array reads in loops that also call, which run outside the hot loop:
// every numeric kind, subviews, out of range, fractional, negative and string
// keys, BigInt views, a view on a detached range and a prototype index.
const kinds = [Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array,
  Int32Array, Uint32Array, Float32Array, Float64Array];
const out = [];
for (const K of kinds) {
  const a = new K(6);
  for (let i = 0; i < a.length; i++) a[i] = i * 77.5 - 120;
  let s = 0;
  const keys = [0, 1, 5, 6, -1, 1.5, "2", 1e10, -0, NaN];
  for (let j = 0; j < keys.length; j++) {
    const x = a[keys[j]];
    s += Math.abs(x === undefined ? 1000 : x);
    out.push(String(x));
  }
  out.push(K.name + ":" + s);
}
const buf = new ArrayBuffer(32);
const f = new Float64Array(buf, 8, 2);
f[0] = -0; f[1] = NaN;
for (let i = 0; i < 3; i++) out.push(Object.is(f[i], -0) + "/" + String(f[i]) + "/" + Math.max(i, 0));
const b = new BigInt64Array(2);
b[1] = -5n;
for (let i = 0; i < 2; i++) out.push(typeof b[i] + String(b[i]) + Math.min(i, 9));
Object.prototype[7] = "proto";
const u = new Uint8Array(8);
for (let i = 6; i < 9; i++) out.push(String(u[i]) + Math.sign(i));
delete Object.prototype[7];
const plain = [1, , 3];
Array.prototype[1] = "hole";
for (let i = 0; i < 3; i++) out.push(String(plain[i]) + Math.sign(i));
delete Array.prototype[1];
console.log(out.join(","));
