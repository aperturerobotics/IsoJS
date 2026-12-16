const C = class {};
const D = class E {};
console.log(C.name, D.name);
let x; x = class {};
console.log(x.name);
const o = { k: class {} };
console.log(o.k.name);
