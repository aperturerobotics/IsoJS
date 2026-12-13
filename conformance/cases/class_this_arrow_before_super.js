class A {}
class B extends A { constructor() { const f = () => this; super(); this.ok = f() === this } }
return new B().ok
