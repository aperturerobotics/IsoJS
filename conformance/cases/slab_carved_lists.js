// Entry pairs from maps, sets, arrays and objects are separate arrays:
// growing one must not touch its neighbours.
const m = new Map([["a", 1], ["b", 2], ["c", 3]]);
const pairs = [...m];
pairs[0].push("x", "y", "z");
pairs[1][1] = 20;
console.log(JSON.stringify(pairs));
const ae = [...["p", "q", "r"].entries()];
ae[0].push(9); ae[1].length = 1;
console.log(JSON.stringify(ae));
const oe = Object.entries({ k1: 1, k2: 2, k3: 3 });
oe[0].push("more"); oe[1].unshift("front");
console.log(JSON.stringify(oe));
const many = Object.entries(Object.fromEntries(Array.from({ length: 40 }, (_, i) => ["key" + i, i])));
console.log(many.length, JSON.stringify(many[0]), JSON.stringify(many[39]));
const ks = Object.keys({ x: 1, y: 2 }); ks.push("z"); const ks2 = Object.keys({ u: 1 });
console.log(ks.join(), ks2.join());
console.log(Object.keys(Object.fromEntries(Array.from({ length: 30 }, (_, i) => ["n" + i, i]))).length);
console.log(JSON.stringify(Object.entries("hey")), Object.keys("ab").join());

// Rest parameters and arguments: each call's list is its own.
function rest(a, ...r) { r.push(a); return r; }
const r1 = rest(1, 2, 3), r2 = rest(4, 5, 6);
r1.push(100); r2[0] = -5;
console.log(r1.join(), r2.join());
function both(a, ...r) { r[0] = "changed"; return [arguments.length, arguments[1], r.join()]; }
console.log(both(1, 2, 3).join("|"));
function extra(a) { const x = arguments; return () => [x[1], x[2], x.length]; }
const e1 = extra(1, 2, 3), e2 = extra(4, 5, 6);
console.log(e1().join(), e2().join());
function big(...r) { return r.length + r[r.length - 1]; }
console.log(big(...Array.from({ length: 300 }, (_, i) => i)));
const bound = rest.bind(null, "b");
console.log(bound(1, 2).join());

// Spread into an array with and without room.
const src = [1, 2, 3];
const s1 = [...src]; const s2 = [0, ...src, ...src, 4]; s1.push(9);
console.log(s1.join(), s2.join());
const longSpread = [...Array.from({ length: 100 }, (_, i) => i)];
console.log(longSpread.length, longSpread[99]);
console.log(Math.max(...src), String.fromCharCode(...[104, 105]));

// Closures: each keeps its own captured cells.
const fs = [];
for (let i = 0; i < 300; i++) { let c = i; fs.push(() => (c += 1000)); }
fs[0](); fs[299]();
console.log(fs[0](), fs[1](), fs[299]());
function counter() { let a = 0, b = 10, c = 100; return { inc: () => ++a + b + c, dec: () => --b, get: () => [a, b, c] }; }
const c1 = counter(), c2 = counter();
c1.inc(); c1.dec(); c2.inc(); c2.inc();
console.log(c1.get().join(), c2.get().join());

// Objects built up one key at a time, past the shared block's limit.
const objs = [];
for (let j = 0; j < 3; j++) { const o = {}; for (let i = 0; i < 70; i++) o["p" + i] = i * j; objs.push(o); }
delete objs[0].p5; objs[1].extra = "e";
console.log(Object.keys(objs[0]).length, objs[1].p69, objs[1].extra, objs[2].p69, "p5" in objs[0]);
const sp = { ...objs[2], tail: 1 };
console.log(Object.keys(sp).length, sp.p68, sp.tail);
const small = []; for (let i = 0; i < 50; i++) small.push({ a: i, b: i + 1, c: i + 2, d: i + 3, e: i + 4 });
small[3].f = "f"; console.log(small[2].e, small[3].f, small[4].f);
class P { constructor() { this.x = 1; this.y = 2; } }
const ps = [new P(), new P()]; ps[0].z = 3; console.log(JSON.stringify(ps));

// Generators: return and throw on finished and unstarted generators.
function* g() { yield 1; yield 2; }
const it = g(); it.next(); it.next(); it.next();
console.log(JSON.stringify(it.return(7)));
try { it.throw(new Error("after done")); } catch (e) { console.log(e.message); }
const fresh = g();
try { fresh.throw(new TypeError("fresh")); } catch (e) { console.log(e.name, e.message); }
console.log(JSON.stringify(fresh.next()));
function* thrower() { yield 1; throw new RangeError("inside"); }
const t = thrower(); t.next();
try { t.next(); } catch (e) { console.log(e.name, e.message); }
let total = 0; for (const x of (function* () { for (let i = 0; i < 500; i++) yield i; })()) total += x;
console.log(total);
