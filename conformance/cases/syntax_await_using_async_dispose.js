const log = [];
async function f() { { await using x = { async [Symbol.asyncDispose]() { log.push('ad'); } }; log.push('b'); } return log; }
return await f();
