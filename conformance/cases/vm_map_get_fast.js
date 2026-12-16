const m = new Map([[1, "a"], ["1", "b"], [NaN, "n"]])
function g(k) { return m.get(k) }
console.log(g(1), g("1"), g(NaN), g(), g({}), m.get())
const w = new WeakMap()
console.log(Map.prototype.get.call(m, 1))
