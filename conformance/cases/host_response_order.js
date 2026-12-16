// host: fixture
// Reads settle through the run's inbox: after the jobs queued before them,
// in the order their chunks arrive.
const log = []
const r = host.respond('slow')
const reader = r.body.getReader()
const a = reader.read().then((s) => log.push('read ' + String.fromCharCode(...s.value)))
const b = reader.read().then((s) => log.push('read ' + String.fromCharCode(...s.value)))
reader.closed.then(() => log.push('closed'))
Promise.resolve().then(() => log.push('job 1')).then(() => log.push('job 2'))
host.later(1).then(() => log.push('later'))
const t = host.respond('text').text().then((x) => log.push('text ' + x))
log.push('sync')
await Promise.all([a, b, t])
log.push(String.fromCharCode(...(await reader.read()).value))
log.push(JSON.stringify(await reader.read()))
await null
await null
return log
