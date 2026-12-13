class A { n = 5; f = () => this.n }
const a = new A()
const g = a.f
return g()
