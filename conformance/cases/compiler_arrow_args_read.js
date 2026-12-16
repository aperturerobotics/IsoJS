function f() { const g = () => arguments[0]; return g() }
console.log(f(7))
