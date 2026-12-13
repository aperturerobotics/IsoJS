// known-broken: new.target accepted but psychoscript rejects it
class A { constructor() { this.n = new.target.name } }
class B extends A {}
return new B().n
