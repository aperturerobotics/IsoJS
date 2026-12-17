const p = Promise.resolve({ a: 1 });
const { a, zz } = p;
console.log(a, zz);
let { then: t2 } = p;
console.log(typeof t2);
