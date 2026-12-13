// Anonymous functions, arrows and classes take their name from the binding,
// default, assignment or property key they are written to.
const s = Symbol.iterator;
const g = function () {};
const p = (function () {});
let x = () => 1;
var z;
z = function () {};
let q;
q ??= function () {};
const o = { a: function () {}, b: () => 1, m(a) {}, get ga() { return 1 }, set ga(v) {}, n: function own() {} };
const c = { [s]() {}, ['k' + 1]: () => 1, [2]: class {}, get ['g' + 'x']() { return 1 } };
let k = 0;
const key = { toString() { k++; return 'kk' } };
const e = { [key]: function () {} };
function f(a = function () {}) { return a.name }
const { dd = function () {} } = {};
let r;
({ r = () => 1 } = {});
let w;
({ v: w = () => 1 } = {});
const C = class {};
const ga = Object.getOwnPropertyDescriptor(o, 'ga');
return [g.name, p.name, x.name, z.name, q.name, o.a.name, o.b.name, o.m.name, ga.get.name, ga.set.name, o.n.name,
  c[s].name, c.k1.name, c[2].name, Object.getOwnPropertyDescriptor(c, 'gx').get.name,
  [k, e.kk.name], f(), dd.name, r.name, w.name, C.name, (() => {}).name, (function () {}).name];
