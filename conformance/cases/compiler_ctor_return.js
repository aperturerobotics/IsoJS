class A { constructor() { return { z: 1 } } }
class B extends A { constructor() { super(); return } }
console.log(new B().z)
