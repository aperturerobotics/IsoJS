async function f() { return import("x", class { static {} }); }
console.log(typeof f);
