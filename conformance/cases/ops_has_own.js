const a = [1, , 3]
console.log(Object.hasOwn(a, 1), Object.hasOwn(a, 2), Object.hasOwn("ab", 1), Object.hasOwn(a, "length"))
