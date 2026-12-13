// In sloppy code a plain function declared in a block also binds its name in
// the enclosing function scope (Annex B), undefined until the block starts
// and defines it, unless that scope bound the name earlier. One standing as
// an if branch or a label's body is declared but never defined. Switch cases
// and catch bodies define theirs on entry.
const t = (f) => { try { return f(); } catch (e) { return e.name + ': ' + e.message; } };
const before = typeof g;
{ function g() { return 1; } }
{ function g() { return 2; } }
console.log(before, typeof g, g());
function late() { return typeof h; }
{ function h() {} }
console.log(late());
if (1) function f() { return 7; }
console.log(typeof f, t(() => f()));
lbl: function k() {}
console.log(typeof k);
switch (2) { case 1: function s() { return 's'; } case 2: console.log(s()); }
try { throw 1; } catch (x) { console.log(c()); function c() { return 'c'; } }
console.log(typeof c, typeof s);
var v = 1; { function v() {} } console.log(v);
{ function w() {} } var w; console.log(typeof w);
(function () { { function inner() {} } console.log(typeof inner); })();
const fs = []; for (let i = 0; i < 3; i++) { function q() { return i; } fs.push(q); }
console.log(fs.map((x) => x()).join(), q());
console.log(t(() => { 'use strict'; { function z() {} } return typeof z; }));
console.log((() => { { function* gen() {} } return typeof gen; })());
