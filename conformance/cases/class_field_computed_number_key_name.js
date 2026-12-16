class B { [1 + 1] = () => 0; ["x"] = function () {}; }
const b = new B();
console.log(b[2].name, b.x.name);
