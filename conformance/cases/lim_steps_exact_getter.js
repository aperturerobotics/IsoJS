// limits: steps=62
class P { constructor() { this._x = 1 } get x() { return this._x } get t() { throw new Error("t") } }
const p = new P()
let n = 0
for (let i = 0; i < 20; i++) { n += p.x; try { p.t } catch (e) { n++ } }
return n
