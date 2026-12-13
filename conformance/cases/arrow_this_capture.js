// An arrow takes this from the frame that created it, through call, apply,
// bind, nested arrows, built-in callbacks and async arrows.
const o = { v: 1, m() { return [1, 2].map(() => this.v) }, n() { return () => () => this.v }, k() { const a = () => this; return [a() === this, a.call(5) === this, a.apply(7) === this, a.bind(9)() === this] } };
const p = { v: 4, q() { return (async () => this.v)() } };
return [
  o.m(),
  o.n()()(),
  o.k(),
  String((() => this).call(5)),
  [1, 2, 3].reduce((acc) => acc + (this === undefined ? 1 : 0), 0),
  typeof p.q(),
  (function () { return (() => typeof this)() }).call(5),
  (function () { 'use strict'; return (() => this)() }).call('s'),
];
