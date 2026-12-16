// lang: typescript
function x() { return 1 }
class x {}
let r; try { r = x() } catch (e) { r = e.message }
[r, x.name, String(x).slice(0, 8)]
