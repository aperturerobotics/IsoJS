console.log(JSON.stringify({ a: 1, a: 2 }), JSON.stringify({ a: 1, b: 2, a: 3 }), JSON.stringify({ a: 1, ...{ a: 2 } }));
class A { constructor() { this.x = 1 } }
class B extends A { x = 2 }
console.log(new B().x);
class P { constructor() { this.y = 0; Object.defineProperty(this, "x", { value: 1, writable: false, configurable: true, enumerable: false }) } }
class Q extends P { x = 5 }
const q = new Q(); console.log(q.x, Object.keys(q));
class R { constructor() { this.a = 1; this.b = 2; this.c = 3; this.d = 4; this.e = 5 } }
class S extends R { c = 30; f = 6 }
console.log(JSON.stringify(new S()));
const big = {}; for (let i = 0; i < 70; i++) big["p" + i] = i; console.log(Object.keys(big).length);
class G { constructor() { for (let i = 0; i < 20; i++) this["g" + i] = i } }
class H extends G { g3 = "x"; z = 1 }
console.log(new H().g3);
