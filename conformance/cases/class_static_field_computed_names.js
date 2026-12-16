const k = "s";
class A { static [k] = function () {}; static [Symbol.iterator] = () => 1; static [k + "c"] = class { static name = "own"; }; }
console.log(A.s.name, A[Symbol.iterator].name, A.sc.name);
class B { [Symbol.for("q")] = function () {}; [1 + 1] = () => 0; }
const b = new B();
console.log(b[Symbol.for("q")].name, b[2].name);
