// known-broken: super method calls unsupported
class A { m() { return 'A' } }
class B extends A { m() { return super.m() + 'B' } }
return new B().m()
