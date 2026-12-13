let this_err
class A {}
class B extends A { constructor() { const f = () => this; try { f() } catch (e) { this_err = e.message } super() } }
new B()
return this_err
