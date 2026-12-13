class A { m() { return 'A' } }
class B extends A { m() { const f = () => super.m(); return f() + 'B' } }
return new B().m()
