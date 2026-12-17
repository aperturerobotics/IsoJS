// limits: array=4
// Appending at an array's end takes the fast path until the array length
// limit or an index accessor on the prototype chain stops it.
function T(f) { try { console.log(String(f())); } catch (e) { console.log(e.name, e.message); } }
T(() => { const a = []; for (let i = 0; i < 6; i++) a[i] = i; return a.join(); });
T(() => {
  const log = [];
  Object.defineProperty(Array.prototype, '2', { set(v) { log.push('set ' + v); }, configurable: true });
  const a = [0, 1];
  a[2] = 9;
  delete Array.prototype[2];
  return a.length + ' ' + log.join();
});
T(() => { const a = [1]; a[1] = 2; a[2] = 3; a[3] = 4; return a.length; });
