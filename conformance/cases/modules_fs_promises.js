// global fs = {"name":"host","promises":{"kind":"p","list":[1,null,"x"],"read":true}}
// The fs/promises alias reads the host global fs.promises.
const t = async (f) => { try { return await f() } catch (e) { return [e.name, e.message] } }
const out = []
for (const s of ['fs', 'fs/promises', 'node:fs', 'node:fs/promises', 'fs/promises/x']) {
  out.push([s, await t(() => { const m = require(s); return [typeof m, m && typeof m === 'object' ? Object.keys(m) : m] })])
  out.push([s, await t(async () => { const ns = await import(s); return [Object.keys(ns), typeof ns.default] })])
}
out.push(await t(() => require('fs/promises') === require('fs').promises), await t(() => require('fs/promises') === require('fs/promises')))
return out
