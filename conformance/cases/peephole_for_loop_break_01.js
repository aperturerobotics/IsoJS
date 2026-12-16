function f() { let n = 5, s = []; for (let i = 0; i < n; i++) { if (i == 3) break; s.push(i) } return s.join() }
console.log(f())
function g() { let n = 5, s = []; for (let i = 0; i <= n; i++) { if (i == 1) continue; if (i == 4) break; s.push(i) } return s.join() }
console.log(g())
