class A {}
const a = new A()
return [a instanceof A, A.prototype.constructor === A]
