function f(a, b) { const c = a + b; const d = a - b; const e = a * b; const g = a / b; const h = 5 - a; const i = a + 3; const j = a * 2; const k = a / 4; const l = a - 7; return [c, d, e, g, h, i, j, k, l] }
console.log(f(6, 3), f("6", "3"), f(1n, 2n).length)
try { f(1n, 2) } catch (e) { console.log(e.constructor.name) }
