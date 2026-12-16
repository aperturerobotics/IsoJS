function* g() { yield 1; yield 2 }
console.log([...g()], Array.from(g()), new Set(g()).size, Math.max(...g()))
const [x, ...r] = g()
console.log(x, r)
