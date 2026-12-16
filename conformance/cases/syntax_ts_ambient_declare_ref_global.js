// lang: typescript
declare const nope: number
let r; try { r = nope } catch (e) { r = e.message }
r
