// known-broken: Function.prototype lacks its own length and name
// A closure's name and length are virtual: read-only, hidden, configurable,
// listed after integer keys, deleted by flag, and replaced by a definition.
const t = (fn) => { try { return fn() } catch (e) { return e.name + ': ' + e.message } };
const d = (x) => JSON.stringify(x);
function f(a, b = 1, ...c) {}
f.x = 1;
f[0] = 2;
const g = function (a, b) {};
return [
  Object.getOwnPropertyNames(f),
  d(Object.getOwnPropertyDescriptor(g, 'name')),
  d(Object.getOwnPropertyDescriptor(g, 'length')),
  t(() => { g.name = 'z'; return g.name }),
  t(() => { const h = function () {}; delete h.length; return [h.length, 'length' in h, Object.getOwnPropertyNames(h)] }),
  t(() => { const h = function () {}; delete h.name; h.name = 3; return h.name }),
  t(() => { const h = function () {}; Object.defineProperty(h, 'name', { value: 'q' }); return [h.name, Object.getOwnPropertyNames(h)] }),
  t(() => { const h = function () {}; Object.freeze(h); return d(Object.getOwnPropertyDescriptor(h, 'name')) }),
  t(() => { const h = function () {}; Object.freeze(h); delete h.name }),
  t(() => { const h = function () {}; const o = Object.create(h); o.name = 2; return o.name }),
  Object.keys(f), (function (a, b = 2, c) {}).length, ((...r) => 0).length, (async function (x) {}).length,
];
