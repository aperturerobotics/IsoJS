function* range(n) { for (let i = 0; i < n; i++) yield i }
let t = 0
for (let r = 0; r < 300; r++) for (const x of range(1000)) t += x
return t
