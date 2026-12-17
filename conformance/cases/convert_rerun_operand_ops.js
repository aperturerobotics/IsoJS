// Operations rerun after an operand converts by calling the program: a
// BigInt from valueOf in a local subtraction, decrements of members and
// globals, computed writes on null, frozen and plain objects, and element
// reads at a converted offset.
const out = [];
const t = (f) => { try { out.push(String(f())); } catch (e) { out.push('E ' + e.constructor.name + ': ' + e.message); } };
const big = () => ({valueOf() { out.push('v'); return 5n; }});
const num = (n) => ({valueOf() { out.push('n'); return n; }});
const key = (k) => ({toString() { out.push('k'); return k; }});
t(() => { let x = big(); x -= 1; return x; });
t(() => { let x = big(); x = x - 1; return x; });
t(() => { const h = {x: num(3)}; h.x--; return h.x; });
t(() => { const h = {x: num(3)}; --h.x; return h.x; });
t(() => { const h = [num(3)]; h[0]--; return h[0]; });
t(() => { const h = {x: big()}; h.x--; return h.x; });
var g = num(4); t(() => { g--; return g; });
t(() => { null[key('a')] = 1; });
t(() => { undefined[key('a')] = 1; return 'u'; });
t(() => { const o = {}; o[key('a')] = 1; return JSON.stringify(o); });
t(() => { const o = Object.freeze({}); o[key('a')] = 1; return JSON.stringify(o); });
t(() => { 'use strict'; const o = Object.freeze({}); o[key('a')] = 1; return JSON.stringify(o); });
t(() => { const a = [1, 2, 3]; const i = num(0); return a[i + 1]; });
t(() => { const a = [1, 2, 3]; let i = num(1); return a[i - 1]; });
t(() => { const a = [1, 2, 3]; const i = key('0'); return a[i + 1]; });
t(() => { const a = [1, 2, 3]; const i = num(0); a[i + 1] = 9; return a.join(); });
console.log(out.join('\n'));
