const a = { __proto__: { x: 1 }, m() { return super.x } }
const k = "n"
const b = { __proto__: { x: 9 }, [k]: a.m, [k + "2"]: function () { return 2 } }
console.log(b.n(), b.n2(), b.n2.name)
