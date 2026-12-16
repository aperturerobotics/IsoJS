function c(x, y) { return [x >= y, x !== y, x <= y, x > y, x < y, x != y] }
console.log(c(1, 2), c(2, 2), c("a", "b"), c(NaN, 1), c(1n, 1), c(null, 0), c("10", 9))
