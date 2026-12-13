class A {}
class B extends A {}
const b = new B()
return [b instanceof B, b instanceof A, Object.getPrototypeOf(B) === A, B.prototype.constructor === B]
