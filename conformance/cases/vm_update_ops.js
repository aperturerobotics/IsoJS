let a = 5, b = "5", c = null, d = 1n
a--; b--; c--; d--
let o = { x: "3" }
o.x--
console.log(a, b, c, d, o.x, --o.x)
for (let i = 3; i > 0; i--) console.log(i)
