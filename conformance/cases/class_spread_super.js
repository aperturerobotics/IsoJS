class A { constructor(...a) { this.a = a } }
class B extends A { constructor(...x) { super(0, ...x, 9) } }
class C extends A {}
return [new B(1, 2).a, new C(4, 5).a]
