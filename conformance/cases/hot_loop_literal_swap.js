// Loops whose bodies swap through array literal patterns and read
// a[i + k] run hot; each must bind and read as the generic path does,
// including when array iteration is patched partway through a loop.
const arr = [];
for (let i = 0; i < 40; i++) arr.push((i * 13) % 17);
for (let r = 0; r < 3; r++) {
  for (let i = 0; i + 1 < arr.length; i += 2) {
    if (arr[i] > arr[i + 1]) [arr[i], arr[i + 1]] = [arr[i + 1], arr[i]];
  }
}
console.log(arr.join(","));

// Holes, strings, non number indices and objects read through the
// generic path from inside the hot loop.
const mixed = [1, , 3, "x", 5];
const out = [];
for (let i = 0; i + 1 < 6; i++) out.push(String(mixed[i + 1]));
console.log(out.join(","));
Array.prototype[1] = "inherited";
const holes = [0, , 2];
const got = [];
for (let i = 0; i < 2; i++) got.push(holes[i + 1]);
console.log(got.join(","));
delete Array.prototype[1];
const str = "hello";
let chars = "";
for (let i = 0; i + 1 < str.length; i++) chars += str[i + 1];
console.log(chars);
const obj = { 1: "a", 2: "b", "1.5": "frac" };
let keys = "";
for (let i = 0; i < 2; i++) keys += obj[i + 1];
console.log(keys);
let fi = 0.5;
const fr = [];
for (let n = 0; n < 2; n++) { fr.push(obj[fi + 1]); fi += 0.5; }
console.log(fr.join(","));

// Swapping plain names and members each iteration.
let a = 1, b = 2, s = 0;
for (let r = 0; r < 20; r++) { [a, b] = [b, a + b & 0xff]; s += a; }
console.log(a, b, s);

// Patching the array iterator mid loop, through locals so the loop
// stays hot, routes later swaps through the generic walk, which calls
// the patched iterator.
const AP = Array.prototype, iter = Symbol.iterator, orig = AP[iter];
function patchMidLoop(AP, iter, orig) {
  let calls = 0;
  const counting = function () { calls++; return orig.call(this); };
  const pairs = [5, 4, 3, 2, 1, 0, 9, 8];
  for (let i = 0; i + 1 < pairs.length; i += 2) {
    if (i === 4) AP[iter] = counting;
    [pairs[i], pairs[i + 1]] = [pairs[i + 1], pairs[i]];
  }
  AP[iter] = orig;
  return pairs.join(",") + " " + calls;
}
console.log(patchMidLoop(AP, iter, orig));

// A patched iterator that yields its own values.
const own = function* () { yield 7; yield 8; };
function ownValues(AP, iter, orig, own) {
  let x = 0, y = 0, sum = 0;
  for (let k = 0; k < 4; k++) {
    if (k === 2) AP[iter] = own;
    [x, y] = [k, k + 1];
    sum = sum * 100 + x * 10 + y;
  }
  AP[iter] = orig;
  return sum;
}
console.log(ownValues(AP, iter, orig, own));

// Restoring the original iterator mid loop still walks generically,
// through the original iterator.
function restoreMidLoop(AP, iter, orig, own) {
  let p = 0, q = 0, t = 0;
  AP[iter] = own;
  for (let k = 0; k < 4; k++) {
    if (k === 2) AP[iter] = orig;
    [p, q] = [k, 5 - k];
    t = t * 100 + p * 10 + q;
  }
  return t;
}
console.log(restoreMidLoop(AP, iter, orig, own));
