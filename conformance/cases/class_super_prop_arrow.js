class A { get g() { return 'A' + this.k } }
class B extends A { constructor() { super(); this.k = 1; this.f = () => super.g } }
return new B().f()
