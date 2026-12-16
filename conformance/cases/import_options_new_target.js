async function f() { return import("x", { with: new.target }); }
console.log(typeof f);
