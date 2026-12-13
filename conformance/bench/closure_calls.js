const mk = k => x => x + k
const fs = []
for (let i = 0; i < 100; i++) fs.push(mk(i))
let s = 0
for (let j = 0; j < 3000; j++) for (const f of fs) s = f(s) % 1000003
return s
