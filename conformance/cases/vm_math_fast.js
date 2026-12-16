function f(x, y) { return [+Math.log(x).toFixed(12), Math.fround(x), +Math.sin(x).toFixed(12), +Math.cos(x).toFixed(12), Math.sqrt(x), Math.abs(x), Math.round(x), Math.trunc(x), Math.min(x, y), Math.max(x, y), Math.imul(x, y)] }
console.log(f(2.5, -3), f(-0, 0), f(NaN, 1))
console.log(Math.min("3", 2), Math.max(1, "9"), Math.imul("4", 2), Math.log("e"), Math.abs(), Math.max(), Math.min(1, 2, 3))
