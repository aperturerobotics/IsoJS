function f() { let x = 1; const g = () => x; x = 2; return g() }
console.log(f())
