class A {}
class B extends A { constructor() { function g() { return this } super(); this.r = [g.call(7), (() => typeof this)()] } }
return new B().r
