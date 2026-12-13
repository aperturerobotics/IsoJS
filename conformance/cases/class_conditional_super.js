class A { constructor(x) { this.x = x } }
class B extends A { constructor(c) { if (c) { super(1) } else { super(2) } this.y = this.x * 10 } }
class C extends A { constructor(c) { if (c) super(3); return this } }
let r = [new B(true).y, new B(false).y]
try { new C(false) } catch (e) { r.push(e.name) }
r.push(new C(true).x)
return r
