// A collection's key methods called with no argument look up undefined.
const s = new Set([1]);
console.log(s.has(), s.add(undefined).has(), s.has());
const m = new Map([[1, 2]]);
console.log(m.has(), m.get(), m.set(undefined, "u").get(), m.has());
const w = new WeakMap();
console.log(w.has(), w.get());
console.log(s.delete(), s.has(), m.delete(), m.get());
