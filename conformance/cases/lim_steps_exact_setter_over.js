// limits: steps=81
class P { set x(v) { this._x = v } set t(v) { throw new Error("t") } }
const p = new P()
let n = 0
for (let i = 0; i < 20; i++) { n += (p.x = i); p.x = 1; try { p.t = i } catch (e) { n++ } }
return n + p._x
