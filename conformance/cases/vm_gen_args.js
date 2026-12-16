function* g(a, b = 2, ...r) { const x = yield a + b; yield [x, r] }
const it = g(1, undefined, 3, 4)
console.log(it.next().value, it.next("v").value, it.next())
