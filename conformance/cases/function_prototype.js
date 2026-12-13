// Function.prototype is a function named "" of length 0 holding toString,
// call, apply, bind and the restricted caller and arguments accessors, and
// Function itself only throws. toString gives a program function's source.
const t = (fn) => { try { return fn() } catch (e) { return e.name + ': ' + e.message } };
const d = (x) => JSON.stringify(x);
function f(a) { return [this === undefined ? 'u' : typeof this, a] }
const o = { m(a, b) { return a }, get g() { return 1 }, async am() {}, *gen() {}, ['k' + 1]: function () {} };
class C { constructor(x) { this.x = x } meth() { return 2 } }
async function af() {}
function* gf() {}
return [
  [typeof Function, Function.name, Function.length, Function.prototype === Object.getPrototypeOf(f), Function.prototype.constructor === Function],
  t(() => Function('return 1')),
  t(() => new Function('return 1')),
  [typeof Function.prototype, t(() => Function.prototype())],
  Object.getOwnPropertyNames(Function.prototype),
  Object.getOwnPropertyNames(Function),
  d(Object.getOwnPropertyDescriptor(Function.prototype, 'name')),
  d(Object.getOwnPropertyDescriptor(Function.prototype, 'length')),
  d(Object.getOwnPropertyDescriptor(Function, 'prototype')),
  t(() => f.caller),
  t(() => { f.caller = 1 }),
  t(() => f.arguments),
  [f.toString(), String(f), Math.max.toString(), f.bind().toString(), (() => 1).toString()],
  [o.m.toString(), Object.getOwnPropertyDescriptor(o, 'g').get.toString(), o.am.toString(), o.gen.toString(), o.k1.toString()],
  [C.toString(), C.prototype.meth.toString(), af.toString(), gf.toString(), `${(x) => x * 2}`],
  [Function.prototype.toString.call(Function.prototype), Function.prototype.toString.call(class {})],
  t(() => Function.prototype.toString.call({})),
  t(() => Function.prototype.toString.call(Object.create(Function.prototype))),
  t(() => Function.prototype.call.call(1)),
  t(() => Function.prototype.apply.call(1)),
  [f.call(), f.call(null, 1), f.apply(null, [2]), f.apply(null), f.apply(null, { length: 1, 0: 3 })],
  t(() => f.apply(null, 5)),
  t(() => f.apply(null, 'ab')),
  String(Math.max.apply(null, [1, , 3])),
  t(() => Math.max.apply(null, { length: 2, get 0() { throw new Error('g') } })),
  [String(Math.max.apply(null, { length: 'x' })), Math.max.apply(null, { length: -5 }), Math.max.apply(null, { length: 2.7, 0: 1, 1: 9 })],
  [Function.prototype.call.length, Function.prototype.apply.length, Function.prototype.bind.length, Function.prototype.toString.length],
  [t(() => f instanceof Function), Function.prototype.call.name, Object.getOwnPropertyDescriptor(Function.prototype, 'caller').get.name],
  [Object.prototype.toString.call(Function.prototype), Function.prototype.bind.call(Math.max).name],
  [t(() => delete Function.prototype.caller), 'caller' in f],
];
