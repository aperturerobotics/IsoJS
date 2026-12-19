// Typed array element reads and writes inside loops runHot runs, for every
// numeric kind, a subview, and keys out of range or fractional.
const kinds = [Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array,
  Int32Array, Uint32Array, Float32Array, Float64Array];
const vals = [0, 1, -1, 127, 128, 255, 256, -129, 32767, 65536, 2147483648, -0.5, 1.5, 2.5, 1e20, NaN, Infinity];

function fill(t, n) {
  for (let i = 0; i < n; i++) t[i] = i * 37 - 50;
  return t;
}
function sum(t, n) {
  let s = 0;
  for (let i = 0; i < n; i++) s += t[i];
  return s;
}
function offsum(t, n, k) {
  let s = 0;
  for (let i = 0; i < n; i++) s += t[i + k] === undefined ? 1000 : t[i + k];
  return s;
}
function fracsum(t, n) {
  let s = 0;
  for (let i = 0; i < n; i++) s += t[i + 0.5] === undefined ? 1 : 2;
  return s;
}
function writeVals(t, vs) {
  for (let i = 0; i < vs.length; i++) t[i] = vs[i];
  const out = [];
  for (let i = 0; i < vs.length; i++) out.push(t[i]);
  return out;
}

for (const K of kinds) {
  const t = fill(new K(64), 64);
  const sub = new K(t.buffer, K.BYTES_PER_ELEMENT * 8, 16);
  console.log(K.name, sum(t, 64), sum(t, 70), offsum(t, 60, 6), fracsum(t, 8),
    sum(sub, 16), sum(sub, 20));
  for (let i = 0; i < 16; i++) sub[i] = sub[i] + 3;
  console.log(K.name, 'sub', sum(t, 64), t[8], t[23], t[24]);
  console.log(K.name, 'vals', writeVals(new K(vals.length), vals).join(','));
}
