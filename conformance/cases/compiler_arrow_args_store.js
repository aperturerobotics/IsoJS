function f() { const g = () => { arguments = 5; return arguments }; return g() }
console.log(f(1))
