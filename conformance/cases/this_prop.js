// A named read of this behaves as this then the read: in methods, plain
// calls, getters, derived constructors before and after super(), and arrows.
class A { constructor() { this.a = 1; } get g() { return this.a + 1; } m() { return this.a + this.g; } }
class B extends A {
  constructor(early) {
    if (early) { try { this.a; } catch (e) { console.log(e.constructor.name); } }
    super();
    this.b = this.a + 10;
  }
}
const b = new B(true);
console.log(b.m(), b.b, b.g);
function plain() { return this === undefined ? "undef" : this.v; }
console.log(plain(), plain.call({ v: 3 }), plain.call(5));
const o = { v: 4, f() { return [1, 2].map(() => this.v); } };
console.log(o.f().join());
console.log((function () { return this.length; }).call("abc"));
try { (function () { "use strict"; return this.x; })(); } catch (e) { console.log(e.constructor.name); }
