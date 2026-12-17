// Requests queued on an async generator while its body runs are answered in
// order once it ends: a queued return waits on its value, a queued throw
// rejects, and a queued next finds the generator done.
async function* g() { await null; yield 1; await null }
const it = g()
const ps = [it.next(), it.next(), it.return(Promise.resolve(5)), it.next(), it.throw(new Error("t")), it.next()]
for (const p of ps) {
  try { console.log(JSON.stringify(await p)) } catch (e) { console.log("rejected", e.message) }
}
async function* h() { await null; return 2 }
const it2 = h()
const qs = [it2.next(), it2.throw(new Error("after")), it2.return(7)]
for (const p of qs) {
  try { console.log(JSON.stringify(await p)) } catch (e) { console.log("rejected", e.message) }
}
