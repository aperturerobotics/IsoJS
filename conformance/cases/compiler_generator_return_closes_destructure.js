const log = []
const src = { [Symbol.iterator]() { return { next() { return { value: undefined, done: false } }, return() { log.push("closed"); return {} } } } }
function* g() { const [a = yield 1] = src; log.push(a) }
const it = g(); it.next(); log.push(JSON.stringify(it.return(5)))
log
