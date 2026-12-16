const p = Math.max.bind(null, 5)
const push = Array.prototype.push.bind([1])
console.log(p(1, 9), p(), push(2, 3), [3, 1, 2].map(Math.abs.bind(null)))
