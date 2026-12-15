// Method calls read the method and keep the receiver for the call.
class P { hi() { return "p:" + this.n; } }
const out = [];
const objs = [];
for (let i = 0; i < 4; i++) { const o = new P(); o.n = i; objs.push(o); }
for (const o of objs) out.push(o.hi());
// A shadowing own method after the prototype read is cached.
objs[2].hi = function () { return "own:" + this.n; };
for (const o of objs) out.push(o.hi());
// Replacing the prototype method after the cache filled.
P.prototype.hi = function () { return "p2:" + this.n; };
out.push(objs[0].hi(), objs[2].hi());
// A getter that returns the method sees the receiver as this.
const g = { n: 7, get m() { const self = this; return function () { return self === this ? this.n : -1; }; } };
out.push(g.m());
// Primitive receivers.
out.push("abc".toUpperCase(), (12.5).toFixed(1), true.toString());
// A method named length, and length on arrays and strings.
const L = { length() { return "fn"; } };
out.push(L.length(), [1, 2, 3].length, "ab".length);
// Optional method calls.
const nul = null;
out.push(String(nul?.hi()), String(g.missing?.()));
// A missing method throws a TypeError naming it.
try { objs[0].nope(); } catch (e) { out.push(e instanceof TypeError); }
try { nul.hi(); } catch (e) { out.push(e instanceof TypeError); }
// Polymorphic receivers through one call site.
const shapes = [{ f() { return 1; } }, { a: 0, f() { return 2; } }, new Map(), [9]];
for (const s of shapes) out.push(typeof s.f === "function" ? s.f() : s.constructor.name);
console.log(JSON.stringify(out));
