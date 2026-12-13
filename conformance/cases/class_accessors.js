// known-broken: class methods and accessors unsupported
class A { get v() { return 1 } set v(x) { this._v = x } }
const a = new A()
a.v = 5
return [a.v, a._v]
