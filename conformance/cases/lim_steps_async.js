// limits: steps=3000
async function tick(i) { await null; return i; }
let s = 0;
for (let i = 0; ; i++) s += await tick(i);
