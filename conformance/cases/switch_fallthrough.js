const r = []
function f(x) { switch (x) { case 1: r.push(1); default: r.push('d'); case 2: r.push(2); break; case 3: r.push(3) } }
f(1); f(9)
return r
