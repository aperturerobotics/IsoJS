class A { set v(x) { this._v = x * 2 } get v() { return this._v } }
class B extends A { set v(x) { super.v = x + 1 } get v() { return super.v } }
const b = new B()
b.v = 3
return b.v
