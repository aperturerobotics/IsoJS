// lang: typescript
let r = []
{ r.push(typeof x); function x() { return 1 } class x {} r.push(typeof x, String(x).slice(0, 5)) }
r
