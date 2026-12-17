async function g() { await null; return new Error('x').stack }
let p = g()
async function a1() { return await p }
async function a2() { return await p }
a1().then(s => console.log('a1', s)); a2().then(s => console.log('a2', s))
async function h() { await null; throw new Error('y') }
let q = h()
q.then(() => {}, e => console.log('h1', e.stack)); (async () => { try { await q } catch (e) { console.log('h2', e.stack) } })()
