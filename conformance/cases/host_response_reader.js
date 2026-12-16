// host: fixture
// A reader locks the body and reads it a chunk at a time.
const out = []
const dec = (step) => (step.done ? ['done', step.value] : [String.fromCharCode(...step.value), step.done])
const r = host.respond('text')
const reader = r.body.getReader()
out.push([r.body.locked, r.bodyUsed])
try { r.body.getReader() } catch (e) { out.push([e.name, e.message]) }
out.push(await r.text().catch((e) => [e.name, e.message]))
out.push(await r.body.cancel().catch((e) => [e.name, e.message]))
out.push(dec(await reader.read()))
out.push(r.bodyUsed)
out.push(dec(await reader.read()))
out.push(dec(await reader.read()))
out.push(await reader.closed)
out.push(reader.closed === reader.closed)
reader.releaseLock()
out.push(r.body.locked)
out.push(await reader.read().catch((e) => [e.name, e.message]))
try { host.respond('text').body.getReader({ mode: 'byob' }) } catch (e) { out.push([e.name, e.message]) }

const f = host.respond('fail').body.getReader()
out.push(dec(await f.read()))
out.push(await f.read().catch((e) => [e.name, e.message]))
out.push(await f.closed.catch((e) => [e.name, e.message]))

const c = host.respond('text')
const cr = c.body.getReader()
const closed = cr.closed.then(() => 'closed', (e) => [e.name, e.message])
out.push(await cr.cancel('why'))
out.push(dec(await cr.read()))
out.push(await closed)

const g = host.respond('slow')
const gr = g.body.getReader()
const gc = gr.closed.catch((e) => [e.name, e.message])
const pending = gr.read()
gr.releaseLock()
out.push(await pending.catch((e) => [e.name, e.message]))
out.push(await gc)
out.push(g.body.locked)
return out
