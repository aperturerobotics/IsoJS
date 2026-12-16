function f() { let n = 3, s = []; for (let i = 0; i < n; i = i * 1) { s.push(i); if (i++ > 5) break } return s.join() } console.log(f())

