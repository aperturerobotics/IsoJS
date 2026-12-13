async function step(x) { return x + 1 }
let v = 0
for (let i = 0; i < 20000; i++) v = await step(v)
return v
