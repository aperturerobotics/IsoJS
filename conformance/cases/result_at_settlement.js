const out = []
async function af() { await null; return 1 }
af().then(v => out.push('then'))
Promise.resolve().then(() => out.push('t1')).then(() => out.push('t2')).then(() => out.push('t3'))
await null
out.push('main')
await null
out.push('main2')
return out
