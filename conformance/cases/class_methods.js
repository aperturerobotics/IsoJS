// known-broken: class methods unsupported
class A { constructor(x) { this.x = x } get() { return this.x } }
return new A(5).get()
