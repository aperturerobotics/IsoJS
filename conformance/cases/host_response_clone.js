// host: fixture
// clone tees the body: each copy reads every chunk. The stream methods that
// need a WritableStream, Blob or FormData throw.
const out = []
const r = host.respond('slow')
const c = r.clone()
out.push(await Promise.all([r.text(), c.text()]))
const s = host.respond('text')
const reader = s.body.getReader()
try { s.clone() } catch (e) { out.push([e.name, e.message]) }
await reader.read()
const t = host.respond('text')
const tc = t.clone()
await tc.body.cancel()
out.push(await t.text())
out.push([tc.bodyUsed, t.bodyUsed])
const e = host.respond('empty').clone()
out.push([e.status, e.body])
const u = host.respond('text')
try { u.body.tee() } catch (x) { out.push([x.name, x.message]) }
try { u.body.pipeThrough() } catch (x) { out.push([x.name, x.message]) }
out.push(await u.body.pipeTo().catch((x) => [x.name, x.message]))
out.push(u.body.locked)
return out
