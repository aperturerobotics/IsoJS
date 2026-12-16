// host: fixture
// Asynchronous calls settle in the order they were made, interleaved with the
// program's jobs as each await resumes.
const log = []
async function step(n) {
  log.push('start ' + n)
  const [v] = await host.later(n)
  log.push('got ' + v)
  await null
  log.push('after ' + v)
  return v
}
const all = await Promise.all([step(1), step(2), step(3)])
log.push(all)
log.push(await Promise.race([host.later('a'), host.pending('b')]))
return log
