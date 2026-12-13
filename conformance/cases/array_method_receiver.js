const out = []
for (const r of [null, undefined, 1, "s", {}, new Map(), () => 1, Promise.resolve()]) { try { Array.prototype.join.call(r) } catch (e) { out.push(String(e)) } }
return out
