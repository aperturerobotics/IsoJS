// lang: typescript
declare class Q {}
let r; try { r = Q } catch (e) { r = e.message }
r
