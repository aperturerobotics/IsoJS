const r = []
function f() { for (const x of [1, 2, 3]) { try { if (x == 2) return r; r.push(x) } finally { r.push('f' + x) } } }
return f()
