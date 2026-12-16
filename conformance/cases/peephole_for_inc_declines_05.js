function f() { let n = 3, s = []; for (let i = 0; i < n; i = g(i)) s.push(i); return s.join() } function g(v) { return v + 1 } console.log(f())

