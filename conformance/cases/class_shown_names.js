// console.log shows a class by its own name only when that is a string, and
// an instance by its prototype's constructor only when that is a class.
class A { static name = 5; }
console.log(A);
class B extends A { static name() {} }
console.log(B);
class P { static name = {}; }
class Q extends P {}
console.log(Q);
class D {}
D.prototype.constructor = 5;
console.log(new D());
class E {}
E.prototype.constructor = function F() {};
console.log(new E());
class G { static name = 9; }
console.log(new G());
console.log([A, new G()]);
