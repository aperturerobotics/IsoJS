const obj = Object.create(Object.prototype, { y: { value: 0, writable: true, enumerable: true, configurable: true }, x: { value: 1, configurable: true } });
class Base { constructor() { return obj } }
class D extends Base { x = 5 }
new D();
const d = Object.getOwnPropertyDescriptor(obj, "x");
console.log(obj.x, d.writable, d.enumerable, d.configurable);
const o2 = {}; Object.defineProperties(o2, { a: { value: 1, enumerable: true, configurable: true, writable: true }, b: { value: 2, configurable: true } });
class B2 { constructor() { return o2 } } class D2 extends B2 { b = 9; c = 1 } new D2(); console.log(JSON.stringify(o2), Object.keys(o2));
