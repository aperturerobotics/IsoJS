// A bound function is named "bound <name>" with the target's length less
// the bound arguments, both read-only own properties.
function f(a, b) {}
const t = (fn) => { try { return fn() } catch (e) { return e.name + ': ' + e.message } };
const d = (x) => JSON.stringify(x);
const bf = f.bind(null, 1);
const anon = [function () {}][0];
return [bf.name, bf.length, Object.getOwnPropertyNames(bf), d(Object.getOwnPropertyDescriptor(bf, 'name')),
  f.bind().bind().name, f.bind(null, 1, 2, 3, 4).length, anon.bind().name, t(() => { bf.name = 'x' }),
  Math.max.bind(null, 1).length, Math.max.bind().name];
