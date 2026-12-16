// At the top level, await starts an await expression, even before + - [ and /, while a declaration may still bind the name.
const $aw00 = 1
var await = 2
console.log(await + $aw00, await - 1, await [1][0], await /x/.source, await (1))
let o = { await: 1 }
console.log(o.await, await o.await)
function f(await) { return await }
function g() { var await = 4; return await }
console.log(f(2), g())
label: { await 1; break label }
for await (const v of [1]) console.log(v)
try { throw 5 } catch (await) { console.log('caught') }
// Inside an async function, await before + - ~ [ and a regular expression is the operator too.
async function h() { return await + 1 }
console.log(await h(), await -2, await /a=/.source, await /=b/.source, await [3][0], await ~4)
