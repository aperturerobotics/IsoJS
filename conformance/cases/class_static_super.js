// known-broken: static super calls unsupported
class A { static s() { return 'sA' } }
class B extends A { static s() { return super.s() + 'B' } }
return B.s()
