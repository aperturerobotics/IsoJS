function f(a, b) {}
delete f.name
console.log(Object.getOwnPropertyNames(f), Reflect.ownKeys(f))
function g(a) {}
delete g.length
console.log(Object.getOwnPropertyNames(g))
delete g.name
console.log(Object.getOwnPropertyNames(g))
