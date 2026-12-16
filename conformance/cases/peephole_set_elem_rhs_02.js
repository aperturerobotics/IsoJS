function f() { let a = [0, 0, 0], i = 0; a[i + 1] = 5n; a[i] = 2n; return a.join() } console.log(f())

