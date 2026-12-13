class A { constructor() { this.n = new.target.name } }
class B extends A {}
return new B().n
