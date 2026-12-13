// A named function expression sees its own name, which shadows outer ones.
const g = 'outer'
const fact = function g(n) { return n <= 1 ? 1 : n * g(n - 1) }
const shadow = function h() { let r = typeof h; return r }
const param = function p(p) { return p }
const inner = function q() { return () => q.name }
const o = { m() { return typeof m }, n: function n2() { return n2 === o.n } }
const assign = function a() { try { a = 1; return typeof a } catch (e) { return e.message } }
async function* ag() {}
const gen = function* gg() {}
return [fact(5), shadow(), param(3), inner()(), o.m(), o.n(), assign(), g, typeof ag]
