const s = "abc";
console.log(s[5], s[1.5], s[-1], s[3]);
for (const b of [null, undefined]) {
  try { b[1] = 2; } catch (e) { console.log(e.name, e.message); }
  try { b["k"] = 2; } catch (e) { console.log(e.name, e.message); }
  const k = "x";
  try { b[k] = 2; } catch (e) { console.log(e.name, e.message); }
}
const ta = new Int16Array(4);
const i = 2;
ta[i] = 70000; ta[1.5] = 3; ta[9] = 1; ta[-1] = 4;
console.log(Array.from(ta), ta[1.5], ta[9]);
const f = new Float64Array(2);
f[0] = "3.5"; f[1] = {valueOf() { return 7; }};
console.log(f[0], f[1]);
const p = Promise.resolve(1);
const { then, catch: c } = p;
console.log(typeof then, typeof c);
const arr = [1, 2];
Object.defineProperty(arr, 2, { value: 3, writable: true, enumerable: true, configurable: true });
Object.defineProperty(arr, 5, { value: 6, writable: true, enumerable: true, configurable: true });
console.log(arr.length, arr[2], arr[5]);
const fr = Object.freeze([1, 2]);
try { "use strict"; fr[0] = 9; } catch (e) { console.log(e.name); }
console.log(fr[0]);
