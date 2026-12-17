var o1 = { a: 1 }; console.log(delete o1.b, delete o1.a, delete o1.a);
var o2 = { a: 1, b: 2 }; console.log(delete o2.c);
var e = {}; Object.defineProperty(e, "x", { get() { return 5 }, configurable: true }); console.log(e.x);
var i1 = { a: 1 }; Object.defineProperty(i1, "y", { get() { return 6 } }); console.log(i1.y, Object.keys(i1));
var i2 = { a: 1 }; Object.defineProperty(i2, "a", { value: 9, writable: false }); console.log(i2.a);
var s = { a: 1, b: 2 }; Object.defineProperty(s, "a", { value: 3 }); console.log(s.a);
var s2 = { a: 1, b: 2 }; Object.defineProperty(s2, "a", { value: 4, enumerable: false }); console.log(Object.keys(s2));
const n = { "a b": {} }; try { n["a b"].f() } catch (x) { console.log(x.message) }
try { n["a b"].g.h } catch (x) { console.log(x.message) }
const fr = Object.freeze({ a: 1 }); console.log(Object.isFrozen(fr), Object.getOwnPropertyNames(Object.freeze({})));
const em = {}; for (const k in em) console.log(k); console.log(Object.entries(em).length, JSON.stringify(em));
const d = { a: 1, b: 2 }; delete d.a; delete d.b; d.c = 3; console.log(Object.keys(d));
class C { x = 1; constructor() { this.y = 2 } } class D extends C { z = 3 } console.log(JSON.stringify(new D()));
class E { static a = 1; static b = 2 } console.log(E.a + E.b);
