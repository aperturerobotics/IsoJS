let x = 1n
x++
x += 5n
const r = []
const n = 3n
for (let i = 0n; i <= n; i++) r.push(String(i))
return [String(x), String(-x), String(~x), String(-7n >> 1n), r, 2n > 1.5, 1n < "2", 0n == "", 1n == 1.5]
