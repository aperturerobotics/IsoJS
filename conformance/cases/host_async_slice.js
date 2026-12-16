// host: fixture
// limits: slice=5000
// Host calls awaited under a slice limit: each outcome starts a new stretch,
// and a run waiting on the host has no stretch in progress.
async function main() {
  const out = []
  out.push(await host.later(1, 'a'))
  const p = host.later(2)
  const q = host.pending(3)
  out.push(await Promise.all([p, q]))
  try { await host.laterFail('boom') } catch (e) { out.push(String(e)) }
  let n = 0
  for (let i = 0; i < 1000; i++) n += i
  out.push(n, await host.later(n))
  return out
}
main()
