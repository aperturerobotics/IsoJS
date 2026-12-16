const f = (...a) => a.length
console.log(f(...[1, 2], 3, ...[]))
console.log([1, , 3, ...[4]].length)
