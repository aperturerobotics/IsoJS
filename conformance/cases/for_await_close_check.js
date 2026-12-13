const log = []
const badRet = { [Symbol.asyncIterator]() { return { next() { return { value: 1, done: false } }, return() { log.push('r'); return 5 } } } }
try { for await (const x of badRet) break } catch (e) { log.push('bad ' + e.message) }
log.push(Object.prototype.toString.call((function*(){})()))
return log
