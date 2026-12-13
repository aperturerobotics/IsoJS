const log = []
const sync = { [Symbol.iterator]() { let i = 0; return { next() { i++; return { value: i < 3 ? Promise.resolve(i) : Promise.reject('rej' + i), done: i > 4 } }, return() { log.push('sync return'); return {} } } } }
try { for await (const x of sync) log.push('x' + x) } catch (e) { log.push('caught ' + e) }
const sync2 = { [Symbol.iterator]() { let i = 0; return { next() { return { value: i++, done: i > 5 } }, return(v) { log.push('ret2 ' + v); return { value: v, done: true } } } } }
for await (const x of sync2) { if (x == 2) break; log.push('y' + x) }
const asyncIt = { [Symbol.asyncIterator]() { let i = 0; return { next() { return { value: i++, done: i > 4 } }, return() { log.push('async return'); return Promise.resolve({ done: true }) } } } }
for await (const x of asyncIt) { if (x == 1) break }
try { for await (const x of asyncIt) { throw new Error('inner') } } catch (e) { log.push(e.message) }
const badRet = { [Symbol.asyncIterator]() { return { next() { return { value: 1, done: false } }, return() { return 5 } } } }
try { for await (const x of badRet) break } catch (e) { log.push('bad ' + e.message) }
const noRet = { [Symbol.asyncIterator]() { return { next() { return { value: 1, done: false } } } } }
for await (const x of noRet) { log.push('noRet'); break }
try { for await (const x of 5) {} } catch (e) { log.push(e.message) }
try { for await (const x of { [Symbol.asyncIterator]: 3 }) {} } catch (e) { log.push(e.message) }
try { for await (const x of { [Symbol.asyncIterator]() { return 3 } }) {} } catch (e) { log.push(e.message) }
try { for await (const x of { [Symbol.asyncIterator]() { return { next() { return 3 } } } }) {} } catch (e) { log.push(e.message) }
outer: for await (const a of [1, 2]) { for await (const b of [10, 20]) { if (b == 20) continue outer; log.push(a + b) } }
async function f() { for await (const x of sync2) { if (x == 1) return 'ret' } }
log.push(await f())
function* sg() { try { yield 1; yield 2 } finally { log.push('sg finally') } }
for await (const x of sg()) { log.push('sg ' + x); break }
async function* d() { const r = yield* sg(); log.push('delegated ' + r) }
const di = d(); log.push(JSON.stringify([await di.next(), await di.return(4)]))
async function* d2() { try { yield* asyncIt } finally { log.push('d2 fin') } }
const d2i = d2(); await d2i.next(); log.push(JSON.stringify(await d2i.throw(new Error('x')).catch(e => 'thrown ' + e.message)))
return log
