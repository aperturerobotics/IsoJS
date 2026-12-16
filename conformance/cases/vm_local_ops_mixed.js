function f(a, b) { const c = a + b; const h = 5 - a; const i = a + 3; return [c, h, i] }
console.log(f("x", 1), f(null, true), f([1], {}), f(undefined, 2))
