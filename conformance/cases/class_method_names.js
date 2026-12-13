class A { foo() {} get bar() { return 1 } static baz() {} ['q' + 1]() {} }
const d = Object.getOwnPropertyDescriptor(A.prototype, 'bar')
return [A.prototype.foo.name, d.get.name, A.baz.name, A.prototype.q1.name, Object.keys(A.prototype), A.prototype.constructor === A]
