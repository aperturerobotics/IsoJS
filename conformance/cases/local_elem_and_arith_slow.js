// Element writes through locals: a plain object key, a primitive or promise
// receiver (vm.rs 8113), and three-local arithmetic converting (8406).
function f() {
  const a = {}; const i = {}; const p = 'str'; let j = 1;
  a[i] = 1; console.log(Object.keys(a).join());
  a[i] += 2; console.log(a[i]);
  const k = { toString() { console.log('ts'); return 'kk'; } };
  a[k] = 3; a[k] += 4; a[k]++; console.log(a.kk);
  try { p[j + 1] = 'x'; console.log(p); } catch (e) { console.log(e.constructor.name); }
  try { p[j] = 'x'; console.log(p); } catch (e) { console.log(e.constructor.name); }
  const pr = Promise.resolve(); try { pr[j + 1] = 1; console.log(pr[2]); } catch (e) { console.log(e.constructor.name, e.message); }
  const arr = [1, 2, 3]; arr[k] = 5; arr[i] = 6; console.log(arr.kk, arr[i]);
  const t = arr[j + 1] = 9; console.log(t);
}
f();
function g() {
  let x = { valueOf() { console.log('vo'); return 3; } }, y = 2, z = 0;
  z = x + y; console.log(z);
  z = x - y; console.log(z);
  z = x * y; console.log(z);
  z = x / y; console.log(z);
  z = y + x; console.log(z);
  let s = { toString() { return 's'; }, valueOf() { return 'v'; } }; z = s + y; console.log(z);
}
g();
