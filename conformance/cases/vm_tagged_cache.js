function t(s) { return s }
function f() { return t`a${1}b` }
console.log(f() === f(), Object.isFrozen(f()), f().raw, t`x` === t`x`)
