// lang: typescript
class x {}
function x() { return 1 }
let r; try { r = x() } catch (e) { r = e.message }
[r, String(x).slice(0, 8)]
