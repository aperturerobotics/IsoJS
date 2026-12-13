const log = []
function* c() { try { yield 1; yield 2 } catch (e) { log.push('c ' + e); yield 'cc' } finally { log.push('c fin') } }
function* b() { try { yield* c() } finally { log.push('b fin') } }
function* a() { yield* b(); yield 'after' }
const x = a(); const r = [x.next(), x.throw('T'), x.next(), x.next()]
const y = a(); y.next(); const rr = y.return('Z')
const z = Array.from(a())
return [r, rr, z, log]
