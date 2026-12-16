// host: fixture
// A body iterates its chunks; breaking out cancels it.
const out = []
const text = (u) => String.fromCharCode(...u)
for await (const chunk of host.respond('slow').body) out.push(text(chunk))
const r = host.respond('text')
for await (const chunk of r.body) {
  out.push([text(chunk), r.body.locked])
  break
}
out.push([r.body.locked, r.bodyUsed])
out.push(await r.text().catch((e) => [e.name, e.message]))
const l = host.respond('text')
l.body.getReader()
try { l.body[Symbol.asyncIterator]() } catch (e) { out.push([e.name, e.message]) }
const it = host.respond('text').body[Symbol.asyncIterator]()
out.push(Object.keys(it), it.next.name, it.return.name)
out.push(await it.next().then((s) => [text(s.value), s.done]))
out.push(await it.return())
out.push(await it.next())
try {
  for await (const c of host.respond('fail').body) out.push(text(c))
} catch (e) {
  out.push([e.name, e.message])
}
return out
