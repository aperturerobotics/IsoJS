class A { get x() { return this.v } }
class B extends A { constructor() { super(); this.v = 3 } get y() { return super.x + 1 } }
const o = { __proto__: { get z() { return 5 } }, get w() { return super.z } }
console.log(new B().y, o.w)
