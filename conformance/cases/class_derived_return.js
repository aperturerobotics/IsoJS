class A {}
class B extends A { constructor() { super(); return 1 } }
class C extends A { constructor() { return {z: 1} } }
let r = []
try { new B() } catch (e) { r.push(e.name) }
r.push(new C().z)
return r
