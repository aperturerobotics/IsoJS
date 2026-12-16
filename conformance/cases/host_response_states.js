// host: fixture
// A body's calls after it closes, fails, or its reader lets go, and the two
// halves of a cloned body when the source fails or both halves cancel.
const out = []
const err = (e) => [e.name, e.message]
const dec = (step) => (step.done ? ['done', step.value] : [String.fromCharCode(...step.value), step.done])

// A released reader's cancel finds the stream detached.
const a = host.respond('text').body.getReader()
a.releaseLock()
out.push(await a.cancel('x').catch(err))
out.push(await a.closed.catch(err))

// An iterator's return after it finished ends the body again.
const b = host.respond('text')
const it = b.body[Symbol.asyncIterator]()
out.push(dec((await it.next()).value ? await it.next() : { done: true }))
out.push(await it.return())
out.push(await it.return())
out.push(await it.next())

// Cancelling a body that closed or failed after its reader let go.
const c = host.respond('text')
const cr = c.body.getReader()
while (!(await cr.read()).done) {}
cr.releaseLock()
out.push(await c.body.cancel('late'))
const f = host.respond('fail')
const fr = f.body.getReader()
out.push(dec(await fr.read()))
out.push(await fr.read().catch(err))
fr.releaseLock()
out.push(await f.body.cancel('late').catch(err))
fr.releaseLock()

// Reads queued behind one that fails see the failure.
const g = host.respond('fail').body.getReader()
out.push(await Promise.all([g.read(), g.read(), g.read()].map((p) => p.then(dec, err))))

// Both halves of a failing clone read the failure.
const h = host.respond('fail')
const hc = h.clone()
out.push(await Promise.all([h.text().catch(err), hc.text().catch(err)]))
const k = host.respond('fail')
const kc = k.clone()
out.push(await k.text().catch(err))
out.push(await kc.text().catch(err))

// Both halves cancelled before the source ends cancel the source.
const m = host.respond('slow')
const mc = m.clone()
out.push(await Promise.all([m.body.cancel('one'), mc.body.cancel('two')]))
out.push([m.bodyUsed, mc.bodyUsed])

// A reader's closed after an iterator released it mid read.
const n = host.respond('slow')
const nr = n.body.getReader()
nr.releaseLock()
out.push(await nr.closed.catch(err))
const it2 = n.body[Symbol.asyncIterator]()
const pend = it2.next()
out.push(await it2.return().catch(err))
out.push(await pend.then((s) => s.done, err))
return out
