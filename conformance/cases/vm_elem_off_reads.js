function f(a, i) { return [a[i + 1], a[i - 1], a[i]] }
console.log(f([1, 2, 3], 1), f("abc", 1), f({ 1: "x", 2: "y" }, 1), f([1], NaN), f(new Float64Array([1, 2, 3]), 1))
