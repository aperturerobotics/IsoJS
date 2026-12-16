const k = "f";
class A { [k] = function () {}; [k + "2"] = class {}; ["g"]; [k + "3"] = () => 1; }
const a = new A();
console.log(a.f.name, a.f2.name, a.g, a.f3.name, Object.keys(a).join());
