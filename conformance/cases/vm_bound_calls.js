function f(a, b) { return [this && this.t, a, b] }
const g = f.bind({ t: 1 }, 2)
const h = g.bind({ t: 9 }, 3)
console.log(g(5), h(), [1].map(g), Reflect.apply(g, null, [7]), g.call(null, 8), new g(4).length)
