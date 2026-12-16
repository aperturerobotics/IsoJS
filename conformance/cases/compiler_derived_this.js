class A {}
class B extends A { constructor() { const f = () => this; super(); this.v = f() === this } }
console.log(new B().v)
