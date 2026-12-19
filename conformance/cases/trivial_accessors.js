'use strict';
// Getters that only return this.k and setters that only store their
// argument on this, run on warm caches across shape changes, frozen and
// non-writable targets, inherited and missing keys, and odd receivers.
class P {
  constructor(x) { this._x = x; }
  get x() { return this._x; }
  set x(v) { this._x = v; }
}
const out = [];
const px = Object.getOwnPropertyDescriptor(P.prototype, 'x');
const a = new P(1);
for (let i = 0; i < 5; i++) { a.x = a.x + i; }
out.push(a.x);
out.push((a.x = 'str'), a.x);
const objVal = { n: 7 };
a.x = objVal;
out.push(a.x === objVal, a.x.n);

// Inherited and missing keys go through the frame.
const b = Object.create({ _x: 'inherited' });
out.push(px.get.call(b));
const c = {};
out.push(px.get.call(c));
px.set.call(c, 9);
out.push(c._x, Object.keys(c).join());

// Different shapes in turn, then a key turned into an accessor.
const shapes = [new P(1), { _x: 2, y: 1 }, { y: 0, _x: 3 }, new P(4)];
for (let r = 0; r < 3; r++) {
  for (const s of shapes) out.push(px.get.call(s));
}
const d = new P(5);
d.x; d.x;
Object.defineProperty(d, '_x', { get() { return 'acc'; }, set(v) { out.push('set ' + v); } });
out.push(d.x);
d.x = 6;
delete d._x;
out.push(d.x);

// Frozen and non-writable targets: class code is strict and throws.
const e = new P(1);
e.x = 2; e.x = 3;
Object.freeze(e);
try { e.x = 4; out.push('no throw'); } catch (err) { out.push(err.constructor.name, e.x); }
const f = new P(1);
f.x = 2;
Object.defineProperty(f, '_x', { writable: false });
try { f.x = 5; out.push('no throw'); } catch (err) { out.push(err.constructor.name, f.x); }

// Object literal accessors refuse the same write.
const lit = { _x: 1, get x() { return this._x; }, set x(v) { this._x = v; } };
lit.x = 2; lit.x = 3;
Object.freeze(lit);
try { lit.x = 4; out.push('no throw'); } catch (err) { out.push(err.constructor.name, lit.x); }

// Arrow accessors read the outer this.
const self = { _x: 'outer' };
const g = (function () {
  const o = { _x: 'own' };
  Object.defineProperty(o, 'x', { get: () => this._x, set: (v) => { this._x = v; } });
  return o;
}).call(self);
g.x; g.x = 'set'; g.x = 'set2';
out.push(g.x, g._x, self._x);

// Function and array receivers.
const fn = function () {};
fn._x = 'fn';
Object.defineProperty(fn, 'x', px);
fn.x; fn.x = 'fn2';
out.push(fn.x);
const arr = [];
arr._x = 'arr';
Object.defineProperty(arr, 'x', px);
arr.x; arr.x = 'arr2'; arr.x = 'arr3';
out.push(arr.x, arr._x);

// A setter with an extra parameter and a getter called with arguments.
class Q {
  constructor() { this._y = 0; }
  get y() { return this._y; }
  set y(v) { this._y = v; }
}
const q = new Q();
for (let i = 0; i < 4; i++) q.y = q.y + 1;
out.push(q.y, Object.getOwnPropertyDescriptor(Q.prototype, 'y').get.call(q, 1, 2));

// Bodies that start like the trivial ones but do more.
class R {
  constructor() { this._z = 1; this.count = 0; }
  get z() { return this._z + 1; }
  set z(v) { this._z = v; this.count++; }
  get w() { return this._z; }
  set w(v) { this._z = v; return; }
  set u(v) { this._z = v + 1; }
  set t(v) { this._z = v; return missingName; }
}
const rr = new R();
for (let i = 0; i < 3; i++) { rr.z = rr.z; rr.w = rr.w; rr.u = rr.w; }
out.push(rr.z, rr.w, rr.count);
for (let i = 0; i < 3; i++) {
  try { rr.t = i; out.push('no throw'); } catch (err) { out.push(err.constructor.name, rr.w); }
}
console.log(out.join('|'));
