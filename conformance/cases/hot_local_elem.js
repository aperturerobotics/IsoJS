// A loop that reads x = a[i + k] into a local runs the read in the hot loop
// when a holds a present element or an ASCII string unit there; every other
// read (a hole, a typed array, arguments, a non ASCII string,
// an index that is not an integer) leaves the hot loop for the full read.
function window3(a) {
  let s = '';
  for (let i = 1; i < a.length - 1; i++) {
    const p = a[i - 1];
    const x = a[i];
    const n = a[i + 1];
    s += p + '' + x + n + ',';
  }
  return s;
}
console.log(window3([1, 2, 3, 4]));
console.log(window3('abcd'));
console.log(window3('aé\u{1F600}b'));
console.log(window3([1, , 3, , 5]));
console.log(window3(new Int8Array([-1, 2, -3])));

function slope(a) {
  let s = 0;
  for (let i = 1; i < a.length - 1; i++) {
    const p = a[i - 1];
    const n = a[i + 1];
    s += n - p;
    s *= 2;
  }
  return s;
}
console.log(slope([1, 2, 4, 8, 16]), slope([3, , 5]), slope('123'));

function records(a) {
  let n = 0;
  for (let i = 0; i < a.length; i++) {
    const o = a[i];
    if (o.k === 'x' && o.v > 2) n += o.v;
  }
  return n;
}
const recs = [];
for (let i = 0; i < 50; i++) recs.push({ k: i % 3 === 0 ? 'x' : 'y', v: i % 7 });
console.log(records(recs));

function holes() {
  const a = [1, , 3, , 5];
  Array.prototype[3] = 40;
  let s = 0;
  for (let i = 0; i < a.length; i++) {
    const x = a[i];
    if (x !== undefined) s += x;
  }
  delete Array.prototype[3];
  return s;
}
console.log(holes());

function args() {
  let s = 0;
  for (let i = 0; i < arguments.length; i++) {
    const x = arguments[i];
    s += x;
  }
  return s;
}
console.log(args(1, 2, 3));

function keys(a, start, step) {
  let s = '';
  for (let i = start; i < 4; i += step) {
    const x = a[i];
    s += x + ',';
  }
  return s;
}
console.log(keys([5, 6, 7, 8], 0, 1), keys([5, 6, 7, 8], 0.5, 1), keys([5, 6, 7, 8], -0, 2));
console.log(keys([5, 6, 7, 8], '1', 1), keys([5, 6, 7, 8], null, 1), keys([5, 6, 7, 8], true, 1));
console.log(keys('wxyz', 0, 1), keys('wxyz', -1, 1), keys({ 0: 'a', 1: 'b' }, 0, 1));

function fixed(a, k) {
  let s = 0;
  for (let j = 0; j < 3; j++) {
    const x = a[k];
    s += x === undefined ? 1 : x;
  }
  return s;
}
const keyed = [5, 6, 7];
keyed.k = 9;
console.log(fixed(keyed, 1), fixed(keyed, '1'), fixed(keyed, 'k'), fixed(keyed, null), fixed(keyed, true), fixed(keyed, 1.5), fixed('abc', '2'));

function swap(a) {
  for (let i = 0; i < a.length; i++) {
    const x = a[i];
    if (i === 1) a.length = 1;
    a.push === undefined || x;
  }
  return a.length;
}
console.log(swap([1, 2, 3]));

let rope = 'ab';
for (let i = 0; i < 6; i++) rope = rope + String.fromCharCode(99 + i);
console.log(window3(rope));
