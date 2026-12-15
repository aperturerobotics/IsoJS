// A const read placed before its declarator ends sees the dead zone even
// when the const holds a foldable primitive; a later call still reads it.
const out = []
function t(f) { try { out.push(f()) } catch (e) { out.push("E:" + String(e).slice(0, 40)) } }
t(() => { const { p = q } = {}; const q = 1; return p })
t(() => { const [p = q] = []; const q = 1; return p })
t(() => { function g(a = q) { return a } const r = g(); const q = 1; return r })
t(() => { const p = q + 1; const q = 1; return p })
t(() => { const h = () => q; const q = 1; return h() })
t(() => { function g() { return q } const q = 2; return g() + q })
t(() => { const h = () => q; const r = h(); const q = 1; return r })
return out
