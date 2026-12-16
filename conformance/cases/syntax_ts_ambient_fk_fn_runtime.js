// lang: typescript
function g() { const r = [typeof x, x()]; function x() { return 1 } class x {} r.push(String(x).slice(0, 5)); return r }
g()
