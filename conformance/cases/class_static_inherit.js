class A { static make() { return new this() } static x = 'ax' }
class B extends A { static y = super.x + '!' }
return [B.make() instanceof B, B.x, B.y]
