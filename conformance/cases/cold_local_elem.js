// Element reads at a local index plus a constant, a[i + k] and a[i - k],
// inside loops that call a function, so they run outside the hot loop.
function id(x) { return x; }
function sum(a, k) {
  let s = 0;
  for (let i = 0; i < a.length; i++) { s += id(a[i + 1]) === undefined ? 100 : a[i + 1]; s += a[i - k] === undefined ? 1000 : a[i - k]; }
  return s;
}
console.log(sum([1, 2, 3, 4], 1));
console.log(sum([1, , 3, 4], 2));
Array.prototype[1] = 7;
console.log(sum([1, , 3, 4], 1));
delete Array.prototype[1];
const parts = [];
const str = 'abcdef';
for (let i = 0; i < str.length; i++) parts.push(id(str[i + 1]) + str[i - 1]);
console.log(parts.join(','));
const typed = new Int16Array([5, -6, 7]);
for (let i = 0; i < typed.length; i++) console.log(id(i), typed[i + 1], typed[i - 1]);
const keys = ['1', 1.5, -0, null, true, 2n];
const arr = [10, 20, 30, 40];
for (const j of keys) {
  let k = j;
  try { console.log(id(String(j)), arr[k + 1], arr[k - 1]); } catch (e) { console.log(String(j), e.constructor.name); }
}
const obj = { 1: 'one', 2: 'two', 11: 'eleven' };
for (let i = 0; i < 2; i++) console.log(id(i), obj[i + 1]);
const big = [];
for (let i = 0; i < 5; i++) big[i * 2] = i;
for (let i = 0; i < 8; i++) console.log(id(i), big[i + 1], big[i + 2]);
