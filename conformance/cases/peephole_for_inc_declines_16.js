function f() { let n = 3, s = [], i = 0; for (i = '0'; i < n; i += 1) { s.push(i); if (s.length > 4) break } return s.join() } console.log(f())

