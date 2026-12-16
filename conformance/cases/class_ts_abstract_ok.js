// lang: typescript
abstract class A { abstract m(): void; n() { return 4 } }
class B extends A { m() {} }
new B().n()
